package ui

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	mygoadapter "github.com/web-casa/divemakeup/internal/adapters/mygo"
	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/telemetry"
	"github.com/web-casa/divemakeup/internal/uiclient"
)

func (a *DesktopApp) currentLockedAppLabel() string {
	if a == nil {
		return ""
	}
	if v, ok := a.lockedAppLabel.Load().(string); ok {
		return v
	}
	return ""
}

func resolveSiblingLauncherExe() string {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return ""
	}
	name := "dive-launcher"
	if runtime.GOOS == "windows" {
		name = "dive-launcher.exe"
	}
	cand := filepath.Join(filepath.Dir(exe), name)
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}

func (a *DesktopApp) setMCPLauncherPath(path string) {
	if a == nil {
		return
	}
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || a.Settings == nil {
		return
	}
	if a.Dispatcher == nil {
		a.Settings.MCPLauncherPath = trimmed
		if a.Settings.MCPLauncherPathSig != nil {
			a.Settings.MCPLauncherPathSig.Set(trimmed)
		}
		return
	}
	a.Dispatcher.Post(WindowRoleSettings, func() {
		if a.Settings == nil {
			return
		}
		a.Settings.MCPLauncherPath = trimmed
		if a.Settings.MCPLauncherPathSig != nil && a.Settings.MCPLauncherPathSig.Peek() != trimmed {
			a.Settings.MCPLauncherPathSig.Set(trimmed)
		}
	})
}

type execTaskCostSnapshot struct {
	nanoUSD      int64
	tokens       int64
	pricedReqs   int64
	unpricedReqs int64
}

func (a *DesktopApp) foldExecTaskCost(st uiclient.ExecTaskStatus) bool {
	if a == nil {
		return false
	}
	jobID := strings.TrimSpace(st.JobID)
	if jobID == "" {
		return false
	}
	if st.CostNanoUSD <= 0 && st.CostTokens <= 0 && st.CostPricedReqs <= 0 && st.CostUnpricedReqs <= 0 {
		return false
	}
	a.execTaskCostMu.Lock()
	if a.execTaskCostByJob == nil {
		a.execTaskCostByJob = make(map[string]execTaskCostSnapshot)
	}
	prev, exists := a.execTaskCostByJob[jobID]
	var dNano, dTok, dPriced, dUnpriced int64
	if st.CostNanoUSD > prev.nanoUSD {
		dNano = st.CostNanoUSD - prev.nanoUSD
		prev.nanoUSD = st.CostNanoUSD
	}
	if st.CostTokens > prev.tokens {
		dTok = st.CostTokens - prev.tokens
		prev.tokens = st.CostTokens
	}
	if st.CostPricedReqs > prev.pricedReqs {
		dPriced = st.CostPricedReqs - prev.pricedReqs
		prev.pricedReqs = st.CostPricedReqs
	}
	if st.CostUnpricedReqs > prev.unpricedReqs {
		dUnpriced = st.CostUnpricedReqs - prev.unpricedReqs
		prev.unpricedReqs = st.CostUnpricedReqs
	}
	if !exists && len(a.execTaskCostByJob) >= 64 {
		clear(a.execTaskCostByJob)
	}
	a.execTaskCostByJob[jobID] = prev
	a.execTaskCostMu.Unlock()
	if dNano == 0 && dTok == 0 && dPriced == 0 && dUnpriced == 0 {
		return false
	}
	telemetry.DefaultSessionCostTracker().RecordRawSnapshotDelta(dNano, dTok, dPriced, dUnpriced)
	a.refreshSessionCostUI()
	return true
}

func (a *DesktopApp) refreshSessionCostUI() {
	if a == nil {
		return
	}
	if a.Dispatcher != nil && a.Settings != nil {
		costCompact := a.sessionCostCompact(a.currentLangSnapshot())
		a.Dispatcher.Post(WindowRoleSettings, func() {
			if a.Settings != nil && a.Settings.SessionCostText != nil {
				a.Settings.SessionCostText.Set(costCompact)
			}
		})
	}
	a.triggerTrayRefresh()
}

func clampIslandSizeToWorkArea(w, h int, wa domain.Rect) (int, int) {
	if w <= 0 {
		w = islandSheetCompactWidth
	}
	if h <= 0 {
		h = islandSheetBarHeight + islandSheetPadV
	}
	if !wa.Valid() {
		return w, h
	}
	const outerMargin = 16
	maxW := int(wa.Width) - outerMargin
	maxH := int(wa.Height) - outerMargin
	if maxW >= 240 && w > maxW {
		w = maxW
	}
	if maxH >= 160 && h > maxH {
		h = maxH
	}
	return w, h
}

func (a *DesktopApp) applyWindowLockState(enabled bool, appLabel string) {
	if a == nil {
		return
	}
	cleanLabel := strings.TrimSpace(appLabel)
	if !enabled {
		cleanLabel = ""
	}
	a.windowLockEnabled.Store(enabled)
	a.lockedAppLabel.Store(cleanLabel)
	if a.Dispatcher == nil {
		return
	}
	if a.LiveBar != nil {
		a.Dispatcher.Post(WindowRoleLiveBar, func() {
			if a.LiveBar == nil {
				return
			}
			if a.LiveBar.SingleWin != nil {
				a.LiveBar.SingleWin.Set(enabled)
			}
			if a.LiveBar.LockedAppLabel != nil {
				a.LiveBar.LockedAppLabel.Set(cleanLabel)
			}
		})
	}
	if a.QuickInput != nil && a.QuickInput.QuickSettings != nil {
		a.Dispatcher.Post(WindowRoleQuickInput, func() {
			if a.QuickInput == nil || a.QuickInput.QuickSettings == nil {
				return
			}
			qs := a.QuickInput.QuickSettings
			if qs.WindowLockEnabled != nil {
				qs.WindowLockEnabled.Set(enabled)
			}
			if qs.LockedAppLabel != nil {
				qs.LockedAppLabel.Set(cleanLabel)
			}
		})
	}
}

func (a *DesktopApp) toggleWindowLockWithFeedback(enabled bool) bool {
	if a == nil {
		return false
	}
	lang := a.currentLangSnapshot()
	if buildflags.DisableControlledExecution {
		a.postWindowLockHint(v0710Label(lang, "win_lock_requires_exec"))
		return false
	}
	a.ipcMu.Lock()
	lc := a.launcherClient
	a.ipcMu.Unlock()
	if lc == nil || !a.isExecModeActive() {
		a.applyWindowLockState(false, "")
		a.postWindowLockHint(v0710Label(lang, "win_lock_requires_exec"))
		return false
	}
	go func(client *uiclient.LauncherClient, want bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		st, err := client.SetWindowLock(ctx, want)
		cancel()
		curLang := a.currentLangSnapshot()
		if err != nil {
			if a.Logger != nil {
				a.Logger.Warn("set window lock failed", "enabled", want, "err", err)
			}
			a.applyWindowLockState(a.windowLockEnabled.Load(), a.currentLockedAppLabel())
			a.postWindowLockHint(v0710Label(curLang, "win_lock_requires_exec"))
			return
		}
		a.applyWindowLockState(st.WindowLockEnabled, st.LockedAppLabel)
		if st.WindowLockEnabled {
			a.postWindowLockHint(v0710Label(curLang, "win_lock_hint_on"))
		} else {
			a.postWindowLockHint(v0710Label(curLang, "win_lock_hint_off"))
		}
	}(lc, enabled)
	return true
}

func (a *DesktopApp) postWindowLockHint(msg string) {
	if a == nil || a.Dispatcher == nil || strings.TrimSpace(msg) == "" {
		return
	}
	if a.QuickInput != nil {
		a.Dispatcher.Post(WindowRoleQuickInput, func() {
			if a.QuickInput != nil && a.QuickInput.StatusHint != nil {
				a.QuickInput.StatusHint.Set(msg)
			}
		})
	}
	if a.LiveBar != nil {
		a.Dispatcher.Post(WindowRoleLiveBar, func() {
			if a.LiveBar != nil {
				a.LiveBar.SetTranscript(msg)
			}
		})
	}
}

func (a *DesktopApp) applyLauncherLocalSTT(st uiclient.LauncherState) LocalSTTSnapshot {
	a.setMCPLauncherPath(st.LauncherExePath)
	snap := LocalSTTSnapshot{
		Supported:         !buildflags.IsStoreBuild(),
		LauncherConnected: true,
	}
	if st.LocalSTT == nil {
		if a != nil && a.Core != nil {
			a.Core.SetLocalSTTRuntime("", "", nil)
		}
		return snap
	}
	ls := st.LocalSTT
	snap.Supported = ls.Supported
	snap.RuntimeInstalled = ls.RuntimeInstalled
	snap.ModelInstalled = ls.ModelInstalled
	snap.Running = ls.Running
	snap.LoopbackBaseURL = strings.TrimSpace(ls.LoopbackBaseURL)
	snap.ActiveModelID = strings.TrimSpace(ls.ActiveModelID)
	snap.LicenseSummary = strings.TrimSpace(ls.LicenseSummary)
	snap.DownloadingID = strings.TrimSpace(ls.DownloadingID)
	snap.DownloadPercent = ls.DownloadPercent
	snap.DownloadStatus = strings.TrimSpace(ls.DownloadStatus)
	snap.ErrorCode = strings.TrimSpace(ls.ErrorText)

	// Store ephemeral loopback URL + BearerToken strictly in SessionCore memory.
	// NEVER persist BearerToken to config files, ui.Signal, or logs.
	if a != nil && a.Core != nil {
		if ls.Running && snap.LoopbackBaseURL != "" {
			var tok []byte
			if ls.BearerToken != "" {
				tok = []byte(ls.BearerToken)
			}
			a.Core.SetLocalSTTRuntime(snap.LoopbackBaseURL, snap.ActiveModelID, tok)
			clear(tok)
		} else {
			a.Core.SetLocalSTTRuntime("", "", nil)
		}
	}

	if a != nil && a.Dispatcher != nil && a.Settings != nil && a.Settings.LocalSTT != nil {
		snapCopy := snap
		a.Dispatcher.Post(WindowRoleSettings, func() {
			if a.Settings != nil && a.Settings.LocalSTT != nil {
				a.Settings.LocalSTT.ApplySnapshot(snapCopy)
			}
		})
	}
	return snap
}

func (a *DesktopApp) sessionCostCompact(lang Language) string {
	unknownLbl := v0710Label(lang, "cost_unknown")
	return telemetry.DefaultSessionCostTracker().FormatCompact(unknownLbl)
}

func (a *DesktopApp) runSelfCheckAsync() {
	if a == nil {
		return
	}
	if !a.selfCheckRunning.CompareAndSwap(false, true) {
		return
	}
	setRunning := func(running bool) {
		if a.Dispatcher == nil {
			return
		}
		if a.Settings != nil {
			a.Dispatcher.Post(WindowRoleSettings, func() {
				if a.Settings != nil && a.Settings.SelfCheckRunning != nil {
					a.Settings.SelfCheckRunning.Set(running)
				}
			})
		}
		if a.QuickInput != nil && a.QuickInput.QuickSettings != nil {
			a.Dispatcher.Post(WindowRoleQuickInput, func() {
				if a.QuickInput != nil && a.QuickInput.QuickSettings != nil && a.QuickInput.QuickSettings.SelfCheckRunning != nil {
					a.QuickInput.QuickSettings.SelfCheckRunning.Set(running)
				}
			})
		}
	}
	setRunning(true)

	go func() {
		defer func() {
			a.selfCheckRunning.Store(false)
			setRunning(false)
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		lang := a.currentLangSnapshot()
		perms := control.PermissionSnapshot{
			ScreenRecording: string(mygoadapter.PermissionUnknown),
			Microphone:      string(mygoadapter.PermissionUnknown),
		}
		if p, err := mygoadapter.CheckAllM1Permissions(); err == nil {
			perms = control.PermissionSnapshot{
				ScreenRecording: string(p.ScreenRecording),
				Microphone:      string(p.Microphone),
			}
		}
		cfg := config.DefaultConfig()
		if a.Core != nil {
			cfg = a.Core.Config()
		}

		nativeAudio := (cfg.Provider.Active == config.ProviderQwen ||
			cfg.Provider.Active == config.ProviderGemini ||
			cfg.Provider.Active == config.ProviderOpenAI ||
			cfg.Provider.Active == config.ProviderDoubao) &&
			cfg.Speech.EffectiveSTTProvider() != config.SpeechSTTLocalSenseVoice
		sttReady := cfg.Speech.CanTranscribeAudio()
		if cfg.Speech.EffectiveSTTProvider() == config.SpeechSTTLocalSenseVoice {
			sttReady = a.Core != nil && a.Core.LocalSTTRuntimeURL() != ""
		}

		deps := SelfCheckDeps{
			Lang:            lang,
			Perms:           perms,
			ExecModeActive:  a.isExecModeActive(),
			MonitorHealthy:  a.brokerMonitorHealthy.Load(),
			VoiceEnabled:    cfg.Audio.MicEnabled,
			STTReady:        sttReady,
			NativeAudioMode: nativeAudio,
			CursorPointFn: func() (domain.Point, bool) {
				if a.opts.SmokeExit {
					return domain.Point{}, false
				}
				pt := mygo.Screen.CursorScreenPoint()
				return domain.Point{X: float64(pt.X), Y: float64(pt.Y)}, true
			},
			DisplaysFn: func(dCtx context.Context) ([]domain.DisplayInfo, error) {
				if a.Core != nil && a.Core.observer != nil {
					if lister, ok := a.Core.observer.(interface {
						Displays(context.Context) ([]domain.DisplayInfo, error)
					}); ok {
						return lister.Displays(dCtx)
					}
				}
				obs := observe.New(observe.Options{})
				defer obs.Close()
				return obs.Displays(dCtx)
			},
			ActiveWindowFn: func(wCtx context.Context) (domain.WindowIdentity, error) {
				if a.Core == nil {
					return domain.WindowIdentity{}, observe.ErrAXUnsupported
				}
				return a.Core.QueryActiveWindowIdentity(wCtx)
			},
		}

		if perms.ScreenGranted() && !a.opts.SmokeExit && a.Core != nil && a.Core.observer != nil {
			deps.CaptureProbe = func(pCtx context.Context) (SelfCheckCaptureProbeResult, error) {
				req := ports.CaptureRequest{
					SessionID:            "self-check",
					Epoch:                a.Epochs.Current(),
					ShareMode:            cfg.Share.DefaultShareMode,
					AuthorizedDisplayIDs: append([]string(nil), cfg.Share.AuthorizedDisplayIDs...),
					MaxLongEdgePx:        640,
					MaxEncodedBytes:      cfg.Privacy.MaxJPEGBytes,
				}
				if req.ShareMode == domain.ShareDisabled {
					req.ShareMode = domain.ShareFollowActive
				} else if req.ShareMode == domain.SharePinnedDisplay && len(req.AuthorizedDisplayIDs) == 0 {
					if resolved := a.resolveDefaultPinnedDisplayID(pCtx); resolved != "" {
						req.AuthorizedDisplayIDs = []string{resolved}
					}
				}
				t0 := time.Now()
				out, err := a.Core.observer.CaptureDetailed(pCtx, req)
				if err != nil {
					return SelfCheckCaptureProbeResult{}, err
				}
				lat := float64(time.Since(t0).Microseconds()) / 1000.0
				w, h := 0, 0
				if len(out.Snapshot.EncodedJPEG) > 0 {
					if ic, _, dErr := image.DecodeConfig(bytes.NewReader(out.Snapshot.EncodedJPEG)); dErr == nil {
						w, h = ic.Width, ic.Height
					}
				}
				if w <= 0 || h <= 0 {
					w = int(out.Snapshot.Layout.EncodedSize.Width)
					h = int(out.Snapshot.Layout.EncodedSize.Height)
				}
				return SelfCheckCaptureProbeResult{
					WidthPx:   w,
					HeightPx:  h,
					LatencyMS: lat,
				}, nil
			}
		}

		rep := RunSelfCheck5(ctx, deps)
		repCopy := rep
		if a.Dispatcher != nil {
			if a.Settings != nil {
				a.Dispatcher.Post(WindowRoleSettings, func() {
					if a.Settings != nil && a.Settings.SelfCheckReport != nil {
						a.Settings.SelfCheckReport.Set(&repCopy)
					}
				})
			}
			if a.QuickInput != nil && a.QuickInput.QuickSettings != nil {
				a.Dispatcher.Post(WindowRoleQuickInput, func() {
					if a.QuickInput != nil && a.QuickInput.QuickSettings != nil && a.QuickInput.QuickSettings.SelfCheckReport != nil {
						a.QuickInput.QuickSettings.SelfCheckReport.Set(&repCopy)
					}
				})
			}
		}
	}()
}
