package domain

import (
	"slices"
	"testing"
)

func TestCanonicalKeyAliasesV071(t *testing.T) {
	cases := []struct {
		name string
		keys []string
		goos string
		want []string
	}{
		{"opt_to_alt", []string{"opt", "f4"}, "windows", []string{"alt", "f4"}},
		{"opt_combo_upper", []string{"OPT+F4"}, "darwin", []string{"alt", "f4"}},
		{"ctl_to_ctrl", []string{"ctl", "w"}, "linux", []string{"ctrl", "w"}},
		{"ctl_shift_w", []string{"CTL+SHIFT+W"}, "windows", []string{"ctrl", "shift", "w"}},
		{"ret_to_enter", []string{"ret"}, "darwin", []string{"enter"}},
		{"ret_upper", []string{"RET"}, "linux", []string{"enter"}},
		{"kp_enter_to_enter", []string{"kp_enter"}, "linux", []string{"enter"}},
		{"kp_enter_upper", []string{"KP_ENTER"}, "windows", []string{"enter"}},
		{"return_glyph_to_enter", []string{"↵"}, "darwin", []string{"enter"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := CanonicalizeActionKeys(tc.keys, tc.goos)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("CanonicalizeActionKeys(%v, %q) = %v, want %v", tc.keys, tc.goos, got, tc.want)
			}
			gotStrict, err := CanonicalizeActionKeysStrict(tc.keys, tc.goos)
			if err != nil || !slices.Equal(gotStrict, tc.want) {
				t.Fatalf("CanonicalizeActionKeysStrict(%v, %q) = %v err=%v, want %v", tc.keys, tc.goos, gotStrict, err, tc.want)
			}
		})
	}
}

func TestIsKnownActionKeyToken(t *testing.T) {
	allowed := []string{
		"cmd", "CMD", "ctrl", "alt", "shift", "super", "meta", "win", "opt", "option", "control", "command",
		"a", "z", "A", "0", "9",
		"f1", "f9", "f10", "f12", "f13", "F24",
		"enter", "return", "tab", "space", "esc", "escape", "backspace", "delete", "del",
		"insert", "home", "end", "pageup", "pagedown", "pgup", "pgdn",
		"up", "down", "left", "right", "capslock", "printscreen", "pause", "menu",
		"plus", "minus", "comma", "period", "slash", "backslash", "semicolon", "quote",
		"backtick", "bracketleft", "bracketright", "equal",
	}
	for _, tok := range allowed {
		if !IsKnownActionKeyToken(tok) {
			t.Errorf("IsKnownActionKeyToken(%q) = false, want true", tok)
		}
	}
	rejected := []string{
		"", " ", " cmd", "cmd ", "cmd\n",
		"hunter2", "SomePassword123", "secret", "password",
		"f-", "f0", "f01", "f25", "f99", "fa",
		"ctrl+c", "ab", "12", "!", "↵",
	}
	for _, tok := range rejected {
		if IsKnownActionKeyToken(tok) {
			t.Errorf("IsKnownActionKeyToken(%q) = true, want false", tok)
		}
	}
}
