package launcher

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/buildflags"
	"github.com/web-casa/divemakeup/internal/config"
)

type stubRT func(*http.Request) (*http.Response, error)

func (f stubRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRunDoctorAndBenchReports(t *testing.T) {
	doc := RunDoctorReport()
	if doc.Version == "" || len(doc.Checks) == 0 {
		t.Fatalf("expected populated DoctorReport, got %+v", doc)
	}
	bench := RunDeterministicBench()
	if bench.SampleCount <= 0 || bench.CanvasZeroDOMClickErrorPx > 0.01 {
		t.Fatalf("unexpected BenchReport: %+v", bench)
	}
}

func TestCheckLatestReleaseOptIn(t *testing.T) {
	// Arbitrary external host AND loopback HTTP must both fail closed (Codex P1-11).
	ssrf := CheckLatestReleaseOptIn(context.Background(), "0.4.0", true, "https://evil.example/releases/latest")
	if ssrf.Checked || ssrf.UpdateAvail || ssrf.Error == "" {
		t.Fatalf("expected SSRF host rejected, got %+v", ssrf)
	}
	loopback := CheckLatestReleaseOptIn(context.Background(), "0.4.0", true, "http://127.0.0.1:8080/repos/web-casa/divemakeup/releases/latest")
	if loopback.Checked || loopback.UpdateAvail || loopback.Error == "" {
		t.Fatalf("expected loopback HTTP rejected in production API, got %+v", loopback)
	}

	rt := stubRT(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"tag_name":"v0.4.1","html_url":"https://github.com/web-casa/divemakeup/releases/tag/v0.4.1"}`)),
		}, nil
	})

	if buildflags.DisableSelfUpdate {
		disabled := checkLatestReleaseWithTransport(context.Background(), "1.0.0", true, config.OfficialReleaseAPIURL, rt)
		if disabled.Checked || disabled.UpdateAvail || disabled.Error != config.ErrSelfUpdateDisabled.Error() {
			t.Fatalf("expected ErrSelfUpdateDisabled on store build, got %+v", disabled)
		}
		return
	}

	off := checkLatestReleaseWithTransport(context.Background(), "0.4.0", false, config.OfficialReleaseAPIURL, rt)
	if off.Checked || off.UpdateAvail {
		t.Fatalf("expected opt-out update check to skip network, got %+v", off)
	}

	on := checkLatestReleaseWithTransport(context.Background(), "0.4.0", true, config.OfficialReleaseAPIURL, rt)
	if !on.Checked || !on.UpdateAvail || on.LatestVersion != "0.4.1" || on.ReleaseURL == "" {
		t.Fatalf("expected opt-in update check to detect v0.4.1, got %+v", on)
	}

	older := checkLatestReleaseWithTransport(context.Background(), "0.5.0", true, config.OfficialReleaseAPIURL, rt)
	if !older.Checked || older.UpdateAvail {
		t.Fatalf("expected newer local version 0.5.0 not to flag downgrade v0.4.1 as update, got %+v", older)
	}
}
