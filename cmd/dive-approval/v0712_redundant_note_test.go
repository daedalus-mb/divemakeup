package main

import (
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestV0712IsRedundantNoteOpenURLWithBrowser(t *testing.T) {
	cases := []struct {
		target string
		note   string
		want   bool
	}{
		{"https://google.com (Safari)", "Open URL https://google.com in Safari", true},
		{"https://google.com (Safari)", "Open https://google.com (Safari)", true},
		{"https://google.com (Safari)", "Open https://google.com in Safari", true},
		{"https://google.com (Safari)", "Open URL https://google.com (Safari)", true},
		{"https://google.com (Safari)", "Open https://google.com", true},
		{"https://google.com (Safari)", "Verify login status page", false},
		{"https://google.com", "Open URL https://google.com", true},
	}
	for _, tc := range cases {
		got := isRedundantNote(domain.ActionOpenURL, tc.target, tc.note)
		if got != tc.want {
			t.Fatalf("isRedundantNote(%q, %q) = %v, want %v", tc.target, tc.note, got, tc.want)
		}
	}
}
