package executor

import (
	"errors"
	"reflect"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestV0712DarwinOpenURLArgs(t *testing.T) {
	// Empty target uses default OS handler.
	args, err := darwinOpenURLArgs("https://example.com", "")
	if err != nil || !reflect.DeepEqual(args, []string{"https://example.com"}) {
		t.Fatalf("default open_url args = %#v err=%v", args, err)
	}

	// Known browser pins strictly to -b <AuthoritativeBundleID>.
	args, err = darwinOpenURLArgs("https://google.com", "Safari")
	if err != nil || !reflect.DeepEqual(args, []string{"-b", "com.apple.Safari", "https://google.com"}) {
		t.Fatalf("Safari open_url args = %#v err=%v", args, err)
	}

	// Alias canonicalizes and pins to authoritative bundle ID.
	args, err = darwinOpenURLArgs("https://google.com", "chrome")
	if err != nil || !reflect.DeepEqual(args, []string{"-b", "com.google.Chrome", "https://google.com"}) {
		t.Fatalf("Chrome open_url args = %#v err=%v", args, err)
	}

	// Unknown or shell apps fail closed.
	for _, bad := range []string{"Terminal", "MyRandomApp", "-b", "/Applications/Safari.app"} {
		if _, err := darwinOpenURLArgs("https://google.com", bad); !errors.Is(err, domain.ErrInvalidOpenURLBrowser) {
			t.Fatalf("bad browser %q: want ErrInvalidOpenURLBrowser, got %v", bad, err)
		}
	}
}
