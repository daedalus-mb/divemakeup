package broker

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

type blockingExec struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (e *blockingExec) Execute(_ context.Context, _ domain.Action) (domain.Outcome, error) {
	e.once.Do(func() { close(e.started) })
	<-e.release
	return domain.OutcomeVerified, nil
}
func (e *blockingExec) ReleaseKey(string) error    { return nil }
func (e *blockingExec) ReleaseButton(string) error { return nil }

func TestQueryActionResultLifecycleAndIsolation(t *testing.T) {
	exec := &blockingExec{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	var mu sync.Mutex
	var lastPrompt ApprovalPrompt
	b, err := NewSafetyBroker(Config{
		SessionID: "sess-ar",
		Executor:  exec,
		Verifier: func(_ context.Context, p domain.ActionProposal) (domain.ObservationSnapshot, error) {
			return domain.ObservationSnapshot{
				ObservationID: "obs-ar",
				SessionID:     "sess-ar",
				Epoch:         p.Epoch,
				CapturedAt:    time.Now(),
				ActiveWindow: domain.WindowIdentity{
					WindowID:             "w1",
					AppID:                "com.example.app",
					PID:                  123,
					ProcessStartUnixNano: 1,
					Integrity:            domain.IntegrityMedium,
				},
			}, nil
		},
		ApprovalSink: func(p ApprovalPrompt) {
			mu.Lock()
			lastPrompt = p
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)

	rt1 := ipc.VerifiedPrincipal{PrincipalID: "rt-1", Role: domain.RoleRuntime, InstanceGen: 1}
	rt1Reconn := ipc.VerifiedPrincipal{PrincipalID: "rt-1", Role: domain.RoleRuntime, InstanceGen: 2}
	rt2 := ipc.VerifiedPrincipal{PrincipalID: "rt-2", Role: domain.RoleRuntime, InstanceGen: 3}
	ui := ipc.VerifiedPrincipal{PrincipalID: "ui-1", Role: domain.RoleUI, InstanceGen: 4}

	if err := b.AcquireWriteLeaseForPrincipal(rt1); err != nil {
		t.Fatalf("AcquireWriteLeaseForPrincipal: %v", err)
	}

	// Missing action returns State="unknown" cleanly.
	unk, err := b.QueryActionResult(rt1, "missing-act")
	if err != nil || unk.State != "unknown" {
		t.Fatalf("expected missing action state=unknown, got resp=%+v err=%v", unk, err)
	}

	// Reject empty caller, non-writer role, and empty actionID.
	if _, err := b.QueryActionResult(ipc.VerifiedPrincipal{}, "missing-act"); !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected empty caller rejected, got %v", err)
	}
	if _, err := b.QueryActionResult(ui, "missing-act"); !errors.Is(err, ipc.ErrForbiddenRole) {
		t.Fatalf("expected RoleUI rejected, got %v", err)
	}
	if _, err := b.QueryActionResult(rt1, "   "); !errors.Is(err, ErrMissingActionID) {
		t.Fatalf("expected empty actionID rejected, got %v", err)
	}

	// Propose L2 click -> requires approval -> State="pending", zero nonce exposure.
	prop := domain.ActionProposal{
		SessionID:     "sess-ar",
		Epoch:         b.CurrentEpoch(),
		ActionID:      "act-ar-1",
		ObservationID: "obs-ar",
		Action:        domain.Action{Kind: domain.ActionClick, BaseRisk: domain.RiskL2Interactive},
	}
	propRes, err := b.ProposeVerified(context.Background(), rt1, prop)
	if err != nil || !propRes.ApprovalRequired {
		t.Fatalf("expected approval required, got res=%+v err=%v", propRes, err)
	}
	pend, err := b.QueryActionResult(rt1, "act-ar-1")
	if err != nil || pend.State != "pending" || pend.Outcome != domain.OutcomeNotStarted {
		t.Fatalf("expected pending state, got resp=%+v err=%v", pend, err)
	}
	mu.Lock()
	prompt := lastPrompt
	mu.Unlock()
	rawJSON, _ := json.Marshal(pend)
	if prompt.ChallengeNonce != "" && strings.Contains(string(rawJSON), prompt.ChallengeNonce) {
		t.Fatal("QueryActionResult leaked ChallengeNonce")
	}

	// Cross-principal and mismatched InstanceGen MUST fail closed!
	if _, err := b.QueryActionResult(rt2, "act-ar-1"); !errors.Is(err, ErrUnknownActionID) {
		t.Fatalf("expected cross-principal query rejected, got %v", err)
	}
	if _, err := b.QueryActionResult(rt1Reconn, "act-ar-1"); !errors.Is(err, ErrNoWriteLease) {
		t.Fatalf("expected mismatched InstanceGen query rejected, got %v", err)
	}

	// Approve in background and observe State="dispatching" while executor blocks, then State="finished".
	doneCh := make(chan error, 1)
	go func() {
		_, subErr := b.SubmitApproval(context.Background(), ipc.VerifiedPrincipal{
			PrincipalID: "app-1",
			Role:        domain.RoleApproval,
		}, ApprovalSubmission{
			ChallengeID:    prompt.ChallengeID,
			ChallengeNonce: prompt.ChallengeNonce,
			Epoch:          prompt.Epoch,
			Approved:       true,
			SubmittedAt:    time.Now(),
		})
		doneCh <- subErr
	}()

	select {
	case <-exec.started:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for executor to start")
	}
	disp, err := b.QueryActionResult(rt1, "act-ar-1")
	if err != nil || disp.State != "dispatching" {
		t.Fatalf("expected dispatching state mid-execution, got resp=%+v err=%v", disp, err)
	}
	close(exec.release)
	if err := <-doneCh; err != nil {
		t.Fatalf("SubmitApproval: %v", err)
	}

	fin, err := b.QueryActionResult(rt1, "act-ar-1")
	if err != nil || fin.State != "finished" || fin.Outcome != domain.OutcomeVerified || fin.Epoch != prop.Epoch {
		t.Fatalf("expected finished OutcomeVerified, got resp=%+v err=%v", fin, err)
	}
}

func TestActionCapacityRetainsActiveLeaseFinishedRecordsOverInactive(t *testing.T) {
	exec := &fakeExecutor{}
	b, err := NewSafetyBroker(Config{
		SessionID:         "sess-ret",
		Executor:          exec,
		Verifier:          defaultVerifier(domain.ObservationSnapshot{}),
		RelaxedApproval:   true,
		MaxTrackedActions: 2,
	})
	if err != nil {
		t.Fatalf("NewSafetyBroker: %v", err)
	}
	b.SetTakeoverMonitorHealthy(true)

	// Lease gen 1 executes an action and disconnects.
	p1 := ipc.VerifiedPrincipal{PrincipalID: "rt-old", Role: domain.RoleRuntime, InstanceGen: 1}
	if err := b.AcquireWriteLeaseForPrincipal(p1); err != nil {
		t.Fatalf("acquire p1: %v", err)
	}
	if _, err := b.ProposeVerified(context.Background(), p1, domain.ActionProposal{
		SessionID: "sess-ret", Epoch: b.CurrentEpoch(), ActionID: "old-act", ObservationID: "obs-1",
		Action: domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
	}); err != nil {
		t.Fatalf("propose old-act: %v", err)
	}
	b.OnPrincipalInstanceDisconnect(p1.PrincipalID, p1.InstanceGen)

	// Lease gen 2 fills capacity with active-act-1 and active-act-2 -> old-act MUST be evicted first.
	p2 := ipc.VerifiedPrincipal{PrincipalID: "rt-new", Role: domain.RoleRuntime, InstanceGen: 2}
	if err := b.AcquireWriteLeaseForPrincipal(p2); err != nil {
		t.Fatalf("acquire p2: %v", err)
	}
	for _, id := range []string{"active-act-1", "active-act-2"} {
		if _, err := b.ProposeVerified(context.Background(), p2, domain.ActionProposal{
			SessionID: "sess-ret", Epoch: b.CurrentEpoch(), ActionID: id, ObservationID: "obs-1",
			Action: domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
		}); err != nil {
			t.Fatalf("propose %s: %v", id, err)
		}
	}

	got1, err := b.QueryActionResult(p2, "active-act-1")
	if err != nil || got1.State != "finished" || got1.Outcome != domain.OutcomeVerified {
		t.Fatalf("expected active-act-1 retained, got resp=%+v err=%v", got1, err)
	}
	got2, err := b.QueryActionResult(p2, "active-act-2")
	if err != nil || got2.State != "finished" || got2.Outcome != domain.OutcomeVerified {
		t.Fatalf("expected active-act-2 retained, got resp=%+v err=%v", got2, err)
	}
	gotOld, err := b.QueryActionResult(p1, "old-act")
	if err != nil || gotOld.State != "unknown" {
		t.Fatalf("expected inactive old-act evicted (state=unknown), got resp=%+v err=%v", gotOld, err)
	}
}

func TestDaemonMsgActionResultIPCEnforcement(t *testing.T) {
	dir, err := os.MkdirTemp("", "dv-brk-ar-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/bin"}
	sock := filepath.Join(dir, "b.sock")
	d, err := NewDaemon(DaemonConfig{
		SocketPath: sock,
		BrokerConfig: Config{
			SessionID:       "sess-ipc-ar",
			Executor:        &fakeExecutor{},
			Verifier:        defaultVerifier(domain.ObservationSnapshot{}),
			RelaxedApproval: true,
		},
		PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	defer func() { _ = d.Close() }()
	d.Broker().SetTakeoverMonitorHealthy(true)

	rtSecret, err := d.Authenticator().RegisterPrincipal("rt-ipc", domain.RoleRuntime, peer)
	if err != nil {
		t.Fatalf("register rt: %v", err)
	}
	uiSecret, err := d.Authenticator().RegisterPrincipal("ui-ipc", domain.RoleUI, peer)
	if err != nil {
		t.Fatalf("register ui: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rtCli, err := ipc.Dial(ctx, sock, "rt-ipc", rtSecret)
	if err != nil {
		t.Fatalf("dial rt: %v", err)
	}
	defer func() { _ = rtCli.Close() }()

	uiCli, err := ipc.Dial(ctx, sock, "ui-ipc", uiSecret)
	if err != nil {
		t.Fatalf("dial ui: %v", err)
	}
	defer func() { _ = uiCli.Close() }()

	// RoleUI calling MsgActionResult MUST be rejected.
	var dummy ipc.ActionResultResponse
	if err := uiCli.Call(ctx, ipc.MsgActionResult, ipc.ActionResultRequest{ActionID: "x"}, &dummy); err == nil || !strings.Contains(err.Error(), ipc.ErrForbiddenRole.Error()) {
		t.Fatalf("expected RoleUI denied MsgActionResult, got %v", err)
	}

	var lease ipc.LeaseResponse
	if err := rtCli.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{SessionID: "sess-ipc-ar"}, &lease); err != nil {
		t.Fatalf("lease acquire: %v", err)
	}
	var propResp ipc.ProposalResponse
	if err := rtCli.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{
		Proposal: domain.ActionProposal{
			SessionID:     "sess-ipc-ar",
			Epoch:         lease.Epoch,
			ActionID:      "ipc-act-1",
			ObservationID: "obs-1",
			Action:        domain.Action{Kind: domain.ActionMove, BaseRisk: domain.RiskL1LowImpact},
		},
	}, &propResp); err != nil {
		t.Fatalf("propose: %v", err)
	}

	// RoleRuntime queries its own action result cleanly over IPC.
	var ar ipc.ActionResultResponse
	if err := rtCli.Call(ctx, ipc.MsgActionResult, ipc.ActionResultRequest{ActionID: "ipc-act-1"}, &ar); err != nil {
		t.Fatalf("MsgActionResult: %v", err)
	}
	if ar.State != "finished" || ar.Outcome != domain.OutcomeVerified || ar.Epoch != lease.Epoch {
		t.Fatalf("unexpected ActionResultResponse: %+v", ar)
	}

	// Sanity check ticket secret is never included anywhere in response.
	raw, _ := json.Marshal(ar)
	if strings.Contains(string(raw), hex.EncodeToString(rtSecret)) {
		t.Fatal("secret leaked in ActionResultResponse")
	}
}
