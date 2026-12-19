//go:build mas || msstore

package main

import (
	"context"
	"errors"
	"testing"
)

func TestCLIBridgeStoreBuildDisabledFailClosed(t *testing.T) {
	if CLIBridgeSupportedOnBuild() {
		t.Fatal("expected CLIBridgeSupportedOnBuild() == false on Store builds")
	}
	if _, err := ExecutePlannerCLIBridge(context.Background(), "codex", "", "hello", false); !errors.Is(err, ErrCLIBridgeUnsupportedOnStore) {
		t.Fatalf("expected ErrCLIBridgeUnsupportedOnStore from ExecutePlannerCLIBridge, got %v", err)
	}
	if err := RunReadOnlyBridgeServer(context.Background(), "", "", 0, "", nil); !errors.Is(err, ErrCLIBridgeUnsupportedOnStore) {
		t.Fatalf("expected ErrCLIBridgeUnsupportedOnStore from RunReadOnlyBridgeServer, got %v", err)
	}
}
