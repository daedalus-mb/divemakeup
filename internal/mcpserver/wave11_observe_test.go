package mcpserver_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/web-casa/divemakeup/internal/broker"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/mcpserver"
)

type progressExec struct {
	out  domain.Outcome
	prog broker.ExecProgress
	err  error
}

func (e *progressExec) Execute(ctx context.Context, act domain.Action) (domain.Outcome, error) {
	out, _, err := e.ExecuteWithProgress(ctx, act)
	return out, err
}

func (e *progressExec) ExecuteWithProgress(_ context.Context, _ domain.Action) (domain.Outcome, broker.ExecProgress, error) {
	if e.out != 0 {
		return e.out, e.prog, e.err
	}
	return domain.OutcomeSubmitted, e.prog, e.err
}

func (e *progressExec) ReleaseKey(string) error    { return nil }
func (e *progressExec) ReleaseButton(string) error { return nil }

func TestWave11MCPObserveInlineAndSingleUseRejection(t *testing.T) {
	exec := &progressExec{out: domain.OutcomeSubmitted}
	daemon, _, session, _, cleanup := setupBrokerAndMCP(t, exec)
	defer cleanup()
	if err := daemon.Broker().SetApprovalTier(broker.ApprovalTierFullAuto); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	leaseRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "divemakeup_acquire_lease", Arguments: map[string]any{}})
	if err != nil || leaseRes.IsError {
		t.Fatalf("acquire lease failed: %v", err)
	}
	var lease ipc.LeaseResponse
	rawLease, _ := json.Marshal(leaseRes.StructuredContent)
	_ = json.Unmarshal(rawLease, &lease)

	// 1. Unknown observation_id rejected fail-closed.
	badRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "divemakeup_propose_action",
		Arguments: map[string]any{
			"action_id":      "mcp-no-obs",
			"session_id":     lease.SessionID,
			"epoch":          lease.Epoch,
			"observation_id": "obs-never-issued",
			"kind":           "move",
			"x":              50,
			"y":              50,
		},
	})
	if err == nil && !badRes.IsError {
		t.Fatal("expected unknown observation_id to fail closed")
	}

	// 2. Call divemakeup_observe, then propose with observe:true to receive NextObservation inline!
	obsRes, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "divemakeup_observe", Arguments: map[string]any{}})
	if err != nil || obsRes.IsError {
		t.Fatalf("divemakeup_observe failed: %v", err)
	}
	var obsOut ipc.BrokerObserveResponse
	rawObs, _ := json.Marshal(obsRes.StructuredContent)
	if err := json.Unmarshal(rawObs, &obsOut); err != nil || obsOut.ObservationID == "" {
		t.Fatalf("unexpected observe output: %+v", obsOut)
	}

	propRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "divemakeup_propose_action",
		Arguments: map[string]any{
			"action_id":      "mcp-inline-obs-1",
			"session_id":     lease.SessionID,
			"epoch":          lease.Epoch,
			"observation_id": obsOut.ObservationID,
			"kind":           "move",
			"x":              60,
			"y":              60,
			"observe":        true,
		},
	})
	if err != nil || propRes.IsError {
		t.Fatalf("propose with observe:true failed: res=%+v err=%v", propRes, err)
	}
	var propOut mcpserver.ProposeActionOutput
	rawProp, _ := json.Marshal(propRes.StructuredContent)
	if err := json.Unmarshal(rawProp, &propOut); err != nil {
		t.Fatalf("unmarshal ProposeActionOutput: %v", err)
	}
	if propOut.NextObservation == nil || propOut.NextObservation.ObservationID == "" || propOut.NextObservation.ObservationID == obsOut.ObservationID {
		t.Fatalf("expected fresh inline NextObservation, got %+v", propOut.NextObservation)
	}

	// 3. Replaying the already-consumed observation token MUST fail closed.
	replayRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "divemakeup_propose_action",
		Arguments: map[string]any{
			"action_id":      "mcp-replay-obs",
			"session_id":     lease.SessionID,
			"epoch":          lease.Epoch,
			"observation_id": obsOut.ObservationID,
			"kind":           "move",
			"x":              70,
			"y":              70,
		},
	})
	if err == nil && !replayRes.IsError {
		t.Fatal("expected replayed observation token to be rejected")
	}

	// 4. Reusing NextObservation from inline observe succeeds for the follow-up action!
	followRes, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "divemakeup_propose_action",
		Arguments: map[string]any{
			"action_id":      "mcp-follow-1",
			"session_id":     lease.SessionID,
			"epoch":          lease.Epoch,
			"observation_id": propOut.NextObservation.ObservationID,
			"kind":           "move",
			"x":              80,
			"y":              80,
		},
	})
	if err != nil || followRes.IsError {
		t.Fatalf("follow-up with NextObservation failed: res=%+v err=%v", followRes, err)
	}
}
