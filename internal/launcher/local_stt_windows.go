//go:build windows && !mas && !msstore

package launcher

import "os"

func verifyLocalSTTDirOwner(fi os.FileInfo) error {
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return errLocalSTTSymlinkBlocked
	}
	return nil
}

func verifySafeLocalSTTDir(_ string, fi os.FileInfo) error {
	return verifyLocalSTTDirOwner(fi)
}
