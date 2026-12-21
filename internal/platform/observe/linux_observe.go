//go:build linux

package observe

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/ebitengine/purego"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/privacy"
)

func hostOS() string   { return runtime.GOOS }
func hostArch() string { return runtime.GOARCH }

func newPlatformBackend() platformBackend {
	return newPlatformBackendWithOptions(Options{})
}

func newPlatformBackendWithOptions(opts Options) platformBackend {
	switch DetectLinuxDesktopSession(nil) {
	case LinuxSessionWaylandGNOME, LinuxSessionWaylandKDE, LinuxSessionWaylandWlroots, LinuxSessionWaylandGeneric:
		return newLinuxWaylandBackendWithOptions(linuxWaylandOptions{
			tokenStore: opts.PortalTokenStore,
		})
	case LinuxSessionX11:
		return newLinuxX11Backend()
	default:
		return linuxHeadlessBackend{}
	}
}

type linuxHeadlessBackend struct{}

func (linuxHeadlessBackend) Name() string { return "linux-headless" }

func headlessLinuxError() error {
	return fmt.Errorf("%w: headless Linux session (neither WAYLAND_DISPLAY nor DISPLAY is set)", ErrUnsupportedPlatform)
}

func (linuxHeadlessBackend) Displays(context.Context) ([]domain.DisplayInfo, error) {
	return nil, headlessLinuxError()
}

func (linuxHeadlessBackend) ActiveWindow(context.Context, []int) (domain.WindowIdentity, *domain.WindowIdentity, error) {
	return domain.WindowIdentity{}, nil, headlessLinuxError()
}

func (linuxHeadlessBackend) ActiveDisplayID(context.Context, []domain.DisplayInfo, domain.WindowIdentity) string {
	return ""
}

func (linuxHeadlessBackend) CaptureDisplays(context.Context, []domain.DisplayInfo, []int, []uint64, SensitiveClassifier) ([]privacy.RawDisplayFrame, error) {
	return nil, headlessLinuxError()
}

func (linuxHeadlessBackend) Close() error { return nil }

func registerLibFuncSafe(fptr any, lib uintptr, name string) error {
	sym, err := purego.Dlsym(lib, name)
	if err != nil || sym == 0 {
		return fmt.Errorf("linux: missing symbol %s: %w", name, err)
	}
	purego.RegisterFunc(fptr, sym)
	return nil
}

func canonicalizePrimaryFirst(displays []domain.DisplayInfo) []domain.DisplayInfo {
	if len(displays) == 0 {
		return nil
	}
	out := make([]domain.DisplayInfo, len(displays))
	copy(out, displays)
	hasPrimary := false
	for i, d := range out {
		if d.IsPrimary {
			hasPrimary = true
			if i > 0 {
				out[0], out[i] = out[i], out[0]
			}
			break
		}
	}
	if !hasPrimary {
		out[0].IsPrimary = true
	}
	for i := range out {
		out[i].ID = strconv.Itoa(i)
	}
	return out
}

func primaryDisplayID(displays []domain.DisplayInfo) string {
	for _, d := range displays {
		if d.IsPrimary {
			return d.ID
		}
	}
	if len(displays) > 0 {
		return displays[0].ID
	}
	return ""
}

func clampRectToDisplay(wx, wy, ww, wh int, disp domain.Rect) (image.Rectangle, bool) {
	if ww <= 0 || wh <= 0 || !disp.Valid() {
		return image.Rectangle{}, false
	}
	dx := int(math.Round(disp.X))
	dy := int(math.Round(disp.Y))
	dw := int(math.Round(disp.Width))
	dh := int(math.Round(disp.Height))
	if dw <= 0 || dh <= 0 {
		return image.Rectangle{}, false
	}
	x0 := max(wx, dx) - dx
	y0 := max(wy, dy) - dy
	x1 := min(wx+ww, dx+dw) - dx
	y1 := min(wy+wh, dy+dh) - dy
	if x1 <= x0 || y1 <= y0 {
		return image.Rectangle{}, false
	}
	return image.Rect(x0, y0, x1, y1), true
}

var (
	linuxBootTimeOnce sync.Once
	linuxBootTimeSec  int64
)

func readLinuxBootTimeSec() int64 {
	linuxBootTimeOnce.Do(func() {
		data, err := os.ReadFile("/proc/stat")
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "btime ") {
				fields := strings.Fields(line)
				if len(fields) >= 2 {
					if v, err := strconv.ParseInt(fields[1], 10, 64); err == nil && v > 0 {
						linuxBootTimeSec = v
					}
				}
				return
			}
		}
	})
	return linuxBootTimeSec
}

// readLinuxProcessStartUnixNano reads process start time from /proc/<pid>/stat using standard
// Linux USER_HZ (100 ticks/sec) without spawning subprocesses or FFI calls.
func readLinuxProcessStartUnixNano(pid int) int64 {
	if pid <= 0 {
		return 0
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0
	}
	raw := string(data)
	closeIdx := strings.LastIndexByte(raw, ')')
	if closeIdx < 0 || closeIdx+2 >= len(raw) {
		return 0
	}
	// Fields after ") " start at field 3 (state); starttime is field 22 -> index 19.
	fields := strings.Fields(raw[closeIdx+2:])
	if len(fields) <= 19 {
		return 0
	}
	startTicks, err := strconv.ParseInt(fields[19], 10, 64)
	if err != nil || startTicks < 0 {
		return 0
	}
	const userHz = 100
	bootSec := readLinuxBootTimeSec()
	return bootSec*1_000_000_000 + startTicks*(1_000_000_000/userHz)
}

// parseLinuxProcStatusUIDs extracts real, effective, and saved UIDs from Linux /proc/<pid>/status.
func parseLinuxProcStatusUIDs(statusContent string) (ruid, euid, suid int, ok bool) {
	for _, line := range strings.Split(statusContent, "\n") {
		if !strings.HasPrefix(line, "Uid:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			return 0, 0, 0, false
		}
		r, errR := strconv.Atoi(fields[1])
		e, errE := strconv.Atoi(fields[2])
		s, errS := strconv.Atoi(fields[3])
		if errR != nil || errE != nil || errS != nil || r < 0 || e < 0 || s < 0 {
			return 0, 0, 0, false
		}
		return r, e, s, true
	}
	return 0, 0, 0, false
}

func classifyLinuxWindowIntegrity(pid int, statusContent string, statusErr error, selfEUID int) domain.IntegrityLevel {
	// Legacy X11/DDE viewable windows may omit optional _NET_WM_PID even after WM_CLIENT_LEADER
	// and ancestor traversal. CaptureDisplays and privacy.Policy still enforce masking independently.
	if pid <= 0 {
		return domain.IntegrityMedium
	}
	if statusErr != nil {
		// Fail closed if the target process vanished or is hidden (e.g. hidepid=2).
		return domain.IntegrityUnknown
	}
	_, euid, suid, ok := parseLinuxProcStatusUIDs(statusContent)
	if !ok {
		return domain.IntegrityUnknown
	}
	// Block elevated root / pkexec / sudo GUI targets inside an unprivileged user desktop session.
	if (euid == 0 || suid == 0) && selfEUID != 0 {
		return domain.IntegrityHigh
	}
	return domain.IntegrityMedium
}

// readLinuxWindowIntegrity classifies the OS privilege level of a Linux window owner process
// by inspecting /proc/<pid>/status without spawning subprocesses or using FFI.
func readLinuxWindowIntegrity(pid int) domain.IntegrityLevel {
	if pid <= 0 {
		return domain.IntegrityMedium
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	return classifyLinuxWindowIntegrity(pid, string(data), err, os.Geteuid())
}
