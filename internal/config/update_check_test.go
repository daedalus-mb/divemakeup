package config

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/buildflags"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestValidateReleaseAPIURL_StrictSSRF(t *testing.T) {
	if err := ValidateReleaseAPIURL(OfficialReleaseAPIURL); err != nil {
		t.Fatalf("official API URL rejected: %v", err)
	}
	badURLs := []string{
		"http://127.0.0.1:8080/repos/web-casa/divemakeup/releases/latest",
		"http://localhost/repos/web-casa/divemakeup/releases/latest",
		"https://api.github.com:8443/repos/web-casa/divemakeup/releases/latest",
		"https://api.github.com/repos/evil/repo/releases/latest",
		"https://api.github.com/repos/web-casa/divemakeup/releases/latest?foo=bar",
		"https://user:pass@api.github.com/repos/web-casa/divemakeup/releases/latest",
		"https://evil.example/repos/web-casa/divemakeup/releases/latest",
	}
	for _, u := range badURLs {
		if err := ValidateReleaseAPIURL(u); err == nil {
			t.Fatalf("expected SSRF rejection for %q", u)
		}
	}
}

func TestValidateReleaseHTMLURL_Strict(t *testing.T) {
	if err := ValidateReleaseHTMLURL("https://github.com/web-casa/divemakeup/releases/tag/v0.4.1"); err != nil {
		t.Fatalf("valid release URL rejected: %v", err)
	}
	bad := []string{
		"https://github.com/web-casa/divemakeup/releases/../../evil/repo",
		"https://github.com/evil/divemakeup/releases/tag/v0.4.1",
		"http://github.com/web-casa/divemakeup/releases/tag/v0.4.1",
		"https://user@github.com/web-casa/divemakeup/releases/tag/v0.4.1",
	}
	for _, u := range bad {
		if err := ValidateReleaseHTMLURL(u); err == nil {
			t.Fatalf("expected rejection for release HTML URL %q", u)
		}
	}
}

func TestCompareSemver_PrereleaseAndMalformed(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.4.1", "0.4.0", 1},
		{"0.4.1", "0.4.1-rc.1", 1},
		{"0.4.1-rc.2", "0.4.1-rc.1", 1},
		{"0.4.1-beta.1", "0.4.1-alpha.9", 1},
		{"v0.4.1", "0.4.1", 0},
		{"0.4.0", "0.4.1", -1},
	}
	for _, tc := range cases {
		got, err := CompareSemver(tc.a, tc.b)
		if err != nil || got != tc.want {
			t.Fatalf("CompareSemver(%q, %q) = (%d, %v), want (%d, nil)", tc.a, tc.b, got, err, tc.want)
		}
	}
	if _, err := CompareSemver("not-a-version", "0.4.0"); err == nil {
		t.Fatal("expected error for malformed semver")
	}
}

func TestCheckLatestReleaseWithTransport_OptInAndErrorDistinction(t *testing.T) {
	called := false
	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		called = true
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"tag_name":"v0.4.2","html_url":"https://github.com/web-casa/divemakeup/releases/tag/v0.4.2"}`)),
		}, nil
	})

	// Store builds (MAS / Microsoft Store) MUST disable self-update checks without touching transport.
	if buildflags.DisableSelfUpdate {
		res := CheckLatestReleaseWithTransport(context.Background(), "1.0.0", true, OfficialReleaseAPIURL, rt)
		if called || res.Checked || res.UpdateAvail || res.Error != ErrSelfUpdateDisabled.Error() {
			t.Fatalf("expected ErrSelfUpdateDisabled without network call on store build, got called=%v res=%+v", called, res)
		}
		return
	}

	// optIn=false must NEVER make a network call.
	res := CheckLatestReleaseWithTransport(context.Background(), "0.4.1", false, OfficialReleaseAPIURL, rt)
	if called || res.Checked || res.UpdateAvail {
		t.Fatalf("optIn=false unexpectedly invoked transport or checked: %+v", res)
	}

	// optIn=true detects newer release and validates ReleaseURL.
	res = CheckLatestReleaseWithTransport(context.Background(), "0.4.1", true, OfficialReleaseAPIURL, rt)
	if !called || !res.Checked || !res.UpdateAvail || res.LatestVersion != "0.4.2" || res.ReleaseURL == "" || res.Error != "" {
		t.Fatalf("expected valid update available, got %+v", res)
	}

	// HTTP 500 must report Error != "" and Checked == false (distinguished from up-to-date).
	rtErr := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusServiceUnavailable,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{}`)),
		}, nil
	})
	errRes := CheckLatestReleaseWithTransport(context.Background(), "0.4.1", true, OfficialReleaseAPIURL, rtErr)
	if errRes.Checked || errRes.Error == "" {
		t.Fatalf("expected Error set & Checked=false on HTTP 503, got %+v", errRes)
	}
}

func TestModelCapabilityCatalog(t *testing.T) {
	qwen, ok := LookupModelCapability(DefaultQwenModel)
	if !ok || qwen.FunctionCalling != CapSupported || qwen.AudioInOut != CapSupported {
		t.Fatalf("unexpected Qwen capability entry: %+v (ok=%v)", qwen, ok)
	}
	glm, ok := LookupModelCapability("glm-realtime-flash")
	if !ok || glm.FunctionCalling != CapUnsupported || glm.VideoFCWarning == "" {
		t.Fatalf("expected GLM-Realtime video FC warning, got %+v", glm)
	}
	unk, ok := LookupModelCapability("my-custom-local-model")
	if ok || unk.FunctionCalling != CapUnknown || unk.AudioInOut != CapUnknown {
		t.Fatalf("expected CapUnknown for unverified custom model, got %+v", unk)
	}
}
