package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
)

// LocalSTTSnapshot is a strictly sanitized UI projection of managed local STT engine state.
// Intentionally omits BearerToken so secrets NEVER enter ui.Signal or logs.
type LocalSTTSnapshot struct {
	Supported         bool
	LauncherConnected bool
	RuntimeInstalled  bool
	ModelInstalled    bool
	Running           bool
	LoopbackBaseURL   string
	ActiveModelID     string
	LicenseSummary    string
	DownloadingID     string
	DownloadPercent   int
	DownloadStatus    string
	ErrorCode         string
}

// LocalSTTUISection holds reactive signals and launcher intent callbacks for SenseVoice-Small int8.
type LocalSTTUISection struct {
	Supported         *ui.Signal[bool]
	LauncherConnected *ui.Signal[bool]
	RuntimeInstalled  *ui.Signal[bool]
	ModelInstalled    *ui.Signal[bool]
	Running           *ui.Signal[bool]
	LoopbackBaseURL   *ui.Signal[string]
	ActiveModelID     *ui.Signal[string]
	LicenseSummary    *ui.Signal[string]
	DownloadingID     *ui.Signal[string]
	DownloadPercent   *ui.Signal[int]
	DownloadStatus    *ui.Signal[string]
	ErrorCode         *ui.Signal[string]

	OnRefresh        func(ctx context.Context) (LocalSTTSnapshot, error)
	OnDownload       func(ctx context.Context, modelID string) (LocalSTTSnapshot, error)
	OnCancelDownload func(ctx context.Context) (LocalSTTSnapshot, error)
	OnStart          func(ctx context.Context, modelID string) (LocalSTTSnapshot, error)
	OnStop           func(ctx context.Context) (LocalSTTSnapshot, error)

	pollMu     sync.Mutex
	pollGen    uint64
	pollCancel context.CancelFunc
}

// StopPolling cancels any active local STT download polling goroutine cleanly.
func (sec *LocalSTTUISection) StopPolling() {
	if sec == nil {
		return
	}
	sec.pollMu.Lock()
	sec.pollGen++
	cancel := sec.pollCancel
	sec.pollCancel = nil
	sec.pollMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// NewLocalSTTUISection initializes sanitized local STT signals with safe defaults.
func NewLocalSTTUISection() *LocalSTTUISection {
	return &LocalSTTUISection{
		Supported:         ui.NewSignal(!buildflags.IsStoreBuild()),
		LauncherConnected: ui.NewSignal(false),
		RuntimeInstalled:  ui.NewSignal(false),
		ModelInstalled:    ui.NewSignal(false),
		Running:           ui.NewSignal(false),
		LoopbackBaseURL:   ui.NewSignal(""),
		ActiveModelID:     ui.NewSignal(config.DefaultLocalSTTModelID),
		LicenseSummary:    ui.NewSignal("sherpa-onnx (Apache-2.0) · SenseVoiceSmall (FunASR Model License)"),
		DownloadingID:     ui.NewSignal(""),
		DownloadPercent:   ui.NewSignal(0),
		DownloadStatus:    ui.NewSignal(""),
		ErrorCode:         ui.NewSignal(""),
	}
}

// ApplySnapshot updates all reactive local STT signals on the owning UI thread.
func (sec *LocalSTTUISection) ApplySnapshot(snap LocalSTTSnapshot) {
	if sec == nil {
		return
	}
	sec.Supported.Set(snap.Supported)
	sec.LauncherConnected.Set(snap.LauncherConnected)
	sec.RuntimeInstalled.Set(snap.RuntimeInstalled)
	sec.ModelInstalled.Set(snap.ModelInstalled)
	sec.Running.Set(snap.Running)
	sec.LoopbackBaseURL.Set(strings.TrimSpace(snap.LoopbackBaseURL))
	if strings.TrimSpace(snap.ActiveModelID) != "" {
		sec.ActiveModelID.Set(strings.TrimSpace(snap.ActiveModelID))
	}
	if strings.TrimSpace(snap.LicenseSummary) != "" {
		sec.LicenseSummary.Set(strings.TrimSpace(snap.LicenseSummary))
	}
	sec.DownloadingID.Set(strings.TrimSpace(snap.DownloadingID))
	pct := snap.DownloadPercent
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	sec.DownloadPercent.Set(pct)
	sec.DownloadStatus.Set(strings.TrimSpace(snap.DownloadStatus))
	sec.ErrorCode.Set(strings.TrimSpace(snap.ErrorCode))
}

func startLocalSTTDownloadPoll(ctx *ui.Context, sec *LocalSTTUISection) {
	if ctx == nil || sec == nil || sec.OnRefresh == nil {
		return
	}
	sec.pollMu.Lock()
	if sec.pollCancel != nil {
		sec.pollMu.Unlock()
		return
	}
	sec.pollGen++
	myGen := sec.pollGen
	pollCtx, cancel := context.WithCancel(context.Background())
	sec.pollCancel = cancel
	sec.pollMu.Unlock()

	go func() {
		defer func() {
			cancel()
			sec.pollMu.Lock()
			if sec.pollGen == myGen {
				sec.pollCancel = nil
			}
			sec.pollMu.Unlock()
		}()
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-pollCtx.Done():
				return
			case <-ticker.C:
			}
			callCtx, callCancel := context.WithTimeout(pollCtx, 5*time.Second)
			snap, err := sec.OnRefresh(callCtx)
			callCancel()
			if pollCtx.Err() != nil {
				return
			}
			if err != nil {
				return
			}
			done := make(chan struct{})
			ctx.Post(func() {
				sec.ApplySnapshot(snap)
				close(done)
			})
			select {
			case <-done:
			case <-pollCtx.Done():
				return
			}
			if strings.TrimSpace(snap.DownloadingID) == "" {
				return
			}
		}
	}()
}

func renderSenseVoiceSTTCard(ctx *ui.Context, state *SettingsState, lang Language, c Copy) {
	if state == nil || state.V030 == nil {
		return
	}
	// Store builds hide the external binary downloader completely and allow loopback URL connection only.
	if buildflags.IsStoreBuild() {
		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(s.Pad(10, 12)),
			s.Gap(6),
			s.Radius(10),
			s.Background(tokSurfaceSubtle),
			s.BorderWidth(1),
			s.BorderColor(tokBorder),
		).Children(func() {
			ui.Text(v0710Label(lang, "local_stt_store_note")).Style(styleMutedCaption)
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text(modelsV042Label(lang, "field_base_url")).Style(styleMutedCaption)
					ui.TextInput(state.V030.STTBaseURL).Placeholder(config.DefaultSTTBaseURL).Style(ccInputStyle, s.Width(s.Fill)).Label("STT · " + modelsV042Label(lang, "field_base_url"))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text(modelsV042Label(lang, "field_model")).Style(styleMutedCaption)
					ui.TextInput(state.V030.STTModel).Placeholder(config.DefaultLocalSTTModelID).Style(ccInputStyle, s.Width(s.Fill)).Label("STT · " + modelsV042Label(lang, "field_model"))
				})
			})
		})
		return
	}

	sec := state.LocalSTT
	if sec == nil {
		sec = NewLocalSTTUISection()
		state.LocalSTT = sec
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(s.Pad(12, 14)),
		s.Gap(8),
		s.Radius(12),
		s.Background(tokSurfaceSubtle),
		s.BorderWidth(1),
		s.BorderColor(tokBorder),
	).Children(func() {
		ui.Dynamic(func() {
			curLang := state.Lang.Get()
			installed := sec.RuntimeInstalled.Get() && sec.ModelInstalled.Get()
			running := sec.Running.Get()
			downloading := strings.TrimSpace(sec.DownloadingID.Get()) != ""
			pct := sec.DownloadPercent.Get()
			connected := sec.LauncherConnected.Get()
			errCode := strings.TrimSpace(sec.ErrorCode.Get())
			licenseTxt := strings.TrimSpace(sec.LicenseSummary.Get())
			if licenseTxt == "" {
				licenseTxt = v0710Label(curLang, "local_stt_license_note")
			}

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(v0710Label(curLang, "local_stt_card_title")).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(tokInkPrimary), s.Grow(1))
				if running {
					renderTinyBadge(v0710Label(curLang, "local_stt_running_badge"), "ok")
				} else if installed {
					renderTinyBadge(v0710Label(curLang, "local_stt_ready_badge"), "ok")
				}
			})

			ui.Text(licenseTxt).Style(s.FontSize(11.5), s.TextColor(tokInkMuted))

			if !connected && sec.OnDownload == nil {
				ui.Text(v0710Label(curLang, "local_stt_launcher_required")).Style(s.FontSize(12), s.TextColor(tokStatusWarnFg))
			}

			if downloading {
				ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text(fmt.Sprintf(v0710Label(curLang, "local_stt_downloading_fmt"), pct)).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokAccentInk), s.Grow(1))
						cancelLbl := v0710Label(curLang, "local_stt_cancel_btn")
						ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(cancelLbl).OnClick(func() {
							if sec.OnCancelDownload == nil {
								return
							}
							go func() {
								callCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
								snap, err := sec.OnCancelDownload(callCtx)
								cancel()
								if ctx != nil {
									ctx.Post(func() {
										if err != nil {
											sec.DownloadingID.Set("")
											sec.StopPolling()
											sec.ErrorCode.Set(classifyLocalSTTUIError(err))
											return
										}
										sec.ApplySnapshot(snap)
										if strings.TrimSpace(snap.DownloadingID) == "" {
											sec.StopPolling()
										}
									})
								}
							}()
						}).Children(func() {
							ui.Text(cancelLbl).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
						})
					})
					// Visual progress bar.
					ui.Box().Style(s.Width(s.Fill), s.Height(6), s.Radius(3), s.Background(tokBorder), s.Overflow(s.Clip)).Children(func() {
						ui.Box().Style(s.Width(s.Percent(float32(pct))), s.Height(s.Fill), s.Radius(3), s.Background(tokAccent))
					})
				})
			} else {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
					if !installed {
						dlLbl := v0710Label(curLang, "local_stt_download_btn")
						ui.Row().Style(stylePrimaryPillBtn, s.NoShrink(true)).Label(dlLbl).OnClick(func() {
							sec.ErrorCode.Set("")
							if sec.OnDownload == nil {
								sec.ErrorCode.Set("local_stt_err:manager_closed")
								return
							}
							sec.DownloadingID.Set(config.DefaultLocalSTTModelID)
							sec.DownloadPercent.Set(0)
							go func() {
								callCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
								snap, err := sec.OnDownload(callCtx, config.DefaultLocalSTTModelID)
								cancel()
								if ctx != nil {
									ctx.Post(func() {
										if err != nil {
											sec.DownloadingID.Set("")
											sec.ErrorCode.Set(classifyLocalSTTUIError(err))
											return
										}
										sec.ApplySnapshot(snap)
										if strings.TrimSpace(snap.DownloadingID) != "" {
											startLocalSTTDownloadPoll(ctx, sec)
										}
									})
								}
							}()
						}).Children(func() {
							ui.Text(dlLbl).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
						})
					} else if !running {
						startLbl := v0710Label(curLang, "local_stt_start_btn")
						ui.Row().Style(stylePrimaryPillBtn, s.NoShrink(true)).Label(startLbl).OnClick(func() {
							if sec.OnStart == nil {
								return
							}
							go func() {
								callCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
								snap, err := sec.OnStart(callCtx, config.DefaultLocalSTTModelID)
								cancel()
								if ctx != nil {
									ctx.Post(func() {
										if err != nil {
											sec.ErrorCode.Set(classifyLocalSTTUIError(err))
											return
										}
										sec.ApplySnapshot(snap)
									})
								}
							}()
						}).Children(func() {
							ui.Text(startLbl).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true))
						})
					} else {
						stopLbl := v0710Label(curLang, "local_stt_stop_btn")
						ui.Row().Style(styleGhostPillBtn, s.NoShrink(true)).Label(stopLbl).OnClick(func() {
							if sec.OnStop == nil {
								return
							}
							go func() {
								callCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
								snap, err := sec.OnStop(callCtx)
								cancel()
								if ctx != nil {
									ctx.Post(func() {
										if err != nil {
											sec.ErrorCode.Set(classifyLocalSTTUIError(err))
											return
										}
										sec.ApplySnapshot(snap)
									})
								}
							}()
						}).Children(func() {
							ui.Text(stopLbl).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(tokInkPrimary), s.NoWrap(true))
						})
					}

					if base := strings.TrimSpace(sec.LoopbackBaseURL.Get()); base != "" && running {
						ui.Text(base).Style(s.FontSize(11.5), s.TextColor(tokInkMuted))
					}
				})
			}

			if errCode != "" {
				ui.Text(localizeLocalSTTError(curLang, errCode)).Style(s.FontSize(12), s.TextColor(tokStatusDangerFg))
			}
		})
	})
}

func classifyLocalSTTUIError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	if strings.HasPrefix(msg, "local_stt_err:") {
		return msg
	}
	if idx := strings.Index(msg, "local_stt_err:"); idx >= 0 {
		code := msg[idx:]
		if sp := strings.IndexAny(code, " \t\r\n"); sp > 0 {
			code = code[:sp]
		}
		return code
	}
	return "local_stt_err:internal"
}
