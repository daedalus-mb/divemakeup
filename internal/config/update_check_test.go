package config

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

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

func TestCheckLatestReleaseWithTransport_RateLimitFallbackAndFailClosed(t *testing.T) {
	if buildflags.DisableSelfUpdate {
		t.Skip("self-update disabled in store build")
	}

	// 1. 403 primary rate limit -> HEAD OfficialReleaseHTMLRedirectURL 302 to valid v0.7.3 tag succeeds with zero Authorization header.
	var sawFallbackAuth string
	var sawFallbackMethod string
	rtFallbackOK := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == OfficialReleaseAPIURL {
			h := make(http.Header)
			h.Set("X-RateLimit-Remaining", "0")
			return &http.Response{
				StatusCode: http.StatusForbidden,
				Header:     h,
				Body:       io.NopCloser(strings.NewReader(`{"message":"API rate limit exceeded"}`)),
			}, nil
		}
		if req.URL.String() == OfficialReleaseHTMLRedirectURL {
			sawFallbackMethod = req.Method
			sawFallbackAuth = req.Header.Get("Authorization")
			h := make(http.Header)
			h.Set("Location", "https://github.com/web-casa/divemakeup/releases/tag/v0.7.3")
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     h,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		}
		t.Fatalf("unexpected request URL: %s", req.URL.String())
		return nil, nil
	})
	res := CheckLatestReleaseWithTransport(context.Background(), "0.7.2", true, OfficialReleaseAPIURL, rtFallbackOK)
	if !res.Checked || !res.UpdateAvail || res.LatestVersion != "0.7.3" || res.ReleaseURL != "https://github.com/web-casa/divemakeup/releases/tag/v0.7.3" || res.Error != "" {
		t.Fatalf("expected 403->302 fallback success, got %+v", res)
	}
	if sawFallbackMethod != http.MethodHead || sawFallbackAuth != "" {
		t.Fatalf("expected unauthenticated HEAD fallback, got method=%q auth=%q", sawFallbackMethod, sawFallbackAuth)
	}

	// 2. Malicious redirect host is rejected fail-closed and surfaces ErrGitHubRateLimited.
	rtMalicious := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == OfficialReleaseAPIURL {
			h := make(http.Header)
			h.Set("X-RateLimit-Remaining", "0")
			return &http.Response{
				StatusCode: http.StatusForbidden,
				Header:     h,
				Body:       io.NopCloser(strings.NewReader(`{}`)),
			}, nil
		}
		h := make(http.Header)
		h.Set("Location", "https://evil.example/web-casa/divemakeup/releases/tag/v9.9.9")
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     h,
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})
	malRes := CheckLatestReleaseWithTransport(context.Background(), "0.7.2", true, OfficialReleaseAPIURL, rtMalicious)
	if malRes.Checked || malRes.UpdateAvail || !strings.Contains(malRes.Error, ErrGitHubRateLimited.Error()) {
		t.Fatalf("expected fail-closed rate-limit error on malicious redirect, got %+v", malRes)
	}

	// 3. 429 secondary rate limit without valid redirect reports clear ErrGitHubRateLimited + Retry-After duration.
	rt429 := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == OfficialReleaseAPIURL {
			h := make(http.Header)
			h.Set("Retry-After", "45")
			return &http.Response{
				StatusCode: http.StatusTooManyRequests,
				Header:     h,
				Body:       io.NopCloser(strings.NewReader(`{}`)),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusServiceUnavailable,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(``)),
		}, nil
	})
	r429 := CheckLatestReleaseWithTransport(context.Background(), "0.7.2", true, OfficialReleaseAPIURL, rt429)
	if r429.Checked || !strings.Contains(r429.Error, ErrGitHubRateLimited.Error()) || !strings.Contains(r429.Error, "45s") {
		t.Fatalf("expected structured 429 rate-limit error with 45s wait, got %+v", r429)
	}
}

func TestCheckLatestReleaseHTMLFallbackGetsFreshTimeoutBudget(t *testing.T) {
	if buildflags.DisableSelfUpdate {
		t.Skip("self-update disabled in store build")
	}

	var fallbackRemaining time.Duration
	rtSlowAPI := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == OfficialReleaseAPIURL {
			time.Sleep(2200 * time.Millisecond)
			h := make(http.Header)
			h.Set("X-RateLimit-Remaining", "0")
			return &http.Response{
				StatusCode: http.StatusForbidden,
				Header:     h,
				Body:       io.NopCloser(strings.NewReader(`{"message":"API rate limit exceeded"}`)),
			}, nil
		}
		if req.URL.String() == OfficialReleaseHTMLRedirectURL {
			if deadline, ok := req.Context().Deadline(); ok {
				fallbackRemaining = time.Until(deadline)
			}
			// Exceed the original 3s API reqCtx budget (2.2s + 1.0s = 3.2s) to prove fallback has a fresh budget.
			time.Sleep(1000 * time.Millisecond)
			if err := req.Context().Err(); err != nil {
				return nil, err
			}
			h := make(http.Header)
			h.Set("Location", "https://github.com/web-casa/divemakeup/releases/tag/v0.7.5")
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     h,
				Body:       io.NopCloser(strings.NewReader("")),
			}, nil
		}
		t.Fatalf("unexpected request URL: %s", req.URL.String())
		return nil, nil
	})

	res := CheckLatestReleaseWithTransport(context.Background(), "0.7.3", true, OfficialReleaseAPIURL, rtSlowAPI)
	if !res.Checked || !res.UpdateAvail || res.LatestVersion != "0.7.5" || res.Error != "" {
		t.Fatalf("expected fallback to succeed with fresh 3s timeout budget after slow API 403, got %+v", res)
	}
	if fallbackRemaining < 2*time.Second {
		t.Fatalf("expected fresh fallback timeout budget >=2s, got %v", fallbackRemaining)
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
