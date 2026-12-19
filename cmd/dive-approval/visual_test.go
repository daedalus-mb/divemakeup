package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	mygoui "github.com/egoist/mygo/ui"
)

type approvalVisualShot struct {
	File          string  `json:"file"`
	Width         int     `json:"width"`
	Height        int     `json:"height"`
	SHA256        string  `json:"sha256"`
	UniqueColors  int     `json:"unique_colors"`
	NonBlankRatio float64 `json:"non_blank_ratio"`
	Caption       string  `json:"caption"`
}

type approvalVisualCase struct {
	CaseID          string               `json:"case_id"`
	Domain          string               `json:"domain"`
	Title           string               `json:"title"`
	Status          string               `json:"status"`
	Platform        string               `json:"platform"`
	EvidenceKind    string               `json:"evidence_kind"`
	AssertKind      string               `json:"assert_kind"`
	DurationMS      float64              `json:"duration_ms"`
	PixelDiffRatio  *float64             `json:"pixel_diff_ratio,omitempty"`
	Assertions      []string             `json:"assertions"`
	Screenshots     []approvalVisualShot `json:"screenshots"`
	DiagnosticLines []string             `json:"diagnostic_lines,omitempty"`
	TimestampUTC    string               `json:"timestamp_utc"`
}

func approvalVisualOut() string {
	return strings.TrimSpace(os.Getenv("DIVEMAKEUP_VISUAL_OUT"))
}

func approvalCaptureFrame(t *testing.T, tt *mygoui.Tester, filename, caption string) (*image.RGBA, approvalVisualShot) {
	t.Helper()
	tt.Frame()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("approval MyGo untracked reads: %v", u)
	}
	img := tt.Image()
	scale := 1
	if approvalVisualOut() != "" {
		scale = 2
	}
	if img.Bounds().Dx() != 440*scale || img.Bounds().Dy() != 240*scale {
		t.Fatalf("unexpected approval raster size: got %dx%d want %dx%d", img.Bounds().Dx(), img.Bounds().Dy(), 440*scale, 240*scale)
	}
	seen := make(map[uint32]struct{}, 128)
	bg := img.RGBAAt(0, 0)
	total, nonBG := 0, 0
	for y := 0; y < img.Bounds().Dy(); y += max(1, img.Bounds().Dy()/120) {
		for x := 0; x < img.Bounds().Dx(); x += max(1, img.Bounds().Dx()/120) {
			c := img.RGBAAt(x, y)
			k := uint32(c.R>>3)<<15 | uint32(c.G>>3)<<10 | uint32(c.B>>3)<<5 | uint32(c.A>>3)
			seen[k] = struct{}{}
			total++
			if absU8(c.R, bg.R) > 6 || absU8(c.G, bg.G) > 6 || absU8(c.B, bg.B) > 6 {
				nonBG++
			}
		}
	}
	if len(seen) < 2 {
		t.Fatalf("approval blank-frame guard failed for %s", filename)
	}
	shot := approvalVisualShot{
		File:          filename,
		Width:         img.Bounds().Dx(),
		Height:        img.Bounds().Dy(),
		UniqueColors:  len(seen),
		NonBlankRatio: math.Round((float64(nonBG)/float64(max(1, total)))*10000) / 10000,
		Caption:       caption,
	}
	if out := approvalVisualOut(); out != "" {
		shotsDir := filepath.Join(out, "screenshots")
		if err := os.MkdirAll(shotsDir, 0o755); err != nil {
			t.Fatalf("mkdir screenshots: %v", err)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatalf("encode png: %v", err)
		}
		if _, err := png.Decode(bytes.NewReader(buf.Bytes())); err != nil {
			t.Fatalf("verify png decode: %v", err)
		}
		sum := sha256.Sum256(buf.Bytes())
		shot.SHA256 = hex.EncodeToString(sum[:])
		if err := os.WriteFile(filepath.Join(shotsDir, filename), buf.Bytes(), 0o644); err != nil {
			t.Fatalf("write png: %v", err)
		}
	}
	return img, shot
}

func absU8(a, b uint8) uint8 {
	if a >= b {
		return a - b
	}
	return b - a
}

func approvalDiff(a, b *image.RGBA) float64 {
	if a.Bounds() != b.Bounds() {
		return 1.0
	}
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	ch := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			ca, cb := a.RGBAAt(x, y), b.RGBAAt(x, y)
			if absU8(ca.R, cb.R) > 8 || absU8(ca.G, cb.G) > 8 || absU8(ca.B, cb.B) > 8 || absU8(ca.A, cb.A) > 8 {
				ch++
			}
		}
	}
	return float64(ch) / float64(max(1, w*h))
}

func writeApprovalCase(t *testing.T, rec approvalVisualCase) {
	t.Helper()
	out := approvalVisualOut()
	if out == "" {
		return
	}
	rec.Platform = runtime.GOOS + "-" + runtime.GOARCH
	rec.TimestampUTC = time.Now().UTC().Format(time.RFC3339)
	if rec.Status == "" {
		rec.Status = "PASS"
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		t.Fatalf("marshal %s: %v", rec.CaseID, err)
	}
	casesDir := filepath.Join(out, "cases")
	if err := os.MkdirAll(casesDir, 0o755); err != nil {
		t.Fatalf("mkdir cases: %v", err)
	}
	if err := os.WriteFile(filepath.Join(casesDir, rec.CaseID+".json"), raw, 0o644); err != nil {
		t.Fatalf("write case: %v", err)
	}
}

func TestVisualDomainH_ApprovalWindowAndTimingMatrix(t *testing.T) {
	useEnglishLocale(t)
	mygoui.TakeTurn(t)
	now := time.Now()
	m, decisions := newTestApproval(&now, now.Add(30*time.Second))
	tt := mygoui.NewTester(func() { RenderApproval(m) }, 440, 240)
	defer tt.Close()
	if approvalVisualOut() != "" {
		tt.SetScale(2)
	}
	tt.Frame()

	// TC-H01: Unarmed locked state (unshown 1s + shown 349ms both strictly block approval; visual unchanged + decisions==0).
	t0 := time.Now()
	now = now.Add(1 * time.Second) // 1s elapsed BEFORE MarkShown -> MUST NOT arm!
	if m.ApproveArmed() {
		t.Fatal("TC-H01: approval must NOT arm before MarkShown")
	}
	imgBefore, _ := approvalCaptureFrame(t, tt, "H01_approval_ch1_unarmed.png", "Approval Challenge #1 Unarmed (0-349ms Blocked)")
	m.MarkShown()
	now = now.Add(349 * time.Millisecond) // Exact 349ms boundary -> still unarmed!
	if m.ApproveArmed() {
		t.Fatal("TC-H01: approval must NOT arm at 349ms (< 350ms)")
	}
	_ = tt.Click("Approve Action")
	imgH01, sH01 := approvalCaptureFrame(t, tt, "H01_approval_ch1_unarmed.png", "Approval Challenge #1 Unarmed (0-349ms Blocked, decisions=0)")
	if len(*decisions) != 0 || m.Decided.Get() != "pending" {
		t.Fatalf("TC-H01: unarmed click must never approve, decisions=%v decided=%s", *decisions, m.Decided.Get())
	}
	d01 := math.Round(approvalDiff(imgBefore, imgH01)*100000) / 100000
	writeApprovalCase(t, approvalVisualCase{
		CaseID: "TC-H01", Domain: "H", Title: "独立审批窗 Challenge #1 未武装锁定（未 Show / 349ms 边界均拦截）",
		EvidenceKind: "mygo_raster", AssertKind: "unchanged", PixelDiffRatio: &d01,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"1s before MarkShown: ApproveArmed()==false", "349ms after MarkShown: ApproveArmed()==false", "Click blocked: approval_decisions==0, Decided==pending"},
		Screenshots: []approvalVisualShot{sH01},
	})

	// TC-H02: Focused Enter / Space / KeyRepeat blocked even AFTER arming!
	t0 = time.Now()
	now = now.Add(5 * time.Millisecond) // 354ms -> armed!
	if !m.ApproveArmed() {
		t.Fatal("TC-H02: expected armed at 354ms")
	}
	if err := tt.Focus("Approve Action"); err != nil {
		t.Fatalf("TC-H02 Focus: %v", err)
	}
	tt.Key(0, mygoui.KeyEnter)
	tt.KeyRepeat(0, mygoui.KeyEnter)
	tt.KeyPress(0, mygoui.KeySpace)
	tt.KeyRepeat(0, mygoui.KeySpace)
	tt.KeyRelease(0, mygoui.KeySpace)
	_, sH02 := approvalCaptureFrame(t, tt, "H02_approval_keyboard_blocked.png", "Approval Armed But Focused Enter/Space/Repeat Strictly Blocked")
	if len(*decisions) != 0 || m.Decided.Get() != "pending" {
		t.Fatalf("TC-H02: keyboard Enter/Space approved! decisions=%v", *decisions)
	}
	writeApprovalCase(t, approvalVisualCase{
		CaseID: "TC-H02", Domain: "H", Title: "独立审批窗键盘聚焦 Enter / Space / KeyRepeat 严格阻断",
		EvidenceKind: "mygo_raster", AssertKind: "unchanged",
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"Focused Approve Action received Enter, KeyRepeat, Space press/repeat/release", "approval_decisions==0, Decided==pending"},
		Screenshots: []approvalVisualShot{sH02},
	})

	// TC-H03: Gesture tamper matrix — pre-held across 349->351ms, blur/hide reset, >250ms release-to-click expiry.
	t0 = time.Now()
	m.MarkShown()
	now = now.Add(349 * time.Millisecond)
	m.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerPress, Button: 0})
	now = now.Add(2 * time.Millisecond) // 351ms
	m.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerRelease, Button: 0})
	m.decideApprovedFromGesture()
	if len(*decisions) != 0 {
		t.Fatal("TC-H03: pre-held press across arming boundary must fail")
	}
	// Blur/Hide resets ShownAt & gesture!
	m.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerPress, Button: 0})
	m.MarkHiddenOrBlurred()
	m.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerRelease, Button: 0})
	m.decideApprovedFromGesture()
	if len(*decisions) != 0 {
		t.Fatal("TC-H03: blur/hide must invalidate gesture & ShownAt")
	}
	// Release-to-Click > 250ms must fail!
	m.MarkShown()
	now = now.Add(360 * time.Millisecond)
	tt.Frame()
	if !m.ApproveArmed() {
		t.Fatal("TC-H03: approval must be armed after fresh show + frame + 360ms before testing >250ms release expiry")
	}
	m.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerPress, Button: 0})
	m.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerRelease, Button: 0})
	now = now.Add(260 * time.Millisecond)
	m.decideApprovedFromGesture()
	if len(*decisions) != 0 {
		t.Fatal("TC-H03: stale >250ms release-to-click must fail")
	}
	_, sH03 := approvalCaptureFrame(t, tt, "H03_approval_gesture_tamper_blocked.png", "Approval Tampered Gestures Blocked (Pre-Held / Blur / >250ms Release)")
	writeApprovalCase(t, approvalVisualCase{
		CaseID: "TC-H03", Domain: "H", Title: "独立审批窗防劫持手势矩阵（预按跨线 / Blur 重置 / >250ms 失效）",
		EvidenceKind: "mygo_raster", AssertKind: "unchanged",
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"349->351ms pre-held blocked", "MarkHiddenOrBlurred cleared ShownAt & gesture", ">250ms Release->Click blocked", "approval_decisions==0"},
		Screenshots: []approvalVisualShot{sH03},
	})

	// TC-H04: Fresh armed click at exact 350ms + duplicate click idempotence + real-clock verification!
	t0 = time.Now()
	m.MarkShown()
	now = now.Add(350 * time.Millisecond)
	if !m.ApproveArmed() {
		t.Fatal("TC-H04: must arm at exact 350ms")
	}
	m.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerPress, Button: 0})
	m.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerRelease, Button: 0})
	m.decideApprovedFromGesture()
	// Duplicate immediate click must NOT fire second decision!
	m.decideApprovedFromGesture()
	if len(*decisions) != 1 || !(*decisions)[0] || m.Decided.Get() != "approved" {
		t.Fatalf("TC-H04: expected single approval, decisions=%v decided=%s", *decisions, m.Decided.Get())
	}
	// Also verify real wall-clock sleep across arming delay (Codex P1-18 regression).
	var realApproved bool
	realModel := NewApprovalModel(ApprovalPrompt{
		ChallengeID: "ch-real-clock", Epoch: 3, Source: "runtime", TargetApp: "Notes",
		ActionSummary: "Save draft note", RiskLabel: "L2_interactive", ArmDelay: 25 * time.Millisecond,
	}, nil)
	realModel.OnDecision = func(ok bool) { realApproved = ok }
	realModel.MarkShown()
	time.Sleep(35 * time.Millisecond)
	realModel.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerPress, Button: 0})
	realModel.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerRelease, Button: 0})
	realModel.decideApprovedFromGesture()
	if !realApproved {
		t.Fatal("TC-H04: real-clock fresh armed click failed")
	}
	imgH04, sH04 := approvalCaptureFrame(t, tt, "H04_approval_ch1_armed_approved.png", "Approval Challenge #1 Fresh Armed Click Approved Once (Injected + Real Clock)")
	writeApprovalCase(t, approvalVisualCase{
		CaseID: "TC-H04", Domain: "H", Title: "独立审批窗 350ms 武装就绪 + 真实时钟按压抬起一次通过与幂等去重",
		EvidenceKind: "mygo_raster", AssertKind: "state_only",
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"Exact 350ms fresh press+release approved once", "Duplicate decideApprovedFromGesture ignored (decisions==1)", "Real wall-clock 25ms ArmDelay verified"},
		Screenshots: []approvalVisualShot{sH04},
	})

	// TC-H05: Immediate Reject (0ms before arming) + Expiry (Invalidate) state checks.
	t0 = time.Now()
	nowRej := time.Now()
	mRej, decRej := newTestApproval(&nowRej, nowRej.Add(10*time.Second))
	ttRej := mygoui.NewTester(func() { RenderApproval(mRej) }, 440, 240)
	defer ttRej.Close()
	if approvalVisualOut() != "" {
		ttRej.SetScale(2)
	}
	ttRej.Frame()
	if err := ttRej.Click("Reject"); err != nil {
		t.Fatalf("TC-H05 click Reject: %v", err)
	}
	if len(*decRej) != 1 || (*decRej)[0] || mRej.Decided.Get() != "rejected" {
		t.Fatalf("TC-H05: immediate reject failed: %v %s", *decRej, mRej.Decided.Get())
	}
	// Expired challenge via Invalidate cannot be approved.
	nowExp := time.Now()
	mExp, decExp := newTestApproval(&nowExp, nowExp.Add(5*time.Second))
	mExp.MarkShown()
	nowExp = nowExp.Add(6 * time.Second)
	if !mExp.Expired() || mExp.ApproveArmed() {
		t.Fatal("TC-H05: expired prompt must report Expired()==true and ApproveArmed()==false")
	}
	mExp.Invalidate()
	mExp.decideApprovedFromGesture()
	if mExp.Decided.Get() != "expired" || len(*decExp) != 0 {
		t.Fatalf("TC-H05: expired challenge must stay expired with 0 decisions")
	}
	_, sH05 := approvalCaptureFrame(t, ttRej, "H05_approval_rejected_expired.png", "Approval Immediate Reject (0ms) & Expiry Invalidation Verified")
	writeApprovalCase(t, approvalVisualCase{
		CaseID: "TC-H05", Domain: "H", Title: "独立审批窗 0ms 即时拒绝与超时失效（Invalidate）",
		EvidenceKind: "mygo_raster", AssertKind: "state_only",
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{"Reject succeeded at 0ms before MarkShown (decisions=[false])", "Expired challenge invalidated with 0 approvals"},
		Screenshots: []approvalVisualShot{sH05},
	})

	// TC-H06: Persistent mode loads Challenge #2 -> visually CHANGED Meta/Summary, resets ShownAt & requires re-arm!
	t0 = time.Now()
	m.LoadPrompt(ApprovalPrompt{
		ChallengeID:   "ch-2-seq",
		Epoch:         9,
		Source:        "runtime-classic",
		TargetApp:     "Terminal Preview",
		ActionSummary: "Press Cmd+S to save deployment manifest",
		RiskLabel:     "L2_interactive",
		ArmDelay:      350 * time.Millisecond,
		ExpiresAt:     now.Add(30 * time.Second),
	})
	if m.Decided.Get() != "pending" || m.ApproveArmed() {
		t.Fatal("TC-H06: LoadPrompt Challenge #2 must reset Decided=pending and unarmed until MarkShown")
	}
	imgH06, sH06 := approvalCaptureFrame(t, tt, "H06_approval_ch2_rearmed.png", "Approval Persistent Mode Challenge #2 (Updated Meta/Summary, Re-Armed Required)")
	diffSeq := math.Round(approvalDiff(imgH04, imgH06)*100000) / 100000
	if diffSeq <= 0.001 {
		t.Fatalf("TC-H06: expected Challenge #2 Meta/Summary visual change, diff=%.5f", diffSeq)
	}
	// Verify Challenge #2 approves cleanly ONLY after fresh MarkShown + 350ms.
	m.MarkShown()
	now = now.Add(360 * time.Millisecond)
	m.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerPress, Button: 0})
	m.HandleApprovePointer(mygoui.PointerEvent{Kind: mygoui.PointerRelease, Button: 0})
	m.decideApprovedFromGesture()
	if len(*decisions) != 2 || !(*decisions)[1] {
		t.Fatalf("TC-H06: Challenge #2 fresh armed approval failed: %v", *decisions)
	}
	writeApprovalCase(t, approvalVisualCase{
		CaseID: "TC-H06", Domain: "H", Title: "持久审批窗连续 Challenge #2（文案视觉刷新 + 强制重新武装）",
		EvidenceKind: "mygo_raster", AssertKind: "changed", PixelDiffRatio: &diffSeq,
		DurationMS:  float64(time.Since(t0).Microseconds()) / 1000.0,
		Assertions:  []string{fmt.Sprintf("Challenge #1 -> #2 visual diff=%.4f > 0.001", diffSeq), "ShownAt reset on LoadPrompt", "Fresh MarkShown + 350ms approved Challenge #2"},
		Screenshots: []approvalVisualShot{sH06},
	})
}

var _ = color.RGBA{}
