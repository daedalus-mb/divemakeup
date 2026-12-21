package launcher

import "testing"

func TestV078ConfigAndExcludePIDHelpers(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"absent", []string{"-lang", "zh"}, ""},
		{"short_flag", []string{"-config", "/tmp/c.json"}, "/tmp/c.json"},
		{"long_flag", []string{"--config", "/tmp/d.json"}, "/tmp/d.json"},
		{"short_eq", []string{"-config=/tmp/e.json"}, "/tmp/e.json"},
		{"long_eq", []string{"--config=/tmp/f.json"}, "/tmp/f.json"},
		{"dangling", []string{"-config"}, ""},
	}
	for _, tc := range cases {
		if got := extractConfigPathFromArgs(tc.args); got != tc.want {
			t.Fatalf("%s: extractConfigPathFromArgs(%v) = %q, want %q", tc.name, tc.args, got, tc.want)
		}
	}

	if got := formatExcludePIDsArg(100, 0, -5, 200, 100, 300, 200); got != "100,200,300" {
		t.Fatalf("formatExcludePIDsArg got %q, want %q", got, "100,200,300")
	}
	if got := formatExcludePIDsArg(0, -1); got != "" {
		t.Fatalf("formatExcludePIDsArg non-positive got %q, want empty", got)
	}
}
