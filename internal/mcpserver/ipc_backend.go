package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ipc"
)

// IPCBackend implements Backend strictly over an authenticated local AF_UNIX ipc.Client.
type IPCBackend struct {
	client   *ipc.Client
	hbCancel context.CancelFunc
}

// NewIPCBackend wraps a dialed ipc.Client and starts periodic authenticated heartbeats
// so long-lived MCP stdio sessions remain healthy across broker idle read deadlines (Codex P1-1).
func NewIPCBackend(parentCtx context.Context, client *ipc.Client, heartbeatInterval time.Duration) (*IPCBackend, error) {
	if client == nil {
		return nil, errors.New("mcpserver: non-nil ipc.Client is required")
	}
	if heartbeatInterval <= 0 {
		heartbeatInterval = 5 * time.Second
	}
	hbCtx, hbCancel := context.WithCancel(parentCtx)
	client.StartHeartbeat(hbCtx, heartbeatInterval)
	return &IPCBackend{
		client:   client,
		hbCancel: hbCancel,
	}, nil
}

// Close stops heartbeats and closes the underlying IPC socket (immediately revoking any MCP write lease).
func (b *IPCBackend) Close() error {
	if b.hbCancel != nil {
		b.hbCancel()
	}
	if b.client != nil {
		return b.client.Close()
	}
	return nil
}

func (b *IPCBackend) Status(ctx context.Context) (ipc.BrokerStatusResponse, error) {
	var out ipc.BrokerStatusResponse
	if err := b.client.Call(ctx, ipc.MsgBrokerStatus, nil, &out); err != nil {
		return ipc.BrokerStatusResponse{}, err
	}
	return out, nil
}

func (b *IPCBackend) Observe(ctx context.Context, req ipc.BrokerObserveRequest) (ipc.BrokerObserveResponse, error) {
	var out ipc.BrokerObserveResponse
	if err := b.client.Call(ctx, ipc.MsgBrokerObserve, req, &out); err != nil {
		return ipc.BrokerObserveResponse{}, err
	}
	return out, nil
}

func (b *IPCBackend) AcquireLease(ctx context.Context, sessionID string) (ipc.LeaseResponse, error) {
	var out ipc.LeaseResponse
	if err := b.client.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{SessionID: sessionID}, &out); err != nil {
		return ipc.LeaseResponse{}, err
	}
	return out, nil
}

func (b *IPCBackend) ReleaseLease(ctx context.Context) (ipc.LeaseResponse, error) {
	var out ipc.LeaseResponse
	if err := b.client.Call(ctx, ipc.MsgLeaseRelease, nil, &out); err != nil {
		return ipc.LeaseResponse{}, err
	}
	return out, nil
}

func (b *IPCBackend) ProposeAction(ctx context.Context, proposal domain.ActionProposal) (domain.ActionResult, error) {
	var resp ipc.ProposalResponse
	if err := b.client.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{Proposal: proposal}, &resp); err != nil {
		return domain.ActionResult{}, err
	}
	return resp.Result, nil
}

func (b *IPCBackend) ListTasks(ctx context.Context, limit int) (ipc.TaskListResponse, error) {
	var resp ipc.TaskListResponse
	if err := b.client.Call(ctx, ipc.MsgTaskList, ipc.TaskListRequest{Limit: limit}, &resp); err != nil {
		return ipc.TaskListResponse{}, err
	}
	return resp, nil
}

func (b *IPCBackend) CreateTask(ctx context.Context, req ipc.TaskCreateRequest) (ipc.TaskSummary, error) {
	var resp ipc.TaskSummary
	if err := b.client.Call(ctx, ipc.MsgTaskCreate, req, &resp); err != nil {
		return ipc.TaskSummary{}, err
	}
	return resp, nil
}

func (b *IPCBackend) ReadVFS(ctx context.Context, path string) (ipc.VFSFileResponse, error) {
	var resp ipc.VFSFileResponse
	if err := b.client.Call(ctx, ipc.MsgVFSRead, ipc.VFSReadRequest{Path: path}, &resp); err != nil {
		return ipc.VFSFileResponse{}, err
	}
	return resp, nil
}

func (b *IPCBackend) PatchVFS(ctx context.Context, req ipc.VFSPatchRequest) (ipc.VFSFileResponse, error) {
	var resp ipc.VFSFileResponse
	if err := b.client.Call(ctx, ipc.MsgVFSPatch, req, &resp); err != nil {
		return ipc.VFSFileResponse{}, err
	}
	return resp, nil
}
