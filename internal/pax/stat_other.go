//go:build !unix

package pax

import (
	"errors"
	"os"
)

type fileIdentityResult struct {
	dev   uint64
	ino   uint64
	nlink uint64
}

func fileIdentity(os.FileInfo) fileIdentityResult {
	return fileIdentityResult{}
}

func makeFIFO(string, os.FileMode) error {
	return errors.New("named pipes are not supported on this platform")
}

func fileOwnership(os.FileInfo) (int, int, bool) {
	return 0, 0, false
}

// Ownership returns a file's numeric owner and group where the platform
// exposes them.
func Ownership(info os.FileInfo) (uid, gid int, ok bool) {
	return fileOwnership(info)
}
