package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/web-casa/divemakeup/internal/buildflags"
)

const (
	// OfficialReleaseAPIURL is the sole fixed GitHub API endpoint queried by opt-in update checks.
	OfficialReleaseAPIURL = "https://api.github.com/repos/web-casa/divemakeup/releases/latest"
	// OfficialReleaseHTMLRedirectURL is the sole fixed GitHub HTML redirect endpoint used when the
	// unauthenticated GitHub REST API returns HTTP 403/429 rate-limit responses.
	OfficialReleaseHTMLRedirectURL = "https://github.com/web-casa/divemakeup/releases/latest"
	officialReleaseHost            = "api.github.com"
	officialReleasePath            = "/repos/web-casa/divemakeup/releases/latest"
	officialHTMLHost               = "github.com"
	officialHTMLPathPref           = "/web-casa/divemakeup/releases/"
	officialHTMLTagPref            = "/web-casa/divemakeup/releases/tag/"
	maxReleaseRespBytes            = 64 * 1024
	maxRateLimitWait               = 24 * time.Hour
)

var (
	// ErrInvalidSemver indicates a malformed version string that cannot be safely ordered.
	ErrInvalidSemver = errors.New("config: malformed semver")
	// ErrDisallowedReleaseURL indicates a release API or HTML URL violated the strict official allowlist.
	ErrDisallowedReleaseURL = errors.New("config: release URL outside official GitHub allowlist")
	// ErrSelfUpdateDisabled indicates in-app GitHub Releases update checks are disabled on store channels (MAS / Microsoft Store).
	ErrSelfUpdateDisabled = errors.New("config: self-update check disabled in store build")
	// ErrGitHubRateLimited indicates GitHub API primary (403 X-RateLimit-Remaining: 0) or secondary (429 / Retry-After) rate limiting.
	ErrGitHubRateLimited = errors.New("config: github api rate limited")
)

// ReleaseCheckResult describes a strictly read-only, opt-in GitHub Release check outcome.
// Always distinguishes network/validation errors (Error != "") from "already up to date".
type ReleaseCheckResult struct {
	Checked        bool   `json:"checked"`
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version,omitempty"`
	UpdateAvail    bool   `json:"update_available"`
	ReleaseURL     string `json:"release_url,omitempty"`
	VerifyHint     string `json:"verify_hint,omitempty"`
	Error          string `json:"error,omitempty"`
}

// ValidateReleaseAPIURL enforces exact https://api.github.com/repos/web-casa/divemakeup/releases/latest
// with zero arbitrary ports, paths, userinfo, query parameters, or loopback bypasses (Codex P1-11).
func ValidateReleaseAPIURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDisallowedReleaseURL, err)
	}
	if u.Scheme != "https" || !strings.EqualFold(u.Hostname(), officialReleaseHost) {
		return fmt.Errorf("%w: must be https://%s", ErrDisallowedReleaseURL, officialReleaseHost)
	}
	if p := u.Port(); p != "" && p != "443" {
		return fmt.Errorf("%w: unexpected port %q", ErrDisallowedReleaseURL, p)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w: userinfo, query, and fragment are forbidden", ErrDisallowedReleaseURL)
	}
	if u.Path != officialReleasePath {
		return fmt.Errorf("%w: path must be %s", ErrDisallowedReleaseURL, officialReleasePath)
	}
	return nil
}

// ValidateReleaseHTMLURL verifies that a GitHub Release download URL returned by the API
// points strictly to https://github.com/web-casa/divemakeup/releases/... with no traversal or userinfo.
func ValidateReleaseHTMLURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrDisallowedReleaseURL, err)
	}
	if u.Scheme != "https" || !strings.EqualFold(u.Hostname(), officialHTMLHost) {
		return fmt.Errorf("%w: host must be %s", ErrDisallowedReleaseURL, officialHTMLHost)
	}
	if p := u.Port(); p != "" && p != "443" {
		return fmt.Errorf("%w: unexpected port %q", ErrDisallowedReleaseURL, p)
	}
	if u.User != nil || strings.Contains(u.RawPath, "..") || strings.Contains(u.Path, "..") {
		return fmt.Errorf("%w: unsafe release path", ErrDisallowedReleaseURL)
	}
	cleaned := path.Clean(u.Path)
	if !strings.HasPrefix(cleaned, officialHTMLPathPref) {
		return fmt.Errorf("%w: release path outside %s", ErrDisallowedReleaseURL, officialHTMLPathPref)
	}
	return nil
}

type parsedSemver struct {
	major int
	minor int
	patch int
	pre   []string // dot-separated prerelease identifiers (empty == stable release)
}

func parseStrictSemver(raw string) (parsedSemver, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return parsedSemver{}, fmt.Errorf("%w: empty version", ErrInvalidSemver)
	}
	// Strip optional build metadata (+...)
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	core := s
	var pre []string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		core = s[:idx]
		preStr := s[idx+1:]
		if preStr == "" {
			return parsedSemver{}, fmt.Errorf("%w: empty prerelease in %q", ErrInvalidSemver, raw)
		}
		pre = strings.Split(preStr, ".")
		for _, id := range pre {
			if id == "" {
				return parsedSemver{}, fmt.Errorf("%w: empty prerelease segment in %q", ErrInvalidSemver, raw)
			}
		}
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return parsedSemver{}, fmt.Errorf("%w: expected MAJOR.MINOR.PATCH in %q", ErrInvalidSemver, raw)
	}
	nums := [3]int{}
	for i := 0; i < 3; i++ {
		if parts[i] == "" {
			return parsedSemver{}, fmt.Errorf("%w: empty numeric component in %q", ErrInvalidSemver, raw)
		}
		v, err := strconv.Atoi(parts[i])
		if err != nil || v < 0 {
			return parsedSemver{}, fmt.Errorf("%w: invalid number %q in %q", ErrInvalidSemver, parts[i], raw)
		}
		nums[i] = v
	}
	return parsedSemver{major: nums[0], minor: nums[1], patch: nums[2], pre: pre}, nil
}

// CompareSemver compares two strict SemVer 2.0.0 strings including prerelease precedence
// (e.g., 0.4.1 > 0.4.1-rc.1 > 0.4.1-beta.2). Returns 1 if a > b, -1 if a < b, 0 if equal.
func CompareSemver(a, b string) (int, error) {
	pa, err := parseStrictSemver(a)
	if err != nil {
		return 0, err
	}
	pb, err := parseStrictSemver(b)
	if err != nil {
		return 0, err
	}
	if pa.major != pb.major {
		return cmpInt(pa.major, pb.major), nil
	}
	if pa.minor != pb.minor {
		return cmpInt(pa.minor, pb.minor), nil
	}
	if pa.patch != pb.patch {
		return cmpInt(pa.patch, pb.patch), nil
	}
	// Stable release always ranks higher than prerelease of same core version.
	if len(pa.pre) == 0 && len(pb.pre) == 0 {
		return 0, nil
	}
	if len(pa.pre) == 0 {
		return 1, nil
	}
	if len(pb.pre) == 0 {
		return -1, nil
	}
	for i := 0; i < len(pa.pre) && i < len(pb.pre); i++ {
		ai, aErr := strconv.Atoi(pa.pre[i])
		bi, bErr := strconv.Atoi(pb.pre[i])
		switch {
		case aErr == nil && bErr == nil:
			if ai != bi {
				return cmpInt(ai, bi), nil
			}
		case aErr == nil && bErr != nil:
			return -1, nil // numeric identifiers have lower precedence than non-numeric
		case aErr != nil && bErr == nil:
			return 1, nil
		default:
			if pa.pre[i] != pb.pre[i] {
				if pa.pre[i] < pb.pre[i] {
					return -1, nil
				}
				return 1, nil
			}
		}
	}
	return cmpInt(len(pa.pre), len(pb.pre)), nil
}

func cmpInt(a, b int) int {
	if a > b {
		return 1
	}
	if a < b {
		return -1
	}
	return 0
}

// CheckLatestReleaseOptIn performs a strictly opt-in, read-only, <=3s GitHub Release check
// against OfficialReleaseAPIURL. Never contacts the network unless optIn == true.
func CheckLatestReleaseOptIn(ctx context.Context, currentVersion string, optIn bool) ReleaseCheckResult {
	return CheckLatestReleaseWithTransport(ctx, currentVersion, optIn, OfficialReleaseAPIURL, nil)
}

// CheckLatestReleaseWithTransport enforces the exact official GitHub API URL allowlist while
// allowing callers/tests to inject an isolated http.RoundTripper without permitting loopback URLs.
func CheckLatestReleaseWithTransport(ctx context.Context, currentVersion string, optIn bool, apiURL string, transport http.RoundTripper) ReleaseCheckResult {
	cur := strings.TrimPrefix(strings.TrimSpace(currentVersion), "v")
	res := ReleaseCheckResult{CurrentVersion: cur}
	if buildflags.DisableSelfUpdate {
		res.Error = ErrSelfUpdateDisabled.Error()
		return res
	}
	if !optIn {
		return res
	}
	if strings.TrimSpace(apiURL) == "" {
		apiURL = OfficialReleaseAPIURL
	}
	if err := ValidateReleaseAPIURL(apiURL); err != nil {
		res.Error = "update_err:disallowed_url"
		return res
	}
	if _, err := parseStrictSemver(cur); err != nil {
		res.Error = "update_err:invalid_version"
		return res
	}
	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, apiURL, nil)
	if err != nil {
		res.Error = "request build failed"
		return res
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "DiveMakeup-ReleaseCheck")
	if transport == nil {
		transport = &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSHandshakeTimeout:   2 * time.Second,
			ResponseHeaderTimeout: 2 * time.Second,
			DisableKeepAlives:     true,
		}
	}
	client := &http.Client{
		Timeout:   3 * time.Second,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		res.Error = "network request failed"
		return res
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			if fbRes, ok := checkLatestReleaseHTMLRedirect(ctx, client, cur); ok {
				return fbRes
			}
		}
		if limited, wait := classifyGitHubRateLimit(resp, time.Now()); limited {
			if wait > 0 {
				res.Error = fmt.Sprintf("%s (HTTP %d, retry after %s)", ErrGitHubRateLimited.Error(), resp.StatusCode, wait.Round(time.Second))
			} else {
				res.Error = fmt.Sprintf("%s (HTTP %d)", ErrGitHubRateLimited.Error(), resp.StatusCode)
			}
			return res
		}
		res.Error = fmt.Sprintf("github api returned HTTP %d", resp.StatusCode)
		return res
	}
	var payload struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReleaseRespBytes)).Decode(&payload); err != nil {
		res.Error = "malformed release payload"
		return res
	}
	latest := strings.TrimPrefix(strings.TrimSpace(payload.TagName), "v")
	cmp, err := CompareSemver(latest, cur)
	if err != nil {
		res.Error = "invalid remote release version"
		return res
	}
	res.Checked = true
	res.LatestVersion = latest
	if ValidateReleaseHTMLURL(payload.HTMLURL) == nil {
		res.ReleaseURL = strings.TrimSpace(payload.HTMLURL)
	}
	res.UpdateAvail = cmp > 0
	if res.UpdateAvail {
		res.VerifyHint = "Download from official GitHub Releases and verify SHA256SUMS before replacing."
	}
	return res
}

func classifyGitHubRateLimit(resp *http.Response, now time.Time) (bool, time.Duration) {
	if resp == nil {
		return false, 0
	}
	retryAfter := strings.TrimSpace(resp.Header.Get("Retry-After"))
	remaining := strings.TrimSpace(resp.Header.Get("X-RateLimit-Remaining"))

	limited := false
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		limited = true
	case http.StatusForbidden:
		if remaining == "0" || retryAfter != "" {
			limited = true
		}
	}
	if !limited {
		return false, 0
	}

	if retryAfter != "" {
		if secs, err := strconv.Atoi(retryAfter); err == nil && secs >= 0 {
			wait := time.Duration(secs) * time.Second
			if wait > maxRateLimitWait {
				wait = maxRateLimitWait
			}
			return true, wait
		}
		if when, err := http.ParseTime(retryAfter); err == nil && when.After(now) {
			wait := when.Sub(now)
			if wait > maxRateLimitWait {
				wait = maxRateLimitWait
			}
			return true, wait
		}
	}
	if resetRaw := strings.TrimSpace(resp.Header.Get("X-RateLimit-Reset")); resetRaw != "" {
		if unixSec, err := strconv.ParseInt(resetRaw, 10, 64); err == nil && unixSec > now.Unix() {
			wait := time.Duration(unixSec-now.Unix()) * time.Second
			if wait > maxRateLimitWait {
				wait = maxRateLimitWait
			}
			return true, wait
		}
	}
	return true, 0
}

func parseOfficialReleaseTagLocation(rawLoc string) (version string, canonicalURL string, err error) {
	trimmed := strings.TrimSpace(rawLoc)
	if trimmed == "" {
		return "", "", fmt.Errorf("%w: empty redirect location", ErrDisallowedReleaseURL)
	}
	if err := ValidateReleaseHTMLURL(trimmed); err != nil {
		return "", "", err
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrDisallowedReleaseURL, err)
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", "", fmt.Errorf("%w: query and fragment are forbidden on redirect target", ErrDisallowedReleaseURL)
	}
	if !strings.HasPrefix(u.Path, officialHTMLTagPref) {
		return "", "", fmt.Errorf("%w: redirect path must start with %s", ErrDisallowedReleaseURL, officialHTMLTagPref)
	}
	tag := strings.TrimPrefix(u.Path, officialHTMLTagPref)
	if tag == "" || !strings.HasPrefix(tag, "v") || strings.ContainsRune(tag, '/') {
		return "", "", fmt.Errorf("%w: redirect tag must match v<semver>", ErrDisallowedReleaseURL)
	}
	ver := strings.TrimPrefix(tag, "v")
	if _, err := parseStrictSemver(ver); err != nil {
		return "", "", err
	}
	return ver, "https://" + officialHTMLHost + officialHTMLTagPref + tag, nil
}

// checkLatestReleaseHTMLRedirect performs an unauthenticated HEAD request (no redirects followed)
// against the pinned official GitHub Releases HTML endpoint and strictly validates the Location header.
func checkLatestReleaseHTMLRedirect(parentCtx context.Context, client *http.Client, cur string) (ReleaseCheckResult, bool) {
	fallbackCtx, cancel := context.WithTimeout(parentCtx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(fallbackCtx, http.MethodHead, OfficialReleaseHTMLRedirectURL, nil)
	if err != nil {
		return ReleaseCheckResult{}, false
	}
	req.Header.Set("User-Agent", "DiveMakeup-ReleaseCheck")
	resp, err := client.Do(req)
	if err != nil {
		return ReleaseCheckResult{}, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusMovedPermanently &&
		resp.StatusCode != http.StatusFound &&
		resp.StatusCode != http.StatusSeeOther &&
		resp.StatusCode != http.StatusTemporaryRedirect &&
		resp.StatusCode != http.StatusPermanentRedirect {
		return ReleaseCheckResult{}, false
	}

	latest, canonicalURL, err := parseOfficialReleaseTagLocation(resp.Header.Get("Location"))
	if err != nil {
		return ReleaseCheckResult{}, false
	}
	cmp, err := CompareSemver(latest, cur)
	if err != nil {
		return ReleaseCheckResult{}, false
	}
	res := ReleaseCheckResult{
		Checked:        true,
		CurrentVersion: cur,
		LatestVersion:  latest,
		UpdateAvail:    cmp > 0,
		ReleaseURL:     canonicalURL,
	}
	if res.UpdateAvail {
		res.VerifyHint = "Download from official GitHub Releases and verify SHA256SUMS before replacing."
	}
	return res, true
}
