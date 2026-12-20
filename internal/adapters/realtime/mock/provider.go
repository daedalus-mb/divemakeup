// Package mock provides a pure-Go, deterministic offline realtime.Provider for
// zero-key, zero-network Tutor vertical-slice verification and Onboarding sandboxes.
package mock

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/realtime"
	"github.com/web-casa/divemakeup/internal/engine/tutor"
)

const (
	mockMicSampleRate    = 16000
	mockOutputSampleRate = 24000
	mockEventBufSize     = 64
)

var (
	// ErrEpochRevoked reports a SubmitTurn targeting an epoch already revoked via CancelTurn (Codex P0-02).
	ErrEpochRevoked = errors.New("mock provider: turn epoch already revoked")
)

// ScriptFunc customizes how MockProvider responds to one TurnInput.
// Return false from emit to stop immediately when cancelled or closed.
type ScriptFunc func(ctx context.Context, in realtime.TurnInput, emit func(realtime.Event) bool)

// Options configures MockProvider behavior for both offline sandboxes and deterministic fault tests.
type Options struct {
	ChunkDelay time.Duration
	Script     ScriptFunc
	DisableUse bool   // When true, suppresses EventUsage emission.
	Language   string // Optional locale ("zh", "zh-TW", "en", "ja", "ko", "de", "es", "fr").
}

type activeTurn struct {
	epoch  uint64
	cancel context.CancelFunc
}

// Provider is a deterministic, zero-network realtime.Provider implementing both SpaceFramePx
// and SpaceTileNorm annotation replay, gentle PCM16 audio output, persisted revocation fencing,
// and race-free Connect/Close synchronization (Codex P0-02, P1-06).
type Provider struct {
	opts Options

	mu              sync.Mutex
	connected       bool
	closed          bool
	policy          config.SessionPolicy
	maxRevokedEpoch uint64
	nextTurnSeq     uint64
	activeTurns     map[uint64]activeTurn

	events    chan realtime.Event
	closeCh   chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
}

// NewProvider creates an offline MockProvider ready for Connect().
func NewProvider(opts Options) *Provider {
	return &Provider{
		opts:        opts,
		activeTurns: make(map[uint64]activeTurn),
		events:      make(chan realtime.Event, mockEventBufSize),
		closeCh:     make(chan struct{}),
	}
}

func (p *Provider) Name() string {
	return string(config.ProviderMock)
}

func (p *Provider) Capabilities() realtime.ProviderCapabilities {
	return realtime.ProviderCapabilities{
		SupportsOnDemandTurnImage:     true,
		SupportsContinuousVideo:       false,
		SupportsAudioInput:            true,
		SupportsAudioOutput:           true,
		SupportsStructuredAnnotations: true,
		SupportsSessionResumption:     false,
		SupportsResponseCancel:        true,
		SupportsAudioTruncate:         false,
		SupportsTextTurn:              true,
		MaxImageBase64Bytes:           256 * 1024,
		TargetMicSampleRate:           mockMicSampleRate,
		OutputSampleRate:              mockOutputSampleRate,
	}
}

func (p *Provider) Connect(ctx context.Context, policy config.SessionPolicy) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errors.New("mock provider: closed")
	}
	p.policy = policy
	p.connected = true
	// Register Connect's ready-event emission in p.wg BEFORE unlocking so Close() can never
	// close p.events while Connect() is emitting (Codex P1-06).
	p.wg.Add(1)
	p.mu.Unlock()
	defer p.wg.Done()

	if !p.emit(ctx, realtime.Event{
		Kind:       realtime.EventSessionReady,
		SessionID:  policy.SessionID(),
		Epoch:      policy.Epoch(),
		ObservedAt: time.Now(),
	}) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("mock provider: closed during connect")
	}
	return nil
}

func (p *Provider) SubmitTurn(ctx context.Context, in realtime.TurnInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errors.New("mock provider: closed")
	}
	if !p.connected {
		p.mu.Unlock()
		return errors.New("mock provider: not connected")
	}
	// Atomically reject revoked epochs even if CancelTurn arrived before SubmitTurn (Codex P0-02).
	if in.Epoch == 0 || in.Epoch <= p.maxRevokedEpoch {
		p.mu.Unlock()
		return ErrEpochRevoked
	}

	turnCtx, cancel := context.WithCancel(context.Background())
	p.nextTurnSeq++
	turnKey := p.nextTurnSeq
	p.activeTurns[turnKey] = activeTurn{epoch: in.Epoch, cancel: cancel}
	p.wg.Add(1)
	p.mu.Unlock()

	go func() {
		defer p.wg.Done()
		defer func() {
			p.mu.Lock()
			delete(p.activeTurns, turnKey)
			p.mu.Unlock()
			cancel()
		}()

		emitFn := func(ev realtime.Event) bool {
			return p.emit(turnCtx, ev)
		}
		if p.opts.Script != nil {
			p.opts.Script(turnCtx, in, emitFn)
			return
		}
		p.runDefaultFlyerScript(turnCtx, in, emitFn)
	}()

	return nil
}

func (p *Provider) CancelTurn(_ context.Context, prevEpoch, _ uint64) error {
	p.mu.Lock()
	if prevEpoch > p.maxRevokedEpoch {
		p.maxRevokedEpoch = prevEpoch
	}
	var toCancel []context.CancelFunc
	for k, turn := range p.activeTurns {
		if turn.epoch <= prevEpoch {
			toCancel = append(toCancel, turn.cancel)
			delete(p.activeTurns, k)
		}
	}
	p.mu.Unlock()

	for _, fn := range toCancel {
		fn()
	}
	return nil
}

func (p *Provider) Events() <-chan realtime.Event {
	return p.events
}

func (p *Provider) Close() error {
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		var toCancel []context.CancelFunc
		for k, turn := range p.activeTurns {
			toCancel = append(toCancel, turn.cancel)
			delete(p.activeTurns, k)
		}
		p.mu.Unlock()

		for _, fn := range toCancel {
			fn()
		}
		close(p.closeCh)
		p.wg.Wait()
		close(p.events)
	})
	return nil
}

func (p *Provider) emit(ctx context.Context, ev realtime.Event) bool {
	if ev.ObservedAt.IsZero() {
		ev.ObservedAt = time.Now()
	}
	select {
	case <-ctx.Done():
		return false
	case <-p.closeCh:
		return false
	case p.events <- ev:
		return true
	}
}

func (p *Provider) sleepChunk(ctx context.Context) bool {
	if p.opts.ChunkDelay <= 0 {
		select {
		case <-ctx.Done():
			return false
		case <-p.closeCh:
			return false
		default:
			return true
		}
	}
	t := time.NewTimer(p.opts.ChunkDelay)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-p.closeCh:
		return false
	case <-t.C:
		return true
	}
}

type sandboxLocaleScript struct {
	chunks []string
	labels [3]string
}

var mockSandboxScripts = map[string]map[string]sandboxLocaleScript{
	tutor.SandboxFlyerAnnotateID: {
		"zh": {
			chunks: []string{
				"发现海报 3 处错误：",
				"1) 2月30日为无效日期，",
				"2) 时间 14:00 - 13:00 倒置，",
				"3) 链接 htp:// 缺少一个 t。",
			},
			labels: [3]string{
				"无效日期（2 月 30 日）",
				"倒置时间（14:00 - 13:00）",
				"错误链接协议（htp://）",
			},
		},
		"zh-TW": {
			chunks: []string{
				"發現海報 3 處錯誤：",
				"1) 2月30日為無效日期，",
				"2) 時間 14:00 - 13:00 倒置，",
				"3) 連結 htp:// 缺少一個 t。",
			},
			labels: [3]string{
				"無效日期（2 月 30 日）",
				"倒置時間（14:00 - 13:00）",
				"錯誤連結通訊協定（htp://）",
			},
		},
		"en": {
			chunks: []string{
				"Found 3 flyer mistakes: ",
				"1) Feb 30 is an invalid date, ",
				"2) 14:00 - 13:00 is reversed, ",
				"3) htp:// is missing a t.",
			},
			labels: [3]string{
				"Invalid date (Feb 30)",
				"Reversed time (14:00 - 13:00)",
				"Broken RSVP URL (htp://)",
			},
		},
		"ja": {
			chunks: []string{
				"ポスターに 3 つの誤りがあります：",
				"1) 2月30日は無効な日付です、",
				"2) 14:00 - 13:00 の時間が逆転しています、",
				"3) htp:// は t が 1 つ足りません。",
			},
			labels: [3]string{
				"無効な日付（2月30日）",
				"逆転した時間（14:00 - 13:00）",
				"不正なリンク形式（htp://）",
			},
		},
		"ko": {
			chunks: []string{
				"포스터에서 3가지 오류를 찾았습니다: ",
				"1) 2월 30일은 잘못된 날짜입니다, ",
				"2) 14:00 - 13:00 시간이 역전되었습니다, ",
				"3) htp:// 에 t가 하나 빠졌습니다.",
			},
			labels: [3]string{
				"잘못된 날짜 (2월 30일)",
				"역전된 시간 (14:00 - 13:00)",
				"잘못된 링크 프로토콜 (htp://)",
			},
		},
		"de": {
			chunks: []string{
				"3 Fehler im Flyer gefunden: ",
				"1) Der 30. Februar ist kein gültiges Datum, ",
				"2) 14:00 - 13:00 ist vertauscht, ",
				"3) Bei htp:// fehlt ein t.",
			},
			labels: [3]string{
				"Ungültiges Datum (30. Feb.)",
				"Vertauschte Zeit (14:00 - 13:00)",
				"Fehlerhafter RSVP-Link (htp://)",
			},
		},
		"es": {
			chunks: []string{
				"Se encontraron 3 errores en el folleto: ",
				"1) El 30 de febrero no es una fecha válida, ",
				"2) 14:00 - 13:00 está invertido, ",
				"3) A htp:// le falta una t.",
			},
			labels: [3]string{
				"Fecha no válida (30 de feb.)",
				"Hora invertida (14:00 - 13:00)",
				"Enlace RSVP incorrecto (htp://)",
			},
		},
		"fr": {
			chunks: []string{
				"3 erreurs trouvées sur l'affiche : ",
				"1) Le 30 février est une date invalide, ",
				"2) 14:00 - 13:00 est inversé, ",
				"3) Il manque un t à htp://.",
			},
			labels: [3]string{
				"Date invalide (30 fév.)",
				"Horaire inversé (14:00 - 13:00)",
				"Lien RSVP invalide (htp://)",
			},
		},
	},
	tutor.SandboxGuideFinderID: {
		"zh": {
			chunks: []string{
				"已定位调音台 3 个控件：",
				"1) 左上角的输入增益，",
				"2) 中间的降噪门限，",
				"3) 右下角的导出主母带按钮。",
			},
			labels: [3]string{
				"输入增益（+0dB）",
				"降噪门限（-42dB）",
				"导出主母带（WAV）",
			},
		},
		"zh-TW": {
			chunks: []string{
				"已定位調音台 3 個控制項：",
				"1) 左上角的輸入增益，",
				"2) 中間的降噪門限，",
				"3) 右下角的匯出主母帶按鈕。",
			},
			labels: [3]string{
				"輸入增益（+0dB）",
				"降噪門限（-42dB）",
				"匯出主母帶（WAV）",
			},
		},
		"en": {
			chunks: []string{
				"Located 3 audio desk controls: ",
				"1) Input Gain Trim at top-left, ",
				"2) Noise Gate Threshold at center, ",
				"3) Export Master WAV at bottom-right.",
			},
			labels: [3]string{
				"Input Gain Trim (INPUT GAIN +0DB)",
				"Noise Gate Threshold (NOISE GATE -42DB)",
				"Export Master (EXPORT MASTER WAV)",
			},
		},
		"ja": {
			chunks: []string{
				"ミキサー上の 3 つの操作箇所を見つけました：",
				"1) 左上の入力ゲイン、",
				"2) 中央のノイズゲートしきい値、",
				"3) 右下のマスター書き出し（WAV）。",
			},
			labels: [3]string{
				"入力ゲイン（+0dB）",
				"ノイズゲートしきい値（-42dB）",
				"マスター書き出し（WAV）",
			},
		},
		"ko": {
			chunks: []string{
				"오디오 콘솔의 3가지 제어 항목을 찾았습니다: ",
				"1) 왼쪽 상단의 입력 게인, ",
				"2) 중앙의 노이즈 게이트 임계값, ",
				"3) 오른쪽 하단의 마스터 내보내기(WAV).",
			},
			labels: [3]string{
				"입력 게인 (+0dB)",
				"노이즈 게이트 임계값 (-42dB)",
				"마스터 내보내기 (WAV)",
			},
		},
		"de": {
			chunks: []string{
				"3 Mischpult-Steuerelemente gefunden: ",
				"1) Eingangsverstärkung oben links, ",
				"2) Noise-Gate-Schwelle in der Mitte, ",
				"3) Master exportieren (WAV) unten rechts.",
			},
			labels: [3]string{
				"Eingangsverstärkung (+0dB)",
				"Noise-Gate-Schwelle (-42dB)",
				"Master exportieren (WAV)",
			},
		},
		"es": {
			chunks: []string{
				"Se localizaron 3 controles de la mesa de audio: ",
				"1) Ganancia de entrada arriba a la izquierda, ",
				"2) Umbral de puerta de ruido en el centro, ",
				"3) Exportar máster (WAV) abajo a la derecha.",
			},
			labels: [3]string{
				"Ganancia de entrada (+0dB)",
				"Umbral de puerta de ruido (-42dB)",
				"Exportar máster (WAV)",
			},
		},
		"fr": {
			chunks: []string{
				"3 commandes de la console audio repérées : ",
				"1) Gain d'entrée en haut à gauche, ",
				"2) Seuil du noise gate au centre, ",
				"3) Exporter le master (WAV) en bas à droite.",
			},
			labels: [3]string{
				"Gain d'entrée (+0dB)",
				"Seuil du noise gate (-42dB)",
				"Exporter le master (WAV)",
			},
		},
	},
	tutor.SandboxMockFormID: {
		"zh": {
			chunks: []string{
				"只读检查发现报销单 3 处异常：",
				"1) USX 不是有效的币种代码，",
				"2) 总金额 -420.00 不能为负数，",
				"3) 缺少发票附件。",
			},
			labels: [3]string{
				"无效币种代码（USX）",
				"负数报销总额（-420.00）",
				"缺少发票附件",
			},
		},
		"zh-TW": {
			chunks: []string{
				"唯讀檢查發現報銷單 3 處異常：",
				"1) USX 不是有效的幣別代碼，",
				"2) 總金額 -420.00 不能為負數，",
				"3) 缺少發票附件。",
			},
			labels: [3]string{
				"無效幣別代碼（USX）",
				"負數報銷總額（-420.00）",
				"缺少發票附件",
			},
		},
		"en": {
			chunks: []string{
				"Found 3 expense form issues (read-only): ",
				"1) USX is not a valid currency code, ",
				"2) Total amount -420.00 cannot be negative, ",
				"3) Receipt attachment is missing.",
			},
			labels: [3]string{
				"Invalid currency code (USX)",
				"Negative total amount (-420.00)",
				"Missing receipt attachment (MISSING)",
			},
		},
		"ja": {
			chunks: []string{
				"読み取り専用チェックで経費申請に 3 件の不備が見つかりました：",
				"1) USX は無効な通貨コードです、",
				"2) 合計金額 -420.00 は負の値にできません、",
				"3) 領収書が未添付です。",
			},
			labels: [3]string{
				"無効な通貨コード（USX）",
				"負の合計金額（-420.00）",
				"領収書が未添付です",
			},
		},
		"ko": {
			chunks: []string{
				"읽기 전용 점검에서 경비 양식 오류 3건을 찾았습니다: ",
				"1) USX는 유효한 통화 코드가 아닙니다, ",
				"2) 총액 -420.00은 음수일 수 없습니다, ",
				"3) 영수증 첨부가 누락되었습니다.",
			},
			labels: [3]string{
				"잘못된 통화 코드 (USX)",
				"음수 총액 (-420.00)",
				"영수증 첨부가 누락되었습니다",
			},
		},
		"de": {
			chunks: []string{
				"3 Probleme im Spesenformular gefunden (schreibgeschützt): ",
				"1) USX ist kein gültiger Währungscode, ",
				"2) Der Gesamtbetrag -420.00 darf nicht negativ sein, ",
				"3) Ein Beleg fehlt.",
			},
			labels: [3]string{
				"Ungültiger Währungscode (USX)",
				"Negativer Gesamtbetrag (-420.00)",
				"Fehlender Beleg",
			},
		},
		"es": {
			chunks: []string{
				"Se encontraron 3 problemas en el formulario de gastos (solo lectura): ",
				"1) USX no es un código de moneda válido, ",
				"2) El importe total -420.00 no puede ser negativo, ",
				"3) Falta el recibo adjunto.",
			},
			labels: [3]string{
				"Código de moneda no válido (USX)",
				"Importe total negativo (-420.00)",
				"Falta el recibo adjunto",
			},
		},
		"fr": {
			chunks: []string{
				"3 anomalies détectées dans la note de frais (lecture seule) : ",
				"1) USX n'est pas un code devise valide, ",
				"2) Le montant total -420.00 ne peut pas être négatif, ",
				"3) Le justificatif est manquant.",
			},
			labels: [3]string{
				"Code devise invalide (USX)",
				"Montant total négatif (-420.00)",
				"Justificatif manquant",
			},
		},
	},
}

func (p *Provider) resolveLocale(inText string) string {
	if code := config.NormalizeLanguageCode(p.opts.Language); code != "" && code != "system" {
		return code
	}
	p.mu.Lock()
	polLang := p.policy.ResponseLanguage()
	p.mu.Unlock()
	if code := config.NormalizeLanguageCode(polLang); code != "" && code != "system" {
		return code
	}
	return inferLocaleFromText(inText)
}

func inferLocaleFromText(text string) string {
	s := strings.TrimSpace(text)
	if s == "" {
		return "en"
	}
	hasHan := false
	for _, r := range s {
		switch {
		case unicode.In(r, unicode.Hiragana, unicode.Katakana):
			return "ja"
		case unicode.In(r, unicode.Hangul):
			return "ko"
		case unicode.In(r, unicode.Han):
			hasHan = true
		}
	}
	if hasHan {
		return "zh"
	}
	return "en"
}

func lookupSandboxScript(sandboxID, locale string) sandboxLocaleScript {
	byLocale, ok := mockSandboxScripts[sandboxID]
	if !ok {
		byLocale = mockSandboxScripts[tutor.SandboxFlyerAnnotateID]
	}
	if sc, ok := byLocale[locale]; ok {
		return sc
	}
	return byLocale["en"]
}

func (p *Provider) runDefaultFlyerScript(ctx context.Context, in realtime.TurnInput, emit func(realtime.Event) bool) {
	spec := tutor.FlyerSandboxSpec()
	if in.Observation != nil && len(in.Observation.Layout.Tiles) > 0 {
		if matched, ok := tutor.SandboxByDisplayID(in.Observation.Layout.Tiles[0].DisplayID); ok {
			spec = matched
		}
	}

	locale := p.resolveLocale(in.Text)
	localized := lookupSandboxScript(spec.ID, locale)
	chunks := localized.chunks
	full := ""
	for _, c := range chunks {
		if !p.sleepChunk(ctx) {
			return
		}
		full += c
		if !emit(realtime.Event{
			Kind:      realtime.EventTranscriptDelta,
			SessionID: in.SessionID,
			Epoch:     in.Epoch,
			TurnID:    in.TurnID,
			Text:      c,
		}) {
			return
		}
	}
	if !emit(realtime.Event{
		Kind:      realtime.EventTranscriptDone,
		SessionID: in.SessionID,
		Epoch:     in.Epoch,
		TurnID:    in.TurnID,
		Text:      full,
	}) {
		return
	}

	// Emit two deterministic annotation batches when an observation is attached:
	// Batch 1 exercises SpaceFramePx (rect + circle + label);
	// Batch 2 exercises SpaceTileNorm [0..1000] (rect + line + platter).
	if in.Observation != nil && len(in.Observation.Layout.Tiles) > 0 && len(spec.Targets) >= 3 {
		tile := in.Observation.Layout.Tiles[0]
		if !p.sleepChunk(ctx) {
			return
		}

		// Target 1 -> SpaceFramePx rect + label.
		dTarget := spec.Targets[0].LogicalRect
		dTL, err1 := in.Observation.Layout.MapDesktopLogicalToModel(tile.DisplayID, domain.Point{X: dTarget.X, Y: dTarget.Y})
		dBR, err2 := in.Observation.Layout.MapDesktopLogicalToModel(tile.DisplayID, domain.Point{X: dTarget.X + dTarget.Width, Y: dTarget.Y + dTarget.Height})

		// Target 2 -> SpaceFramePx circle at exact center.
		tTarget := spec.Targets[1].LogicalRect
		tCenter, err3 := in.Observation.Layout.MapDesktopLogicalToModel(tile.DisplayID, domain.Point{
			X: tTarget.X + tTarget.Width/2,
			Y: tTarget.Y + tTarget.Height/2,
		})
		tRadiusPx := 36.0 * (tile.ContentTileRect().Height / tile.LogicalBounds.Height)

		idBox1, idLbl1, idCir2 := spec.ID+"-target1-box", spec.ID+"-target1-label", spec.ID+"-target2-circle"
		idBox3, idArr3, idNote3 := spec.ID+"-target3-box", spec.ID+"-target3-arrow", spec.ID+"-target3-note"
		if spec.ID == tutor.SandboxFlyerAnnotateID {
			idBox1, idLbl1, idCir2 = "flyer-date-box", "flyer-date-label", "flyer-time-circle"
			idBox3, idArr3, idNote3 = "flyer-rsvp-box", "flyer-rsvp-arrow", "flyer-rsvp-note"
		}

		if err1 == nil && err2 == nil && err3 == nil {
			if !emit(realtime.Event{
				Kind:      realtime.EventAnnotationBatch,
				SessionID: in.SessionID,
				Epoch:     in.Epoch,
				TurnID:    in.TurnID,
				AnnotationEnv: dsl.AnnotationEnvelope{
					SessionID:       in.SessionID,
					Epoch:           in.Epoch,
					TurnID:          in.TurnID,
					ObservationID:   in.Observation.ObservationID,
					DisplayRevision: in.Observation.DisplayRevision,
					TargetRevision:  in.Observation.TargetRevision,
					TileID:          tile.DisplayID,
					Space:           dsl.SpaceFramePx,
				},
				Annotations: []dsl.AnnotationCommand{
					{
						Op:     dsl.AnnotRect,
						ID:     idBox1,
						Points: []domain.Point{dTL, dBR},
						Color:  "red",
					},
					{
						Op:     dsl.AnnotLabel,
						ID:     idLbl1,
						Points: []domain.Point{dTL},
						Color:  "red",
						Text:   localized.labels[0],
					},
					{
						Op:     dsl.AnnotCircle,
						ID:     idCir2,
						Points: []domain.Point{tCenter},
						Radius: tRadiusPx,
						Color:  "amber",
					},
				},
			}) {
				return
			}
		}

		// Target 3 -> SpaceTileNorm [0..1000] rect + arrow line + platter.
		if !p.sleepChunk(ctx) {
			return
		}
		rTarget := spec.Targets[2].LogicalRect
		nx0 := (rTarget.X / spec.LogicalSize.Width) * 1000.0
		ny0 := (rTarget.Y / spec.LogicalSize.Height) * 1000.0
		nx1 := ((rTarget.X + rTarget.Width) / spec.LogicalSize.Width) * 1000.0
		ny1 := ((rTarget.Y + rTarget.Height) / spec.LogicalSize.Height) * 1000.0
		ncx := ((rTarget.X + rTarget.Width/2) / spec.LogicalSize.Width) * 1000.0
		ncy := ((rTarget.Y + rTarget.Height/2) / spec.LogicalSize.Height) * 1000.0

		if !emit(realtime.Event{
			Kind:      realtime.EventAnnotationBatch,
			SessionID: in.SessionID,
			Epoch:     in.Epoch,
			TurnID:    in.TurnID,
			AnnotationEnv: dsl.AnnotationEnvelope{
				SessionID:       in.SessionID,
				Epoch:           in.Epoch,
				TurnID:          in.TurnID,
				ObservationID:   in.Observation.ObservationID,
				DisplayRevision: in.Observation.DisplayRevision,
				TargetRevision:  in.Observation.TargetRevision,
				TileID:          tile.DisplayID,
				Space:           dsl.SpaceTileNorm,
			},
			Annotations: []dsl.AnnotationCommand{
				{
					Op:     dsl.AnnotRect,
					ID:     idBox3,
					Points: []domain.Point{{X: nx0, Y: ny0}, {X: nx1, Y: ny1}},
					Color:  "blue",
				},
				{
					Op:     dsl.AnnotLine,
					ID:     idArr3,
					Points: []domain.Point{{X: ncx, Y: math.Max(0, ny0-90)}, {X: ncx, Y: ncy}},
					Color:  "blue",
				},
				{
					Op:     dsl.AnnotPlatter,
					ID:     idNote3,
					Points: []domain.Point{{X: nx0, Y: ny0}},
					Color:  "blue",
					Text:   localized.labels[2],
				},
			},
		}) {
			return
		}
	}

	// Emit 3 short deterministic 20ms PCM16LE mono 24 kHz voice frames (960 bytes each).
	frame := synthMockVoiceFrame(mockOutputSampleRate, 20*time.Millisecond, 440)
	for i := 0; i < 3; i++ {
		if !p.sleepChunk(ctx) {
			return
		}
		if !emit(realtime.Event{
			Kind:       realtime.EventAudioDelta,
			SessionID:  in.SessionID,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			AudioPCM16: frame,
		}) {
			return
		}
	}
	if !emit(realtime.Event{
		Kind:      realtime.EventAudioDone,
		SessionID: in.SessionID,
		Epoch:     in.Epoch,
		TurnID:    in.TurnID,
	}) {
		return
	}

	if !p.opts.DisableUse {
		if !emit(realtime.Event{
			Kind:       realtime.EventUsage,
			SessionID:  in.SessionID,
			Epoch:      in.Epoch,
			TurnID:     in.TurnID,
			ResponseID: "mock-resp-" + in.TurnID,
			Usage: &realtime.UsageDelta{
				ResponseID:       "mock-resp-" + in.TurnID,
				InputTokens:      128,
				OutputTokens:     64,
				ConfirmedCostUSD: 0,
			},
		}) {
			return
		}
	}

	_ = emit(realtime.Event{
		Kind:      realtime.EventTurnComplete,
		SessionID: in.SessionID,
		Epoch:     in.Epoch,
		TurnID:    in.TurnID,
	})
}

func synthMockVoiceFrame(sampleRate int, dur time.Duration, freqHz float64) []byte {
	samples := int(math.Round(float64(sampleRate) * dur.Seconds()))
	if samples <= 0 {
		samples = 480
	}
	pcm := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		t := float64(i) / float64(sampleRate)
		v := math.Sin(2*math.Pi*freqHz*t) * 0.15
		s16 := int16(math.Round(v * 32767.0))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(s16))
	}
	return pcm
}
