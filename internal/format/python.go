package format

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
	"github.com/meenbeese/pax/internal/tool"
)

// Python reads Python distributions and wheels.
type Python struct{ pax.NopFormat }

func (Python) Type() string { return "python" }

func (Python) Options() []flags.Option {
	return []flags.Option{
		flags.Str("python-bin", "Python executable").WithFormat("python").WithKey("python_bin").WithDefault("python"),
		flags.Str("python-pip", "pip executable").WithFormat("python").WithKey("python_pip"),
		flags.Str("python-pypi", "PyPI index URL").WithFormat("python").WithKey("python_pypi").WithDefault("https://pypi.python.org/simple"),
		flags.Str("python-trusted-host", "Trusted PyPI host").WithFormat("python").WithKey("python_trusted_host"),
		flags.Str("python-package-name-prefix", "Package name prefix").WithFormat("python").WithKey("python_package_name_prefix").WithDefault("python"),
		flags.BoolOpt("python-fix-name", "Prefix package names", true).WithFormat("python").WithKey("python_fix_name"),
		flags.BoolOpt("python-fix-dependencies", "Prefix dependency names", true).WithFormat("python").WithKey("python_fix_dependencies"),
		flags.BoolOpt("python-downcase-name", "Lowercase package names", true).WithFormat("python").WithKey("python_downcase_name"),
		flags.BoolOpt("python-downcase-dependencies", "Lowercase dependency names", true).WithFormat("python").WithKey("python_downcase_dependencies"),
		flags.BoolOpt("python-dependencies", "Include Python requirements", true).WithFormat("python").WithKey("python_dependencies"),
		flags.BoolOpt("python-obey-requirements-txt", "Use requirements.txt instead of metadata", false).WithFormat("python").WithKey("python_obey_requirements_txt"),
		flags.Slice("python-disable-dependency", "Python dependency to omit").WithFormat("python").WithKey("python_disable_dependency"),
		flags.BoolOpt("python-internal-pip", "Use python -m pip", true).WithFormat("python").WithKey("python_internal_pip"),
		flags.Slice("python-setup-py-arguments", "Deprecated setup.py arguments").WithFormat("python").WithKey("python_setup_py_arguments"),
	}
}

func (Python) Output(*pax.Package, string) error {
	return fmt.Errorf("%w: python cannot produce output packages", pax.ErrUnsupported)
}

func (Python) Input(p *pax.Package, arg string) error {
	path, err := pythonPackagePath(p, arg)
	if err != nil {
		return err
	}
	if strings.HasSuffix(strings.ToLower(path), ".whl") {
		if err := loadPythonWheel(p, path); err != nil {
			return err
		}
	} else if isDir(path) {
		build, err := p.BuildPath()
		if err != nil {
			return err
		}
		runner := sourceRunner(p)
		python := p.Attrs.String("python_bin")
		if python == "" {
			python = "python"
		}
		if p.Attrs.Bool("python_internal_pip") {
			if err := runner.Run(p.Context, python, "-m", "pip", "wheel", "--no-deps", "-w", build, path); err != nil {
				return err
			}
		} else {
			pip := p.Attrs.String("python_pip")
			if pip == "" {
				pip = "pip"
			}
			if err := runner.Run(p.Context, pip, "wheel", "--no-deps", "-w", build, path); err != nil {
				return err
			}
		}
		matches, _ := filepath.Glob(filepath.Join(build, "*.whl"))
		if len(matches) != 1 {
			return &pax.InvalidConfigurationError{Message: "Failed to build a single Python wheel"}
		}
		path = matches[0]
		if err := loadPythonWheel(p, path); err != nil {
			return err
		}
	} else if strings.HasSuffix(strings.ToLower(path), ".tar.gz") || strings.HasSuffix(strings.ToLower(path), ".tgz") ||
		strings.HasSuffix(strings.ToLower(path), ".zip") {
		build, err := p.BuildPath()
		if err != nil {
			return err
		}
		runner := sourceRunner(p)
		python := p.Attrs.String("python_bin")
		if python == "" {
			python = "python"
		}
		if err := runner.Run(p.Context, python, "-m", "pip", "wheel", "--no-deps", "-w", build, path); err != nil {
			return err
		}
		matches, _ := filepath.Glob(filepath.Join(build, "*.whl"))
		if len(matches) != 1 {
			return &pax.InvalidConfigurationError{Message: "Failed to build a single Python wheel"}
		}
		path = matches[0]
		if err := loadPythonWheel(p, path); err != nil {
			return err
		}
	} else {
		return &pax.InvalidConfigurationError{Message: "Python input must be a wheel, sdist, or source directory"}
	}

	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	runner := sourceRunner(p)
	python := p.Attrs.String("python_bin")
	if python == "" {
		python = "python"
	}
	args := []string{"-m", "pip", "install", "--no-deps", "--ignore-installed", "--root", root}
	if prefix := p.Attrs.String("prefix"); prefix != "" {
		args = append(args, "--prefix", prefix)
	}
	args = append(args, path)
	return runner.Run(p.Context, python, args...)
}

func pythonPackagePath(p *pax.Package, arg string) (string, error) {
	if fileExists(arg) || isDir(arg) {
		return arg, nil
	}
	build, err := p.BuildPath("python")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(build, 0755); err != nil {
		return "", err
	}
	runner := sourceRunner(p)
	python := p.Attrs.String("python_bin")
	if python == "" {
		python = "python"
	}
	want := arg
	if p.Version != "" && p.Version != "1.0" {
		want += "==" + p.Version
	}
	args := []string{"-m", "pip", "download", "--no-clean", "--no-deps", "-d", build, "-i", p.Attrs.String("python_pypi")}
	if host := p.Attrs.String("python_trusted_host"); host != "" {
		args = append(args, "--trusted-host", host)
	}
	args = append(args, want)
	if err := runner.Run(p.Context, python, args...); err != nil {
		return "", err
	}
	matches := []string{}
	for _, ext := range []string{"*.whl", "*.tar.gz", "*.tgz", "*.zip"} {
		found, _ := filepath.Glob(filepath.Join(build, ext))
		matches = append(matches, found...)
	}
	if len(matches) != 1 {
		return "", &pax.InvalidConfigurationError{Message: "Unexpected Python download: expected exactly one supported package file"}
	}
	return matches[0], nil
}

type pythonMetadata struct {
	name, version, summary, description, maintainer, license, homepage string
	requires                                                           []string
	pure                                                               bool
}

func loadPythonWheel(p *pax.Package, path string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot read Python wheel '%s': %v", path, err)}
	}
	defer z.Close()
	var metadataText, wheelText string
	for _, file := range z.File {
		if strings.HasSuffix(file.Name, ".dist-info/METADATA") {
			metadataText, err = readZipText(file)
		} else if strings.HasSuffix(file.Name, ".dist-info/WHEEL") {
			wheelText, err = readZipText(file)
		}
		if err != nil {
			return err
		}
	}
	if metadataText == "" {
		return &pax.InvalidConfigurationError{Message: "Python wheel has no dist-info/METADATA"}
	}
	meta, err := parsePythonMetadata(metadataText)
	if err != nil {
		return err
	}
	if strings.Contains(wheelText, "Root-Is-Purelib: false") {
		meta.pure = false
	} else {
		meta.pure = true
	}

	p.Architecture = "all"
	if !meta.pure {
		p.Architecture = "native"
	}
	p.Name = meta.name
	if p.Attrs.Bool("python_fix_name") {
		prefix := p.Attrs.String("python_package_name_prefix")
		if prefix == "" {
			prefix = "python"
		}
		if strings.HasPrefix(meta.name, "python-") {
			p.Name = prefix + "-" + strings.TrimPrefix(meta.name, "python-")
		} else {
			p.Name = prefix + "-" + meta.name
		}
	}
	if p.Attrs.Bool("python_downcase_name") {
		p.Name = strings.ToLower(p.Name)
	}
	p.Version = meta.version
	p.Description = meta.description
	if p.Description == "" {
		p.Description = meta.summary
	}
	p.License = meta.license
	p.Maintainer = meta.maintainer
	p.URL = meta.homepage

	if !p.Attrs.Bool("no_auto_depends") && p.Attrs.Bool("python_dependencies") {
		for _, requirement := range meta.requires {
			name, cmp, version := splitPythonRequirement(requirement)
			if name == "" || containsString(p.Attrs.Strings("python_disable_dependency"), name) {
				continue
			}
			if p.Attrs.Bool("python_fix_dependencies") {
				prefix := p.Attrs.String("python_package_name_prefix")
				if prefix == "" {
					prefix = "python"
				}
				name = prefix + "-" + strings.TrimPrefix(name, "python-")
			}
			if p.Attrs.Bool("python_downcase_dependencies") {
				name = strings.ToLower(name)
			}
			if cmp == "==" || cmp == "~=" {
				cmp = "="
			}
			if cmp == "" {
				p.Dependencies = append(p.Dependencies, name)
			} else {
				p.Dependencies = append(p.Dependencies, strings.TrimSpace(name+" "+cmp+" "+version))
			}
		}
	}
	return nil
}

func readZipText(file *zip.File) (string, error) {
	rc, err := file.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	return string(data), err
}

func parsePythonMetadata(text string) (pythonMetadata, error) {
	headers := map[string][]string{}
	scanner := bufio.NewScanner(strings.NewReader(text))
	current := ""
	for scanner.Scan() {
		line := scanner.Text()
		if line != "" && (line[0] == ' ' || line[0] == '\t') {
			if current != "" {
				i := len(headers[current]) - 1
				headers[current][i] += "\n" + strings.TrimSpace(line)
			}
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		current = strings.TrimSpace(key)
		headers[current] = append(headers[current], strings.TrimSpace(value))
	}
	if err := scanner.Err(); err != nil {
		return pythonMetadata{}, err
	}
	name := firstHeader(headers, "Name")
	version := firstHeader(headers, "Version")
	if name == "" || version == "" {
		return pythonMetadata{}, &pax.InvalidConfigurationError{Message: "Python metadata missing Name or Version"}
	}
	description := firstHeader(headers, "Description")
	if description == "" {
		parts := strings.SplitN(text, "\n\n", 2)
		if len(parts) == 2 {
			description = strings.TrimSpace(parts[1])
		}
	}
	homepage := firstHeader(headers, "Home-page")
	projectURLs := withHeaderValues(headers, "Project-URL")
	for _, projectURL := range projectURLs {
		label, target, ok := strings.Cut(projectURL, ",")
		if ok && strings.EqualFold(strings.TrimSpace(label), "Homepage") {
			homepage = strings.TrimSpace(target)
		}
	}
	license := firstHeader(headers, "License-Expression")
	if license == "" {
		license = firstHeader(headers, "License")
	}
	return pythonMetadata{
		name:        name,
		version:     version,
		summary:     firstHeader(headers, "Summary"),
		description: description,
		maintainer:  firstHeader(headers, "Maintainer-email"),
		license:     license,
		homepage:    homepage,
		requires:    withHeaderValues(headers, "Requires-Dist"),
	}, nil
}

func firstHeader(headers map[string][]string, key string) string {
	values := headers[key]
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func withHeaderValues(headers map[string][]string, key string) []string {
	return append([]string(nil), headers[key]...)
}

func splitPythonRequirement(requirement string) (name, cmp, version string) {
	requirement = strings.TrimSpace(strings.SplitN(requirement, ";", 2)[0])
	requirement = strings.TrimSpace(strings.TrimPrefix(requirement, "("))
	requirement = strings.TrimSpace(strings.TrimSuffix(requirement, ")"))
	re := regexp.MustCompile(`^([A-Za-z0-9_.-]+)\s*(===|==|!=|<=|>=|~=|<|>)?\s*([^,\s][^,]*)?$`)
	match := re.FindStringSubmatch(requirement)
	if match == nil {
		return requirement, "", ""
	}
	name = match[1]
	cmp = match[2]
	version = strings.TrimSpace(match[3])
	return
}

func sourceRunner(p *pax.Package) tool.Runner {
	if p.Runner != nil {
		return p.Runner
	}
	return tool.ExecRunner{}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func downloadFile(ctxURL string, destination string) error {
	u, err := url.Parse(ctxURL)
	if err != nil {
		return err
	}
	response, err := http.Get(u.String())
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("download failed: %s", response.Status)
	}
	file, err := os.Create(destination)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(file, response.Body)
	return err
}
