//go:build !windows && !mas && !msstore

package launcher

import (
	"fmt"
	"os"
	"syscall"
)

func verifyLocalSTTDirOwner(fi os.FileInfo) error {
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return errLocalSTTSymlinkBlocked
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%w: stat unavailable", errLocalSTTDiskIO)
	}
	if int(st.Uid) != os.Getuid() {
		return fmt.Errorf("%w: cache dir owned by unexpected uid", errLocalSTTSymlinkBlocked)
	}
	return nil
}

func verifySafeLocalSTTDir(_ string, fi os.FileInfo) error {
	if err := verifyLocalSTTDirOwner(fi); err != nil {
		return err
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%w: cache dir is group or world writable", errLocalSTTSymlinkBlocked)
	}
	return nil
}
