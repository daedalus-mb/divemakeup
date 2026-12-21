//go:build darwin

package ipc

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

const (
	darwinSolLocal     = 0
	darwinLocalPeerPID = 0x002
)

var (
	darwinProcOnce    sync.Once
	darwinProcErr     error
	darwinProcPIDPath func(pid int32, buf unsafe.Pointer, bufSize uint32) int32
)

func initDarwinProcPIDPath() error {
	darwinProcOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			darwinProcErr = fmt.Errorf("dlopen libSystem: %w", err)
			return
		}
		sym, err := purego.Dlsym(lib, "proc_pidpath")
		if err != nil || sym == 0 {
			darwinProcErr = fmt.Errorf("dlsym proc_pidpath: %w", err)
			return
		}
		purego.RegisterFunc(&darwinProcPIDPath, sym)
	})
	return darwinProcErr
}

// InspectOSPeer extracts authoritative macOS peer credentials from an accepted AF_UNIX connection
// via LOCAL_PEERCRED (verifying same UID), LOCAL_PEERPID, and purego proc_pidpath (CGO_ENABLED=0).
func InspectOSPeer(conn net.Conn) (PeerIdentity, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return PeerIdentity{}, ErrInvalidPeer
	}
	if err := initDarwinProcPIDPath(); err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: %v", ErrInvalidPeer, err)
	}
	rc, err := uc.SyscallConn()
	if err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: syscall conn: %v", ErrInvalidPeer, err)
	}
	var peerPID int
	var xucred *unix.Xucred
	var pidErr, credErr error
	if err := rc.Control(func(fd uintptr) {
		peerPID, pidErr = unix.GetsockoptInt(int(fd), darwinSolLocal, darwinLocalPeerPID)
		xucred, credErr = unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
	}); err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: control: %v", ErrInvalidPeer, err)
	}
	if credErr != nil || xucred == nil {
		return PeerIdentity{}, fmt.Errorf("%w: LOCAL_PEERCRED failed: %v", ErrInvalidPeer, credErr)
	}
	if int(xucred.Uid) != os.Geteuid() {
		return PeerIdentity{}, fmt.Errorf("%w: peer uid %d does not match broker euid %d", ErrPeerMismatch, xucred.Uid, os.Geteuid())
	}
	if pidErr != nil || peerPID <= 0 {
		return PeerIdentity{}, fmt.Errorf("%w: LOCAL_PEERPID failed: %v", ErrInvalidPeer, pidErr)
	}
	var buf [4096]byte
	n := darwinProcPIDPath(int32(peerPID), unsafe.Pointer(&buf[0]), uint32(len(buf)))
	if n <= 0 || int(n) > len(buf) {
		return PeerIdentity{}, fmt.Errorf("%w: proc_pidpath failed for pid %d", ErrInvalidPeer, peerPID)
	}
	exePath := string(buf[:n])
	if resolved, rErr := filepath.EvalSymlinks(exePath); rErr == nil && resolved != "" {
		exePath = resolved
	}
	return PeerIdentity{
		PID:        peerPID,
		BinaryPath: exePath,
	}, nil
}

// CurrentPeerIdentity returns the authoritative PeerIdentity for the current macOS process.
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
