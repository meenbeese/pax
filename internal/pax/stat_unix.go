//go:build unix

package pax

import (
	"os"
	"path/filepath"
	"syscall"
)

type fileIdentityResult struct {
	dev   uint64
	ino   uint64
	nlink uint64
}

// fileIdentity returns the device, inode, and link count of a file.
func fileIdentity(info os.FileInfo) fileIdentityResult {
	var result fileIdentityResult
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		result.dev = uint64(st.Dev)
		result.ino = uint64(st.Ino)
		result.nlink = uint64(st.Nlink)
	}
	return result
}

func makeFIFO(path string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return syscall.Mkfifo(path, uint32(mode.Perm()))
}

func fileOwnership(info os.FileInfo) (int, int, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}

// Ownership returns a file's numeric owner and group where the platform
// exposes them.
func Ownership(info os.FileInfo) (uid, gid int, ok bool) {
	return fileOwnership(info)
}
