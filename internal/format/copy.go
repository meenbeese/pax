package format

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/meenbeese/pax/internal/pax"
)

// clonePath copies src to dst recursively. Directory metadata is applied after
// its children so copying does not alter the destination parent's timestamps
// prematurely.
func clonePath(p *pax.Package, src, dst string, preserve bool) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}

	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return p.CopyEntry(src, dst, preserve, true)
	}

	if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
		return err
	}
	if err := p.CopyEntry(src, dst, false, false); err != nil {
		return err
	}

	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := clonePath(p, filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name()), preserve); err != nil {
			return err
		}
	}

	if preserve {
		if err := p.CopyEntry(src, dst, true, false); err != nil {
			return err
		}
	}
	return nil
}

// cloneContents copies the contents of the src directory into dst. The source
// directory itself is not recreated beneath dst.
func cloneContents(p *pax.Package, src, dst string, preserve bool) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", src)
	}
	if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
		return err
	}

	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := clonePath(p, filepath.Join(src, entry.Name()), filepath.Join(dst, entry.Name()), preserve); err != nil {
			return err
		}
	}
	return nil
}

// inputPath resolves a source argument relative to the chdir option.
func inputPath(chdir, source string) string {
	if filepath.IsAbs(source) || chdir == "" || chdir == "." {
		return source
	}
	return filepath.Join(chdir, source)
}

// destinationBase maps a source argument to its path beneath the package root.
// Ruby's dir format treats source paths as relative names, including absolute
// ones (their leading slash is discarded by File.join).
func destinationBase(source string) string {
	clean := filepath.ToSlash(filepath.Clean(source))
	if clean == "." || clean == "/" {
		return ""
	}
	return strings.TrimLeft(clean, "/")
}

// cloneInput copies one input argument into the staging tree using the
// source=destination mapping rules of the original dir format.
func cloneInput(p *pax.Package, chdir, source, destination string, preserve bool) error {
	src := inputPath(chdir, source)
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}

	destIsDir := false
	if st, err := os.Stat(destination); err == nil {
		destIsDir = st.IsDir()
	}

	if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		target := filepath.Join(destination, destinationBase(source))
		return clonePath(p, src, target, preserve)
	}

	target := destination
	if destIsDir || strings.HasSuffix(destination, string(os.PathSeparator)) {
		target = filepath.Join(destination, destinationBase(source))
	}
	return p.CopyEntry(src, target, preserve, true)
}

// stagingDestination returns the staging path for a package destination after
// applying the package prefix.
func stagingDestination(p *pax.Package, destination string) (string, error) {
	root, err := p.StagingPath()
	if err != nil {
		return "", err
	}
	prefix := p.Attrs.String("prefix")
	return filepath.Join(root, strings.TrimLeft(filepath.ToSlash(prefix), "/"), strings.TrimLeft(filepath.ToSlash(destination), "/")), nil
}

// safeJoin joins name onto root, rejecting paths that escape root.
func safeJoin(root, name string) (string, error) {
	name = filepath.FromSlash(name)
	if filepath.IsAbs(name) {
		name = strings.TrimLeft(name, string(os.PathSeparator))
	}
	clean := filepath.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("archive entry escapes destination: %s", name)
	}
	target := filepath.Join(root, clean)
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("archive entry escapes destination: %s", name)
	}
	return target, nil
}

// walkEntries visits all entries beneath root, including directories, in
// lexical order. The root itself is not visited.
func walkEntries(root string, fn func(path string, entry fs.DirEntry, info os.FileInfo) error) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return fn(path, entry, info)
	})
}

// relativeSlash returns path relative to root using forward slashes.
func relativeSlash(root, path string) (string, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}
