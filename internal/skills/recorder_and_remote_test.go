package skills

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
)

func TestSkillRecorder_PrivacyFloor_Masking_Scrubbing_Coalescing_And_DryRun(t *testing.T) {
	t0 := time.Now()
	curTime := t0
	rec := NewSkillRecorder(RecorderOptions{
		SettleWindow: 600 * time.Millisecond,
		NowFn:        func() time.Time { return curTime },
	})
	rec.Start()

	winBounds := domain.Rect{X: 0, Y: 0, Width: 400, Height: 300}
	frameA := solidRGBA(image.Rect(0, 0, 400, 300), color.RGBA{R: 50, G: 80, B: 120, A: 255})
	frameB := solidRGBA(image.Rect(0, 0, 400, 300), color.RGBA{R: 200, G: 210, B: 220, A: 255})

	// 1. Password manager window MUST be dropped completely (PrivacyGap=true, nil FrameRGBA, zero title).
	pwEv, err := rec.ObserveFrame(RecordObservationInput{
		ObservedAt: t0,
		ActiveWindow: domain.WindowIdentity{
			AppID:  "1Password",
			Title:  "1Password — Bank Vault master_secret=supersecret",
			Bounds: winBounds,
		},
		FrameRGBA: frameA,
	})
	if err != nil {
		t.Fatalf("ObserveFrame(1Password) unexpected err: %v", err)
	}
	if !pwEv.PrivacyGap || pwEv.FrameRGBA != nil || pwEv.ActiveWindow.Title != "" {
		t.Fatalf("1Password frame leaked data! ev=%+v", pwEv)
	}

	// 2. SecureInput window MUST also be dropped!
	secEv, err := rec.ObserveFrame(RecordObservationInput{
		ObservedAt: t0.Add(100 * time.Millisecond),
		ActiveWindow: domain.WindowIdentity{
			AppID:         "com.example.App",
			Title:         "Settings",
			IsSecureInput: true,
			Bounds:        winBounds,
		},
		FrameRGBA: frameA,
	})
	if err != nil || !secEv.PrivacyGap || secEv.FrameRGBA != nil {
		t.Fatalf("SecureInput frame MUST be dropped: ev=%+v err=%v", secEv, err)
	}

	// 3. Normal frame with SensitiveRect + sensitive AX + secret/home-path in title!
	sensitiveBox := domain.Rect{X: 20, Y: 20, Width: 60, Height: 25}
	ev1, err := rec.ObserveFrame(RecordObservationInput{
		ObservedAt: t0.Add(2 * time.Second),
		ActiveWindow: domain.WindowIdentity{
			AppID:  "com.adobe.Photoshop",
			Title:  "/Users/alice/projects/api_key=sk-secret999999999999 — Adobe Photoshop",
			Bounds: winBounds,
		},
		CursorPos: &domain.Point{X: 40, Y: 15},
		UnderCursorAX: &grounding.Element{
			ID:        "pw-1",
			Role:      "AXSecureTextField",
			Name:      "MasterPassword",
			Sensitive: true,
			Bounds:    sensitiveBox,
			Enabled:   true,
		},
		FrameRGBA:      frameA,
		SensitiveRects: []domain.Rect{sensitiveBox},
	})
	if err != nil {
		t.Fatalf("ObserveFrame(normal+sensitiveRect) failed: %v", err)
	}
	if ev1.PrivacyGap {
		t.Fatalf("expected normal app frame with local SensitiveRect to be redacted (not full-dropped)")
	}
	if !ev1.SensitiveOmitted || ev1.UnderCursorAX != nil {
		t.Fatalf("sensitive AX element MUST be discarded")
	}
	if strings.Contains(ev1.ActiveWindow.Title, "alice") || strings.Contains(ev1.ActiveWindow.Title, "sk-secret") {
		t.Fatalf("home path or API key leaked into recorded window title: %q", ev1.ActiveWindow.Title)
	}
	// Verify SensitiveRect pixels in retained FrameRGBA are solid black #000000!
	px := ev1.FrameRGBA.RGBAAt(30, 30)
	if px.R != 0 || px.G != 0 || px.B != 0 || px.A != 255 {
		t.Fatalf("expected SensitiveRect pixel (30,30) to be black-masked, got %+v", px)
	}

	// Voice narration with PII/secret MUST be scrubbed immediately.
	if err := rec.RecordVoiceSegment(t0.Add(2500*time.Millisecond), "Click Export and email bob@example.com with sk-supersecret123456 from /home/alice/work"); err != nil {
		t.Fatalf("RecordVoiceSegment failed: %v", err)
	}

	// 4. Visual transition to frameB + non-sensitive AX button.
	_, err = rec.ObserveFrame(RecordObservationInput{
		ObservedAt: t0.Add(4 * time.Second),
		ActiveWindow: domain.WindowIdentity{
			AppID:  "com.adobe.Photoshop",
			Title:  "Export As — Adobe Photoshop",
			Bounds: winBounds,
		},
		CursorPos: &domain.Point{X: 320, Y: 260},
		UnderCursorAX: &grounding.Element{
			ID:      "btn-export",
			Role:    "AXButton",
			Name:    "Export",
			Bounds:  domain.Rect{X: 300, Y: 245, Width: 80, Height: 30},
			Enabled: true,
		},
		FrameRGBA: frameB,
	})
	if err != nil {
		t.Fatalf("ObserveFrame(step2) failed: %v", err)
	}

	// 5. Detour / undo sequence: frameB -> frameA -> frameB within DetourWindow -> collapsed!
	_, _ = rec.ObserveFrame(RecordObservationInput{
		ObservedAt:   t0.Add(6 * time.Second),
		ActiveWindow: domain.WindowIdentity{AppID: "com.adobe.Photoshop", Title: "Wrong Tab", Bounds: winBounds},
		FrameRGBA:    frameA,
	})
	_, _ = rec.ObserveFrame(RecordObservationInput{
		ObservedAt:   t0.Add(8 * time.Second),
		ActiveWindow: domain.WindowIdentity{AppID: "com.adobe.Photoshop", Title: "Export As — Adobe Photoshop", Bounds: winBounds},
		FrameRGBA:    frameB,
	})

	report := rec.Stop()
	if report.DroppedSensitiveFrames < 2 || report.MaskedSensitiveRects < 1 || report.OmittedSensitiveAX < 1 {
		t.Fatalf("unexpected privacy report: %+v", report)
	}

	draft, err := rec.BuildDraft("my-recorded-ps-flow", "Recorded test flow for /Users/alice with token=sk-abcd1234567890")
	if err != nil {
		t.Fatalf("BuildDraft failed: %v", err)
	}
	if !draft.Unverified {
		t.Fatalf("recorded draft MUST be marked Unverified=true")
	}
	if draft.PrivacyReport.CollapsedDetours < 1 {
		t.Fatalf("expected undo/backtrack detour to be collapsed, got %+v", draft.PrivacyReport)
	}

	md, err := RenderSkillMarkdown(draft)
	if err != nil {
		t.Fatalf("RenderSkillMarkdown failed: %v", err)
	}
	for _, secret := range []string{"alice", "bob@example.com", "sk-secret", "sk-supersecret", "sk-abcd1234", "MasterPassword"} {
		if strings.Contains(md, secret) {
			t.Fatalf("sensitive token %q leaked into rendered SKILL.md:\n%s", secret, md)
		}
	}

	// Phase C: SaveRecordedSkill MUST REFUSE when humanApproved == false!
	skillsRoot := t.TempDir()
	if _, err := SaveRecordedSkill(skillsRoot, draft, false); !errors.Is(err, ErrHumanApprovalRequired) {
		t.Fatalf("expected ErrHumanApprovalRequired when humanApproved=false, got: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(skillsRoot, draft.Name, "SKILL.md")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("unapproved draft MUST NOT write any file to disk")
	}

	// Save with explicit humanApproved == true.
	savedPath, err := SaveRecordedSkill(skillsRoot, draft, true)
	if err != nil {
		t.Fatalf("SaveRecordedSkill(approved=true) failed: %v", err)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(savedPath); err == nil && fi.Mode().Perm() != 0o600 {
			t.Fatalf("expected 0600 file permissions, got %o", fi.Mode().Perm())
		}
	}

	// Phase D: Load into Registry (initially unverified) -> Dry-Run Verify -> persisted in .local-state.json!
	reg, err := NewRegistry(RegistryOptions{IncludeBuiltin: false, UserDir: skillsRoot})
	if err != nil {
		t.Fatalf("NewRegistry(userDir) failed: %v", err)
	}
	savedDoc, ok := reg.Get(draft.Name)
	if !ok || !savedDoc.Unverified {
		t.Fatalf("expected newly saved skill in registry with Unverified=true, got ok=%v doc=%+v", ok, savedDoc)
	}

	verifier, err := StartDryRunGuide(savedDoc, SessionOptions{})
	if err != nil {
		t.Fatalf("StartDryRunGuide failed: %v", err)
	}
	for range savedDoc.Desktop.Steps {
		obs := StepObservation{
			ObservedAt: time.Now(),
			ActiveWindow: domain.WindowIdentity{
				AppID:  "com.adobe.Photoshop",
				Title:  "Export As — Adobe Photoshop",
				Bounds: winBounds,
			},
			ManualConfirm: true,
		}
		rep, adv, err := verifier.VerifyCurrentStep(context.Background(), obs)
		if err != nil || !rep.Passed || !adv.Advanced {
			t.Fatalf("dry-run step failed: rep=%+v adv=%+v err=%v", rep, adv, err)
		}
	}
	if _, err := verifier.CompleteAndMarkVerified(reg, "26.0.0"); err != nil {
		t.Fatalf("CompleteAndMarkVerified failed: %v", err)
	}

	// Reload registry and verify .local-state.json restored Verified status without altering SKILL.md hash!
	reg2, err := NewRegistry(RegistryOptions{IncludeBuiltin: false, UserDir: skillsRoot})
	if err != nil {
		t.Fatalf("NewRegistry reload failed: %v", err)
	}
	reloaded, ok := reg2.Get(draft.Name)
	if !ok || reloaded.Unverified {
		t.Fatalf("expected dry-run verified skill to remain verified after reload")
	}
	if reloaded.SourceSHA256 != savedDoc.SourceSHA256 {
		t.Fatalf("SKILL.md SHA-256 changed during verification!")
	}
}

func TestRemoteRegistry_Ed25519Signature_SHA256_And_Revocation(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	skillBytes := []byte(minimalValidSkill)
	skillHash := sha256Hex(skillBytes)

	manifest := PackageManifest{
		SchemaVersion: 1,
		Name:          "sample-valid-skill",
		Version:       "1.0.0",
		Files: []PackageFileEntry{
			{Path: "SKILL.md", SHA256: skillHash, SizeBytes: int64(len(skillBytes))},
		},
	}
	manifestJSON, _ := json.Marshal(manifest)
	manifestHash := sha256Hex(manifestJSON)

	idx := RegistryIndex{
		SchemaVersion:  1,
		GeneratedAtUTC: "2026-12-20T00:00:00Z",
		Skills: []RegistrySkillEntry{
			{
				Name:           "sample-valid-skill",
				Version:        "1.0.0",
				Description:    "Sample signed skill",
				License:        "Apache-2.0",
				Author:         "divemakeup-official",
				OS:             []string{"darwin", "windows", "linux"},
				ExecutionMode:  ExecModeGuideOnly,
				RiskCeiling:    RiskL0,
				HasScripts:     false,
				ManifestURL:    "v1/packages/sample-valid-skill/1.0.0/manifest.json",
				ManifestSHA256: manifestHash,
				SkillSHA256:    skillHash,
			},
		},
	}
	idxJSON, _ := json.Marshal(idx)
	idxSig := ed25519.Sign(priv, idxJSON)

	// 1. Valid Ed25519 signature passes.
	parsedIdx, err := ParseAndVerifyIndex(pub, idxJSON, idxSig)
	if err != nil || len(parsedIdx.Skills) != 1 {
		t.Fatalf("expected valid signed index to verify, got err=%v", err)
	}

	// 2. Tampered index payload fails closed.
	tampered := append([]byte(nil), idxJSON...)
	tampered[len(tampered)-2] ^= 0x01
	if _, err := ParseAndVerifyIndex(pub, tampered, idxSig); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature on tampered payload, got: %v", err)
	}

	// 3. Valid empty revocation list + valid package install passes -> TrustRegistrySigned.
	revEmpty := RevocationList{SchemaVersion: 1, GeneratedAtUTC: "2026-12-20T00:00:00Z"}
	revEmptyJSON, _ := json.Marshal(revEmpty)
	revEmptySig := ed25519.Sign(priv, revEmptyJSON)
	rl, err := ParseAndVerifyRevocations(pub, revEmptyJSON, revEmptySig)
	if err != nil {
		t.Fatalf("ParseAndVerifyRevocations failed: %v", err)
	}

	doc, err := VerifyPackageInstall(parsedIdx.Skills[0], manifestJSON, map[string][]byte{"SKILL.md": skillBytes}, rl)
	if err != nil {
		t.Fatalf("VerifyPackageInstall valid package failed: %v", err)
	}
	if doc.Trust != TrustRegistrySigned {
		t.Fatalf("expected TrustRegistrySigned, got %q", doc.Trust)
	}

	// 4. Tampered SKILL.md bytes fail closed with ErrDigestMismatch.
	badBytes := append([]byte(nil), skillBytes...)
	badBytes[len(badBytes)-1] = '!'
	if _, err := VerifyPackageInstall(parsedIdx.Skills[0], manifestJSON, map[string][]byte{"SKILL.md": badBytes}, rl); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch on tampered SKILL.md, got: %v", err)
	}

	// 5. Revoked skill hash fails closed with ErrSkillRevoked.
	revBlocked := RevocationList{
		SchemaVersion: 1,
		RevokedSHA256: []string{skillHash},
	}
	revBlockedJSON, _ := json.Marshal(revBlocked)
	rlBlocked, err := ParseAndVerifyRevocations(pub, revBlockedJSON, ed25519.Sign(priv, revBlockedJSON))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyPackageInstall(parsedIdx.Skills[0], manifestJSON, map[string][]byte{"SKILL.md": skillBytes}, rlBlocked); !errors.Is(err, ErrSkillRevoked) {
		t.Fatalf("expected ErrSkillRevoked on revoked hash, got: %v", err)
	}

	// 6. Remote package with HasScripts==true fails closed!
	scriptEntry := parsedIdx.Skills[0]
	scriptEntry.HasScripts = true
	if _, err := VerifyPackageInstall(scriptEntry, manifestJSON, map[string][]byte{"SKILL.md": skillBytes}, rl); !errors.Is(err, ErrRemoteScriptsForbidden) {
		t.Fatalf("expected ErrRemoteScriptsForbidden, got: %v", err)
	}

	// 7. Safe HTTP client rejects cross-host & non-HTTPS redirects.
	hc := NewSafeRegistryHTTPClient(DefaultRegistryHost, 5*time.Second)
	evilURL, _ := url.Parse("https://evil.example.com/v1/index.json")
	if err := hc.CheckRedirect(&http.Request{URL: evilURL}, []*http.Request{{}}); !errors.Is(err, ErrDisallowedRedirect) {
		t.Fatalf("expected ErrDisallowedRedirect for evil host, got: %v", err)
	}
	httpURL, _ := url.Parse("http://skills.dive.makeup/v1/index.json")
	if err := hc.CheckRedirect(&http.Request{URL: httpURL}, []*http.Request{{}}); !errors.Is(err, ErrDisallowedRedirect) {
		t.Fatalf("expected ErrDisallowedRedirect for HTTP downgrade, got: %v", err)
	}
}
