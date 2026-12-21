//go:build !linux && !darwin && !windows

package ipc

import (
	"errors"
	"net"
	"os"
)

func InspectOSPeer(_ net.Conn) (PeerIdentity, error) {
	return PeerIdentity{}, errors.New("ipc: OS peer credential inspection unsupported on this platform")
}

func CurrentPeerIdentity() (PeerIdentity, error) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return PeerIdentity{}, errors.New("ipc: resolve current executable failed")
	}
	return PeerIdentity{PID: os.Getpid(), BinaryPath: exe}, nil
}

func hardenSocketDir(dir string) error {
	return os.Chmod(dir, 0o700)
}

func hardenSocketPermissions(dir, sockPath string) error {
	_ = hardenSocketDir(dir)
	return os.Chmod(sockPath, 0o600)
}
