//go:build windows

package ipc

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SIO_AF_UNIX_GETPEERPID retrieves the connecting peer process ID for Windows AF_UNIX sockets
// (Windows 10/11 afunix.h: _WSAIOR(IOC_VENDOR, 256) = 0x58000100).
const sioAFUnixGetPeerPID uint32 = 0x58000100

// InspectOSPeer extracts authoritative Windows peer credentials from an accepted AF_UNIX connection
// via WSAIoctl(SIO_AF_UNIX_GETPEERPID) + QueryFullProcessImageNameW (fail-closed if unavailable).
func InspectOSPeer(conn net.Conn) (PeerIdentity, error) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return PeerIdentity{}, ErrInvalidPeer
	}
	rc, err := uc.SyscallConn()
	if err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: syscall conn: %v", ErrInvalidPeer, err)
	}
	var peerPID uint32
	var bytesRet uint32
	var ioctlErr error
	if err := rc.Control(func(fd uintptr) {
		ioctlErr = windows.WSAIoctl(
			windows.Handle(fd),
			sioAFUnixGetPeerPID,
			nil,
			0,
			(*byte)(unsafe.Pointer(&peerPID)),
			uint32(unsafe.Sizeof(peerPID)),
			&bytesRet,
			nil,
			0,
		)
	}); err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: control: %v", ErrInvalidPeer, err)
	}
	if ioctlErr != nil || peerPID == 0 {
		return PeerIdentity{}, fmt.Errorf("%w: SIO_AF_UNIX_GETPEERPID failed: %v", ErrInvalidPeer, ioctlErr)
	}
	hProc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, peerPID)
	if err != nil {
		return PeerIdentity{}, fmt.Errorf("%w: OpenProcess pid %d: %v", ErrInvalidPeer, peerPID, err)
	}
	defer func() { _ = windows.CloseHandle(hProc) }()

	// Verify same Windows user SID as broker process (fail-closed against cross-user connections).
	if err := verifySameProcessUser(hProc); err != nil {
		return PeerIdentity{}, err
	}

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(hProc, 0, &buf[0], &size); err != nil || size == 0 {
		return PeerIdentity{}, fmt.Errorf("%w: QueryFullProcessImageName pid %d: %v", ErrInvalidPeer, peerPID, err)
	}
	exePath := windows.UTF16ToString(buf[:size])
	if resolved, rErr := filepath.EvalSymlinks(exePath); rErr == nil && resolved != "" {
		exePath = resolved
	}
	return PeerIdentity{
		PID:        int(peerPID),
		BinaryPath: exePath,
	}, nil
}

func verifySameProcessUser(peerProc windows.Handle) error {
	var selfTok, peerTok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &selfTok); err != nil {
		return fmt.Errorf("%w: open self token: %v", ErrInvalidPeer, err)
	}
	defer func() { _ = selfTok.Close() }()
	if err := windows.OpenProcessToken(peerProc, windows.TOKEN_QUERY, &peerTok); err != nil {
		return fmt.Errorf("%w: open peer token: %v", ErrInvalidPeer, err)
	}
	defer func() { _ = peerTok.Close() }()

	selfUser, err := selfTok.GetTokenUser()
	if err != nil || selfUser == nil || selfUser.User.Sid == nil {
		return fmt.Errorf("%w: self token user: %v", ErrInvalidPeer, err)
	}
	peerUser, err := peerTok.GetTokenUser()
	if err != nil || peerUser == nil || peerUser.User.Sid == nil {
		return fmt.Errorf("%w: peer token user: %v", ErrInvalidPeer, err)
	}
	if !selfUser.User.Sid.Equals(peerUser.User.Sid) {
		return fmt.Errorf("%w: peer user SID differs from broker user SID", ErrPeerMismatch)
	}
	return nil
}

// CurrentPeerIdentity returns the authoritative PeerIdentity for the current Windows process.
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

// buildOwnerOnlyDACL builds a Protected DACL granting GENERIC_ALL solely to the current user's SID
// with container/object inheritance so child AF_UNIX sockets inherit owner-only access atomically.
func buildOwnerOnlyDACL() (*windows.ACL, error) {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &tok); err != nil {
		return nil, fmt.Errorf("ipc: open process token for ACL: %w", err)
	}
	defer func() { _ = tok.Close() }()
	tu, err := tok.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return nil, fmt.Errorf("ipc: query token user SID: %w", err)
	}
	ea := []windows.EXPLICIT_ACCESS{{
		AccessPermissions: windows.GENERIC_ALL,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(tu.User.Sid),
		},
	}}
	acl, err := windows.ACLFromEntries(ea, nil)
	if err != nil {
		return nil, fmt.Errorf("ipc: build owner-only DACL: %w", err)
	}
	return acl, nil
}

// hardenSocketDir applies a restrictive owner-only Protected DACL with inheritance to the private
// socket directory BEFORE net.Listen creates the AF_UNIX socket reparse point (Issue #16).
func hardenSocketDir(dir string) error {
	acl, err := buildOwnerOnlyDACL()
	if err != nil {
		return err
	}
	return applyOwnerOnlyDACLToDir(dir, acl)
}

func applyOwnerOnlyDACLToDir(dir string, acl *windows.ACL) error {
	if err := windows.SetNamedSecurityInfo(
		dir,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		acl,
		nil,
	); err != nil {
		return fmt.Errorf("ipc: apply owner-only DACL to %s: %w", dir, err)
	}
	return nil
}

const (
	// Win32 reparse tags used when verifying AF_UNIX sockets inside MSIX-virtualized %TEMP% (Issue #16).
	ioReparseTagAFUnix     uint32 = 0x80000023
	ioReparseTagWcifs      uint32 = 0x80000018
	ioReparseTagSymlink    uint32 = 0xA000000C
	ioReparseTagMountPoint uint32 = 0xA0000003
)

// isSafeAFUnixReparseFindData verifies FindFirstFile metadata for an AF_UNIX socket entry
// without opening a handle. Rejects directories, symlinks, mount points, non-reparse files,
// and any reparse tag other than IO_REPARSE_TAG_AF_UNIX or MSIX IO_REPARSE_TAG_WCIFS.
func isSafeAFUnixReparseFindData(attrs, reparseTag uint32) bool {
	if attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return false
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false
	}
	if reparseTag == ioReparseTagSymlink || reparseTag == ioReparseTagMountPoint {
		return false
	}
	return reparseTag == ioReparseTagAFUnix || reparseTag == ioReparseTagWcifs
}

// isRetriableAFUnixDACLError reports Win32 errors emitted when Windows denies direct handle-based
// DACL mutation on an IO_REPARSE_TAG_AF_UNIX socket inside restricted/virtualized %TEMP% (Issue #16).
func isRetriableAFUnixDACLError(err error) bool {
	return errors.Is(err, windows.ERROR_CANT_ACCESS_FILE) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}

func applyOwnerOnlyDACLToSocket(dir, sockPath string, acl *windows.ACL) error {
	// 1. Primary path: SetNamedSecurityInfo works on standard Windows 10/11 and CI runners.
	err := windows.SetNamedSecurityInfo(
		sockPath,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		acl,
		nil,
	)
	if err == nil {
		return nil
	}
	// Non-reparse-point errors (e.g. ERROR_ACCESS_DENIED) remain strictly fail-closed.
	if !isRetriableAFUnixDACLError(err) {
		return fmt.Errorf("ipc: apply owner-only DACL to %s: %w", sockPath, err)
	}

	// 2. Fallback for Windows 11 26xxx / restricted %TEMP% where SetNamedSecurityInfo returns
	// ERROR_CANT_ACCESS_FILE (1920) or ERROR_SHARING_VIOLATION (32) on IO_REPARSE_TAG_AF_UNIX (Issue #16).
	if p16, pErr := windows.UTF16PtrFromString(sockPath); pErr == nil {
		h, cErr := windows.CreateFile(
			p16,
			windows.WRITE_DAC,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_FLAG_OPEN_REPARSE_POINT,
			0,
		)
		if cErr == nil {
			defer func() { _ = windows.CloseHandle(h) }()
			if sErr := windows.SetSecurityInfo(
				h,
				windows.SE_FILE_OBJECT,
				windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
				nil,
				nil,
				acl,
				nil,
			); sErr == nil {
				return nil
			}
		}
	}

	// 3. Final bounded tolerance: parent directory already holds a verified owner-only
	// PROTECTED_DACL with SUB_CONTAINERS_AND_OBJECTS_INHERIT (applied BEFORE net.Listen).
	// Permit only if sockPath is strictly inside dir and verified to be an actual non-symlink socket.
	if strings.EqualFold(filepath.Clean(filepath.Dir(sockPath)), filepath.Clean(dir)) {
		fi, statErr := os.Lstat(sockPath)
		if statErr == nil && fi.Mode()&os.ModeSymlink == 0 && fi.Mode()&os.ModeSocket != 0 {
			return nil
		}
		// Inside MSIX-virtualized %LOCALAPPDATA%\Temp (Wcifs), os.Lstat can fail with
		// ERROR_CANT_ACCESS_FILE (1920) or omit os.ModeSocket because Wcifs wraps the reparse tag.
		// Fall back to handle-free FindFirstFile metadata inspection (never for wildcards or confirmed symlinks).
		if (statErr != nil || fi.Mode()&os.ModeSymlink == 0) && !strings.ContainsAny(sockPath, "*?") {
			if p16, pErr := windows.UTF16PtrFromString(sockPath); pErr == nil {
				var fd windows.Win32finddata
				if hFind, fErr := windows.FindFirstFile(p16, &fd); fErr == nil {
					_ = windows.FindClose(hFind)
					if isSafeAFUnixReparseFindData(fd.FileAttributes, fd.Reserved0) {
						return nil
					}
				}
			}
		}
	}
	return fmt.Errorf("ipc: apply owner-only DACL to %s: %w", sockPath, err)
}

// hardenSocketPermissions applies a restrictive owner-only DACL (Protected DACL granting GENERIC_ALL
// solely to the current user's SID) on both the socket directory and AF_UNIX socket file (ZCode J1, Issue #16).
func hardenSocketPermissions(dir, sockPath string) error {
	acl, err := buildOwnerOnlyDACL()
	if err != nil {
		return err
	}
	if err := applyOwnerOnlyDACLToDir(dir, acl); err != nil {
		return err
	}
	return applyOwnerOnlyDACLToSocket(dir, sockPath, acl)
}
