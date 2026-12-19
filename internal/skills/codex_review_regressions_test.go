package skills

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

type captureBytesVLM struct {
	called   bool
	gotBytes []byte
	point    domain.Point
}

func (c *captureBytesVLM) Resolve(_ context.Context, _ string, frameJPEG []byte) (domain.Point, float64, error) {
	c.called = true
	c.gotBytes = append([]byte(nil), frameJPEG...)
	return c.point, 0.95, nil
}

// Codex B1 regression: full-frame VLM fallback MUST irreversibly black-mask SensitiveRects before
// sending any JPEG bytes to vlm.Resolve, and fail closed if JPEG decoding fails.
func TestResolveStepAnchor_FullFrameVLMFallbackMasksSensitiveRects(t *testing.T) {
	img := solidRGBA(image.Rect(0, 0, 200, 120), color.RGBA{R: 230, G: 30, B: 30, A: 255})
	var rawBuf bytes.Buffer
	if err := jpeg.Encode(&rawBuf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}

	sensitive := domain.Rect{X: 20, Y: 20, Width: 60, Height: 40}
	step := SkillStep{
		ID:          "step-vlm-full",
		Title:       "Click safe button",
		Instruction: "Click outside password field",
		AnchorStrategy: AnchorStrategy{
			VLM: &VLMAnchor{
				VisualDesc:   "Export button",
				ZoomCropHint: false, // Forces full-frame VLM fallback!
			},
		},
	}

	vlm := &captureBytesVLM{point: domain.Point{X: 160, Y: 90}}
	rect, src, err := ResolveStepAnchor(context.Background(), vlm, step, StepObservation{
		ObservedAt:     time.Now(),
		FrameJPEG:      rawBuf.Bytes(),
		SensitiveRects: []domain.Rect{sensitive},
		ActiveWindow:   domain.WindowIdentity{Bounds: domain.Rect{X: 0, Y: 0, Width: 200, Height: 120}},
	}, false)
	if err != nil || src != "vlm" || !rect.Valid() {
		t.Fatalf("expected full-frame VLM resolution to succeed on non-sensitive point, got rect=%+v src=%q err=%v", rect, src, err)
	}
	if !vlm.called || len(vlm.gotBytes) == 0 {
		t.Fatal("expected VLM to receive redacted JPEG bytes")
	}

	decoded, err := jpeg.Decode(bytes.NewReader(vlm.gotBytes))
	if err != nil {
		t.Fatalf("decode VLM-received JPEG: %v", err)
	}
	// Pixel well inside SensitiveRect (50, 40) MUST be masked black!
	r, g, b, _ := decoded.At(50, 40).RGBA()
	if r>>8 > 20 || g>>8 > 20 || b>>8 > 20 {
		t.Fatalf("SensitiveRect pixel leaked unmasked color to full-frame VLM: R=%d G=%d B=%d", r>>8, g>>8, b>>8)
	}
	// Pixel outside SensitiveRect (160, 90) MUST remain red!
	r2, g2, b2, _ := decoded.At(160, 90).RGBA()
	if r2>>8 < 180 || g2>>8 > 80 || b2>>8 > 80 {
		t.Fatalf("non-sensitive pixel corrupted unexpectedly: R=%d G=%d B=%d", r2>>8, g2>>8, b2>>8)
	}

	// Corrupt JPEG with non-empty SensitiveRects MUST fail closed without ever calling vlm.Resolve!
	vlmCorrupt := &captureBytesVLM{point: domain.Point{X: 160, Y: 90}}
	if _, _, err := ResolveStepAnchor(context.Background(), vlmCorrupt, step, StepObservation{
		ObservedAt:     time.Now(),
		FrameJPEG:      []byte("not-a-valid-jpeg"),
		SensitiveRects: []domain.Rect{sensitive},
		ActiveWindow:   domain.WindowIdentity{Bounds: domain.Rect{X: 0, Y: 0, Width: 200, Height: 120}},
	}, false); err == nil {
		t.Fatal("expected corrupt JPEG with SensitiveRects to fail closed")
	}
	if vlmCorrupt.called {
		t.Fatal("VLM must NEVER be called when sensitive-rect redaction fails")
	}
}

// Codex B2 regression: symlinks anywhere in the ancestor chain (2+ levels above leaf) MUST be
// rejected by ParseSkillFile, ParseSkillDir, NewRegistry, and SaveRecordedSkill.
func TestSymlinkRejection_HigherAncestorAndOpenRootWrites(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privilege on default Windows runners")
	}
	base := t.TempDir()
	realRoot := filepath.Join(base, "real-root")
	nestedDir := filepath.Join(realRoot, "nested", "sample-valid-skill")
	if err := os.MkdirAll(nestedDir, 0o700); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(nestedDir, "SKILL.md")
	if err := os.WriteFile(skillPath, []byte(minimalValidSkill), 0o600); err != nil {
		t.Fatal(err)
	}

	// Create symlink TWO levels above SKILL.md: base/link-ancestor -> base/real-root
	linkAncestor := filepath.Join(base, "link-ancestor")
	if err := os.Symlink(realRoot, linkAncestor); err != nil {
		t.Fatal(err)
	}

	viaLinkFile := filepath.Join(linkAncestor, "nested", "sample-valid-skill", "SKILL.md")
	viaLinkDir := filepath.Join(linkAncestor, "nested", "sample-valid-skill")
	viaLinkRoot := filepath.Join(linkAncestor, "nested")

	if _, err := ParseSkillFile(viaLinkFile, TrustUserLocal); !errors.Is(err, ErrSymlinkForbidden) {
		t.Fatalf("ParseSkillFile MUST reject higher-ancestor symlink, got: %v", err)
	}
	if _, err := ParseSkillDir(viaLinkDir, TrustUserLocal); !errors.Is(err, ErrSymlinkForbidden) {
		t.Fatalf("ParseSkillDir MUST reject higher-ancestor symlink, got: %v", err)
	}
	reg, err := NewRegistry(RegistryOptions{IncludeBuiltin: false, UserDir: viaLinkRoot})
	if err != nil {
		t.Fatalf("NewRegistry returned unexpected fatal err: %v", err)
	}
	if len(reg.List()) != 0 || len(reg.LoadErrors()) == 0 {
		t.Fatalf("NewRegistry MUST reject symlinked ancestor UserDir with LoadError; list=%d errs=%+v", len(reg.List()), reg.LoadErrors())
	}

	draft := RecordedSkillDraft{
		Name:        "symlink-write-test",
		Description: "Should never be written through ancestor symlink.",
		OS:          []string{"darwin", "windows", "linux"},
		TargetApp:   AppMatchRule{DisplayName: "App", TitlePatterns: []string{"App"}},
		Steps: []RecordedStepDraft{{
			ID:            "step-1",
			Title:         "Step One",
			Instruction:   "Click OK",
			RelativeROI:   RelativeROI{X: 0.1, Y: 0.1, Width: 0.2, Height: 0.1},
			VisualCueKind: CueSpotlight,
			MinDeltaRatio: 0.02,
		}},
		Unverified: true,
	}
	if _, err := SaveRecordedSkill(viaLinkRoot, draft, true); !errors.Is(err, ErrSymlinkForbidden) {
		t.Fatalf("SaveRecordedSkill MUST reject higher-ancestor symlink, got: %v", err)
	}
}

// Codex B4 regression: user-local skills without metadata.status=unverified MUST still default to
// Unverified=true until proven by a local dry-run recorded in .local-state.json.
func TestRegistry_UserLocalSkillDefaultsUnverifiedUntilDryRun(t *testing.T) {
	userDir := t.TempDir()
	skillDir := filepath.Join(userDir, "sample-valid-skill")
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(minimalValidSkill), 0o600); err != nil {
		t.Fatal(err)
	}

	reg, err := NewRegistry(RegistryOptions{IncludeBuiltin: true, UserDir: userDir})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	userDoc, ok := reg.Get("sample-valid-skill")
	if !ok {
		t.Fatal("expected user-local skill loaded")
	}
	if !userDoc.Unverified {
		t.Fatal("user-local skill WITHOUT status:unverified metadata MUST default to Unverified=true")
	}
	builtinDoc, ok := reg.Get("photoshop-export-transparent-png")
	if !ok || builtinDoc.Unverified {
		t.Fatalf("builtin starter skill must remain verified (ok=%v doc=%+v)", ok, builtinDoc)
	}
}

// Codex B5 regression: modifying a skill on disk & reloading reg mid-dry-run MUST fail closed
// with ErrDigestMismatch so untested content is NEVER marked verified.
func TestDryRunVerifier_RejectsHashMutationMidDryRun(t *testing.T) {
	userDir := t.TempDir()
	skillDir := filepath.Join(userDir, "sample-valid-skill")
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(skillDir, "SKILL.md")
	if err := os.WriteFile(skillPath, []byte(minimalValidSkill), 0o600); err != nil {
		t.Fatal(err)
	}

	reg, err := NewRegistry(RegistryOptions{IncludeBuiltin: false, UserDir: userDir})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	docV1, ok := reg.Get("sample-valid-skill")
	if !ok || !docV1.Unverified {
		t.Fatalf("expected unverified v1 doc")
	}

	verifier, err := StartDryRunGuide(docV1, SessionOptions{})
	if err != nil {
		t.Fatalf("StartDryRunGuide failed: %v", err)
	}
	win := domain.WindowIdentity{
		AppID:  "com.example.Sample",
		Title:  "Sample App",
		Bounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600},
	}
	rep, adv, err := verifier.VerifyCurrentStep(context.Background(), StepObservation{
		ObservedAt:    time.Now(),
		ActiveWindow:  win,
		ManualConfirm: true,
	})
	if err != nil || !rep.Passed || !adv.Advanced {
		t.Fatalf("VerifyCurrentStep v1 failed: rep=%+v adv=%+v err=%v", rep, adv, err)
	}

	// Mutate SKILL.md on disk BEFORE CompleteAndMarkVerified and reload registry.
	v2Skill := strings.Replace(minimalValidSkill, "Click the Save button.", "Click the Save button v2 tampered.", 1)
	if err := os.WriteFile(skillPath, []byte(v2Skill), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(); err != nil {
		t.Fatalf("Reload failed: %v", err)
	}

	if _, err := verifier.CompleteAndMarkVerified(reg, "1.0.0"); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch when skill mutated mid-dry-run, got: %v", err)
	}
	docV2, _ := reg.Get("sample-valid-skill")
	if !docV2.Unverified {
		t.Fatal("mutated untested skill v2 MUST remain Unverified=true")
	}
}

// Codex B7 regression: VerifyPackageInstall MUST fail closed with ErrRevocationListRequired
// whenever revocations is nil or has an unsupported schema version.
func TestRemoteRegistry_NilRevocationListFailsClosed(t *testing.T) {
	_, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	skillBytes := []byte(minimalValidSkill)
	skillHash := sha256Hex(skillBytes)
	manifest := PackageManifest{
		SchemaVersion: CurrentSchemaVersion,
		Name:          "sample-valid-skill",
		Version:       "1.0.0",
		Files: []PackageFileEntry{
			{Path: "SKILL.md", SHA256: skillHash, SizeBytes: int64(len(skillBytes))},
		},
	}
	manifestJSON, _ := json.Marshal(manifest)
	entry := RegistrySkillEntry{
		Name:           "sample-valid-skill",
		Version:        "1.0.0",
		ManifestSHA256: sha256Hex(manifestJSON),
		SkillSHA256:    skillHash,
	}

	if _, err := VerifyPackageInstall(entry, manifestJSON, map[string][]byte{"SKILL.md": skillBytes}, nil); !errors.Is(err, ErrRevocationListRequired) {
		t.Fatalf("expected ErrRevocationListRequired for nil revocation list, got: %v", err)
	}
	if _, err := VerifyPackageInstall(entry, manifestJSON, map[string][]byte{"SKILL.md": skillBytes}, &RevocationList{SchemaVersion: 0}); !errors.Is(err, ErrRevocationListRequired) {
		t.Fatalf("expected ErrRevocationListRequired for uninitialized revocation list, got: %v", err)
	}
}
