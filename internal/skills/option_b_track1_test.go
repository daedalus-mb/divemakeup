package skills

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
)

func TestStandardFallback_OrderedListSectionsOverviewAndStrictGuards(t *testing.T) {
	// 1. Ordered list with fenced code blocks (``` and ~~~) and inline markdown wrappers.
	orderedMD := `---
name: external-recorded-flow
description: Standard agentskills.io skill without dive_desktop.
license: MIT
---

# External Flow

Intro paragraph.

` + "```bash" + `
9. This fake step inside backtick fence MUST be skipped.
` + "```" + `

~~~markdown
8. This fake step inside tilde fence MUST be skipped.
~~~

1. **Open Settings**: Click ` + "`Settings`" + ` in the sidebar.
2) __Export File__: Choose ` + "`PNG`" + ` format and save.
`
	doc, err := ParseSkillMarkdown([]byte(orderedMD), TrustUserLocal)
	if err != nil {
		t.Fatalf("expected standard fallback to parse, got: %v", err)
	}
	if !doc.IsStandardFallback() {
		t.Fatal("expected IsStandardFallback()==true")
	}
	if !doc.Unverified || !IsSkillTainted(doc) {
		t.Fatal("standard fallback MUST be Unverified=true and tainted")
	}
	if doc.Desktop.ExecutionMode != ExecModeGuideOnly || doc.Desktop.RiskCeiling != RiskL0 {
		t.Fatalf("unexpected fallback mode/risk: %+v", doc.Desktop)
	}
	if len(doc.Desktop.Apps) != 0 {
		t.Fatalf("expected nil/empty Apps on standard fallback, got %+v", doc.Desktop.Apps)
	}
	if len(doc.Desktop.RequiredCapabilities) != 1 || doc.Desktop.RequiredCapabilities[0] != CapScreenRead {
		t.Fatalf("expected [screen_read] only, got %+v", doc.Desktop.RequiredCapabilities)
	}
	if len(doc.Desktop.Steps) != 2 {
		t.Fatalf("expected 2 steps (fenced fake steps skipped), got %d: %+v", len(doc.Desktop.Steps), doc.Desktop.Steps)
	}
	if strings.Contains(doc.Desktop.Steps[0].Instruction, "**") || strings.Contains(doc.Desktop.Steps[0].Instruction, "`") {
		t.Fatalf("expected inline markdown wrappers stripped, got %q", doc.Desktop.Steps[0].Instruction)
	}
	if doc.Desktop.Steps[0].VisualCue.Kind != CueStepCard || doc.Desktop.Steps[0].VisualCue.Color != "blue" {
		t.Fatalf("unexpected fallback visual cue: %+v", doc.Desktop.Steps[0].VisualCue)
	}
	for _, st := range doc.Desktop.Steps {
		if st.Precondition.ActiveAppMatch || !st.Precondition.WindowNotSensitive {
			t.Fatalf("unexpected fallback precondition: %+v", st.Precondition)
		}
		if len(st.PostconditionVerify.Checks) != 1 || st.PostconditionVerify.Checks[0].Kind != CheckManualConfirm {
			t.Fatalf("expected manual_confirm check only, got %+v", st.PostconditionVerify)
		}
	}

	// cloneSkillDocument preserves standardFallback.
	cloned := cloneSkillDocument(doc)
	if !cloned.IsStandardFallback() {
		t.Fatal("cloneSkillDocument MUST preserve standardFallback")
	}

	// Mutating fallback invariants fails Validate().
	tampered := cloneSkillDocument(doc)
	tampered.Desktop.ExecutionMode = ExecModeAssistedConfirm
	if err := tampered.Validate(); err == nil {
		t.Fatal("expected Validate() to reject assisted_confirm on standard fallback")
	}
	tampered2 := cloneSkillDocument(doc)
	tampered2.Desktop.Steps[0].AnchorStrategy.RelativeROI = &RelativeROI{X: 0.1, Y: 0.1, Width: 0.2, Height: 0.2}
	if err := tampered2.Validate(); err == nil {
		t.Fatal("expected Validate() to reject anchor_strategy on standard fallback")
	}

	// FilterStage0 does NOT auto-inject fallback skills into an active app window.
	win := domain.WindowIdentity{AppID: "com.adobe.Photoshop", Title: "poster.psd"}
	stage0 := FilterStage0([]*SkillDocument{doc}, "darwin", win)
	if len(stage0) != 0 {
		t.Fatalf("fallback skill with Apps==nil MUST NOT be auto-injected into active-app Stage0: %+v", stage0)
	}
	// Still discoverable via explicit browse / empty window.
	if all := FilterStage0([]*SkillDocument{doc}, "darwin", domain.WindowIdentity{}); len(all) != 1 {
		t.Fatalf("expected fallback skill discoverable in empty-window Stage0, got %d", len(all))
	}

	// 2. Section headings fallback (## / ###).
	sectionMD := `---
name: section-based-skill
description: Uses heading sections.
---

## Prepare Canvas
Open a **blank** document.

### Save Copy
Use ` + "`File -> Save`" + `.
`
	secDoc, err := ParseSkillMarkdown([]byte(sectionMD), TrustUserLocal)
	if err != nil || !secDoc.IsStandardFallback() || len(secDoc.Desktop.Steps) != 2 {
		t.Fatalf("expected 2 section fallback steps, got doc=%+v err=%v", secDoc, err)
	}
	if secDoc.Desktop.Steps[0].Title != "Prepare Canvas" || secDoc.Desktop.Steps[1].Title != "Save Copy" {
		t.Fatalf("unexpected section titles: %+v", secDoc.Desktop.Steps)
	}

	// 3. Single overview fallback with multi-byte UTF-8 truncation.
	longCJK := strings.Repeat("桌面引导步骤说明文字", 300)
	overviewMD := "---\nname: overview-only-skill\ndescription: Single overview fallback.\n---\n\n" + longCJK + "\n"
	ovDoc, err := ParseSkillMarkdown([]byte(overviewMD), TrustUserLocal)
	if err != nil || !ovDoc.IsStandardFallback() || len(ovDoc.Desktop.Steps) != 1 {
		t.Fatalf("expected 1 overview step, got doc=%+v err=%v", ovDoc, err)
	}
	if len(ovDoc.Desktop.Steps[0].Instruction) > MaxStringFieldBytes {
		t.Fatalf("expected instruction truncated <= %d bytes, got %d", MaxStringFieldBytes, len(ovDoc.Desktop.Steps[0].Instruction))
	}

	// 4. Explicit dive_desktop (null, empty, wrong type, duplicate) MUST fail closed — never fallback!
	badCases := []struct {
		name string
		md   string
	}{
		{"null dive_desktop", "---\nname: bad-null\ndescription: desc\ndive_desktop: null\n---\n\n1. Step one\n"},
		{"empty dive_desktop", "---\nname: bad-empty\ndescription: desc\ndive_desktop:\n---\n\n1. Step one\n"},
		{"wrong type dive_desktop", "---\nname: bad-type\ndescription: desc\ndive_desktop: \"oops\"\n---\n\n1. Step one\n"},
		{"duplicate dive_desktop", "---\nname: bad-dup\ndescription: desc\ndive_desktop: {}\ndive_desktop: {}\n---\n\n1. Step one\n"},
	}
	for _, tc := range badCases {
		if got, err := ParseSkillMarkdown([]byte(tc.md), TrustUserLocal); err == nil {
			t.Fatalf("%s: expected error, got fallback=%v doc=%+v", tc.name, got.IsStandardFallback(), got)
		}
	}
}

func TestSkillSession_StepBack_ManualSkip_And_SerializedDryRun(t *testing.T) {
	multiStepMD := `---
name: multi-step-nav
description: Three-step test skill.
dive_desktop:
  schema_version: 1
  execution_mode: guide_only
  os: [darwin, windows, linux]
  apps:
    - display_name: TestApp
      bundle_ids: [com.example.TestApp]
  required_capabilities: [screen_read]
  risk_ceiling: L0
  sensitive_policy: default_hard_floor
  steps:
    - id: step-1
      title: "First"
      instruction: "Do first."
      anchor_strategy:
        relative_roi: { x: 0.1, y: 0.1, width: 0.2, height: 0.1 }
      visual_cue: { kind: spotlight, color: blue, label: "1" }
      postcondition_verify:
        mode: any_of
        checks: [{ kind: manual_confirm }]
    - id: step-2
      title: "Second"
      instruction: "Do second."
      anchor_strategy:
        relative_roi: { x: 0.2, y: 0.2, width: 0.2, height: 0.1 }
      visual_cue: { kind: spotlight, color: blue, label: "2" }
      postcondition_verify:
        mode: any_of
        checks: [{ kind: manual_confirm }]
---
# Multi Step
`
	doc, err := ParseSkillMarkdown([]byte(multiStepMD), TrustUserLocal)
	if err != nil {
		t.Fatal(err)
	}
	win := domain.WindowIdentity{AppID: "com.example.TestApp", Title: "TestApp", Bounds: domain.Rect{X: 0, Y: 0, Width: 800, Height: 600}}
	sensitiveWin := domain.WindowIdentity{AppID: "1Password", Title: "Vault", IsSecureInput: true, Bounds: win.Bounds}

	sess, err := NewSkillSession(doc, SessionOptions{M1Only: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sess.StepBack(); ok {
		t.Fatal("StepBack at step 0 must return false")
	}
	// Empty window & mismatched window fail closed when ActiveAppMatch is true.
	if _, err := sess.ManualSkipStep(domain.WindowIdentity{}); !errors.Is(err, ErrActiveAppMismatch) {
		t.Fatalf("expected ErrActiveAppMismatch for empty window, got: %v", err)
	}
	if _, err := sess.ManualSkipStep(sensitiveWin); !errors.Is(err, ErrSensitiveWindowBlocked) {
		t.Fatalf("expected ErrSensitiveWindowBlocked for sensitive window, got: %v", err)
	}
	adv, err := sess.ManualSkipStep(win)
	if err != nil || !adv.Advanced || adv.Reason != "manual_skip_unverified" || adv.NextIndex != 1 {
		t.Fatalf("unexpected ManualSkipStep result: adv=%+v err=%v", adv, err)
	}
	backSnap, ok := sess.StepBack()
	if !ok || backSnap.StepIndex != 0 || backSnap.CanGoBack {
		t.Fatalf("unexpected StepBack snapshot: snap=%+v ok=%v", backSnap, ok)
	}

	// DryRunVerifier: StepBack clears reports for stepped-back and later steps.
	verifier, err := StartDryRunGuide(doc, SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	obs := StepObservation{ObservedAt: time.Now(), ActiveWindow: win, ManualConfirm: true}
	if _, _, err := verifier.VerifyCurrentStep(context.Background(), obs); err != nil {
		t.Fatalf("step 0 verify failed: %v", err)
	}
	if _, ok := verifier.StepBack(); !ok {
		t.Fatal("expected DryRunVerifier.StepBack to succeed")
	}
	// Advance only step 1 after stepping back via direct session bypass would still leave report 0 cleared:
	if _, err := verifier.CompleteAndMarkVerified(nil, "1.0.0"); !errors.Is(err, ErrDryRunIncomplete) {
		t.Fatalf("expected ErrDryRunIncomplete after StepBack, got: %v", err)
	}

	// Concurrent serialization smoke under -race.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _, _ = verifier.VerifyCurrentStep(context.Background(), obs)
		}()
		go func() {
			defer wg.Done()
			_, _ = verifier.StepBack()
		}()
	}
	wg.Wait()

	// Standard fallback dry-run: requires ManualConfirm, records manual_walkthrough, NEVER marks anchor-verified.
	fbMD := "---\nname: fallback-dryrun\ndescription: Fallback doc.\n---\n\n1. First step.\n"
	fbDoc, err := ParseSkillMarkdown([]byte(fbMD), TrustUserLocal)
	if err != nil {
		t.Fatal(err)
	}
	fbVer, err := StartDryRunGuide(fbDoc, SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Without ManualConfirm, must not advance.
	rep0, adv0, err := fbVer.VerifyCurrentStep(context.Background(), StepObservation{ActiveWindow: win, ManualConfirm: false})
	if err != nil || adv0.Advanced || rep0.Passed || rep0.AnchorSource != "manual_walkthrough" {
		t.Fatalf("expected waiting_manual_confirm, got rep=%+v adv=%+v err=%v", rep0, adv0, err)
	}
	// Sensitive window blocked.
	if _, _, err := fbVer.VerifyCurrentStep(context.Background(), StepObservation{ActiveWindow: sensitiveWin, ManualConfirm: true}); !errors.Is(err, ErrSensitiveWindowBlocked) {
		t.Fatalf("expected ErrSensitiveWindowBlocked on fallback dry-run, got: %v", err)
	}
	// Valid ManualConfirm advances, then CompleteAndMarkVerified returns ErrFallbackNotAnchorVerifiable.
	rep1, adv1, err := fbVer.VerifyCurrentStep(context.Background(), StepObservation{ActiveWindow: win, ManualConfirm: true})
	if err != nil || !adv1.Advanced || !adv1.AllDone || !rep1.Passed || rep1.AnchorSource != "manual_walkthrough" {
		t.Fatalf("expected fallback walkthrough step to finish, got rep=%+v adv=%+v err=%v", rep1, adv1, err)
	}
	if _, err := fbVer.CompleteAndMarkVerified(nil, "1.0.0"); !errors.Is(err, ErrFallbackNotAnchorVerifiable) {
		t.Fatalf("expected ErrFallbackNotAnchorVerifiable, got: %v", err)
	}
}

func TestRegistry_DiskFirstState_ReleaseSeq_And_OriginInvalidation(t *testing.T) {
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
		t.Fatal(err)
	}
	doc, ok := reg.Get("sample-valid-skill")
	if !ok || !doc.Unverified {
		t.Fatal("expected unverified skill")
	}

	// Origin metadata never upgrades trust or clears Unverified.
	if err := reg.RecordInstalledOrigin("sample-valid-skill", "1.2.3", doc.SourceSHA256); err != nil {
		t.Fatalf("RecordInstalledOrigin failed: %v", err)
	}
	if err := reg.Reload(); err != nil {
		t.Fatal(err)
	}
	st, ok := reg.LocalVerificationState("sample-valid-skill")
	if !ok || st.OriginRegistryVersion != "1.2.3" {
		t.Fatalf("expected origin metadata persisted, got ok=%v st=%+v", ok, st)
	}
	doc, _ = reg.Get("sample-valid-skill")
	if !doc.Unverified {
		t.Fatal("origin metadata MUST NOT clear Unverified")
	}

	// Anti-rollback release_seq monotonicity.
	if err := reg.RecordRegistryReleaseSeq(10); err != nil {
		t.Fatalf("RecordRegistryReleaseSeq(10) failed: %v", err)
	}
	if err := reg.RecordRegistryReleaseSeq(9); !errors.Is(err, ErrReleaseRollback) {
		t.Fatalf("expected ErrReleaseRollback for seq 9 < 10, got: %v", err)
	}
	if err := reg.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := reg.LastRegistryReleaseSeq(); got != 10 {
		t.Fatalf("expected persisted release_seq 10, got %d", got)
	}

	// Disk-first MarkVerifiedHash: if .local-state.json write fails (directory swap), in-memory Unverified stays true!
	statePath := filepath.Join(userDir, localStateFilename)
	_ = os.Remove(statePath)
	if err := os.Mkdir(statePath, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := reg.MarkVerifiedHash("sample-valid-skill", doc.SourceSHA256, "1.0.0", time.Now()); err == nil {
		t.Fatal("expected MarkVerifiedHash to fail when .local-state.json is a directory")
	}
	afterFail, _ := reg.Get("sample-valid-skill")
	if !afterFail.Unverified {
		t.Fatal("failed disk write MUST NOT flip in-memory Unverified to false")
	}
	_ = os.Remove(statePath)

	// On-disk SKILL.md mutation without Reload() MUST be caught by MarkVerifiedHash!
	mutated := strings.Replace(minimalValidSkill, "Click the Save button.", "Mutated on disk.", 1)
	if err := os.WriteFile(skillPath, []byte(mutated), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reg.MarkVerifiedHash("sample-valid-skill", doc.SourceSHA256, "1.0.0", time.Now()); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch on out-of-band disk edit, got: %v", err)
	}
	// Reload clears stale origin metadata when SKILL.md hash changed.
	if err := reg.Reload(); err != nil {
		t.Fatal(err)
	}
	st2, _ := reg.LocalVerificationState("sample-valid-skill")
	if st2.OriginRegistryVersion != "" || st2.OriginSkillSHA256 != "" {
		t.Fatalf("expected stale origin metadata cleared after hash change, got %+v", st2)
	}
}

func TestApprovedDraftSnapshot_HashBindingAndOverwriteGuard(t *testing.T) {
	draft := RecordedSkillDraft{
		Name:        "approved-snap-skill",
		Description: "Immutable draft snapshot test.",
		OS:          []string{"darwin", "windows", "linux"},
		TargetApp:   AppMatchRule{DisplayName: "App", TitlePatterns: []string{"App"}},
		Steps: []RecordedStepDraft{{
			ID:            "step-1",
			Title:         "Click OK",
			Instruction:   "Click the OK button.",
			RelativeROI:   RelativeROI{X: 0.1, Y: 0.1, Width: 0.2, Height: 0.1},
			VisualCueKind: CueSpotlight,
			MinDeltaRatio: 0.02,
		}},
		Unverified: false, // Snapshot MUST force true!
	}
	snap, err := BuildApprovedDraftSnapshot(draft)
	if err != nil {
		t.Fatalf("BuildApprovedDraftSnapshot failed: %v", err)
	}
	if !snap.Draft.Unverified {
		t.Fatal("expected snapshot Draft.Unverified forced to true")
	}
	// Mutating original draft must not alter snapshot.
	draft.Steps[0].Title = "Tampered after snapshot"

	root := t.TempDir()
	// Mismatched hash fails closed.
	if _, err := SaveApprovedRecordedSkill(root, snap, "deadbeef", false); !errors.Is(err, ErrDraftApprovalMismatch) {
		t.Fatalf("expected ErrDraftApprovalMismatch, got: %v", err)
	}
	// Mutated MarkdownBytes fails closed.
	badSnap := snap
	badSnap.MarkdownBytes = append([]byte(nil), snap.MarkdownBytes...)
	badSnap.MarkdownBytes[len(badSnap.MarkdownBytes)-1] = 'X'
	if _, err := SaveApprovedRecordedSkill(root, badSnap, badSnap.MarkdownSHA256, false); !errors.Is(err, ErrDraftApprovalMismatch) {
		t.Fatalf("expected ErrDraftApprovalMismatch on tampered MarkdownBytes, got: %v", err)
	}
	// Valid save succeeds with 0600 permissions.
	savedPath, err := SaveApprovedRecordedSkill(root, snap, snap.MarkdownSHA256, false)
	if err != nil {
		t.Fatalf("SaveApprovedRecordedSkill failed: %v", err)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(savedPath); err == nil && fi.Mode().Perm() != 0o600 {
			t.Fatalf("expected 0600 permissions, got %o", fi.Mode().Perm())
		}
	}
	// Overwrite guard refuses when allowOverwrite=false.
	if _, err := SaveApprovedRecordedSkill(root, snap, snap.MarkdownSHA256, false); !errors.Is(err, ErrSkillAlreadyExists) {
		t.Fatalf("expected ErrSkillAlreadyExists when allowOverwrite=false, got: %v", err)
	}
}

func TestDefaultRegistryKeys_Valid(t *testing.T) {
	pub, err := DefaultRegistryPublicKey()
	if err != nil || len(pub) != ed25519.PublicKeySize {
		t.Fatalf("invalid embedded public key: len=%d err=%v", len(pub), err)
	}
	keys := DefaultRegistryTrustedKeys()
	got, ok := keys[DefaultRegistryKeyID]
	if !ok || hex.EncodeToString(got) != DefaultRegistryPublicKeyHex {
		t.Fatalf("DefaultRegistryTrustedKeys missing expected key_id %q", DefaultRegistryKeyID)
	}
}

type signedTestRegistry struct {
	mu          sync.Mutex
	keyID       string
	priv        ed25519.PrivateKey
	files       map[string][]byte
	redirects   map[string]string
	lastUA      string
	sawCookie   bool
	extraReqCnt map[string]int
}

func buildSignedTestRegistry(t *testing.T, keyID string, pub ed25519.PublicKey, priv ed25519.PrivateKey, relSeq uint64, expiresAt time.Time, skillBytes []byte, extraFiles map[string][]byte, rev RevocationList) (*signedTestRegistry, RegistrySkillEntry) {
	t.Helper()
	_ = pub
	skillHash := sha256Hex(skillBytes)
	pkgFiles := []PackageFileEntry{{Path: "SKILL.md", SHA256: skillHash, SizeBytes: int64(len(skillBytes))}}
	served := make(map[string][]byte)
	basePkg := "v1/packages/sample-valid-skill/1.0.0"
	served[basePkg+"/SKILL.md"] = skillBytes
	for rel, data := range extraFiles {
		pkgFiles = append(pkgFiles, PackageFileEntry{Path: rel, SHA256: sha256Hex(data), SizeBytes: int64(len(data))})
		served[basePkg+"/"+rel] = data
	}
	manifest := PackageManifest{
		SchemaVersion: CurrentSchemaVersion,
		Name:          "sample-valid-skill",
		Version:       "1.0.0",
		Files:         pkgFiles,
	}
	manifestJSON, _ := json.Marshal(manifest)
	manifestHash := sha256Hex(manifestJSON)
	served[basePkg+"/manifest.json"] = manifestJSON

	entry := RegistrySkillEntry{
		Name:           "sample-valid-skill",
		Version:        "1.0.0",
		Description:    "Sample signed skill",
		License:        "Apache-2.0",
		Author:         "dive-makeup",
		OS:             []string{"darwin", "windows", "linux"},
		ExecutionMode:  ExecModeGuideOnly,
		RiskCeiling:    RiskL0,
		HasScripts:     false,
		ManifestURL:    basePkg + "/manifest.json",
		ManifestSHA256: manifestHash,
		SkillSHA256:    skillHash,
	}
	idx := RegistryIndex{
		SchemaVersion:  CurrentSchemaVersion,
		GeneratedAtUTC: time.Now().UTC().Add(-time.Minute).Format(time.RFC3339),
		Skills:         []RegistrySkillEntry{entry},
	}
	idxJSON, _ := json.Marshal(idx)
	rev.SchemaVersion = CurrentSchemaVersion
	revJSON, _ := json.Marshal(rev)
	served["v1/index.json"] = idxJSON
	served["v1/revoked.json"] = revJSON

	rel := RegistryRelease{
		SchemaVersion:    CurrentSchemaVersion,
		KeyID:            keyID,
		ReleaseSeq:       relSeq,
		GeneratedAtUTC:   time.Now().UTC().Add(-time.Minute).Format(time.RFC3339),
		ExpiresAtUTC:     expiresAt.UTC().Format(time.RFC3339),
		IndexPath:        "v1/index.json",
		IndexSHA256:      sha256Hex(idxJSON),
		IndexSizeBytes:   int64(len(idxJSON)),
		RevokedPath:      "v1/revoked.json",
		RevokedSHA256:    sha256Hex(revJSON),
		RevokedSizeBytes: int64(len(revJSON)),
	}
	relJSON, _ := json.Marshal(rel)
	relSig := ed25519.Sign(priv, relJSON)
	served["v1/release.json"] = relJSON
	served["v1/release.json.sig"] = []byte(hex.EncodeToString(relSig))

	return &signedTestRegistry{
		keyID:       keyID,
		priv:        priv,
		files:       served,
		redirects:   make(map[string]string),
		extraReqCnt: make(map[string]int),
	}, entry
}

func (s *signedTestRegistry) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.lastUA = r.Header.Get("User-Agent")
		if r.Header.Get("Cookie") != "" {
			s.sawCookie = true
		}
		s.extraReqCnt[r.URL.Path]++
		if redir, ok := s.redirects[r.URL.Path]; ok {
			s.mu.Unlock()
			http.Redirect(w, r, redir, http.StatusFound)
			return
		}
		rel := strings.TrimPrefix(r.URL.Path, "/skills/")
		data, ok := s.files[rel]
		s.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
}

func TestRemoteRegistryClient_EndToEnd_SecurityAndTransactions(t *testing.T) {
	pub1, priv1, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pub2, priv2, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	regSrv, entry := buildSignedTestRegistry(t, "k1", pub1, priv1, 5, now.Add(24*time.Hour), []byte(minimalValidSkill), map[string][]byte{
		"references/guide.md": []byte("# Extra ref\n"),
	}, RevocationList{})

	ts := httptest.NewTLSServer(regSrv.handler())
	defer ts.Close()
	parsedTS, _ := url.Parse(ts.URL)
	hc := ts.Client()
	hc.Jar = nil
	hc.CheckRedirect = NewSafeRegistryHTTPClientWithPrefix(parsedTS.Host, "/skills/", 5*time.Second).CheckRedirect

	client := &RemoteRegistryClient{
		BaseURL:           ts.URL + "/skills",
		AllowedHost:       parsedTS.Host,
		AllowedPathPrefix: "/skills/",
		TrustedKeys:       map[string]ed25519.PublicKey{"k1": pub1, "k2": pub2},
		HTTPClient:        hc,
		NowFn:             func() time.Time { return now },
	}

	// 1. Happy path FetchCatalog + InstallFromCatalog.
	cat, err := client.FetchCatalog(context.Background(), 1)
	if err != nil {
		t.Fatalf("FetchCatalog failed: %v", err)
	}
	if regSrv.sawCookie || regSrv.lastUA != registryUserAgent {
		t.Fatalf("privacy violation: sawCookie=%v ua=%q", regSrv.sawCookie, regSrv.lastUA)
	}
	if cat.Release().ReleaseSeq != 5 || len(cat.Entries()) != 1 {
		t.Fatalf("unexpected catalog: rel=%+v entries=%d", cat.Release(), len(cat.Entries()))
	}

	userDir := t.TempDir()
	doc, installedPath, err := client.InstallFromCatalog(context.Background(), cat, 5, entry.Name, entry.Version, entry.ManifestSHA256, userDir, false)
	if err != nil {
		t.Fatalf("InstallFromCatalog failed: %v", err)
	}
	if doc.Trust != TrustRegistrySigned || !doc.Unverified {
		t.Fatalf("expected TrustRegistrySigned & Unverified=true, got trust=%q unverified=%v", doc.Trust, doc.Unverified)
	}
	if _, err := os.Stat(filepath.Join(userDir, entry.Name, "references", "guide.md")); err != nil {
		t.Fatalf("expected reference file installed: %v", err)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(installedPath); err == nil && fi.Mode().Perm() != 0o600 {
			t.Fatalf("expected 0600 permissions, got %o", fi.Mode().Perm())
		}
	}

	// 1b. Codex P1-1 regression: stale catalog (release_seq 5 < accepted minReleaseSeq 6) MUST fail closed!
	if _, _, err := client.InstallFromCatalog(context.Background(), cat, 6, entry.Name, entry.Version, entry.ManifestSHA256, userDir, true); !errors.Is(err, ErrReleaseRollback) {
		t.Fatalf("expected ErrReleaseRollback when installing from stale catalog seq 5 < min 6, got: %v", err)
	}

	// 2. Overwrite refused when allowOverwrite=false.
	if _, _, err := client.InstallFromCatalog(context.Background(), cat, 5, entry.Name, entry.Version, entry.ManifestSHA256, userDir, false); !errors.Is(err, ErrSkillAlreadyExists) {
		t.Fatalf("expected ErrSkillAlreadyExists, got: %v", err)
	}

	// 3. Forged/zero VerifiedCatalog rejected.
	if _, _, err := client.InstallFromCatalog(context.Background(), &VerifiedCatalog{}, 0, entry.Name, entry.Version, entry.ManifestSHA256, userDir, true); !errors.Is(err, ErrUntrustedCatalog) {
		t.Fatalf("expected ErrUntrustedCatalog, got: %v", err)
	}

	// 4. Transactional failure: tamper file bytes on server -> existing installed skill stays intact!
	origData := append([]byte(nil), regSrv.files["v1/packages/sample-valid-skill/1.0.0/references/guide.md"]...)
	regSrv.files["v1/packages/sample-valid-skill/1.0.0/references/guide.md"] = []byte("TAMPERED!")
	if _, _, err := client.InstallFromCatalog(context.Background(), cat, 5, entry.Name, entry.Version, entry.ManifestSHA256, userDir, true); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch on tampered remote file, got: %v", err)
	}
	gotRef, err := os.ReadFile(filepath.Join(userDir, entry.Name, "references", "guide.md"))
	if err != nil || string(gotRef) != string(origData) {
		t.Fatalf("existing installed file was corrupted on failed overwrite!")
	}
	regSrv.files["v1/packages/sample-valid-skill/1.0.0/references/guide.md"] = origData

	// 5. Key rotation with k2 succeeds; unknown key k3 fails closed.
	regSrvK2, _ := buildSignedTestRegistry(t, "k2", pub2, priv2, 6, now.Add(time.Hour), []byte(minimalValidSkill), nil, RevocationList{})
	tsK2 := httptest.NewTLSServer(regSrvK2.handler())
	defer tsK2.Close()
	uK2, _ := url.Parse(tsK2.URL)
	hcK2 := tsK2.Client()
	hcK2.CheckRedirect = NewSafeRegistryHTTPClientWithPrefix(uK2.Host, "/skills/", 5*time.Second).CheckRedirect
	cK2 := &RemoteRegistryClient{
		BaseURL:           tsK2.URL + "/skills",
		AllowedHost:       uK2.Host,
		AllowedPathPrefix: "/skills/",
		TrustedKeys:       map[string]ed25519.PublicKey{"k1": pub1, "k2": pub2},
		HTTPClient:        hcK2,
		NowFn:             func() time.Time { return now },
	}
	if _, err := cK2.FetchCatalog(context.Background(), 5); err != nil {
		t.Fatalf("expected rotated key k2 to verify, got: %v", err)
	}
	// Rollback seq < 6 rejected!
	if _, err := cK2.FetchCatalog(context.Background(), 7); !errors.Is(err, ErrReleaseRollback) {
		t.Fatalf("expected ErrReleaseRollback, got: %v", err)
	}
	// Expired rejected!
	cK2Expired := *cK2
	cK2Expired.NowFn = func() time.Time { return now.Add(2 * time.Hour) }
	if _, err := cK2Expired.FetchCatalog(context.Background(), 1); !errors.Is(err, ErrReleaseExpired) {
		t.Fatalf("expected ErrReleaseExpired, got: %v", err)
	}
	// Unknown key rejected!
	cNoK2 := *cK2
	cNoK2.TrustedKeys = map[string]ed25519.PublicKey{"k1": pub1}
	if _, err := cNoK2.FetchCatalog(context.Background(), 1); !errors.Is(err, ErrUnknownSigningKey) {
		t.Fatalf("expected ErrUnknownSigningKey, got: %v", err)
	}

	// 6. Tampered index.json disagreeing with release.json fails closed.
	origIdx := append([]byte(nil), regSrv.files["v1/index.json"]...)
	tamperedIdx := append([]byte(nil), origIdx...)
	tamperedIdx[0] = ' ' // same length, different SHA-256
	regSrv.files["v1/index.json"] = tamperedIdx
	if _, err := client.FetchCatalog(context.Background(), 1); !errors.Is(err, ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch on tampered index.json, got: %v", err)
	}
	regSrv.files["v1/index.json"] = origIdx

	// 7. Case-insensitive path collision in manifest.json rejected before file fetch.
	colManifest := PackageManifest{
		SchemaVersion: CurrentSchemaVersion,
		Name:          "sample-valid-skill",
		Version:       "1.0.0",
		Files: []PackageFileEntry{
			{Path: "SKILL.md", SHA256: sha256Hex([]byte(minimalValidSkill)), SizeBytes: int64(len(minimalValidSkill))},
			{Path: "references/Guide.md", SHA256: sha256Hex([]byte("a")), SizeBytes: 1},
			{Path: "references/guide.md", SHA256: sha256Hex([]byte("b")), SizeBytes: 1},
		},
	}
	colJSON, _ := json.Marshal(colManifest)
	colEntry := entry
	colEntry.ManifestSHA256 = sha256Hex(colJSON)
	if _, err := VerifyPackageInstall(colEntry, colJSON, map[string][]byte{}, &RevocationList{SchemaVersion: 1}); err == nil || !strings.Contains(err.Error(), "collision") {
		t.Fatalf("expected case-insensitive path collision error, got: %v", err)
	}

	// 8. Redirect URL validation enforces host, HTTPS, prefix, no query/fragment/userinfo/encoded slash/dotdot.
	strictHC := NewSafeRegistryHTTPClientWithPrefix("dive.makeup", "/skills/", 5*time.Second)
	badURLs := []string{
		"http://dive.makeup/skills/v1/release.json",
		"https://evil.example/skills/v1/release.json",
		"https://dive.makeup/other/v1/release.json",
		"https://dive.makeup:8443/skills/v1/release.json",
		"https://user:pass@dive.makeup/skills/v1/release.json",
		"https://dive.makeup/skills/v1/release.json?x=1",
		"https://dive.makeup/skills/v1/release.json#frag",
		"https://dive.makeup/skills/v1%2frelease.json",
		"https://dive.makeup/skills/v1/../other/release.json",
	}
	for _, raw := range badURLs {
		u, _ := url.Parse(raw)
		if err := strictHC.CheckRedirect(&http.Request{URL: u}, []*http.Request{{}}); !errors.Is(err, ErrDisallowedRedirect) {
			t.Fatalf("expected ErrDisallowedRedirect for %q, got: %v", raw, err)
		}
	}
	goodURL, _ := url.Parse("https://dive.makeup/skills/v1/release.json")
	if err := strictHC.CheckRedirect(&http.Request{URL: goodURL}, []*http.Request{{}}); err != nil {
		t.Fatalf("expected valid redirect URL allowed, got: %v", err)
	}
}

// Codex P1-2 regression: corrupt or unreadable .local-state.json MUST NOT reset anti-rollback
// release_seq to zero on Reload, and writes MUST fail closed instead of overwriting corrupt state.
func TestRegistry_CorruptLocalStatePreservesAntiRollbackFloor(t *testing.T) {
	userDir := t.TempDir()
	reg, err := NewRegistry(RegistryOptions{IncludeBuiltin: false, UserDir: userDir})
	if err != nil {
		t.Fatalf("NewRegistry failed: %v", err)
	}
	if err := reg.RecordRegistryReleaseSeq(12); err != nil {
		t.Fatalf("RecordRegistryReleaseSeq(12) failed: %v", err)
	}
	if got := reg.LastRegistryReleaseSeq(); got != 12 {
		t.Fatalf("expected seq=12, got %d", got)
	}

	// Corrupt .local-state.json on disk.
	statePath := filepath.Join(userDir, localStateFilename)
	if err := os.WriteFile(statePath, []byte("{corrupt-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reg.Reload(); err != nil {
		t.Fatalf("Reload returned unexpected fatal err: %v", err)
	}
	if got := reg.LastRegistryReleaseSeq(); got != 12 {
		t.Fatalf("corrupt .local-state.json reset anti-rollback floor! want 12, got %d", got)
	}
	if len(reg.LoadErrors()) == 0 {
		t.Fatal("expected LoadError recorded for corrupt .local-state.json")
	}
	// Attempting to overwrite with a lower or new seq while disk state is corrupt MUST fail closed!
	if err := reg.RecordRegistryReleaseSeq(13); err == nil {
		t.Fatal("expected RecordRegistryReleaseSeq to refuse overwriting corrupt .local-state.json")
	}
}
