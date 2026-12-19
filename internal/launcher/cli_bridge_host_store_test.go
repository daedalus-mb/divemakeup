//go:build mas || msstore

package launcher

import (
	"context"
	"testing"

	"github.com/web-casa/divemakeup/internal/ipc"
)

func TestOrchestratorCLIBridgeDisabledOnStoreBuild(t *testing.T) {
	o := &Orchestrator{}
	rawResp, err := o.handleCLIBridge(context.Background(), []byte(`{"action":"discover"}`))
	if err != nil {
		t.Fatalf("handleCLIBridge store stub returned unexpected error: %v", err)
	}
	resp, ok := rawResp.(ipc.CLIBridgeResponse)
	if !ok {
		t.Fatalf("expected ipc.CLIBridgeResponse, got %T", rawResp)
	}
	if resp.SupportedOnBuild || resp.ErrorText == "" {
		t.Fatalf("expected SupportedOnBuild=false and ErrorText on Store build, got %+v", resp)
	}
}
