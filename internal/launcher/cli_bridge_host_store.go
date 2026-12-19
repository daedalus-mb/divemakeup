//go:build mas || msstore

package launcher

import (
	"context"

	"github.com/web-casa/divemakeup/internal/ipc"
)

type cliBridgeHostState struct{}

func (o *Orchestrator) closeCLIBridge() {}

func (o *Orchestrator) handleCLIBridge(_ context.Context, _ []byte) (any, error) {
	return ipc.CLIBridgeResponse{
		SupportedOnBuild: false,
		ErrorText:        "CLI bridges are disabled in Store builds",
	}, nil
}
