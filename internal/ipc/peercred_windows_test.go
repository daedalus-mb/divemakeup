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

func TestIsSafeAFUnixReparseFindData(t *testing.T) {
	tests := []struct {
		name  string
		attrs uint32
		tag   uint32
		want  bool
	}{
		{"af_unix_reparse", windows.FILE_ATTRIBUTE_REPARSE_POINT, ioReparseTagAFUnix, true},
		{"wcifs_msix_reparse", windows.FILE_ATTRIBUTE_REPARSE_POINT | windows.FILE_ATTRIBUTE_ARCHIVE, ioReparseTagWcifs, true},
		{"symlink_rejected", windows.FILE_ATTRIBUTE_REPARSE_POINT, ioReparseTagSymlink, false},
		{"mount_point_rejected", windows.FILE_ATTRIBUTE_REPARSE_POINT, ioReparseTagMountPoint, false},
		{"directory_rejected", windows.FILE_ATTRIBUTE_DIRECTORY | windows.FILE_ATTRIBUTE_REPARSE_POINT, ioReparseTagAFUnix, false},
		{"missing_reparse_attr", windows.FILE_ATTRIBUTE_NORMAL, ioReparseTagAFUnix, false},
		{"unknown_reparse_tag", windows.FILE_ATTRIBUTE_REPARSE_POINT, 0x80000099, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isSafeAFUnixReparseFindData(tc.attrs, tc.tag); got != tc.want {
				t.Fatalf("isSafeAFUnixReparseFindData(0x%x, 0x%x) = %v, want %v", tc.attrs, tc.tag, got, tc.want)
			}
		})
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
