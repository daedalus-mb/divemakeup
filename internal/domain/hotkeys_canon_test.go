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
