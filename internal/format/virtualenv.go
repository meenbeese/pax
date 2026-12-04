package format

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
	"github.com/meenbeese/pax/internal/tool"
)

// Virtualenv builds a Python virtual environment as a source package.
type Virtualenv struct{ pax.NopFormat }

func (Virtualenv) Type() string { return "virtualenv" }

func (Virtualenv) Options() []flags.Option {
	return []flags.Option{
		flags.Str("virtualenv-pypi", "PyPI index URL").WithFormat("virtualenv").WithKey("virtualenv_pypi").WithDefault("https://pypi.python.org/simple"),
		flags.Str("virtualenv-package-name-prefix", "Package name prefix").WithFormat("virtualenv").WithKey("virtualenv_package_name_prefix").WithDefault("virtualenv"),
		flags.Str("virtualenv-install-location", "Deprecated default virtualenv install location").WithFormat("virtualenv").WithKey("virtualenv_install_location").WithDefault("/usr/share/python"),
		flags.BoolOpt("virtualenv-fix-name", "Prefix the target package name", true).WithFormat("virtualenv").WithKey("virtualenv_fix_name"),
		flags.Str("virtualenv-other-files-dir", "Directory with additional files to include").WithFormat("virtualenv").WithKey("virtualenv_other_files_dir"),
		flags.Slice("virtualenv-pypi-extra-url", "Additional PyPI index URL").WithFormat("virtualenv").WithKey("virtualenv_pypi_extra_index_urls"),
		flags.BoolOpt("virtualenv-setup-install", "Run setup.py install after creating the virtualenv", false).WithFormat("virtualenv").WithKey("virtualenv_setup_install"),
		flags.BoolOpt("virtualenv-system-site-packages", "Allow access to global site-packages", false).WithFormat("virtualenv").WithKey("virtualenv_system_site_packages"),
		flags.Slice("virtualenv-find-links", "Additional pip find-links URL or directory").WithFormat("virtualenv").WithKey("virtualenv_find_links_urls"),
	}
}

func (Virtualenv) Output(*pax.Package, string) error {
	return fmt.Errorf("%w: virtualenv cannot produce output packages", pax.ErrUnsupported)
}

func (Virtualenv) Input(p *pax.Package, arg string) error {
	packageName, packageVersion, requirementsFile, err := virtualenvInput(arg)
	if err != nil {
		return err
	}
	if requirementsFile {
		absolute, err := filepath.Abs(arg)
		if err != nil {
			return err
		}
		arg = absolute
	}

	if requirementsFile {
		packageName = filepath.Base(filepath.Dir(arg))
	}
	if p.Name == "" {
		p.Name = packageName
	}
	if p.Attrs.Bool("virtualenv_fix_name") {
		prefix := p.Attrs.String("virtualenv_package_name_prefix")
		if prefix == "" {
			prefix = "virtualenv"
		}
		p.Name = prefix + "-" + p.Name
	}
	if packageVersion != "" && !p.Attrs.Bool("version_given") {
		p.Version = packageVersion
	}

	virtualenvPath := p.Attrs.String("prefix")
	if virtualenvPath == "" {
		virtualenvPath = filepath.Join(p.Attrs.String("virtualenv_install_location"), packageName)
	}
	virtualenvPath = filepath.Clean(virtualenvPath)
	buildRoot, err := p.BuildPath()
	if err != nil {
		return err
	}
	virtualenvRoot := filepath.Join(buildRoot, strings.TrimLeft(filepath.ToSlash(virtualenvPath), "/"))
	if err := os.MkdirAll(filepath.Dir(virtualenvRoot), 0755); err != nil {
		return err
	}

	runner := sourceRunner(p)
	virtualenvArgs := []string{}
	if p.Attrs.Bool("virtualenv_system_site_packages") {
		virtualenvArgs = append(virtualenvArgs, "--system-site-packages")
	}
	virtualenvArgs = append(virtualenvArgs, virtualenvRoot)
	if err := runner.Run(p.Context, "virtualenv", virtualenvArgs...); err != nil {
		return err
	}

	pip := filepath.Join(virtualenvRoot, "bin", "pip")
	python := filepath.Join(virtualenvRoot, "bin", "python")
	index := p.Attrs.String("virtualenv_pypi")
	if index == "" {
		index = "https://pypi.python.org/simple"
	}
	if err := runner.Run(p.Context, python, pip, "install", "-U", "-i", index, "pip"); err != nil {
		return err
	}

	pipArgs := []string{python, pip, "install", "-i", index}
	for _, extra := range p.Attrs.Strings("virtualenv_pypi_extra_index_urls") {
		pipArgs = append(pipArgs, "--extra-index-url", extra)
	}
	for _, links := range p.Attrs.Strings("virtualenv_find_links_urls") {
		pipArgs = append(pipArgs, "--find-links", links)
	}
	if requirementsFile {
		pipArgs = append(pipArgs, "-r", arg)
	} else {
		pipArgs = append(pipArgs, arg)
	}
	if err := runner.Run(p.Context, pipArgs[0], pipArgs[1:]...); err != nil {
		return err
	}

	if p.Attrs.Bool("virtualenv_setup_install") {
		if err := runSourceInDir(runner, p.Context, virtualenvRoot, python, "setup.py", "install"); err != nil {
			return err
		}
	}

	if !requirementsFile && packageVersion == "" && !p.Attrs.Bool("version_given") {
		frozen, err := runner.Output(p.Context, python, pip, "freeze")
		if err != nil {
			return err
		}
		if version := virtualenvFrozenVersion(frozen, packageName); version != "" {
			p.Version = version
		}
	}

	if err := makeTreeReadable(buildRoot); err != nil {
		return err
	}
	if err := patchVirtualenvActivate(filepath.Join(virtualenvRoot, "bin", "activate")); err != nil {
		return err
	}
	if err := runSourceInDir(runner, p.Context, virtualenvRoot, "virtualenv-tools", "--update-path", virtualenvPath); err != nil {
		return err
	}
	if otherFiles := p.Attrs.String("virtualenv_other_files_dir"); otherFiles != "" {
		if !isDir(otherFiles) {
			return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Other files path is not a directory: %s", otherFiles)}
		}
		if err := cloneContents(p, otherFiles, buildRoot, true); err != nil {
			return err
		}
	}
	if err := removePythonBytecode(virtualenvRoot); err != nil {
		return err
	}

	stagingRoot, err := p.StagingPath()
	if err != nil {
		return err
	}
	return cloneContents(p, buildRoot, stagingRoot, true)
}

func virtualenvInput(arg string) (name, version string, requirementsFile bool, err error) {
	if filepath.Base(arg) == "requirements.txt" {
		if !fileExists(arg) {
			return "", "", false, &pax.InvalidConfigurationError{Message: fmt.Sprintf("Path looks like a requirements.txt, but it doesn't exist: %s", arg)}
		}
		return "", "", true, nil
	}
	if strings.Contains(arg, "==") {
		name, version, found := strings.Cut(arg, "==")
		if !found || name == "" || version == "" || strings.Contains(version, "=") {
			return "", "", false, &pax.InvalidConfigurationError{Message: fmt.Sprintf("Invalid package version %q (expected NAME==VERSION)", arg)}
		}
		return name, version, false, nil
	}
	return arg, "", false, nil
}

func virtualenvFrozenVersion(frozen, name string) string {
	for _, line := range strings.Split(frozen, "\n") {
		pkg, version, found := strings.Cut(strings.TrimSpace(line), "==")
		if found && strings.EqualFold(strings.ReplaceAll(pkg, "_", "-"), strings.ReplaceAll(name, "_", "-")) {
			return strings.TrimSpace(version)
		}
	}
	return ""
}

var virtualenvAssignment = regexp.MustCompile(`^VIRTUAL_ENV=(.*)$`)

func patchVirtualenvActivate(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.SplitAfter(string(data), "\n")
	for i, line := range lines {
		ending := ""
		if strings.HasSuffix(line, "\n") {
			ending = "\n"
			line = strings.TrimSuffix(line, "\n")
		}
		match := virtualenvAssignment.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		value := strings.Trim(match[1], `"'`)
		lines[i] = "VIRTUAL_ENV='" + value + "'" + ending
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "")), 0644)
}

func runSourceInDir(runner tool.Runner, ctx context.Context, dir, name string, args ...string) error {
	if dirRunner, ok := runner.(tool.DirRunner); ok {
		return dirRunner.RunDir(ctx, dir, name, args...)
	}
	return runner.Run(ctx, name, args...)
}

func makeTreeReadable(root string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0444 == 0 {
			return os.Chmod(path, info.Mode().Perm()|0444)
		}
		return nil
	})
}

func removePythonBytecode(root string) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		ext := filepath.Ext(path)
		if ext == ".pyc" || ext == ".pyo" {
			return os.Remove(path)
		}
		return nil
	})
}
