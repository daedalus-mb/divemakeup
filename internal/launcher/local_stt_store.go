//go:build mas || msstore

package launcher

import (
	"context"
	"errors"
	"log/slog"

	"github.com/web-casa/divemakeup/internal/ipc"
)

const localSTTStoreLicenseSummary = "sherpa-onnx v2.0.4 (Apache-2.0) / SenseVoice-Small int8 (FunASR Model License)"

// LocalSTTManager is disabled in Mac App Store and Microsoft Store builds to comply with
// store rules against downloading and executing external runtime binaries.
type LocalSTTManager struct{}

// NewLocalSTTManager returns a no-op store-build stub.
func NewLocalSTTManager(_ string, _ *ChildGuard, _ *slog.Logger) *LocalSTTManager {
	return &LocalSTTManager{}
}

// StatusPayload reports that managed local STT is unsupported on store builds.
func (m *LocalSTTManager) StatusPayload() ipc.LocalSTTStatusPayload {
	return ipc.LocalSTTStatusPayload{
		Supported:      false,
		LicenseSummary: localSTTStoreLicenseSummary,
	}
}

// StartDownload always fails closed on store builds.
func (m *LocalSTTManager) StartDownload(_ string) (ipc.LocalSTTStatusPayload, error) {
	return m.StatusPayload(), errors.New("local_stt_err:unsupported_store_build")
}

// CancelDownload is a no-op on store builds.
func (m *LocalSTTManager) CancelDownload() ipc.LocalSTTStatusPayload {
	return m.StatusPayload()
}

// Start always fails closed on store builds.
func (m *LocalSTTManager) Start(_ context.Context, _ string) (ipc.LocalSTTStatusPayload, error) {
	return m.StatusPayload(), errors.New("local_stt_err:unsupported_store_build")
}

// Stop is a no-op on store builds.
func (m *LocalSTTManager) Stop(_ context.Context) error {
	return nil
}

// Close is a no-op on store builds.
func (m *LocalSTTManager) Close(_ context.Context) error {
	return nil
}
