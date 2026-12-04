package pax

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
)

// linkKey identifies a file by device and inode so hardlinks can be preserved.
type linkKey struct {
	dev uint64
	ino uint64
}

// CopyEntry copies src to dst, following the same rules as the Ruby
// implementation: symlinks are copied as symlinks, directories are created,
// hardlinks are recreated when possible, and FIFOs/sockets are recreated.
//
// When preserve is true, permissions, timestamps, and ownership are copied
// where permitted.
func (p *Package) CopyEntry(src, dst string, preserve, removeDestination bool) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}

	if removeDestination {
		if err := os.RemoveAll(dst); err != nil {
			return err
		}
	}

	mode := info.Mode()
	identity := fileIdentity(info)
	isHardlink := mode.IsRegular() && identity.nlink > 1

	switch {
	case mode&os.ModeNamedPipe != 0:
		if err := makeFIFO(dst, mode); err != nil {
			return &NamedPipeCannotBeCopiedError{Path: src}
		}
	case mode&os.ModeSocket != 0:
		if err := copySocket(dst); err != nil {
			return err
		}
	case mode&os.ModeDevice != 0:
		return &UnsupportedSpecialFileError{Path: src, Mode: mode.String()}
	case mode.IsDir():
		if err := os.MkdirAll(dst, mode.Perm()); err != nil {
			return err
		}
	case mode&os.ModeSymlink != 0:
		if err := copySymlink(src, dst); err != nil {
			return err
		}
	case isHardlink:
		key := linkKey{dev: identity.dev, ino: identity.ino}
		if known, ok := p.copiedEntries()[key]; ok {
			_ = os.Remove(dst)
			if err := os.Link(known, dst); err != nil {
				// Fall back to a regular copy if linking fails (for example,
				// across filesystems).
				return copyFile(src, dst, mode)
			}
		} else {
			if err := copyFile(src, dst, mode); err != nil {
				return err
			}
			p.copiedEntries()[key] = dst
		}
	default:
		if err := copyFile(src, dst, mode); err != nil {
			return err
		}
	}

	if preserve {
		copyMetadata(info, dst)
	}

	return nil
}

func (p *Package) copiedEntries() map[linkKey]string {
	if p.copied == nil {
		p.copied = make(map[linkKey]string)
	}
	return p.copied
}

func copyFile(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func copySymlink(src, dst string) error {
	target, err := os.Readlink(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if _, err := os.Lstat(dst); err == nil {
		if err := os.Remove(dst); err != nil {
			return err
		}
	}
	return os.Symlink(target, dst)
}

func copySocket(dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if _, err := os.Lstat(dst); err == nil {
		if err := os.Remove(dst); err != nil {
			return err
		}
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: dst, Net: "unix"})
	if err != nil {
		return fmt.Errorf("create unix socket %s: %w", dst, err)
	}
	return listener.Close()
}

// copyMetadata copies permissions and timestamps, and attempts to preserve
// ownership. Ownership failures are ignored; pax may run without privileges.
func copyMetadata(info os.FileInfo, dst string) {
	if info.Mode()&os.ModeSymlink != 0 {
		return
	}

	if uid, gid, ok := fileOwnership(info); ok {
		_ = os.Chown(dst, uid, gid)
	}

	mode := info.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	_ = os.Chmod(dst, mode)

	mtime := info.ModTime()
	_ = os.Chtimes(dst, mtime, mtime)
}
