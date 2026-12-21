//go:build linux

package ipc

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// InspectOSPeer extracts authoritative OS peer credentials from an accepted AF_UNIX connection
// using Linux SO_PEERCRED and /proc/<pid>/exe, failing closed if the peer UID differs from ours.
func InspectOSPeer(conn net.Conn) (PeerIdentity, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return PeerIdentity{}, ErrInvalidPeer
	}
	rc, err := uc.SyscallConn()
	if err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: syscall conn: %v", ErrInvalidPeer, err)
	}
	var ucred *unix.Ucred
	var ctlErr error
	if err := rc.Control(func(fd uintptr) {
		ucred, ctlErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: control: %v", ErrInvalidPeer, err)
	}
	if ctlErr != nil || ucred == nil || ucred.Pid <= 0 {
		return PeerIdentity{}, fmt.Errorf("%w: SO_PEERCRED failed: %v", ErrInvalidPeer, ctlErr)
	}
	if int(ucred.Uid) != os.Geteuid() {
		return PeerIdentity{}, fmt.Errorf("%w: peer uid %d does not match broker euid %d", ErrPeerMismatch, ucred.Uid, os.Geteuid())
	}
	exePath, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", ucred.Pid))
	if err != nil || exePath == "" {
		return PeerIdentity{}, fmt.Errorf("%w: resolve peer exe: %v", ErrInvalidPeer, err)
	}
	if resolved, rErr := filepath.EvalSymlinks(exePath); rErr == nil && resolved != "" {
		exePath = resolved
	}
	return PeerIdentity{
		PID:        int(ucred.Pid),
		BinaryPath: exePath,
	}, nil
}

// CurrentPeerIdentity returns the authoritative PeerIdentity for the current process.
func CurrentPeerIdentity() (PeerIdentity, error) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return PeerIdentity{}, errors.New("ipc: resolve current executable failed")
	}
	if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil && resolved != "" {
		exe = resolved
	}
	return PeerIdentity{
		PID:        os.Getpid(),
		BinaryPath: exe,
	}, nil
}

func hardenSocketDir(dir string) error {
	return os.Chmod(dir, 0o700)
}

func hardenSocketPermissions(dir, sockPath string) error {
	if err := hardenSocketDir(dir); err != nil {
		return err
	}
	return os.Chmod(sockPath, 0o600)
}
