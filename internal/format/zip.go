package format

import (
	"archive/zip"
	"compress/flate"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

// Zip reads and writes zip archives.
type Zip struct {
	pax.NopFormat
}

// Type returns "zip".
func (Zip) Type() string { return "zip" }

// Options returns no format-specific options.
func (Zip) Options() []flags.Option { return nil }

// Input extracts a zip archive into the package.
func (Zip) Input(p *pax.Package, path string) error {
	if !p.Attrs.Bool("name_given") {
		p.Name = strings.TrimPrefix(filepath.Ext(path), ".")
	}

	reader, err := zip.OpenReader(path)
	if err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot read zip archive '%s': %v", path, err)}
	}
	defer reader.Close()

	build, err := p.BuildPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(build, 0755); err != nil {
		return err
	}

	for _, file := range reader.File {
		target, err := safeJoin(build, file.Name)
		if err != nil {
			return err
		}
		mode := file.Mode()

		switch {
		case strings.HasSuffix(file.Name, "/") || mode.IsDir():
			if err := os.MkdirAll(target, mode.Perm()); err != nil {
				return err
			}
			_ = os.Chtimes(target, file.Modified, file.Modified)
		case mode&os.ModeSymlink != 0:
			body, err := readZipFile(file)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(string(body), target); err != nil {
				return err
			}
		default:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			perm := mode.Perm()
			if perm == 0 {
				perm = 0644
			}
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
			if err != nil {
				return err
			}
			in, err := file.Open()
			if err != nil {
				out.Close()
				return err
			}
			if _, err := io.Copy(out, in); err != nil {
				in.Close()
				out.Close()
				return err
			}
			in.Close()
			if err := out.Close(); err != nil {
				return err
			}
			_ = os.Chtimes(target, file.Modified, file.Modified)
		}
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

// Output writes the package as a zip archive.
func (Zip) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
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
	writer := zip.NewWriter(file)
	writer.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})

	err = writeZip(root, writer, sourceDateEpoch(p))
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

func readZipFile(file *zip.File) ([]byte, error) {
	in, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	return io.ReadAll(in)
}

func writeZip(root string, writer *zip.Writer, mtime time.Time) error {
	return walkEntries(root, func(path string, entry os.DirEntry, info os.FileInfo) error {
		rel, err := relativeSlash(root, path)
		if err != nil {
			return err
		}

		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}

		name := rel
		if info.IsDir() && !strings.HasSuffix(name, "/") {
			name += "/"
		}

		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(info.Mode())
		header.Modified = info.ModTime()
		if !mtime.IsZero() {
			header.Modified = mtime
		}
		header.SetModTime(header.Modified)

		out, err := writer.CreateHeader(header)
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			return nil
		case info.Mode()&os.ModeSymlink != 0:
			_, err := io.WriteString(out, link)
			return err
		case info.Mode().IsRegular():
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, file); err != nil {
				file.Close()
				return err
			}
			return file.Close()
		default:
			return nil
		}
	})
}
