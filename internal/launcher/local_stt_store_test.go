//go:build mas || msstore

package launcher

import (
	"context"
	"testing"
)

func TestLocalSTTStoreBuildDisabled(t *testing.T) {
	mgr := NewLocalSTTManager(t.TempDir(), nil, nil)
	defer func() { _ = mgr.Close(context.Background()) }()

	st := mgr.StatusPayload()
	if st.Supported {
		t.Fatal("expected Supported=false on store build")
	}
	if _, err := mgr.StartDownload("sensevoice-small-int8"); err == nil || err.Error() != "local_stt_err:unsupported_store_build" {
		t.Fatalf("expected unsupported_store_build on StartDownload, got %v", err)
	}
	if _, err := mgr.Start(context.Background(), "sensevoice-small-int8"); err == nil || err.Error() != "local_stt_err:unsupported_store_build" {
		t.Fatalf("expected unsupported_store_build on Start, got %v", err)
	}
	if err := mgr.Stop(context.Background()); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
}
