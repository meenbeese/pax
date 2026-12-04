//go:build unix

package format

import (
	"os"
	"path/filepath"
	"syscall"
)

func makeFIFO(path string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return syscall.Mkfifo(path, uint32(mode.Perm()))
}
