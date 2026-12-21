package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

//go:embed app-icon.png
var approvalAppIconPNG []byte

// Self-contained 8-locale resolution for isolated cmd/dive-approval (AGENTS.md §2.3: never imports internal/ui).
func normalizeApprovalLocaleTag(raw string) string {
	s := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(raw, "_", "-")))
	if idx := strings.IndexAny(s, ".@"); idx >= 0 {
		s = s[:idx]
	}
	switch {
	case s == "zh-tw" || s == "zh-hk" || s == "zh-mo" || strings.HasPrefix(s, "zh-hant"):
		return "zh-TW"
	case s == "zh" || s == "zh-cn" || s == "zh-sg" || strings.HasPrefix(s, "zh-hans") || strings.HasPrefix(s, "zh-"):
		return "zh"
	case s == "ja" || strings.HasPrefix(s, "ja-"):
		return "ja"
	case s == "de" || strings.HasPrefix(s, "de-"):
		return "de"
	case s == "ko" || strings.HasPrefix(s, "ko-"):
		return "ko"
	case s == "es" || strings.HasPrefix(s, "es-"):
		return "es"
	case s == "fr" || strings.HasPrefix(s, "fr-"):
		return "fr"
	case s == "en" || strings.HasPrefix(s, "en-"):
		return "en"
	default:
		return ""
	}
}

func isCLocale(raw string) bool {
	u := strings.ToUpper(strings.TrimSpace(raw))
	return u == "C" || u == "POSIX" || strings.HasPrefix(u, "C.") || strings.HasPrefix(u, "POSIX.")
}

func matchApprovalLang(locales ...string) string {
	for _, raw := range locales {
		for _, part := range strings.Split(raw, ":") {
			if code := normalizeApprovalLocaleTag(part); code != "" {
				return code
			}
		}
	}
	return ""
}

func resolveApprovalLang(locales ...string) string {
	if code := matchApprovalLang(locales...); code != "" {
		return code
	}
	return "en"
}

func resolveApprovalLangFromEnv(osLocales ...string) string {
	// Explicit app override env var takes highest priority.
	if v := strings.TrimSpace(os.Getenv("DIVE_LANG")); v != "" {
		if code := matchApprovalLang(v); code != "" {
			return code
		}
	}
	// POSIX/gettext semantics: explicit LC_ALL=C/POSIX forces English without consulting LANGUAGE or OS locales.
	if lcAll := strings.TrimSpace(os.Getenv("LC_ALL")); lcAll != "" {
		if isCLocale(lcAll) {
			return "en"
		}
		if code := matchApprovalLang(lcAll); code != "" {
			return code
		}
	}
	for _, env := range []string{"LANGUAGE", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			if code := matchApprovalLang(v); code != "" {
				return code
			}
		}
	}
	return resolveApprovalLang(osLocales...)
}

func currentApprovalLang() string {
	osLocales := append([]string(nil), mygo.App.PreferredLanguages()...)
	if loc := strings.TrimSpace(mygo.App.Locale()); loc != "" {
		osLocales = append(osLocales, loc)
	}
	return resolveApprovalLangFromEnv(osLocales...)
}

type approvalCopy struct {
	title                string
	sourceLabel          string
	targetLabel          string
	riskLabel            string
	epochLabel           string
	echoLabel            string
	confirmScroll        string
	rejectBtn            string
	approveBtn           string
	truncatedWarning     string
	deliverApproveFailed string
	deliverRejectFailed  string
}

var approvalCopyTable = map[string]approvalCopy{
	"en": {
		title:                "Security Approval Required",
		sourceLabel:          "Source",
		targetLabel:          "Target App",
		riskLabel:            "Risk Tier",
		epochLabel:           "Epoch",
		echoLabel:            "Typed Text",
		confirmScroll:        "Confirm Full Payload Read",
		rejectBtn:            "Reject",
		approveBtn:           "Approve Action",
		truncatedWarning:     payloadTruncatedWarning,
		deliverApproveFailed: "Failed to deliver approval decision. Please retry or reject.",
		deliverRejectFailed:  "Failed to deliver rejection decision. Please retry.",
	},
	"zh": {
		title:                "高危操作安全确认",
		sourceLabel:          "来源",
		targetLabel:          "目标应用",
		riskLabel:            "风险等级",
		epochLabel:           "代次",
		echoLabel:            "输入文本",
		confirmScroll:        "确认已完整阅读",
		rejectBtn:            "拒绝",
		approveBtn:           "允许此操作",
		truncatedWarning:     "内容已截断；已安全拦截，禁止批准。",
		deliverApproveFailed: "审批结果发送失败，请重试或拒绝此操作。",
		deliverRejectFailed:  "拒绝结果发送失败，请重试。",
	},
	"zh-TW": {
		title:                "高風險操作安全確認",
		sourceLabel:          "來源",
		targetLabel:          "目標應用",
		riskLabel:            "風險等級",
		epochLabel:           "代次",
		echoLabel:            "輸入文字",
		confirmScroll:        "確認已完整閱讀",
		rejectBtn:            "拒絕",
		approveBtn:           "允許此操作",
		truncatedWarning:     "內容已截斷；已安全攔截，禁止核准。",
		deliverApproveFailed: "核准結果傳送失敗，請重試或拒絕此操作。",
		deliverRejectFailed:  "拒絕結果傳送失敗，請重試。",
	},
	"ja": {
		title:                "セキュリティ承認が必要です",
		sourceLabel:          "送信元",
		targetLabel:          "対象アプリ",
		riskLabel:            "リスク区分",
		epochLabel:           "エポック",
		echoLabel:            "入力テキスト",
		confirmScroll:        "全文を確認済み",
		rejectBtn:            "拒否",
		approveBtn:           "操作を許可",
		truncatedWarning:     "内容が切り詰められたため、承認は安全のためブロックされました。",
		deliverApproveFailed: "承認結果の送信に失敗しました。再試行または拒否してください。",
		deliverRejectFailed:  "拒否結果の送信に失敗しました。再試行してください。",
	},
	"de": {
		title:                "Sicherheitsfreigabe erforderlich",
		sourceLabel:          "Quelle",
		targetLabel:          "Ziel-App",
		riskLabel:            "Risikostufe",
		epochLabel:           "Epoche",
		echoLabel:            "Eingabetext",
		confirmScroll:        "Alles gelesen",
		rejectBtn:            "Ablehnen",
		approveBtn:           "Aktion erlauben",
		truncatedWarning:     "Inhalt abgeschnitten; Freigabe sicherheitshalber blockiert.",
		deliverApproveFailed: "Freigabe konnte nicht übermittelt werden. Bitte erneut versuchen oder ablehnen.",
		deliverRejectFailed:  "Ablehnung konnte nicht übermittelt werden. Bitte erneut versuchen.",
	},
	"ko": {
		title:                "보안 승인이 필요합니다",
		sourceLabel:          "출처",
		targetLabel:          "대상 앱",
		riskLabel:            "위험 등급",
		epochLabel:           "에포크",
		echoLabel:            "입력 텍스트",
		confirmScroll:        "전체 내용 확인 완료",
		rejectBtn:            "거부",
		approveBtn:           "작업 허용",
		truncatedWarning:     "내용이 잘렸습니다. 안전을 위해 승인이 차단되었습니다.",
		deliverApproveFailed: "승인 결과를 전송하지 못했습니다. 다시 시도하거나 거부하세요.",
		deliverRejectFailed:  "거부 결과를 전송하지 못했습니다. 다시 시도하세요.",
	},
	"es": {
		title:                "Se requiere aprobación de seguridad",
		sourceLabel:          "Origen",
		targetLabel:          "App destino",
		riskLabel:            "Nivel de riesgo",
		epochLabel:           "Época",
		echoLabel:            "Texto escrito",
		confirmScroll:        "Leído completo",
		rejectBtn:            "Rechazar",
		approveBtn:           "Aprobar acción",
		truncatedWarning:     "Contenido truncado; aprobación bloqueada por seguridad.",
		deliverApproveFailed: "No se pudo enviar la aprobación. Reintenta o rechaza la acción.",
		deliverRejectFailed:  "No se pudo enviar el rechazo. Inténtalo de nuevo.",
	},
	"fr": {
		title:                "Approbation de sécurité requise",
		sourceLabel:          "Source",
		targetLabel:          "App cible",
		riskLabel:            "Niveau de risque",
		epochLabel:           "Époque",
		echoLabel:            "Texte saisi",
		confirmScroll:        "J'ai tout lu",
		rejectBtn:            "Refuser",
		approveBtn:           "Approuver l'action",
		truncatedWarning:     "Contenu tronqué ; approbation bloquée par sécurité.",
		deliverApproveFailed: "Échec de l'envoi de l'approbation. Veuillez réessayer ou refuser.",
		deliverRejectFailed:  "Échec de l'envoi du refus. Veuillez réessayer.",
	},
}

func approvalCopyFor(lang string) approvalCopy {
	if c, ok := approvalCopyTable[lang]; ok {
		return c
	}
	return approvalCopyTable["en"]
}

func currentApprovalCopy() approvalCopy {
	return approvalCopyFor(currentApprovalLang())
}

func approvalHeaderTitle() string {
	return currentApprovalCopy().title
}

const (
	maxApprovalMetaFieldRunes = 160
	// Covers 240B+ approval summaries even under worst-case escape expansion; anything larger blocks fail-closed.
	maxApprovalSummaryRunes = 4096
	// Broker enforces maxActionTextBytes = 4096 (internal/broker/broker.go). Worst-case escape
	// expansion for valid UTF-8 control/format runes is 6 runes/byte (4096 * 6 = 24576), so normal
	// broker payloads display in full; anything larger is blocked fail-closed.
	maxApprovalEchoRunes    = 24576
	payloadTruncatedWarning = "Payload truncated; approval blocked fail-closed"
)

// EscapeApprovalText deterministically escapes all Unicode control (C0/C1, NUL, CR, LF, TAB),
// format/bidi (unicode.Cf: ALM U+061C, ZWSP/ZWNJ/ZWJ/LRM/RLM U+200B..U+200F,
// LRE/RLE/PDF/LRO/RLO U+202A..U+202E, WJ/LRI/RLI/FSI/PDI U+2060..U+2069, BOM U+FEFF),
// and line/paragraph separator (unicode.Zl U+2028, unicode.Zp U+2029) runes,
// and bounds the escaped output to at most maxRunes with a "..." suffix when truncated.
func EscapeApprovalText(raw string, maxRunes int) string {
	escaped, _ := EscapeApprovalTextWithTruncated(raw, maxRunes)
	return escaped
}

// EscapeApprovalTextWithTruncated escapes control/bidi runes like EscapeApprovalText and also
// reports whether any input rune had to be omitted due to maxRunes.
func EscapeApprovalTextWithTruncated(raw string, maxRunes int) (string, bool) {
	if raw == "" {
		return "", false
	}
	if maxRunes <= 0 {
		return "", true
	}
	var b strings.Builder
	b.Grow(min(len(raw), maxRunes))
	outRunes := 0
	cutByteIdx := 0
	truncated := false

	for _, r := range raw {
		var tok string
		var tokRunes int
		if r == '\n' {
			tok = `\n`
			tokRunes = 2
		} else if r == '\r' {
			tok = `\r`
			tokRunes = 2
		} else if r == '\t' {
			tok = `\t`
			tokRunes = 2
		} else if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r) || domain.IsInvisibleTextRune(r) {
			if r <= 0xFFFF {
				tok = fmt.Sprintf(`\u%04x`, r)
				tokRunes = 6
			} else {
				tok = fmt.Sprintf(`\U%08x`, r)
				tokRunes = 10
			}
		} else {
			tokRunes = 1
		}

		if outRunes+tokRunes > maxRunes {
			truncated = true
			break
		}
		if tok != "" {
			b.WriteString(tok)
		} else {
			b.WriteRune(r)
		}
		outRunes += tokRunes
		if maxRunes > 3 && outRunes <= maxRunes-3 {
			cutByteIdx = b.Len()
		}
	}

	if !truncated {
		return b.String(), false
	}
	if maxRunes <= 3 {
		return strings.Repeat(".", maxRunes), true
	}
	// Avoid splitting an already-written escape token; cutByteIdx always sits on a rune/token boundary.
	return b.String()[:cutByteIdx] + "...", true
}

func sanitizeApprovalPrompt(prompt ApprovalPrompt) (ApprovalPrompt, bool) {
	if prompt.ArmDelay <= 0 {
		prompt.ArmDelay = 350 * time.Millisecond
	}
	prompt.Source = EscapeApprovalText(prompt.Source, maxApprovalMetaFieldRunes)
	prompt.TargetApp = EscapeApprovalText(prompt.TargetApp, maxApprovalMetaFieldRunes)
	summary, summaryTruncated := EscapeApprovalTextWithTruncated(prompt.ActionSummary, maxApprovalSummaryRunes)
	prompt.ActionSummary = summary
	prompt.RiskLabel = EscapeApprovalText(prompt.RiskLabel, maxApprovalMetaFieldRunes)
	echo, echoTruncated := EscapeApprovalTextWithTruncated(FormatTypedEcho(prompt.TypedEcho, prompt.SensitiveRedacted), maxApprovalEchoRunes)
	prompt.TypedEcho = echo
	return prompt, summaryTruncated || echoTruncated
}

// approvalPromptFromChallenge converts a raw IPC challenge payload into an unescaped ApprovalPrompt.
// Single-point escaping happens strictly once inside LoadPrompt / NewApprovalModel.
func approvalPromptFromChallenge(ch ipc.ApprovalChallengePayload, expiresAt time.Time) ApprovalPrompt {
	return ApprovalPrompt{
		ChallengeID:           ch.ChallengeID,
		ChallengeNonce:        ch.ChallengeNonce,
		Epoch:                 ch.Epoch,
		Source:                ch.PrincipalID,
		TargetApp:             ch.TargetAppID,
		TargetX:               ch.TargetX,
		TargetY:               ch.TargetY,
		HasTarget:             ch.HasTarget,
		ActionSummary:         ch.Summary,
		TypedEcho:             ch.TypedEcho,
		SensitiveRedacted:     ch.SensitiveRedacted,
		RequireScrollConfirm:  ch.RequireScrollConfirm,
		RequirePaintedBarrier: true,
		RiskLabel:             ch.EffectiveRisk.String(),
		ArmDelay:              350 * time.Millisecond,
		ExpiresAt:             expiresAt,
	}
}

// ApprovalPrompt is the minimal structured payload rendered by the isolated dive-approval process.
// By architecture rule (Pi P0-1 / AGENTS.md §2.3), this binary NEVER imports internal/dsl,
// internal/ui, internal/broker, internal/launcher, internal/uiclient, or any ActionProposer path.
type ApprovalPrompt struct {
	ChallengeID           string
	ChallengeNonce        string
	Epoch                 uint64
	Source                string
	TargetApp             string
	TargetX               float64
	TargetY               float64
	HasTarget             bool
	ActionSummary         string
	TypedEcho             string // Exact text to be injected (ALWAYS redacted to "<redacted>" when SensitiveRedacted is true)
	SensitiveRedacted     bool   // True when targeting password/secure input so echo is strictly "<redacted>"
	RequireScrollConfirm  bool   // Long payloads require scrolling to bottom before Approve arms (read-to-bottom)
	RequirePaintedBarrier bool   // When true, MarkPaintedFrame() must fire before arming timer unlocks Approve
	RequireExposedWindow  bool   // When true, broker 4-point exposure check must report WindowExposedOK=true
	RiskLabel             string
	ArmDelay              time.Duration
	ExpiresAt             time.Time
}

// FormatTypedEcho returns the safe same-window text echo ("<redacted>" for sensitive/password fields).
func FormatTypedEcho(raw string, sensitive bool) string {
	if sensitive {
		return "<redacted>"
	}
	return raw
}

func formatApprovalMeta(p ApprovalPrompt) string {
	c := currentApprovalCopy()
	return fmt.Sprintf("%s: %s | %s: %s | %s: %s | %s: %d",
		c.sourceLabel, p.Source,
		c.targetLabel, p.TargetApp,
		c.riskLabel, p.RiskLabel,
		c.epochLabel, p.Epoch)
}

// ApprovalModel guards against clickjacking, focused keyboard Enter/Space activation,
// pre-held mouse buttons across the arming window, blur/hide races, and challenge expiry.
// Signals allow ONE persistent hidden MyGo window to safely handle sequential challenges (ADR-0004).
type ApprovalModel struct {
	Prompt           ApprovalPrompt
	ShownAt          time.Time
	NowFn            func() time.Time
	MetaText         *ui.Signal[string]
	SummaryText      *ui.Signal[string]
	EchoText         *ui.Signal[string]
	ErrorText        *ui.Signal[string]
	NeedScrollUnlock *ui.Signal[bool]
	ScrollConfirmed  *ui.Signal[bool]
	Decided          *ui.Signal[string]
	// Scroll tracks the bounded content region so long-payload confirmation requires the CURRENT
	// challenge to actually be scrolled to its end (reset on every LoadPrompt).
	Scroll *ui.ScrollState
	// measuredOverflow mirrors Scroll.MaxY() > 0.5 via a reactive signal updated outside layout/draw
	// so the Confirm Full Payload Read button mounts immediately when overflow is measured.
	measuredOverflow *ui.Signal[bool]
	// PayloadTruncated is set fail-closed when ActionSummary or TypedEcho exceeded its display
	// rune budget; unseen bytes may never be approved.
	PayloadTruncated bool
	// ChallengeSeq changes on every LoadPrompt so the content region repaints and records which
	// challenge its latest laid-out scroll metrics belong to.
	ChallengeSeq *ui.Signal[uint64]
	layoutGen    uint64 // challengeGen whose frame produced the current Scroll metrics
	viewMounted  bool   // true once RenderApproval has mounted a live ScrollView
	OnDecision   func(approved bool)

	armedPressActive  bool
	armedReleaseReady bool
	armedReleaseAt    time.Time
	armedReleaseGen   uint64
	challengeGen      uint64
	scrolledToBottom  bool
	paintedFrameReady bool
	windowExposedOK   bool
}

// NewApprovalModel initializes the approval model in an UNARMED state.
// The anti-clickjacking timer does NOT start until MarkShown() is invoked when the window actually appears.
func NewApprovalModel(prompt ApprovalPrompt, nowFn func() time.Time) *ApprovalModel {
	if nowFn == nil {
		nowFn = time.Now
	}
	prompt, echoTruncated := sanitizeApprovalPrompt(prompt)
	initialErr := ""
	if echoTruncated {
		initialErr = currentApprovalCopy().truncatedWarning
	}
	return &ApprovalModel{
		Prompt:            prompt,
		NowFn:             nowFn,
		MetaText:          ui.NewSignal(formatApprovalMeta(prompt)),
		SummaryText:       ui.NewSignal(prompt.ActionSummary),
		EchoText:          ui.NewSignal(prompt.TypedEcho),
		ErrorText:         ui.NewSignal(initialErr),
		NeedScrollUnlock:  ui.NewSignal(prompt.RequireScrollConfirm),
		ScrollConfirmed:   ui.NewSignal(false),
		Decided:           ui.NewSignal("pending"),
		Scroll:            ui.NewScrollState(),
		measuredOverflow:  ui.NewSignal(false),
		PayloadTruncated:  echoTruncated,
		ChallengeSeq:      ui.NewSignal(uint64(0)),
		layoutGen:         ^uint64(0), // no frame laid out yet
		scrolledToBottom:  !prompt.RequireScrollConfirm,
		paintedFrameReady: !prompt.RequirePaintedBarrier,
		windowExposedOK:   !prompt.RequireExposedWindow,
	}
}

// LoadPrompt resets the model to a fresh UNARMED pending state for the next broker challenge.
// MUST be called on the approval window's UI thread (via w.Update or UI event handler).
func (m *ApprovalModel) LoadPrompt(prompt ApprovalPrompt) {
	prompt, echoTruncated := sanitizeApprovalPrompt(prompt)
	m.challengeGen++
	m.layoutGen = ^uint64(0)
	m.Prompt = prompt
	m.PayloadTruncated = echoTruncated
	m.ShownAt = time.Time{}
	m.scrolledToBottom = !prompt.RequireScrollConfirm
	m.paintedFrameReady = !prompt.RequirePaintedBarrier
	m.windowExposedOK = !prompt.RequireExposedWindow
	m.ResetGesture()
	m.MetaText.Set(formatApprovalMeta(prompt))
	m.SummaryText.Set(prompt.ActionSummary)
	m.EchoText.Set(prompt.TypedEcho)
	if m.ErrorText != nil {
		if echoTruncated {
			m.ErrorText.Set(currentApprovalCopy().truncatedWarning)
		} else {
			m.ErrorText.Set("")
		}
	}
	m.NeedScrollUnlock.Set(prompt.RequireScrollConfirm)
	if m.ScrollConfirmed != nil {
		m.ScrollConfirmed.Set(false)
	}
	if m.measuredOverflow != nil {
		m.measuredOverflow.Set(false)
	}
	m.Decided.Set("pending")
	if m.Scroll != nil {
		m.Scroll.ScrollTo(0, 0)
	}
	if m.ChallengeSeq != nil {
		m.ChallengeSeq.Set(m.challengeGen)
	}
}

// SetError updates the sanitized non-secret delivery error banner on the UI thread (AGENTS §3.4).
func (m *ApprovalModel) SetError(msg string) {
	if m.ErrorText != nil {
		m.ErrorText.Set(EscapeApprovalText(msg, maxApprovalMetaFieldRunes))
	}
}

// ReopenForRetry restores pending state after a transient decision delivery failure so the user
// can retry with a fresh armed gesture or reject immediately (Pi P2-7). Restarts the ArmDelay
// settle window so layout shifts from the error banner cannot trigger instantaneous re-approval.
func (m *ApprovalModel) ReopenForRetry(errMsg string) {
	m.ShownAt = time.Time{}
	m.ResetGesture()
	if m.PayloadTruncated {
		m.SetError(currentApprovalCopy().truncatedWarning)
	} else {
		m.SetError(errMsg)
	}
	if m.Decided.Get() != "expired" {
		m.Decided.Set("pending")
		m.MarkShown()
	}
}

// markContentLaidOut records that a frame for the current challenge has been laid out and painted, so
// Scroll.Y()/MaxY() now describe THIS challenge (ScrollTo and new content apply on the next layout).
// Returns true on the first laid-out frame for the current challenge generation.
func (m *ApprovalModel) markContentLaidOut() bool {
	if m.layoutGen == m.challengeGen {
		return false
	}
	m.layoutGen = m.challengeGen
	return true
}

// syncMeasuredOverflow mirrors measured scroll overflow into measuredOverflow via ctx.Post when
// available so UI reactivity updates cleanly without owned-write warnings during layout or draw.
func (m *ApprovalModel) syncMeasuredOverflow(ctx *ui.Context, overflow bool) {
	if m.measuredOverflow == nil || m.measuredOverflow.Peek() == overflow {
		return
	}
	gen := m.challengeGen
	if ctx != nil {
		ctx.Post(func() {
			if m.challengeGen == gen && m.measuredOverflow != nil && m.measuredOverflow.Peek() != overflow {
				m.measuredOverflow.Set(overflow)
			}
		})
		return
	}
	m.measuredOverflow.Set(overflow)
}

// contentFullyRead reports whether the current challenge's content region is scrolled to its end
// (or needs no scrolling at all).
func (m *ApprovalModel) contentFullyRead() bool {
	if m.Scroll == nil || m.layoutGen != m.challengeGen {
		return false // no presented frame yet for this challenge: metrics may be the previous one's
	}
	maxY := m.Scroll.MaxY()
	return maxY <= 0.5 || m.Scroll.Y() >= maxY-2
}

// showScrollConfirmButton reports reactively whether the "Confirm Full Payload Read" button should be
// rendered at the bottom of the scroll region (true when explicitly required by the broker OR when a
// short multiline payload physically overflows the bounded viewport).
func (m *ApprovalModel) showScrollConfirmButton() bool {
	if m.ChallengeSeq != nil {
		_ = m.ChallengeSeq.Get()
	}
	if m.ScrollConfirmed != nil && m.ScrollConfirmed.Get() {
		return false
	}
	if m.NeedScrollUnlock != nil && m.NeedScrollUnlock.Get() {
		return true
	}
	if m.measuredOverflow != nil && m.measuredOverflow.Get() {
		return true
	}
	if m.Prompt.RequireScrollConfirm {
		return true
	}
	return m.Scroll != nil && m.Scroll.MaxY() > 0.5
}

// requiresScrollUnlockForApprove enforces fail-closed read-to-bottom confirmation whenever the broker
// flagged a long payload OR the mounted content region physically overflows the viewport (including
// short <240B multiline payloads).
func (m *ApprovalModel) requiresScrollUnlockForApprove() bool {
	if m.ScrollConfirmed != nil && m.ScrollConfirmed.Get() {
		return false
	}
	if m.Prompt.RequireScrollConfirm {
		return true
	}
	if m.viewMounted {
		if m.layoutGen != m.challengeGen {
			return true // fail-closed until current challenge layout has been measured & painted
		}
		return (m.measuredOverflow != nil && m.measuredOverflow.Peek()) || (m.Scroll != nil && m.Scroll.MaxY() > 0.5)
	}
	return false
}

// MarkScrolledToBottom unlocks read-to-bottom long-payload approval once the user scrolled to the end.
// MUST be called on the approval window's UI thread (AGENTS §3.4).
func (m *ApprovalModel) MarkScrolledToBottom() {
	if !m.contentFullyRead() {
		return // fail-closed: the user has not actually reached the end of this challenge
	}
	m.scrolledToBottom = true
	if m.ScrollConfirmed != nil {
		m.ScrollConfirmed.Set(true)
	}
	if m.NeedScrollUnlock != nil {
		m.NeedScrollUnlock.Set(false)
	}
}

// NeedsPaintedFrame reports whether the active prompt is still waiting for a painted frame barrier.
func (m *ApprovalModel) NeedsPaintedFrame() bool {
	return m.Prompt.RequirePaintedBarrier && !m.paintedFrameReady
}

// MarkPaintedFrame satisfies the first-frame painted barrier before approval can arm.
// MUST be called on the approval window's UI thread (AGENTS §3.4).
func (m *ApprovalModel) MarkPaintedFrame() {
	m.paintedFrameReady = true
}

// SetWindowExposed records the 4-point OS WindowFromPoint exposure check verdict.
// MUST be called on the approval window's UI thread (AGENTS §3.4).
// Losing exposure clears ShownAt and gesture state so re-exposure requires a fresh show + ArmDelay settle.
func (m *ApprovalModel) SetWindowExposed(exposed bool) {
	m.windowExposedOK = exposed
	if !exposed {
		m.ShownAt = time.Time{}
		m.ResetGesture()
	}
}

// MarkHiddenOrBlurred clears pointer gesture, ShownAt, AND repaint/exposure/scroll barriers so a hidden
// or blurred approval window MUST complete a fresh show + arming + barrier cycle before approval (Pi P1-3).
func (m *ApprovalModel) MarkHiddenOrBlurred() {
	m.ShownAt = time.Time{}
	m.paintedFrameReady = !m.Prompt.RequirePaintedBarrier
	m.windowExposedOK = !m.Prompt.RequireExposedWindow
	m.scrolledToBottom = !m.Prompt.RequireScrollConfirm
	if m.ScrollConfirmed != nil {
		m.ScrollConfirmed.Set(false)
	}
	if m.NeedScrollUnlock != nil {
		m.NeedScrollUnlock.Set(m.Prompt.RequireScrollConfirm)
	}
	if m.measuredOverflow != nil {
		m.measuredOverflow.Set(false)
	}
	if m.Scroll != nil {
		m.Scroll.ScrollTo(0, 0)
	}
	m.challengeGen++
	m.layoutGen = ^uint64(0)
	if m.ChallengeSeq != nil {
		m.ChallengeSeq.Set(m.challengeGen)
	}
	m.ResetGesture()
}

// NeedsRearmOnFocus reports whether a visible pending challenge lost its arming timestamp
// (e.g., after window blur) and requires a fresh ArmDelay cycle when focus returns.
func (m *ApprovalModel) NeedsRearmOnFocus() bool {
	return m.ShownAt.IsZero() && m.Decided.Peek() == "pending" && !m.Expired()
}

// OnWindowFocus restarts a fresh ArmDelay timer when an active, visible, pending challenge
// regains focus after being disarmed by blur. It never resets an already-running timer.
func (m *ApprovalModel) OnWindowFocus(hasActive bool) {
	if hasActive && m.NeedsRearmOnFocus() {
		m.MarkShown()
	}
}

// MarkShown records the monotonic timestamp when the approval window becomes visible to the user
// and clears any prior pointer gesture state.
func (m *ApprovalModel) MarkShown() {
	m.ShownAt = m.NowFn()
	m.ResetGesture()
}

// ResetGesture clears any in-progress pointer press/release state (called on blur, hide, cancel, or key events).
func (m *ApprovalModel) ResetGesture() {
	m.armedPressActive = false
	m.armedReleaseReady = false
	m.armedReleaseAt = time.Time{}
}

// Expired reports whether the prompt deadline has passed.
func (m *ApprovalModel) Expired() bool {
	if m.Prompt.ExpiresAt.IsZero() {
		return false
	}
	return !m.NowFn().Before(m.Prompt.ExpiresAt)
}

// ApproveArmed returns true only AFTER the window has been shown, painted, verified exposed,
// scrolled to bottom (if long payload), the monotonic settle window has elapsed, and not expired.
func (m *ApprovalModel) ApproveArmed() bool {
	if m.PayloadTruncated {
		return false
	}
	if m.Decided.Get() != "pending" || m.ShownAt.IsZero() || m.Expired() {
		return false
	}
	if !m.paintedFrameReady || !m.windowExposedOK {
		return false
	}
	if m.requiresScrollUnlockForApprove() {
		return false
	}
	return m.NowFn().Sub(m.ShownAt) >= m.Prompt.ArmDelay
}

// Invalidate marks the pending challenge as expired/invalidated so it can never be approved.
func (m *ApprovalModel) Invalidate() {
	m.ResetGesture()
	if m.Decided.Get() == "pending" {
		m.Decided.Set("expired")
	}
}

// Reject immediately records a fail-safe rejection at any time while still pending.
func (m *ApprovalModel) Reject() {
	m.ResetGesture()
	if m.Decided.Get() != "pending" {
		return
	}
	m.Decided.Set("rejected")
	if m.OnDecision != nil {
		m.OnDecision(false)
	}
}

// HandleApprovePointer tracks a complete, fresh primary-button press-and-release gesture
// that MUST start after the window is armed and complete without cancellation.
func (m *ApprovalModel) HandleApprovePointer(ev ui.PointerEvent) {
	switch ev.Kind {
	case ui.PointerPress:
		if ev.Button == 0 && m.ApproveArmed() {
			m.armedPressActive = true
			m.armedReleaseReady = false
			m.armedReleaseAt = time.Time{}
		} else {
			// Pre-held press before arming or non-primary button is rejected.
			m.ResetGesture()
		}
	case ui.PointerRelease:
		if ev.Button == 0 && m.armedPressActive && m.ApproveArmed() {
			m.armedPressActive = false
			m.armedReleaseReady = true
			m.armedReleaseAt = m.NowFn()
			m.armedReleaseGen = m.challengeGen
		} else {
			m.ResetGesture()
		}
	case ui.PointerCancel:
		m.ResetGesture()
	}
}

// decideApprovedFromGesture commits approval ONLY when backed by a freshly verified
// armed primary-button press-and-release gesture on the Approve button.
func (m *ApprovalModel) decideApprovedFromGesture() {
	defer m.ResetGesture()
	if m.Decided.Get() != "pending" {
		return
	}
	if m.Expired() {
		m.Decided.Set("expired")
		return
	}
	if !m.armedReleaseReady || !m.ApproveArmed() || m.armedReleaseGen != m.challengeGen {
		return
	}
	// Codex P1-18: MyGo delivers PointerRelease and OnClick in separate sequential callbacks on the
	// UI thread (separated by nanoseconds/microseconds under real time.Now()). Allow a tight bounded
	// 250ms single-use gesture window bound to the exact challengeGen instead of impossible delta==0!
	elapsed := m.NowFn().Sub(m.armedReleaseAt)
	if elapsed < 0 || elapsed > 250*time.Millisecond {
		return
	}
	m.Decided.Set("approved")
	if m.OnDecision != nil {
		m.OnDecision(true)
	}
}

const (
	approvalWindowWidth   = 460
	approvalWindowHeight  = 280
	approvalCornerMargin  = 24
	approvalTargetClearPx = 32
)

var defaultApprovalFallbackPos = mygo.Point{X: 80, Y: 80}

func approvalDisplayUsableRect(d mygo.Display) (mygo.Rectangle, bool) {
	if d.WorkArea.Width > 0 && d.WorkArea.Height > 0 {
		return d.WorkArea, true
	}
	if d.Bounds.Width > 0 && d.Bounds.Height > 0 {
		return d.Bounds, true
	}
	return mygo.Rectangle{}, false
}

func approvalRectContainsHalfOpen(r mygo.Rectangle, x, y float64) bool {
	if r.Width <= 0 || r.Height <= 0 {
		return false
	}
	return x >= float64(r.X) && x < float64(r.X+r.Width) &&
		y >= float64(r.Y) && y < float64(r.Y+r.Height)
}

func approvalDisplayContainsPoint(d mygo.Display, x, y float64) bool {
	if d.Bounds.Width > 0 && d.Bounds.Height > 0 {
		return approvalRectContainsHalfOpen(d.Bounds, x, y)
	}
	return approvalRectContainsHalfOpen(d.WorkArea, x, y)
}

func approvalWindowHitsTarget(pos mygo.Point, winW, winH int, targetX, targetY float64) bool {
	return targetX >= float64(pos.X-approvalTargetClearPx) &&
		targetX <= float64(pos.X+winW+approvalTargetClearPx) &&
		targetY >= float64(pos.Y-approvalTargetClearPx) &&
		targetY <= float64(pos.Y+winH+approvalTargetClearPx)
}

// computeSafeApprovalCorner picks a WorkArea-clamped safe screen corner (24px margin)
// that never overlaps an optional target coordinate (32px clearance buffer).
// Preference order: top-left, bottom-right, top-right, bottom-left.
// Falls back to {80, 80} when no valid display is available.
func computeSafeApprovalCorner(winW, winH int, displays []mygo.Display, targetX, targetY float64, hasTarget bool) mygo.Point {
	if winW <= 0 {
		winW = approvalWindowWidth
	}
	if winH <= 0 {
		winH = approvalWindowHeight
	}
	if hasTarget && (math.IsNaN(targetX) || math.IsInf(targetX, 0) || math.IsNaN(targetY) || math.IsInf(targetY, 0)) {
		hasTarget = false
	}

	var wa mygo.Rectangle
	haveChosen := false

	if hasTarget {
		for _, d := range displays {
			rect, ok := approvalDisplayUsableRect(d)
			if !ok {
				continue
			}
			if approvalDisplayContainsPoint(d, targetX, targetY) {
				wa = rect
				haveChosen = true
				break
			}
		}
	}
	if !haveChosen {
		for _, d := range displays {
			rect, ok := approvalDisplayUsableRect(d)
			if !ok {
				continue
			}
			if !haveChosen {
				wa = rect
				haveChosen = true
			}
			if d.Primary {
				wa = rect
				haveChosen = true
				break
			}
		}
	}
	if !haveChosen {
		return defaultApprovalFallbackPos
	}

	leftX := wa.X + approvalCornerMargin
	rightX := wa.X + wa.Width - winW - approvalCornerMargin
	if wa.Width < winW+2*approvalCornerMargin {
		leftX = wa.X
		rightX = max(wa.X, wa.X+wa.Width-winW)
	}
	topY := wa.Y + approvalCornerMargin
	// On compact laptop screens (<1440px wide), top-left (X=24..484) overlaps the top-centered
	// 436px unified bar (X≈422..858, Y≈25..110). Offset topY cleanly below the bar when vertical space allows.
	if wa.Width < 1440 && wa.Height >= winH+112+approvalCornerMargin {
		topY = wa.Y + 112
	}
	bottomY := wa.Y + wa.Height - winH - approvalCornerMargin
	if wa.Height < winH+2*approvalCornerMargin {
		topY = wa.Y
		bottomY = max(wa.Y, wa.Y+wa.Height-winH)
	}

	candidates := [4]mygo.Point{
		{X: leftX, Y: topY},
		{X: rightX, Y: bottomY},
		{X: rightX, Y: topY},
		{X: leftX, Y: bottomY},
	}
	if !hasTarget {
		return candidates[0]
	}
	for _, p := range candidates {
		if !approvalWindowHitsTarget(p, winW, winH, targetX, targetY) {
			return p
		}
	}

	// Screen is too small for any corner to clear the target buffer; pick the
	// clamped corner whose center is farthest from the target coordinate.
	best := candidates[0]
	bestDistSq := -1.0
	halfW := float64(winW) / 2
	halfH := float64(winH) / 2
	for _, p := range candidates {
		dx := (float64(p.X) + halfW) - targetX
		dy := (float64(p.Y) + halfH) - targetY
		distSq := dx*dx + dy*dy
		if distSq > bestDistSq {
			bestDistSq = distSq
			best = p
		}
	}
	return best
}

func safeApprovalWindowPosition(targetX, targetY float64, hasTarget bool) mygo.Point {
	return computeSafeApprovalCorner(approvalWindowWidth, approvalWindowHeight, mygo.Screen.Displays(), targetX, targetY, hasTarget)
}

// ApprovalWindowOptions creates a fixed-position, standard, non-click-through security dialog.
// NEVER uses SetInputRegion, NEVER places over target coordinates, and consumes activation clicks.
// Uses defaultApprovalFallbackPos directly so unit tests and headless callers never block on the
// MyGo main loop; live UI entrypoints override opts.Position inside App.WhenReady via
// safeApprovalWindowPosition(targetX, targetY, hasTarget).
func ApprovalWindowOptions(m *ApprovalModel) mygo.WindowOptions {
	pos := defaultApprovalFallbackPos
	return mygo.WindowOptions{
		Title:                  "Dive Makeup Security Approval",
		Width:                  approvalWindowWidth,
		Height:                 approvalWindowHeight,
		Position:               &pos,
		UseContentSize:         true,
		AlwaysOnTop:            true,
		Panel:                  true,
		DisableResize:          true,
		ConsumeActivationClick: true,
		Content:                ui.View(func() { RenderApproval(m) }),
	}
}

var (
	// The approval surface deliberately keeps its own high-contrast "security slate + amber" identity,
	// visually unlike every model-driven Dive Makeup surface, so it cannot be mimicked by an overlay.
	approvalCard = s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(s.Pad(16, 12)),
		s.Gap(10),
		s.Background(s.Hex("#0F1626")),
		s.BorderWidth(2),
		s.BorderColor(s.Hex("#F59E0B")),
	)
	approvalTitle = s.Of(
		s.FontSize(18),
		s.FontWeight(s.Semibold),
		s.LetterSpacing(-0.2),
		s.TextColor(s.Hex("#FDE68A")),
	)
	approvalMeta = s.Of(
		s.FontSize(13),
		s.LineHeight(1.45),
		s.TextColor(s.Hex("#B8C4D6")),
	)
	approvalError = s.Of(
		s.FontSize(13),
		s.FontWeight(s.Medium),
		s.LineHeight(1.4),
		s.TextColor(s.Hex("#FCA5A5")),
	)
	approvalBody = s.Of(
		s.FontSize(16),
		s.FontWeight(s.Medium),
		s.LineHeight(1.45),
		s.TextColor(s.Hex("#F8FAFC")),
	)
	approvalRow = s.Of(
		s.Width(s.Fill),
		s.Gap(6),
		s.Align(s.Center),
	)
)

// RenderApproval builds the isolated approval surface.
// Focused keyboard activation via Enter or Space is explicitly intercepted and blocked;
// approval requires a fresh armed primary-pointer press-and-release inside the button.
func RenderApproval(m *ApprovalModel) {
	m.viewMounted = true
	c := currentApprovalCopy()
	ctx := ui.Current()
	ctx.SetTheme(ui.DarkTheme())
	ui.Column().Style(approvalCard).Children(func() {
		// Variable-length content scrolls inside a bounded region so the Reject / Approve row below is
		// always fully visible and clickable, whatever the metadata or payload length.
		ui.ScrollView().TrackScroll(m.Scroll).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
			// Zero-gap outer wrapper so the 0×0 layout probe never adds a ghost vertical gap above the title.
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				probe := ui.Box().Style(s.Width(0), s.Height(0)).Draw(func(_ *ui.Painter, _ ui.Rect) {
					firstLayout := m.markContentLaidOut()
					needsPaint := m.NeedsPaintedFrame()
					if (firstLayout || needsPaint) && ctx != nil {
						gen := m.challengeGen
						ctx.Post(func() {
							if m.challengeGen != gen {
								return
							}
							if firstLayout && m.layoutGen == gen {
								m.syncMeasuredOverflow(nil, m.Scroll != nil && m.Scroll.MaxY() > 0.5)
							}
							if m.NeedsPaintedFrame() {
								m.MarkPaintedFrame()
							}
						})
					}
				})
				ui.Watch(m.ChallengeSeq.Get, func(_, _ uint64) { probe.Repaint() })
				ui.Watch(func() bool {
					return m.Scroll != nil && m.Scroll.MaxY() > 0.5
				}, func(overflow, _ bool) {
					if m.layoutGen == m.challengeGen {
						m.syncMeasuredOverflow(ctx, overflow)
					}
				})
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Text(c.title).Style(approvalTitle)
					ui.Text(m.MetaText).Style(approvalMeta)
					ui.Text(m.SummaryText).Style(approvalBody)
					ui.Show(func() bool { return m.EchoText != nil && m.EchoText.Get() != "" }, func() {
						ui.Text(func() string { return c.echoLabel + ": " + m.EchoText.Get() }).Style(approvalMeta)
					})
					ui.Show(func() bool { return m.ErrorText != nil && m.ErrorText.Get() != "" }, func() {
						ui.Text(m.ErrorText).Style(approvalError)
					})
				})
			})
		})
		ui.Row().Style(approvalRow, s.NoShrink(true)).Children(func() {
			// Rendered in the fixed-height action row (never inside ScrollView) so the confirmation
			// button cannot inflate or perpetuate the ScrollView's measured MaxY() across challenges.
			ui.Show(func() bool { return m.showScrollConfirmButton() }, func() {
				ui.Button(c.confirmScroll).
					Style(s.FontSize(13), s.Padding(s.Pad(5, 7))).
					OnClick(func() { m.MarkScrolledToBottom() })
			})
			ui.Spacer()
			ui.Button(c.rejectBtn).
				Style(s.FontSize(13), s.Padding(s.Pad(5, 8))).
				OnClick(func() { m.Reject() })
			ui.PrimaryButton(c.approveBtn).
				Style(s.FontSize(13), s.Padding(s.Pad(5, 10))).
				OnKey(func(k ui.KeyEvent) bool {
					if k.Key == ui.KeyEnter || k.Key == ui.KeySpace {
						m.ResetGesture()
						return true
					}
					return false
				}).
				OnKeyUp(func(k ui.KeyEvent) bool {
					if k.Key == ui.KeyEnter || k.Key == ui.KeySpace {
						m.ResetGesture()
						return true
					}
					return false
				}).
				OnFocus(func(focused bool) {
					if !focused {
						m.ResetGesture()
					}
				}).
				OnPointer(func(ev ui.PointerEvent) {
					m.HandleApprovePointer(ev)
				}).
				OnClick(func() {
					m.decideApprovedFromGesture()
				})
		})
	})
}

func main() {
	summary := flag.String("summary", "Confirm sensitive desktop action", "Action summary")
	source := flag.String("source", "runtime", "Verified caller source")
	target := flag.String("target", "Active Window", "Target application")
	risk := flag.String("risk", "L3_high_risk", "Effective risk label")
	ticketFile := flag.String("ticket-file", "", "Optional one-shot 0600 IPC ticket file to connect to dive-broker as RoleApproval")
	ticketStdin := flag.Bool("ticket-stdin", false, "Read one-shot broker ticket path from inherited stdin pipe (zero-race launcher mode)")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	resolvedTicket := *ticketFile
	if *ticketStdin {
		p, err := ipc.ReadTicketPathFromReader(os.Stdin)
		if err != nil {
			logger.Error("failed to read approval ticket path from stdin", "err", err)
			os.Exit(1)
		}
		resolvedTicket = p
	}

	if resolvedTicket != "" {
		ticket, secret, err := ipc.ConsumeTicketFile(resolvedTicket)
		if err != nil {
			logger.Error("failed to consume approval IPC ticket", "err", err)
			os.Exit(1)
		}
		if ticket.Role != domain.RoleApproval {
			clear(secret)
			logger.Error("fail-closed: ticket role is not approval", "role", ticket.Role)
			os.Exit(1)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		client, err := ipc.Dial(ctx, ticket.SocketPath, ticket.PrincipalID, secret)
		clear(secret)
		if err != nil {
			cancel()
			logger.Error("failed to dial broker IPC", "err", err)
			os.Exit(1)
		}
		if err := client.SubscribeApproval(ctx); err != nil {
			cancel()
			_ = client.Close()
			logger.Error("failed to subscribe as isolated RoleApproval", "err", err)
			os.Exit(1)
		}
		cancel()
		defer func() { _ = client.Close() }()
		logger.Info("dive-approval subscribed to persistent broker challenge stream", "principal", ticket.PrincipalID)
		runPersistentApprovalUI(client, logger)
		return
	}

	model := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "m0-poc",
		Epoch:         1,
		Source:        *source,
		TargetApp:     *target,
		ActionSummary: *summary,
		RiskLabel:     *risk,
		ExpiresAt:     time.Now().Add(45 * time.Second),
	}, time.Now)
	runSingleApprovalUI(model, logger)
}

const (
	decisionCallTimeout = 5 * time.Second
	decisionRetryDelay  = 150 * time.Millisecond
	expiryCallTimeout   = 3 * time.Second
	boundsCallTimeout   = 300 * time.Millisecond
)

type decisionSendFn func(ctx context.Context, payload ipc.ApprovalDecisionPayload) error
type boundsSendFn func(ctx context.Context, payload ipc.ApprovalWindowBoundsPayload) error

func windowOuterRect(w *mygo.Window, fallbackPos mygo.Point) domain.Rect {
	if w != nil {
		b := w.Bounds()
		if b.Width > 0 && b.Height > 0 {
			return domain.Rect{
				X:      float64(b.X),
				Y:      float64(b.Y),
				Width:  float64(b.Width),
				Height: float64(b.Height),
			}
		}
	}
	return domain.Rect{
		X:      float64(fallbackPos.X),
		Y:      float64(fallbackPos.Y),
		Width:  float64(approvalWindowWidth),
		Height: float64(approvalWindowHeight),
	}
}

func reportApprovalWindowBounds(parentCtx context.Context, send boundsSendFn, chID string, epoch uint64, b domain.Rect) error {
	if send == nil || strings.TrimSpace(chID) == "" || epoch == 0 || !b.Valid() {
		return nil
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(parentCtx, boundsCallTimeout)
	defer cancel()
	return send(callCtx, ipc.ApprovalWindowBoundsPayload{
		ChallengeID: chID,
		Epoch:       epoch,
		Bounds:      b,
	})
}

func isTerminalApprovalError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "approval challenge invalid") ||
		strings.Contains(msg, "approval challenge expired") ||
		strings.Contains(msg, "approval challenge already consumed") ||
		strings.Contains(msg, "unknown approval challenge") ||
		strings.Contains(msg, "challenge expired") ||
		strings.Contains(msg, "already consumed") ||
		strings.Contains(msg, "invalid or expired")
}

func sanitizedDecisionErrorText(approved bool) string {
	c := currentApprovalCopy()
	if approved {
		return c.deliverApproveFailed
	}
	return c.deliverRejectFailed
}

func sendDecisionWithRetry(parentCtx context.Context, timeout, retryDelay time.Duration, send decisionSendFn, payload ipc.ApprovalDecisionPayload) error {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	if timeout <= 0 {
		timeout = decisionCallTimeout
	}
	if retryDelay <= 0 {
		retryDelay = decisionRetryDelay
	}
	attempt := func() error {
		callCtx, cancel := context.WithTimeout(parentCtx, timeout)
		defer cancel()
		return send(callCtx, payload)
	}
	err := attempt()
	if err == nil || isTerminalApprovalError(err) {
		return err
	}
	timer := time.NewTimer(retryDelay)
	defer timer.Stop()
	select {
	case <-parentCtx.Done():
		return err
	case <-timer.C:
	}
	return attempt()
}

type persistentApprovalCoordinator struct {
	mu                 sync.Mutex
	activeChallenge    *ipc.ApprovalChallengePayload
	sendingChallengeID string
	model              *ApprovalModel
	logger             *slog.Logger
	send               decisionSendFn
	runOnUI            func(func())
	showWindow         func()
	hideWindow         func()
	callTimeout        time.Duration
	retryDelay         time.Duration
	expiryTimeout      time.Duration
}

func (c *persistentApprovalCoordinator) setActive(ch ipc.ApprovalChallengePayload) {
	chCopy := ch
	c.mu.Lock()
	c.activeChallenge = &chCopy
	c.sendingChallengeID = ""
	c.mu.Unlock()
}

func (c *persistentApprovalCoordinator) clearIfMatches(cid string, epoch uint64) {
	c.mu.Lock()
	if c.activeChallenge != nil && c.activeChallenge.ChallengeID == cid && c.activeChallenge.Epoch == epoch {
		c.activeChallenge = nil
		if c.sendingChallengeID == cid {
			c.sendingChallengeID = ""
		}
	}
	c.mu.Unlock()
}

func (c *persistentApprovalCoordinator) hasActive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.activeChallenge != nil
}

func (c *persistentApprovalCoordinator) activeIdentity() (string, uint64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.activeChallenge == nil {
		return "", 0, false
	}
	return c.activeChallenge.ChallengeID, c.activeChallenge.Epoch, true
}

func (c *persistentApprovalCoordinator) matches(cid string, epoch uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.activeChallenge != nil && c.activeChallenge.ChallengeID == cid && c.activeChallenge.Epoch == epoch
}

func (c *persistentApprovalCoordinator) isSending() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.activeChallenge != nil && c.sendingChallengeID == c.activeChallenge.ChallengeID
}

func (c *persistentApprovalCoordinator) deliverDecision(parentCtx context.Context, ch ipc.ApprovalChallengePayload, approved bool) {
	payload := ipc.ApprovalDecisionPayload{
		ChallengeID:     ch.ChallengeID,
		ChallengeNonce:  ch.ChallengeNonce,
		Epoch:           ch.Epoch,
		Approved:        approved,
		SubmittedAtUnix: time.Now().UTC().UnixMilli(),
	}
	err := sendDecisionWithRetry(parentCtx, c.callTimeout, c.retryDelay, c.send, payload)
	if err == nil || isTerminalApprovalError(err) {
		if err != nil && c.logger != nil {
			c.logger.Warn("approval challenge closed by broker", "challenge_id", ch.ChallengeID, "epoch", ch.Epoch, "err", err)
		}
		c.runOnUI(func() {
			if c.matches(ch.ChallengeID, ch.Epoch) {
				c.clearIfMatches(ch.ChallengeID, ch.Epoch)
				if err != nil {
					c.model.ResetGesture()
					c.model.Decided.Set("expired")
				} else {
					c.model.SetError("")
				}
				c.hideWindow()
			}
		})
		return
	}
	if c.logger != nil {
		c.logger.Error("failed to submit approval decision", "challenge_id", ch.ChallengeID, "epoch", ch.Epoch, "approved", approved, "err", err)
	}
	c.runOnUI(func() {
		c.mu.Lock()
		match := c.activeChallenge != nil && c.activeChallenge.ChallengeID == ch.ChallengeID && c.activeChallenge.Epoch == ch.Epoch
		if match && c.sendingChallengeID == ch.ChallengeID {
			c.sendingChallengeID = ""
		}
		c.mu.Unlock()
		if !match {
			return
		}
		expired := c.model.Expired() || (ch.ExpiresAtUnix > 0 && !c.model.NowFn().Before(time.UnixMilli(ch.ExpiresAtUnix)))
		if expired {
			c.model.ResetGesture()
			c.model.Decided.Set("expired")
			go c.expireChallenge(parentCtx, ch.ChallengeID, ch.Epoch)
			return
		}
		c.model.ReopenForRetry(sanitizedDecisionErrorText(approved))
		if c.showWindow != nil {
			c.showWindow()
		}
	})
}

func (c *persistentApprovalCoordinator) submitDecision(parentCtx context.Context, approved bool, async bool) {
	c.mu.Lock()
	if c.activeChallenge == nil || c.sendingChallengeID == c.activeChallenge.ChallengeID {
		c.mu.Unlock()
		return
	}
	ch := *c.activeChallenge
	c.sendingChallengeID = ch.ChallengeID
	c.mu.Unlock()

	if c.logger != nil {
		c.logger.Info("approval decision recorded", "approved", approved, "epoch", ch.Epoch)
	}
	if async {
		go c.deliverDecision(parentCtx, ch, approved)
	} else {
		c.deliverDecision(parentCtx, ch, approved)
	}
}

func (c *persistentApprovalCoordinator) expireChallenge(parentCtx context.Context, cid string, epoch uint64) {
	c.mu.Lock()
	if c.activeChallenge == nil || c.activeChallenge.ChallengeID != cid || c.activeChallenge.Epoch != epoch || c.sendingChallengeID == cid {
		c.mu.Unlock()
		return
	}
	expiredCh := *c.activeChallenge
	c.sendingChallengeID = cid
	c.mu.Unlock()

	// Lock out approval immediately on UI thread while retaining activeChallenge until broker notification completes.
	c.runOnUI(func() {
		if c.matches(cid, epoch) {
			c.model.Invalidate()
		}
	})

	timeout := c.expiryTimeout
	if timeout <= 0 {
		timeout = expiryCallTimeout
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(parentCtx, timeout)
	err := c.send(callCtx, ipc.ApprovalDecisionPayload{
		ChallengeID:     expiredCh.ChallengeID,
		ChallengeNonce:  expiredCh.ChallengeNonce,
		Epoch:           expiredCh.Epoch,
		Approved:        false,
		SubmittedAtUnix: time.Now().UTC().UnixMilli(),
	})
	cancel()
	if err != nil && !isTerminalApprovalError(err) && c.logger != nil {
		c.logger.Error("failed to submit expired approval rejection", "challenge_id", expiredCh.ChallengeID, "epoch", expiredCh.Epoch, "reason", "expired", "err", err)
	}

	c.runOnUI(func() {
		if c.matches(cid, epoch) {
			c.clearIfMatches(cid, epoch)
			c.model.ResetGesture()
			c.model.Decided.Set("expired")
			c.hideWindow()
		}
	})
}

func runPersistentApprovalUI(client *ipc.Client, logger *slog.Logger) {
	// Keep the persistent hidden approval helper out of the macOS Dock and prevent
	// startup activateIgnoringOtherApps focus stealing while idle (Audit P1-1).
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)

	model := NewApprovalModel(ApprovalPrompt{
		ChallengeID:   "idle",
		ActionSummary: "Waiting for broker challenge",
		ArmDelay:      350 * time.Millisecond,
	}, time.Now)
	model.Invalidate()

	var quitting atomic.Bool

	offBeforeQuit := mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		quitting.Store(true)
	})
	defer offBeforeQuit()

	mygo.App.SetLanguages("en", "zh-Hans", "zh-Hant", "ja", "de", "ko", "es", "fr")
	mygo.App.WhenReady(func() {
		opts := ApprovalWindowOptions(model)
		pos := safeApprovalWindowPosition(0, 0, false)
		opts.Position = &pos
		opts.Hidden = true
		lastSetPos := pos
		w := mygo.NewWindow(opts)
		w.SetContentProtection(approvalContentProtection)
		if len(approvalAppIconPNG) > 0 {
			_ = w.SetIcon(approvalAppIconPNG)
		}
		sendBounds := func(ctx context.Context, payload ipc.ApprovalWindowBoundsPayload) error {
			return client.Call(ctx, ipc.MsgApprovalWindowBounds, payload, nil)
		}
		type boundsReport struct {
			challengeID string
			epoch       uint64
			bounds      domain.Rect
		}
		boundsCh := make(chan boundsReport, 1)
		enqueueBounds := func(chID string, epoch uint64, b domain.Rect) {
			if strings.TrimSpace(chID) == "" || epoch == 0 || !b.Valid() {
				return
			}
			rep := boundsReport{challengeID: chID, epoch: epoch, bounds: b}
			// Keep-latest non-blocking push so UI callbacks (OnMove / showWindow) never block on IPC.
			select {
			case boundsCh <- rep:
			default:
				select {
				case <-boundsCh:
				default:
				}
				select {
				case boundsCh <- rep:
				default:
				}
			}
		}
		var coord *persistentApprovalCoordinator
		coord = &persistentApprovalCoordinator{
			model:  model,
			logger: logger,
			send: func(ctx context.Context, payload ipc.ApprovalDecisionPayload) error {
				return client.Call(ctx, ipc.MsgApprovalDecision, payload, nil)
			},
			runOnUI: w.Update,
			showWindow: func() {
				pos := safeApprovalWindowPosition(model.Prompt.TargetX, model.Prompt.TargetY, model.Prompt.HasTarget)
				lastSetPos = pos
				w.SetPosition(pos.X, pos.Y)
				preBounds := windowOuterRect(w, pos)
				if chID, epoch, ok := coord.activeIdentity(); ok {
					enqueueBounds(chID, epoch, preBounds)
				}
				w.Show()
				w.Focus()
				if shownBounds := windowOuterRect(w, pos); shownBounds != preBounds {
					if chID, epoch, ok := coord.activeIdentity(); ok {
						enqueueBounds(chID, epoch, shownBounds)
					}
				}
			},
			hideWindow:    w.Hide,
			callTimeout:   decisionCallTimeout,
			retryDelay:    decisionRetryDelay,
			expiryTimeout: expiryCallTimeout,
		}
		go func() {
			for {
				select {
				case <-client.Done():
					return
				case rep := <-boundsCh:
					if !coord.matches(rep.challengeID, rep.epoch) {
						continue
					}
					if err := reportApprovalWindowBounds(context.Background(), sendBounds, rep.challengeID, rep.epoch, rep.bounds); err != nil && !isTerminalApprovalError(err) {
						logger.Warn("failed to sync approval window bounds", "challenge_id", rep.challengeID, "epoch", rep.epoch, "err", err)
					}
				}
			}
		}()
		w.OnShow(func() {
			model.MarkShown()
		})
		w.OnMove(func() {
			if chID, epoch, ok := coord.activeIdentity(); ok && w.IsVisible() {
				enqueueBounds(chID, epoch, windowOuterRect(w, lastSetPos))
			}
		})
		w.OnFocus(func() {
			model.OnWindowFocus(coord.hasActive() && w.IsVisible())
		})
		w.OnBlur(func() {
			model.MarkHiddenOrBlurred()
		})
		w.OnHide(func() {
			model.MarkHiddenOrBlurred()
		})
		w.OnClose(func(e *mygo.CloseEvent) {
			if quitting.Load() {
				return
			}
			e.PreventDefault()
			if coord.isSending() {
				return
			}
			if coord.hasActive() && model.Decided.Get() == "pending" {
				model.Reject()
			} else {
				w.Hide()
			}
		})
		model.OnDecision = func(approved bool) {
			coord.submitDecision(context.Background(), approved, true)
		}

		go func() {
			for {
				select {
				case ch, ok := <-client.Challenges():
					if !ok {
						quitting.Store(true)
						w.Update(func() {
							model.Invalidate()
							w.Hide()
							mygo.App.Quit()
						})
						return
					}
					chCopy := ch
					expiresAt := time.UnixMilli(chCopy.ExpiresAtUnix)
					// Codex P1-20: Never display an already-expired challenge; immediately reject fail-closed.
					if !expiresAt.IsZero() && !time.Now().Before(expiresAt) {
						go func(c ipc.ApprovalChallengePayload) {
							callCtx, callCancel := context.WithTimeout(context.Background(), expiryCallTimeout)
							defer callCancel()
							if err := client.Call(callCtx, ipc.MsgApprovalDecision, ipc.ApprovalDecisionPayload{
								ChallengeID:     c.ChallengeID,
								ChallengeNonce:  c.ChallengeNonce,
								Epoch:           c.Epoch,
								Approved:        false,
								SubmittedAtUnix: time.Now().UTC().UnixMilli(),
							}, nil); err != nil && !isTerminalApprovalError(err) {
								logger.Error("failed to reject already-expired challenge", "challenge_id", c.ChallengeID, "epoch", c.Epoch, "reason", "expired", "err", err)
							}
						}(chCopy)
						continue
					}
					// 1. Reposition the hidden window on the UI thread and read its real outer bounds.
					boundsReady := make(chan domain.Rect, 1)
					w.Update(func() {
						coord.setActive(chCopy)
						model.LoadPrompt(approvalPromptFromChallenge(chCopy, expiresAt))
						// Force a real hidden -> shown transition so OnShow starts the arming timer
						// strictly after the new prompt has been committed to the window (Codex P1-19).
						if w.IsVisible() {
							w.Hide()
						}
						pos := safeApprovalWindowPosition(model.Prompt.TargetX, model.Prompt.TargetY, model.Prompt.HasTarget)
						lastSetPos = pos
						w.SetPosition(pos.X, pos.Y)
						boundsReady <- windowOuterRect(w, pos)
					})
					var preBounds domain.Rect
					select {
					case preBounds = <-boundsReady:
					case <-client.Done():
						quitting.Store(true)
						w.Update(func() {
							model.Invalidate()
							w.Hide()
							mygo.App.Quit()
						})
						return
					}
					// 2. Synchronously send real outer window bounds to broker BEFORE showing the window
					// so watcher.SetApprovalWindowRect covers the exact dialog rect from the first frame.
					if err := reportApprovalWindowBounds(context.Background(), sendBounds, chCopy.ChallengeID, chCopy.Epoch, preBounds); err != nil && !isTerminalApprovalError(err) {
						logger.Warn("failed to report approval window bounds before show", "challenge_id", chCopy.ChallengeID, "epoch", chCopy.Epoch, "err", err)
					}
					// 3. Show & focus only if this challenge is still active and unexpired, and re-sync
					// asynchronously if the OS clamped window bounds on Show (e.g., menu bar offset).
					w.Update(func() {
						if !coord.matches(chCopy.ChallengeID, chCopy.Epoch) {
							return
						}
						if !expiresAt.IsZero() && !time.Now().Before(expiresAt) {
							return
						}
						w.Show()
						w.Focus()
						if shownBounds := windowOuterRect(w, lastSetPos); shownBounds != preBounds {
							enqueueBounds(chCopy.ChallengeID, chCopy.Epoch, shownBounds)
						}
					})
					// Automatically expire challenge and notify broker fail-closed before clearing.
					if ttl := time.Until(expiresAt); ttl > 0 {
						go func(cid string, epoch uint64, wait time.Duration) {
							timer := time.NewTimer(wait)
							defer timer.Stop()
							select {
							case <-client.Done():
								return
							case <-timer.C:
								coord.expireChallenge(context.Background(), cid, epoch)
							}
						}(chCopy.ChallengeID, chCopy.Epoch, ttl+25*time.Millisecond)
					} else if !expiresAt.IsZero() {
						go coord.expireChallenge(context.Background(), chCopy.ChallengeID, chCopy.Epoch)
					}
				case <-client.Done():
					quitting.Store(true)
					w.Update(func() {
						model.Invalidate()
						w.Hide()
						mygo.App.Quit()
					})
					return
				}
			}
		}()
	})

	if err := mygo.App.Run(); err != nil {
		logger.Error("dive-approval exited", "err", err)
		os.Exit(1)
	}
}

func runSingleApprovalUI(model *ApprovalModel, logger *slog.Logger) {
	mygo.App.SetLanguages("en", "zh-Hans", "zh-Hant", "ja", "de", "ko", "es", "fr")
	mygo.App.WhenReady(func() {
		opts := ApprovalWindowOptions(model)
		pos := safeApprovalWindowPosition(model.Prompt.TargetX, model.Prompt.TargetY, model.Prompt.HasTarget)
		opts.Position = &pos
		w := mygo.NewWindow(opts)
		w.SetContentProtection(approvalContentProtection)
		if len(approvalAppIconPNG) > 0 {
			_ = w.SetIcon(approvalAppIconPNG)
		}
		w.OnShow(func() {
			model.MarkShown()
		})
		w.OnFocus(func() {
			model.OnWindowFocus(w.IsVisible())
		})
		w.OnBlur(func() {
			model.MarkHiddenOrBlurred()
		})
		w.OnHide(func() {
			model.MarkHiddenOrBlurred()
		})
		w.OnClose(func(_ *mygo.CloseEvent) {
			model.Reject()
		})
		model.OnDecision = func(approved bool) {
			logger.Info("approval decision recorded", "approved", approved)
			w.Close()
		}
		// MarkShown MUST fire strictly inside w.OnShow (AGENTS.md §3.5 / Codex P1 #6).
	})
	if err := mygo.App.Run(); err != nil {
		logger.Error("dive-approval exited", "err", err)
		os.Exit(1)
	}
}
