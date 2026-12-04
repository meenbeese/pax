package format

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

// Tar reads and writes tar archives, optionally compressed.
type Tar struct {
	pax.NopFormat
}

// Type returns "tar".
func (Tar) Type() string { return "tar" }

// Options returns no format-specific options.
func (Tar) Options() []flags.Option { return nil }

// Input extracts a tarball into the package.
func (Tar) Input(p *pax.Package, path string) error {
	if !p.Attrs.Bool("name_given") {
		base := filepath.Base(path)
		p.Name = strings.SplitN(base, ".", 2)[0]
	}

	file, err := os.Open(path)
	if err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot read tar archive '%s': %v", path, err)}
	}
	defer file.Close()

	compression, reader := sniffCompression(file)
	if compression == "none" {
		if fromPath := compressionFromPath(path); fromPath != "none" {
			compression = fromPath
		}
	}
	stream, err := compressionReader(compression, reader)
	if err != nil {
		return err
	}
	if closer, ok := stream.(io.Closer); ok {
		defer closer.Close()
	}

	build, err := p.BuildPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(build, 0755); err != nil {
		return err
	}
	if err := extractTar(stream, build); err != nil {
		return err
	}

	source := build
	if chdir := p.Attrs.String("chdir"); chdir != "" {
		source = filepath.Join(build, strings.TrimLeft(filepath.ToSlash(chdir), "/"))
	}
	dest, err := stagingDestination(p, "/")
	if err != nil {
		return err
	}
	return cloneContents(p, source, dest, true)
}

// Output writes the package as a tar archive. The filename selects
// compression: .tar, .tar.gz/.tgz, .tar.bz2, .tar.xz, or .tar.zst.
func (Tar) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	if err := p.WriteScripts(); err != nil {
		return err
	}
	root, err := p.StagingPath()
	if err != nil {
		return err
	}

	file, err := os.Create(path)
	if err != nil {
		return err
	}
	compression := compressionFromPath(path)
	writer, err := compressionWriter(compression, -1, file)
	if err != nil {
		file.Close()
		os.Remove(path)
		return err
	}

	err = writeTar(root, writer, sourceDateEpoch(p))
	closeErr := writer.Close()
	if err == nil {
		err = closeErr
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func tarReader(reader io.Reader) *tar.Reader {
	return tar.NewReader(reader)
}

func extractTar(reader io.Reader, root string) error {
	tr := tar.NewReader(reader)
	var directories []struct {
		path string
		hdr  *tar.Header
	}

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar archive: %w", err)
		}

		if hdr.Name == "" {
			continue
		}
		target, err := safeJoin(root, hdr.Name)
		if err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, os.FileMode(hdr.Mode)&os.ModePerm); err != nil {
				return err
			}
			copied := *hdr
			directories = append(directories, struct {
				path string
				hdr  *tar.Header
			}{target, &copied})
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.FileMode(hdr.Mode)&os.ModePerm)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
			applyTarMetadata(target, hdr)
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		case tar.TypeLink:
			linkTarget, err := safeJoin(root, hdr.Linkname)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Link(linkTarget, target); err != nil {
				return err
			}
		case tar.TypeFifo:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			if err := makeFIFO(target, os.FileMode(hdr.Mode)); err != nil {
				return err
			}
		case tar.TypeChar, tar.TypeBlock:
			// Device nodes cannot be created without privileges.
			continue
		case tar.TypeXGlobalHeader:
			continue
		default:
			continue
		}
	}

	for i := len(directories) - 1; i >= 0; i-- {
		applyTarMetadata(directories[i].path, directories[i].hdr)
	}
	return nil
}

func applyTarMetadata(path string, hdr *tar.Header) {
	mode := os.FileMode(hdr.Mode) & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	_ = os.Chmod(path, mode)
	if !hdr.ModTime.IsZero() {
		_ = os.Chtimes(path, hdr.ModTime, hdr.ModTime)
	}
	if hdr.Uid >= 0 || hdr.Gid >= 0 {
		_ = os.Chown(path, hdr.Uid, hdr.Gid)
	}
}

// tarOwner overrides archive entry ownership, like tar's --owner and --group
// options. A nil owner preserves the on-disk values.
type tarOwner struct {
	UID   int
	GID   int
	UName string
	GName string
}

func writeTar(root string, out io.Writer, mtime time.Time) error {
	return writeTarArchive(root, out, mtime, nil)
}

// writeTarArchive writes root as a tar stream. When owner is non-nil it
// replaces the on-disk ownership for every entry.
func writeTarArchive(root string, out io.Writer, mtime time.Time, owner *tarOwner) error {
	tw := tar.NewWriter(out)
	defer tw.Close()

	applyOwner := func(hdr *tar.Header) {
		if owner == nil {
			return
		}
		hdr.Uid = owner.UID
		hdr.Gid = owner.GID
		hdr.Uname = owner.UName
		hdr.Gname = owner.GName
	}

	rootInfo, err := os.Lstat(root)
	if err != nil {
		return err
	}
	rootHeader, err := tar.FileInfoHeader(rootInfo, "")
	if err != nil {
		return err
	}
	rootHeader.Name = "."
	applyOwner(rootHeader)
	if !mtime.IsZero() {
		rootHeader.ModTime = mtime
	}
	if err := tw.WriteHeader(rootHeader); err != nil {
		return err
	}

	return walkEntries(root, func(path string, entry os.DirEntry, info os.FileInfo) error {
		rel, err := relativeSlash(root, path)
		if err != nil {
			return err
		}
		if info.IsDir() {
			rel += "/"
		}

		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}

		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			return err
		}
		hdr.Name = rel
		if fileUID, fileGID, ok := pax.Ownership(info); ok {
			hdr.Uid, hdr.Gid = fileUID, fileGID
		}
		applyOwner(hdr)
		if !mtime.IsZero() {
			hdr.ModTime = mtime
		}
		hdr.AccessTime = time.Time{}
		hdr.ChangeTime = time.Time{}

		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			if _, err := io.Copy(tw, file); err != nil {
				file.Close()
				return err
			}
			if err := file.Close(); err != nil {
				return err
			}
		}
		return nil
	})
}

func sourceDateEpoch(p *pax.Package) time.Time {
	raw := p.Attrs.String("source_date_epoch")
	if raw == "" {
		raw = p.Attrs.String("source_date_epoch_default")
	}
	if raw == "" {
		return time.Time{}
	}
	var seconds int64
	if _, err := fmt.Sscanf(raw, "%d", &seconds); err != nil {
		return time.Time{}
	}
	return time.Unix(seconds, 0)
}
