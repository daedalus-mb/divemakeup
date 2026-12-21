package observe

import (
	"runtime"
	"testing"
)

func TestSampleSystemCursorNilAndNonWindows(t *testing.T) {
	var nilObs *Observer
	if _, ok := nilObs.SampleSystemCursor(); ok {
		t.Fatal("nil Observer.SampleSystemCursor must return ok=false")
	}
	if runtime.GOOS != "windows" {
		obs := &Observer{}
		if _, ok := obs.SampleSystemCursor(); ok {
			t.Fatalf("expected SampleSystemCursor unsupported on %s", runtime.GOOS)
		}
	}
}

func TestClassifySystemCursorShape(t *testing.T) {
	std := systemCursorHandles{
		arrow:       101,
		ibeam:       102,
		wait:        103,
		cross:       104,
		sizeWE:      105,
		sizeNS:      106,
		hand:        107,
		appStarting: 108,
	}

	cases := []struct {
		name      string
		hCursor   uintptr
		visible   bool
		wantShape string
		wantYield bool
	}{
		{"arrow", std.arrow, true, "arrow", false},
		{"ibeam", std.ibeam, true, "ibeam", false},
		{"hand", std.hand, true, "hand", false},
		{"crosshair", std.cross, true, "crosshair", false},
		{"resize_ew", std.sizeWE, true, "resize_ew", false},
		{"resize_ns", std.sizeNS, true, "resize_ns", false},
		{"wait_yields", std.wait, true, "arrow", true},
		{"appstarting_yields", std.appStarting, true, "arrow", true},
		{"custom_app_cursor_yields", 9999, true, "arrow", true},
		{"hidden_arrow_yields", std.arrow, false, "arrow", true},
		{"zero_handle_yields", 0, true, "arrow", true},
		{"zero_unloaded_std_does_not_match", 0, false, "arrow", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shape, yield := classifySystemCursorShape(tc.hCursor, tc.visible, std)
			if shape != tc.wantShape || yield != tc.wantYield {
				t.Fatalf("got (%q, %v), want (%q, %v)", shape, yield, tc.wantShape, tc.wantYield)
			}
		})
	}
}

func TestIsHighBandWindowsClass(t *testing.T) {
	shouldYield := []string{
		"Shell_TrayWnd",
		"shell_secondarytraywnd",
		"#32768",
		"XamlExplorerHostIslandWindow",
		"Windows.UI.Core.CoreWindow",
		"NotifyIconOverflowWindow",
		"TaskListThumbnailWnd",
		"MultitaskingViewFrame",
		"IME",
		"MSCTFIME UI",
		"CandidateWindow",
		"Microsoft.IME.CandidateUI",
		"Windows.UI.Input.InputSite.WindowClass",
		"Windows.UI.Input.InputExperience",
		"Sogou_IME_Cand",
		"ChsCandUI",
		"CustomInputCandidatePopup",
	}
	for _, cls := range shouldYield {
		if !isHighBandWindowsClass(cls) {
			t.Fatalf("expected class %q to yield to native cursor", cls)
		}
	}

	shouldNotYield := []string{
		"",
		"Chrome_WidgetWin_1",
		"Notepad",
		"Photoshop",
		"TimerWindow",
		"TimelineApp",
		"MultimediaPlayer",
		"CabinetWClass",
	}
	for _, cls := range shouldNotYield {
		if isHighBandWindowsClass(cls) {
			t.Fatalf("expected normal class %q NOT to yield", cls)
		}
	}
}

func TestIsFullscreenCoveringMonitor(t *testing.T) {
	cases := []struct {
		name string
		win  [4]int32
		mon  [4]int32
		cls  string
		want bool
	}{
		{"exact_fullscreen_game", [4]int32{0, 0, 1920, 1080}, [4]int32{0, 0, 1920, 1080}, "UnrealWindow", true},
		{"oversized_borderless_fullscreen", [4]int32{-4, -4, 1924, 1084}, [4]int32{0, 0, 1920, 1080}, "UnityWndClass", true},
		{"secondary_monitor_fullscreen", [4]int32{-1920, 0, 0, 1080}, [4]int32{-1920, 0, 0, 1080}, "mpv", true},
		{"maximized_leaving_taskbar", [4]int32{0, 0, 1920, 1032}, [4]int32{0, 0, 1920, 1080}, "Chrome_WidgetWin_1", false},
		{"normal_window", [4]int32{100, 100, 1200, 800}, [4]int32{0, 0, 1920, 1080}, "Notepad", false},
		{"desktop_progman_ignored", [4]int32{0, 0, 1920, 1080}, [4]int32{0, 0, 1920, 1080}, "Progman", false},
		{"desktop_workerw_ignored", [4]int32{0, 0, 1920, 1080}, [4]int32{0, 0, 1920, 1080}, "WorkerW", false},
		{"invalid_monitor_rect", [4]int32{0, 0, 1920, 1080}, [4]int32{0, 0, 0, 0}, "Game", false},
		{"invalid_window_rect", [4]int32{100, 100, 100, 100}, [4]int32{0, 0, 1920, 1080}, "Game", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := isFullscreenCoveringMonitor(
				tc.win[0], tc.win[1], tc.win[2], tc.win[3],
				tc.mon[0], tc.mon[1], tc.mon[2], tc.mon[3],
				tc.cls,
			)
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
