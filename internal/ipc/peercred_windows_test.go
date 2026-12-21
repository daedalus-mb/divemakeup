//go:build windows

package ipc

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestIsRetriableAFUnixDACLError(t *testing.T) {
	if !isRetriableAFUnixDACLError(windows.ERROR_CANT_ACCESS_FILE) {
		t.Fatal("expected ERROR_CANT_ACCESS_FILE to be retriable")
	}
	if !isRetriableAFUnixDACLError(windows.ERROR_SHARING_VIOLATION) {
		t.Fatal("expected ERROR_SHARING_VIOLATION to be retriable")
	}
	if isRetriableAFUnixDACLError(windows.ERROR_ACCESS_DENIED) {
		t.Fatal("expected ERROR_ACCESS_DENIED to fail closed")
	}
}

func TestHardenSocketDirAndPermissionsWindowsAFUnix(t *testing.T) {
	dir, err := os.MkdirTemp("", "dv-acl-*")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	if err := hardenSocketDir(dir); err != nil {
		t.Fatalf("hardenSocketDir failed: %v", err)
	}

	sockPath := filepath.Join(dir, "t.sock")
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("listen unix %s: %v", sockPath, err)
	}
	defer func() { _ = ln.Close() }()

	if err := hardenSocketPermissions(dir, sockPath); err != nil {
		t.Fatalf("hardenSocketPermissions on AF_UNIX socket failed: %v", err)
	}
}
