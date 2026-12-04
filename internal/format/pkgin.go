package format

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

// Pkgin writes pkgin packages using pkg_create.
type Pkgin struct{ pax.NopFormat }

func (Pkgin) Type() string { return "pkgin" }

func (Pkgin) Options() []flags.Option { return nil }

func (Pkgin) Input(*pax.Package, string) error {
	return fmt.Errorf("%w: pkgin cannot read packages", pax.ErrUnsupported)
}

func (Pkgin) OutputName(p *pax.Package, format string) string {
	if format == "" {
		format = "NAME-VERSION-ITERATION.tgz"
	}
	if p.Iteration == "" {
		format = strings.ReplaceAll(format, "ITERATION", "1")
	}
	return p.ToString(format)
}

func (Pkgin) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}
	runner := sourceRunner(p)
	pkgInfo, err := runner.Output(ctx, "pkg_info", "-X", "pkg_install")
	if err != nil {
		return err
	}
	buildInfo, err := pkginBuildInfo(pkgInfo)
	if err != nil {
		return err
	}

	stage, err := p.StagingPath()
	if err != nil {
		return err
	}
	files, err := pkginPacklist(stage)
	if err != nil {
		return err
	}
	build, err := p.BuildPath()
	if err != nil {
		return err
	}
	commentPath := filepath.Join(build, "comment")
	descriptionPath := filepath.Join(build, "description")
	packlistPath := filepath.Join(build, "packlist")
	buildInfoPath := filepath.Join(build, "build-info")
	for file, contents := range map[string]string{
		commentPath:     p.Description + "\n",
		descriptionPath: p.Description + "\n",
		packlistPath:    strings.Join(files, "\n") + "\n",
		buildInfoPath:   buildInfo,
	} {
		if err := os.WriteFile(file, []byte(contents), 0644); err != nil {
			return err
		}
	}
	absOutput, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	return runner.Run(ctx, "pkg_create",
		"-B", buildInfoPath,
		"-c", commentPath,
		"-d", descriptionPath,
		"-f", packlistPath,
		"-I", "/opt/local",
		"-p", stage,
		"-U", absOutput,
	)
}

func pkginBuildInfo(text string) (string, error) {
	var lines []string
	required := map[string]bool{
		"MACHINE_ARCH":     false,
		"OPSYS":            false,
		"OS_VERSION":       false,
		"PKGTOOLS_VERSION": false,
	}
	for _, line := range strings.Split(text, "\n") {
		for key := range required {
			if strings.HasPrefix(line, key+"=") {
				lines = append(lines, line)
				required[key] = true
				break
			}
		}
	}
	for key, found := range required {
		if !found {
			return "", fmt.Errorf("pkg_info output is missing %s", key)
		}
	}
	return strings.Join(lines, "\n") + "\n", nil
}

func pkginPacklist(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root || entry.IsDir() {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			files = append(files, "./"+filepath.ToSlash(relative))
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}
