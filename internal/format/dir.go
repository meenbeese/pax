package format

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

// Dir reads and writes directory packages.
type Dir struct {
	pax.NopFormat
}

// Type returns "dir".
func (Dir) Type() string { return "dir" }

// Options returns no format-specific options.
func (Dir) Options() []flags.Option { return nil }

// Input adds a path to the package. Paths may be mapped with source=destination.
func (Dir) Input(p *pax.Package, arg string) error {
	chdir := p.Attrs.String("chdir")
	if chdir == "" {
		chdir = "."
	}

	source, destination := arg, "/"

	mapping := strings.Index(arg, "=")
	mapped := mapping > 0 && mapping < len(arg)-1 && !exists(inputPath(chdir, arg))
	if mapped {
		origin, dest, _ := strings.Cut(arg, "=")
		if info, err := os.Stat(inputPath(chdir, origin)); err == nil && info.IsDir() && strings.HasSuffix(origin, "/") {
			chdir = inputPath(chdir, origin)
			source = "."
		} else {
			originDir := filepath.Dir(origin)
			chdir = inputPath(chdir, originDir)
			source = filepath.Base(origin)
		}
		destination = dest
	}

	src := inputPath(chdir, source)
	info, err := os.Lstat(src)
	if err != nil {
		if _, statErr := os.Stat(chdir); statErr != nil {
			return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot chdir to '%s'. Does it exist?", chdir)}
		}
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot package the path '%s', does it exist?", inputPath(chdir, source))}
	}

	tmp := os.TempDir()
	if absSrc, err := filepath.Abs(src); err == nil {
		if absTmp, err := filepath.Abs(tmp); err == nil && absSrc == absTmp && info.IsDir() {
			return &pax.InvalidConfigurationError{Message: fmt.Sprintf("A source directory cannot be the root of your temporary directory (%s). pax uses the temporary directory to stage files during packaging, so this setting would have caused pax to loop creating staging directories and copying them into your package! Oops! If you are confused, maybe you could check your TMPDIR, TMP, or TEMP environment variables?", tmp)}
		}
	}

	dest, err := stagingDestination(p, destination)
	if err != nil {
		return err
	}
	if err := cloneInput(p, chdir, source, dest, true); err != nil {
		return err
	}

	if p.License == "" {
		p.License = "unknown"
	}
	if p.Vendor == "" {
		p.Vendor = "unknown"
	}
	return nil
}

// Output writes the package as a directory tree.
func (Dir) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	// Clone before writing scripts: the Ruby implementation writes scripts
	// into the staging directory after cloning, so `.scripts` is not part of
	// the directory output.
	if err := cloneContents(p, root, path, true); err != nil {
		return err
	}
	return p.WriteScripts()
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
