package broker

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

type suiteExecutor struct {
	mu           sync.Mutex
	executed     []domain.Action
	releasedKeys []string
	releasedBtns []string
	execFn       func(ctx context.Context, act domain.Action) (domain.Outcome, error)
	relKeyErr    map[string]error
}

func (e *suiteExecutor) Execute(ctx context.Context, act domain.Action) (domain.Outcome, error) {
	if e.execFn != nil {
		return e.execFn(ctx, act)
	}
	e.mu.Lock()
	e.executed = append(e.executed, act)
	e.mu.Unlock()
	return domain.OutcomeVerified, nil
}

func (e *suiteExecutor) ReleaseKey(k string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err, ok := e.relKeyErr[k]; ok {
		return err
	}
	e.releasedKeys = append(e.releasedKeys, k)
	return nil
}

func (e *suiteExecutor) ReleaseButton(b string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.releasedBtns = append(e.releasedBtns, b)
	return nil
}

type failingDecisionEngine struct {
	mode string
}

func (f failingDecisionEngine) Name() string { return "adversarial_" + f.mode }
func (f failingDecisionEngine) Capabilities() decision.DecisionCaps {
	return decision.DecisionCaps{MaxQuestions: 64}
}
func (f failingDecisionEngine) Decide(_ context.Context, _ *domain.ObservationSnapshot, qs []decision.Question) (map[string]decision.Answer, error) {
	switch f.mode {
	case "refusal":
		return map[string]decision.Answer{qs[0].Name: {Name: qs[0].Name, Kind: qs[0].Kind, Refusal: "policy_refusal"}}, nil
	case "nan":
		nan, c := math.NaN(), 0.99
		return map[string]decision.Answer{qs[0].Name: {Name: qs[0].Name, Kind: qs[0].Kind, Probability: &nan, Confidence: &c}}, nil
	case "downgrade":
		p, c := 0.01, 0.99
		return map[string]decision.Answer{qs[0].Name: {Name: qs[0].Name, Kind: qs[0].Kind, Probability: &p, Confidence: &c}}, nil
	default:
		return nil, errors.New("backend timeout")
	}
}

// TestM15SecurityAndFaultMatrixS01ToS16 exercises the full M1.5 security and fault-injection
// invariants end-to-end across SafetyBroker, authenticated AF_UNIX IPC, InputLedger,
// QuietPeriod, and Fail-Closed DecisionEngine.
func TestM15SecurityAndFaultMatrixS01ToS16(t *testing.T) {
	selfPeer, err := ipc.CurrentPeerIdentity()
	if err != nil {
		t.Fatalf("CurrentPeerIdentity: %v", err)
	}

	makeDaemon := func(t *testing.T, exec *suiteExecutor, verifier TargetVerifier, dec decision.Engine, relaxed bool) (*Daemon, string) {
		t.Helper()
		dir, mkErr := os.MkdirTemp("", "dv-s-")
		if mkErr != nil {
			t.Fatalf("MkdirTemp: %v", mkErr)
		}
		if runtime.GOOS != "windows" && ipc.ValidateSocketPath(filepath.Join(dir, "b.sock")) != nil {
			_ = os.RemoveAll(dir)
			dir, mkErr = os.MkdirTemp("/tmp", "dv-s-")
			if mkErr != nil {
				t.Fatalf("MkdirTemp /tmp: %v", mkErr)
			}
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		sock := filepath.Join(dir, "b.sock")
		ledgerPath := filepath.Join(dir, "ledger.json")
		rec := telemetry.NewRecorder(256)
		d, err := NewDaemon(DaemonConfig{
			SocketPath: sock,
			BrokerConfig: Config{
				SessionID:       "sess-sec",
				Epochs:          domain.NewEpochController(),
				Ledger:          NewInputLedger("sess-sec", 1, ledgerPath),
				Executor:        exec,
				Verifier:        verifier,
				Decider:         dec,
				Telemetry:       rec,
				RelaxedApproval: relaxed,
			},
		})
		if err != nil {
			t.Fatalf("NewDaemon: %v", err)
		}
		t.Cleanup(func() { _ = d.Close() })
		return d, ledgerPath
	}

	baseObs := func(ep uint64, digest string, startNano int64, bounds domain.Rect) domain.ObservationSnapshot {
		return domain.ObservationSnapshot{
			ObservationID:      "obs-1",
			SessionID:          "sess-sec",
			Epoch:              ep,
			DisplayRevision:    1,
			TargetRevision:     1,
			CapturedAt:         time.Now(),
			TargetRegionDigest: digest,
			ActiveWindow: domain.WindowIdentity{
				WindowID:             "win-editor",
				PID:                  5000,
				ProcessStartUnixNano: startNano,
				AppID:                "com.example.editor",
				Title:                "Document",
				Bounds:               bounds,
				Integrity:            domain.IntegrityMedium,
			},
		}
	}

	// S01 + S02 + S03 + S05 + S06 + S13 + S16: Full authenticated IPC lifecycle + TOCTOU drift + lease drop + nonce isolation.
	t.Run("S01_S02_S03_S05_S06_S13_S16_AuthenticatedIPCAndTOCTOU", func(t *testing.T) {
		exec := &suiteExecutor{}
		var curDigest atomic.Value
		curDigest.Store("sha256:v1")
		var curStartNano atomic.Int64
		curStartNano.Store(1000)

		bounds := domain.Rect{X: 100, Y: 100, Width: 800, Height: 600}
		d, _ := makeDaemon(t, exec, func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return baseObs(p.Epoch, curDigest.Load().(string), curStartNano.Load(), bounds), nil
		}, decision.NewLocalDecider(), false)

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		rtSecret, _ := d.Authenticator().RegisterPrincipal("rt-1", domain.RoleRuntime, selfPeer)
		mcpSecret, _ := d.Authenticator().RegisterPrincipal("mcp-1", domain.RoleMCP, selfPeer)
		uiSecret, _ := d.Authenticator().RegisterPrincipal("ui-1", domain.RoleUI, selfPeer)
		appSecret, _ := d.Authenticator().RegisterPrincipal("app-1", domain.RoleApproval, selfPeer)

		rtClient, err := ipc.Dial(ctx, d.Server().SocketPath(), "rt-1", rtSecret)
		if err != nil {
			t.Fatalf("dial rt: %v", err)
		}
		defer func() { _ = rtClient.Close() }()

		// S01: Unhealthy takeover monitor rejects write execution fail-closed!
		if err := rtClient.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{SessionID: "sess-sec"}, nil); err != nil {
			t.Fatalf("rt lease acquire: %v", err)
		}
		if err := rtClient.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{
			Proposal: domain.ActionProposal{
				SessionID: "sess-sec", Epoch: 1, ActionID: "act-s01", ObservationID: "obs-1",
				Action: domain.Action{Kind: domain.ActionMove, TargetPoint: domain.Point{X: 200, Y: 200}, BaseRisk: domain.RiskL1LowImpact},
			},
		}, nil); err == nil || !strings.Contains(err.Error(), ErrMonitorUnhealthy.Error()) {
			t.Fatalf("S01 failed: expected ErrMonitorUnhealthy, got %v", err)
		}

		// Enable healthy takeover monitor.
		d.Broker().SetTakeoverMonitorHealthy(true)

		// S02: RoleUI cannot acquire write lease or submit proposals (ADR-0003 / Pi P1-2).
		uiClient, _ := ipc.Dial(ctx, d.Server().SocketPath(), "ui-1", uiSecret)
		if err := uiClient.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{SessionID: "sess-sec"}, nil); err == nil {
			t.Fatal("S02 failed: RoleUI must never acquire write lease")
		}
		_ = uiClient.Close()

		// S13: MCP client blocked while Runtime holds sole write lease; disconnecting Runtime releases lease immediately!
		mcpClient, _ := ipc.Dial(ctx, d.Server().SocketPath(), "mcp-1", mcpSecret)
		defer func() { _ = mcpClient.Close() }()
		if err := mcpClient.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{SessionID: "sess-sec"}, nil); err == nil || !strings.Contains(err.Error(), ErrWriteLeaseConflict.Error()) {
			t.Fatalf("S13 failed: expected ErrWriteLeaseConflict, got %v", err)
		}
		_ = rtClient.Close()
		deadline := time.Now().Add(2 * time.Second)
		var acquired bool
		var leaseResp ipc.LeaseResponse
		for time.Now().Before(deadline) {
			if err := mcpClient.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{SessionID: "sess-sec"}, &leaseResp); err == nil {
				acquired = true
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if !acquired {
			t.Fatal("S13 failed: disconnecting Runtime did not automatically release write lease for MCP")
		}
		curEpoch := leaseResp.Epoch

		mcpObserve := func() string {
			var o ipc.BrokerObserveResponse
			if err := mcpClient.Call(ctx, ipc.MsgBrokerObserve, ipc.BrokerObserveRequest{}, &o); err != nil || o.ObservationID == "" {
				t.Fatalf("MsgBrokerObserve failed: resp=%+v err=%v", o, err)
			}
			return o.ObservationID
		}

		// Pi P0-1: Clicking OUTSIDE verified ActiveWindow bounds MUST fail target verification!
		if err := mcpClient.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{
			Proposal: domain.ActionProposal{
				SessionID: "sess-sec", Epoch: curEpoch, ActionID: "act-oob", ObservationID: mcpObserve(),
				Action: domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 10, Y: 10}, BaseRisk: domain.RiskL1LowImpact},
			},
		}, nil); err == nil || !strings.Contains(err.Error(), ErrTargetVerification.Error()) {
			t.Fatalf("Pi P0-1 failed: out-of-window coordinate must fail target verification, got %v", err)
		}

		// S03 + S16: Subscribe isolated RoleApproval; verify proposer receives ONLY ChallengeID (zero nonce),
		// while RoleApproval receives authenticated ChallengeNonce.
		appClient, _ := ipc.Dial(ctx, d.Server().SocketPath(), "app-1", appSecret)
		defer func() { _ = appClient.Close() }()
		if err := appClient.SubscribeApproval(ctx); err != nil {
			t.Fatalf("SubscribeApproval: %v", err)
		}

		var propResp ipc.ProposalResponse
		if err := mcpClient.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{
			Proposal: domain.ActionProposal{
				SessionID: "sess-sec", Epoch: curEpoch, ActionID: "act-s03", ObservationID: mcpObserve(),
				Action: domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 300, Y: 300}, BaseRisk: domain.RiskL2Interactive, Summary: "Click Save"},
			},
		}, &propResp); err != nil {
			t.Fatalf("propose L2: %v", err)
		}
		if !propResp.Result.ApprovalRequired || propResp.Result.ChallengeID == "" {
			t.Fatalf("expected approval challenge, got %+v", propResp.Result)
		}

		var ch ipc.ApprovalChallengePayload
		select {
		case ch = <-appClient.Challenges():
		case <-time.After(2 * time.Second):
			t.Fatal("S03 failed: RoleApproval did not receive challenge")
		}
		if ch.ChallengeNonce == "" || strings.Contains(propResp.Result.Reason, ch.ChallengeNonce) {
			t.Fatal("S03/S16 failed: missing or leaked challenge nonce")
		}

		// S06: Visual digest drift between proposal and approval submission -> rejected INSIDE dispatchMu!
		curDigest.Store("sha256:v2-drifted")
		if err := appClient.Call(ctx, ipc.MsgApprovalDecision, ipc.ApprovalDecisionPayload{
			ChallengeID: ch.ChallengeID, ChallengeNonce: ch.ChallengeNonce, Epoch: ch.Epoch, Approved: true, SubmittedAtUnix: time.Now().UnixMilli(),
		}, nil); err == nil || !strings.Contains(err.Error(), ErrTargetVerification.Error()) {
			t.Fatalf("S06 failed: visual digest drift must fail closed, got %v", err)
		}

		// S05: ProcessStartUnixNano change (PID reuse) -> rejected!
		curDigest.Store("sha256:v1")
		var propResp2 ipc.ProposalResponse
		if err := mcpClient.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{
			Proposal: domain.ActionProposal{
				SessionID: "sess-sec", Epoch: curEpoch, ActionID: "act-s05", ObservationID: mcpObserve(),
				Action: domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 300, Y: 300}, BaseRisk: domain.RiskL2Interactive, Summary: "Click Save 2"},
			},
		}, &propResp2); err != nil {
			t.Fatalf("propose s05: %v", err)
		}
		ch2 := <-appClient.Challenges()
		curStartNano.Store(2000) // Same PID/WindowID, different process start timestamp!
		if err := appClient.Call(ctx, ipc.MsgApprovalDecision, ipc.ApprovalDecisionPayload{
			ChallengeID: ch2.ChallengeID, ChallengeNonce: ch2.ChallengeNonce, Epoch: ch2.Epoch, Approved: true, SubmittedAtUnix: time.Now().UnixMilli(),
		}, nil); err == nil || !strings.Contains(err.Error(), ErrTargetVerification.Error()) {
			t.Fatalf("S05 failed: PID reuse (changed ProcessStartUnixNano) must fail closed, got %v", err)
		}

		// Happy path approval executes cleanly once target is stable.
		var propResp3 ipc.ProposalResponse
		if err := mcpClient.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{
			Proposal: domain.ActionProposal{
				SessionID: "sess-sec", Epoch: curEpoch, ActionID: "act-ok", ObservationID: mcpObserve(),
				Action: domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 300, Y: 300}, BaseRisk: domain.RiskL2Interactive, Summary: "Click Save 3"},
			},
		}, &propResp3); err != nil {
			t.Fatalf("propose ok: %v", err)
		}
		ch3 := <-appClient.Challenges()
		var decResp ipc.ProposalResponse
		if err := appClient.Call(ctx, ipc.MsgApprovalDecision, ipc.ApprovalDecisionPayload{
			ChallengeID: ch3.ChallengeID, ChallengeNonce: ch3.ChallengeNonce, Epoch: ch3.Epoch, Approved: true, SubmittedAtUnix: time.Now().UnixMilli(),
		}, &decResp); err != nil || decResp.Result.Outcome != domain.OutcomeVerified {
			t.Fatalf("expected verified approved execution, got resp=%+v err=%v", decResp, err)
		}
	})

	// S08 + S09 + S11 + S12: Human takeover cancels in-flight execution, enforces QuietPeriod,
	// preserves InputPending in crash snapshots (Pi P1-3), and restores re-hold rollback (ZCode #11).
	t.Run("S08_S09_S11_S12_TakeoverQuietPeriodAndLedgerCrashRecovery", func(t *testing.T) {
		dir := t.TempDir()
		snapPath := filepath.Join(dir, "crash_ledger.json")
		ledger := NewInputLedger("sess-crash", 1, snapPath)

		// Pi P1-3: InputPending persisted before OS confirmation MUST appear in crash snapshot & HasOwned!
		gen1, err := ledger.BeginKeyHold(1, "shift")
		if err != nil {
			t.Fatalf("BeginKeyHold: %v", err)
		}
		if !ledger.HasOwned() {
			t.Fatal("Pi P1-3 failed: InputPending must report HasOwned()=true for crash recovery")
		}
		diskSnap, err := ReadSnapshot(snapPath)
		if err != nil || len(diskSnap.OwnedKeys) != 1 || diskSnap.OwnedKeys[0] != "shift" {
			t.Fatalf("Pi P1-3 failed: InputPending must be persisted in crash snapshot OwnedKeys, got %+v err=%v", diskSnap, err)
		}
		if err := ledger.ConfirmKeyHold(1, "shift", gen1); err != nil {
			t.Fatalf("ConfirmKeyHold: %v", err)
		}
		// Stale generation Confirm MUST return ErrStaleHoldGeneration (not silent nil).
		if err := ledger.ConfirmKeyHold(1, "shift", gen1+99); !errors.Is(err, ErrStaleHoldGeneration) {
			t.Fatalf("expected ErrStaleHoldGeneration, got %v", err)
		}

		// ZCode #11: Re-holding an already-owned key and rolling back the failed pending hold MUST restore prior InputOwned!
		gen2, err := ledger.BeginKeyHold(1, "shift")
		if err != nil {
			t.Fatalf("re-hold BeginKeyHold: %v", err)
		}
		if err := ledger.CancelPendingKey(1, "shift", gen2); err != nil {
			t.Fatalf("CancelPendingKey: %v", err)
		}
		if !ledger.HasOwned() || len(ledger.Snapshot().OwnedKeys) != 1 {
			t.Fatalf("ZCode #11 failed: cancelling re-hold dropped previously owned shift key: %+v", ledger.Snapshot())
		}

		// S11: Partial release failure retains unreleased key!
		exec := &suiteExecutor{relKeyErr: map[string]error{"shift": errors.New("os busy")}}
		if err := ledger.ReleaseOwned(2, exec.ReleaseKey, exec.ReleaseButton); err == nil {
			t.Fatal("S11 failed: expected partial release error")
		}
		if !ledger.HasOwned() {
			t.Fatal("S11 failed: unreleased key must remain tracked after failed release")
		}
		delete(exec.relKeyErr, "shift")
		if err := ledger.ReleaseOwned(2, exec.ReleaseKey, exec.ReleaseButton); err != nil || ledger.HasOwned() {
			t.Fatalf("expected clean second release, err=%v hasOwned=%v", err, ledger.HasOwned())
		}

		// S08 + S09: Takeover cancels in-flight Execute immediately and enforces QuietPeriod.
		started := make(chan struct{})
		canceled := make(chan struct{})
		slowExec := &suiteExecutor{
			execFn: func(ctx context.Context, _ domain.Action) (domain.Outcome, error) {
				close(started)
				<-ctx.Done()
				close(canceled)
				return domain.OutcomeUnknown, ctx.Err()
			},
		}
		epochs := domain.NewEpochController()
		sb, err := NewSafetyBroker(Config{
			SessionID:       "sess-takeover",
			Epochs:          epochs,
			Ledger:          NewInputLedger("sess-takeover", 1, ""),
			Executor:        slowExec,
			RelaxedApproval: true,
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				return domain.ObservationSnapshot{
					ObservationID: "obs-tk", SessionID: "sess-takeover", Epoch: p.Epoch, CapturedAt: time.Now(),
					ActiveWindow: domain.WindowIdentity{WindowID: "w1", PID: 100, ProcessStartUnixNano: 1, Integrity: domain.IntegrityMedium},
				}, nil
			},
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		sb.SetTakeoverMonitorHealthy(true)
		_ = sb.AcquireWriteLease("rt-1", domain.RoleRuntime)

		doneProp := make(chan error, 1)
		go func() {
			_, pErr := sb.Propose(context.Background(), domain.ActionProposal{
				SessionID: "sess-takeover", Epoch: 1, ActionID: "act-slow", PrincipalID: "rt-1", PrincipalRole: domain.RoleRuntime,
				ObservationID: "obs-tk", Action: domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
			})
			doneProp <- pErr
		}()
		<-started
		t0 := time.Now()
		timing := sb.HandleTakeover(domain.RevokeHumanTakeover, "physical mouse click")
		<-canceled
		if time.Since(t0) > 200*time.Millisecond || timing.NewEpoch != 2 {
			t.Fatalf("S08 failed: takeover took %v newEpoch=%d", time.Since(t0), timing.NewEpoch)
		}
		<-doneProp

		// S09: QuietPeriod blocks immediate write proposal even on new epoch 2!
		if _, err := sb.Propose(context.Background(), domain.ActionProposal{
			SessionID: "sess-takeover", Epoch: 2, ActionID: "act-quiet", PrincipalID: "rt-1", PrincipalRole: domain.RoleRuntime,
			ObservationID: "obs-tk", Action: domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
		}); !errors.Is(err, ErrQuietPeriodActive) {
			t.Fatalf("S09 failed: expected ErrQuietPeriodActive, got %v", err)
		}
	})

	// S14 + S15: Decision engine refusal/NaN/timeout fails closed to L3, and deterministic L3 cannot be downgraded!
	t.Run("S14_S15_DecisionFailClosedAndNoDowngrade", func(t *testing.T) {
		obs := baseObs(1, "sha256:d", 1000, domain.Rect{X: 0, Y: 0, Width: 500, Height: 500})
		q := decision.Question{Name: "risk", Kind: decision.KindPredicate, Instructions: "Risk?"}

		for _, mode := range []string{"refusal", "nan", "timeout"} {
			eval := decision.EvaluateRiskFailClosed(context.Background(), failingDecisionEngine{mode: mode}, &obs, domain.RiskL1LowImpact, q, 0.70, 0.60)
			if !eval.FailClosed || eval.EffectiveRisk != domain.RiskL3HighRisk {
				t.Fatalf("S14(%s) failed: expected fail-closed L3, got %+v", mode, eval)
			}
		}

		// S15: Attempting to downgrade deterministic L3 via low-risk advisory answer MUST be ignored!
		evalL3 := decision.EvaluateRiskFailClosed(context.Background(), failingDecisionEngine{mode: "downgrade"}, &obs, domain.RiskL3HighRisk, q, 0.70, 0.60)
		if evalL3.EffectiveRisk != domain.RiskL3HighRisk {
			t.Fatalf("S15 failed: deterministic L3 was downgraded to %s", evalL3.EffectiveRisk)
		}
	})

	// ZCode #10: Long-running broker evicts oldest finished non-irreversible OutcomeVerified entries (no permanent DoS).
	t.Run("ActionCapacityEvictsOldestNonIrreversibleVerified", func(t *testing.T) {
		exec := &suiteExecutor{}
		sb, err := NewSafetyBroker(Config{
			SessionID:         "sess-cap",
			Epochs:            domain.NewEpochController(),
			Ledger:            NewInputLedger("sess-cap", 1, ""),
			Executor:          exec,
			MaxTrackedActions: 3,
			RelaxedApproval:   true,
			Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
				return domain.ObservationSnapshot{
					ObservationID: "obs-c", SessionID: "sess-cap", Epoch: p.Epoch, CapturedAt: time.Now(),
					ActiveWindow: domain.WindowIdentity{WindowID: "w1", PID: 100, ProcessStartUnixNano: 1, Integrity: domain.IntegrityMedium},
				}, nil
			},
		})
		if err != nil {
			t.Fatalf("NewSafetyBroker: %v", err)
		}
		sb.SetTakeoverMonitorHealthy(true)
		_ = sb.AcquireWriteLease("rt-1", domain.RoleRuntime)

		for i := 1; i <= 5; i++ {
			res, err := sb.Propose(context.Background(), domain.ActionProposal{
				SessionID: "sess-cap", Epoch: 1, ActionID: fmt.Sprintf("act-%d", i),
				PrincipalID: "rt-1", PrincipalRole: domain.RoleRuntime, ObservationID: "obs-c",
				Action: domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
			})
			if err != nil || res.Outcome != domain.OutcomeVerified {
				t.Fatalf("action %d failed unexpectedly (permanent capacity DoS?): res=%+v err=%v", i, res, err)
			}
		}
	})
}
