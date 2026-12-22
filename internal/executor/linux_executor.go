//go:build linux

package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
)

type linuxInputBackend interface {
	name() string
	moveAbs(ctx context.Context, pt domain.Point) error
	mouseButton(button string, pressed bool) error
	scroll(dx, dy float64) error
	keyPress(ctx context.Context, token string, pressed bool, modMask uint32) error
	typeText(ctx context.Context, text string) error
	roundtrip(ctx context.Context) error
	close() error
}

type linuxExecutor struct {
	opts      Options
	tracker   *LinuxKeyReleaseTracker
	mu        sync.Mutex
	backend   linuxInputBackend
	lastPoint domain.Point
}

func newNativeExecutor(opts Options) broker.Executor {
	return &linuxExecutor{
		opts:    opts,
		tracker: NewLinuxKeyReleaseTracker(),
	}
}

func newLinuxExecutorWithBackend(opts Options, backend linuxInputBackend) *linuxExecutor {
	return &linuxExecutor{
		opts:    opts,
		tracker: NewLinuxKeyReleaseTracker(),
		backend: backend,
	}
}

func (e *linuxExecutor) setAutomation(active bool) {
	if e.opts.OnAutomationState != nil {
		e.opts.OnAutomationState(active)
	}
}

func (e *linuxExecutor) ensureBackend(ctx context.Context) (linuxInputBackend, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.backend != nil {
		return e.backend, nil
	}
	if strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != "" {
		sockPath, err := resolveWaylandSocketPath()
		if err == nil {
			if wl, wlErr := dialWaylandVirtualBackend(ctx, sockPath); wlErr == nil {
				e.backend = wl
				return wl, nil
			}
		}
		if portal, pErr := dialPortalRemoteDesktopBackend(ctx); pErr == nil {
			e.backend = portal
			return portal, nil
		} else {
			return nil, fmt.Errorf("%w: no Wayland virtual input protocol or RemoteDesktop portal available (%v)", ErrExecutorUnsupported, pErr)
		}
	}
	if disp := strings.TrimSpace(os.Getenv("DISPLAY")); disp != "" {
		x11, err := dialX11TestBackend(ctx, disp)
		if err != nil {
			return nil, fmt.Errorf("%w: x11 XTEST unavailable: %v", ErrExecutorUnsupported, err)
		}
		e.backend = x11
		return x11, nil
	}
	return nil, fmt.Errorf("%w: neither WAYLAND_DISPLAY nor DISPLAY is set", ErrExecutorUnsupported)
}

func (e *linuxExecutor) moveTo(ctx context.Context, be linuxInputBackend, to domain.Point, preset domain.SpeedPreset) error {
	e.mu.Lock()
	from := e.lastPoint
	e.mu.Unlock()
	pts, stepDelay := InterpolatePath(from, to, preset)
	if e.opts.StepIntervalOverride > 0 {
		stepDelay = e.opts.StepIntervalOverride
	}
	for i, pt := range pts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := be.moveAbs(ctx, pt); err != nil {
			return err
		}
		e.mu.Lock()
		e.lastPoint = pt
		e.mu.Unlock()
		if i < len(pts)-1 && stepDelay > 0 {
			if err := sleepContext(ctx, stepDelay); err != nil {
				return err
			}
		}
	}
	return nil
}

type linuxProgressTyper interface {
	typeTextWithProgress(ctx context.Context, text string) (int, error)
}

func (e *linuxExecutor) Execute(ctx context.Context, act domain.Action) (domain.Outcome, error) {
	out, _, err := e.ExecuteWithProgress(ctx, act)
	return out, err
}

func (e *linuxExecutor) ExecuteWithProgress(ctx context.Context, act domain.Action) (domain.Outcome, broker.ExecProgress, error) {
	if err := ctx.Err(); err != nil {
		return domain.OutcomeNotStarted, broker.ExecProgress{}, err
	}

	switch act.Kind {
	case domain.ActionOpenURL:
		cleanURL, err := domain.ValidateOpenURLTarget(act.Text)
		if err != nil {
			return domain.OutcomeRejected, broker.ExecProgress{}, err
		}
		lower := strings.ToLower(cleanURL)
		if strings.HasPrefix(cleanURL, "-") || (!strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://")) {
			return domain.OutcomeRejected, broker.ExecProgress{}, fmt.Errorf("%w: only http/https URLs permitted", domain.ErrInvalidOpenURL)
		}
		var cmd *exec.Cmd
		if strings.TrimSpace(act.App) == "" {
			cmd = exec.Command("xdg-open", cleanURL)
		} else {
			cleanBrowser, err := domain.ValidateOpenURLBrowserTarget(act.App, "linux")
			if err != nil {
				return domain.OutcomeRejected, broker.ExecProgress{}, err
			}
			binPath, err := resolveTrustedLinuxBrowserPath(cleanBrowser, trustedLinuxBrowserDirs, trustedLinuxBrowserTargetPrefixes)
			if err != nil {
				return domain.OutcomeFailed, broker.ExecProgress{}, err
			}
			cmd = exec.Command(binPath, cleanURL)
		}
		e.setAutomation(true)
		defer e.setAutomation(false)
		if err := ctx.Err(); err != nil {
			return domain.OutcomeNotStarted, broker.ExecProgress{}, err
		}
		if err := cmd.Start(); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, fmt.Errorf("linux open_url failed: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionOpenApp:
		cleanApp, _, err := domain.ValidateOpenAppTarget(act.Text)
		if err != nil {
			return domain.OutcomeRejected, broker.ExecProgress{}, err
		}
		e.setAutomation(true)
		defer e.setAutomation(false)
		candidates := []string{cleanApp}
		if lower := strings.ToLower(cleanApp); lower != cleanApp {
			candidates = append(candidates, lower)
		}
		if !strings.HasSuffix(strings.ToLower(cleanApp), ".desktop") {
			candidates = append(candidates, cleanApp+".desktop")
			if lower := strings.ToLower(cleanApp) + ".desktop"; lower != cleanApp+".desktop" {
				candidates = append(candidates, lower)
			}
		}
		var lastErr error
		for _, id := range candidates {
			if err := exec.CommandContext(ctx, "gtk-launch", id).Run(); err == nil {
				return domain.OutcomeSubmitted, broker.ExecProgress{}, nil
			} else {
				lastErr = err
			}
		}
		return domain.OutcomeFailed, broker.ExecProgress{}, fmt.Errorf("linux open_app failed for %q: %w", cleanApp, lastErr)
	}

	be, err := e.ensureBackend(ctx)
	if err != nil {
		return domain.OutcomeFailed, broker.ExecProgress{}, err
	}

	if actionMovesPointer(act) {
		if err := waitForUserMouseRelease(ctx, e.opts.IsUserMouseButtonHeld); err != nil {
			if errors.Is(err, ErrUserMouseHeld) {
				return domain.OutcomeFailed, broker.ExecProgress{}, err
			}
			return domain.OutcomeNotStarted, broker.ExecProgress{}, err
		}
	}

	e.setAutomation(true)
	defer e.setAutomation(false)

	switch act.Kind {
	case domain.ActionMove:
		if err := e.moveTo(ctx, be, act.TargetPoint, act.Speed); err != nil {
			return domain.OutcomeUnknown, broker.ExecProgress{}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick:
		if err := e.moveTo(ctx, be, act.TargetPoint, act.Speed); err != nil {
			return domain.OutcomeUnknown, broker.ExecProgress{}, err
		}
		btn := act.MouseButton
		if act.Kind == domain.ActionRightClick {
			btn = "right"
		}
		if btn == "" {
			btn = "left"
		}
		clicks := 1
		if act.Kind == domain.ActionDoubleClick {
			clicks = 2
		}
		for i := 0; i < clicks; i++ {
			if err := ctx.Err(); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
			if err := be.mouseButton(btn, true); err != nil {
				return domain.OutcomeFailed, broker.ExecProgress{}, err
			}
			if act.Hold && i == clicks-1 {
				return domain.OutcomeSubmitted, broker.ExecProgress{}, nil
			}
			if err := be.mouseButton(btn, false); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionDrag:
		if err := e.moveTo(ctx, be, act.TargetPoint, act.Speed); err != nil {
			return domain.OutcomeUnknown, broker.ExecProgress{}, err
		}
		if err := be.mouseButton("left", true); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		if err := e.moveTo(ctx, be, act.EndPoint, act.Speed); err != nil {
			_ = be.mouseButton("left", false)
			return domain.OutcomeUnknown, broker.ExecProgress{}, err
		}
		if !act.Hold {
			if err := be.mouseButton("left", false); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionScroll:
		if act.TargetPoint.X != 0 || act.TargetPoint.Y != 0 {
			if err := e.moveTo(ctx, be, act.TargetPoint, act.Speed); err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
		}
		if err := be.scroll(act.DeltaX, act.DeltaY); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionPress:
		if len(act.Keys) != 1 {
			return domain.OutcomeRejected, broker.ExecProgress{}, broker.ErrUnsupportedAction
		}
		key := act.Keys[0]
		mod := linuxModifierBit(key)
		if act.Hold {
			e.tracker.MarkPressed(key)
		}
		if err := be.keyPress(ctx, key, true, mod); err != nil {
			return domain.OutcomeFailed, broker.ExecProgress{}, err
		}
		if !act.Hold {
			if err := be.keyPress(ctx, key, false, 0); err != nil {
				e.tracker.MarkPressed(key)
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
			if err := be.roundtrip(ctx); err != nil {
				e.tracker.MarkPressed(key)
				return domain.OutcomeUnknown, broker.ExecProgress{}, fmt.Errorf("%w: %v", ErrRoundtripUnconfirmed, err)
			}
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionHotkey:
		if len(act.Keys) == 0 {
			return domain.OutcomeRejected, broker.ExecProgress{}, broker.ErrUnsupportedAction
		}
		// Validate every key before sending any key-down event.
		for _, k := range act.Keys {
			if _, ok := linuxEvdevCode(k); !ok {
				if _, ksOK := linuxTokenToKeysym(k); !ksOK {
					return domain.OutcomeRejected, broker.ExecProgress{}, fmt.Errorf("%w: unknown linux key %q", broker.ErrUnsupportedAction, k)
				}
			}
		}
		var modMask uint32
		pressedKeys := make([]string, 0, len(act.Keys))
		releasePressedReverse := func() {
			for i := len(pressedKeys) - 1; i >= 0; i-- {
				pk := pressedKeys[i]
				modMask &^= linuxModifierBit(pk)
				if rErr := be.keyPress(context.Background(), pk, false, modMask); rErr != nil {
					e.tracker.MarkPressed(pk)
				}
			}
		}
		for _, k := range act.Keys {
			if err := ctx.Err(); err != nil {
				releasePressedReverse()
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
			modMask |= linuxModifierBit(k)
			if act.Hold {
				e.tracker.MarkPressed(k)
			}
			if err := be.keyPress(ctx, k, true, modMask); err != nil {
				modMask &^= linuxModifierBit(k)
				releasePressedReverse()
				return domain.OutcomeUnknown, broker.ExecProgress{}, err
			}
			pressedKeys = append(pressedKeys, k)
		}
		if !act.Hold {
			for i := len(pressedKeys) - 1; i >= 0; i-- {
				k := pressedKeys[i]
				modMask &^= linuxModifierBit(k)
				if err := be.keyPress(ctx, k, false, modMask); err != nil {
					e.tracker.MarkPressed(k)
					for j := i - 1; j >= 0; j-- {
						pk := pressedKeys[j]
						modMask &^= linuxModifierBit(pk)
						if rErr := be.keyPress(context.Background(), pk, false, modMask); rErr != nil {
							e.tracker.MarkPressed(pk)
						}
					}
					return domain.OutcomeUnknown, broker.ExecProgress{}, err
				}
			}
			if err := be.roundtrip(ctx); err != nil {
				for _, k := range pressedKeys {
					e.tracker.MarkPressed(k)
				}
				return domain.OutcomeUnknown, broker.ExecProgress{}, fmt.Errorf("%w: %v", ErrRoundtripUnconfirmed, err)
			}
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	case domain.ActionText:
		if pt, ok := be.(linuxProgressTyper); ok {
			dispatched, err := pt.typeTextWithProgress(ctx, act.Text)
			if err != nil {
				return domain.OutcomeUnknown, broker.ExecProgress{DispatchedRunes: dispatched, ProgressUnconfirmed: true}, err
			}
			return domain.OutcomeSubmitted, broker.ExecProgress{DispatchedRunes: dispatched}, nil
		}
		if err := be.typeText(ctx, act.Text); err != nil {
			return domain.OutcomeUnknown, broker.ExecProgress{ProgressUnconfirmed: true}, err
		}
		return domain.OutcomeSubmitted, broker.ExecProgress{}, nil

	default:
		return domain.OutcomeRejected, broker.ExecProgress{}, broker.ErrUnsupportedAction
	}
}

func (e *linuxExecutor) ReleaseKey(key string) error {
	ctx := context.Background()
	be, err := e.ensureBackend(ctx)
	if err != nil {
		return err
	}
	e.setAutomation(true)
	defer e.setAutomation(false)
	return e.tracker.ReleaseOneWithRoundtrip(
		key,
		func(k string) error {
			return be.keyPress(ctx, k, false, 0)
		},
		func() error {
			return be.roundtrip(ctx)
		},
	)
}

func (e *linuxExecutor) ReleaseButton(button string) error {
	ctx := context.Background()
	be, err := e.ensureBackend(ctx)
	if err != nil {
		return err
	}
	e.setAutomation(true)
	defer e.setAutomation(false)
	if err := be.mouseButton(button, false); err != nil {
		return err
	}
	return be.roundtrip(ctx)
}

var (
	trustedLinuxBrowserDirs           = []string{"/usr/bin", "/usr/local/bin", "/snap/bin", "/var/lib/flatpak/exports/bin"}
	trustedLinuxBrowserTargetPrefixes = []string{"/usr/", "/lib/", "/opt/", "/snap/", "/var/lib/flatpak/"}
)

var linuxBrowserBinaryCandidates = map[string][]string{
	"google-chrome":   {"google-chrome", "google-chrome-stable"},
	"chromium":        {"chromium", "chromium-browser"},
	"brave-browser":   {"brave-browser", "brave"},
	"microsoft-edge":  {"microsoft-edge", "microsoft-edge-stable"},
	"firefox":         {"firefox", "firefox-esr"},
	"zen":             {"zen", "zen-browser"},
	"vivaldi":         {"vivaldi", "vivaldi-stable"},
	"opera":           {"opera"},
	"epiphany":        {"epiphany", "epiphany-browser"},
	"librewolf":       {"librewolf"},
	"waterfox":        {"waterfox"},
	"floorp":          {"floorp"},
	"mullvad-browser": {"mullvad-browser"},
	"ladybird":        {"ladybird"},
}

// resolveTrustedLinuxBrowserPath locates a validated browser executable strictly inside fixed
// system directories (never user PATH), verifies filepath.EvalSymlinks resolves to a regular
// executable file inside a trusted system prefix where neither the target nor its parent directory
// is world-writable, and returns the canonical resolved path.
func resolveTrustedLinuxBrowserPath(cleanBrowser string, searchDirs, trustedPrefixes []string) (string, error) {
	cands, ok := linuxBrowserBinaryCandidates[strings.ToLower(cleanBrowser)]
	if !ok {
		cands = []string{cleanBrowser}
	}
	for _, dir := range searchDirs {
		for _, cand := range cands {
			if strings.ContainsRune(cand, '/') || cand == "" || cand == "." || cand == ".." {
				continue
			}
			candPath := filepath.Join(dir, cand)
			resolved, err := filepath.EvalSymlinks(candPath)
			if err != nil {
				continue
			}
			trusted := false
			for _, prefix := range trustedPrefixes {
				if strings.HasPrefix(resolved, prefix) {
					trusted = true
					break
				}
			}
			if !trusted {
				continue
			}
			info, err := os.Stat(resolved)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 || info.Mode().Perm()&0o002 != 0 {
				continue
			}
			parentInfo, err := os.Stat(filepath.Dir(resolved))
			if err != nil || !parentInfo.IsDir() || parentInfo.Mode().Perm()&0o002 != 0 {
				continue
			}
			return resolved, nil
		}
	}
	return "", fmt.Errorf("linux open_url: trusted executable for browser %q not found", cleanBrowser)
}
