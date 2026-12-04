// Package pax implements pax's format-independent package model.
//
// A Package holds metadata, attributes, scripts, and staging/build locations.
// Format-specific behavior lives in Format implementations registered with a
// Registry.
package pax

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/tool"
)

// Meta is the format-independent package metadata.
type Meta struct {
	Name         string
	Version      string
	Epoch        string
	Iteration    string
	Maintainer   string
	Vendor       string
	URL          string
	Category     string
	License      string
	Architecture string
	Description  string

	Dependencies []string
	Provides     []string
	Conflicts    []string
	Replaces     []string

	ConfigFiles []string
	Directories []string

	Scripts map[string]string
}

// Package is a package being built or converted.
//
// A Package carries shared state and delegates reading/writing to its Format.
type Package struct {
	Type string
	Meta

	Attrs Attributes

	Workdir string
	Runner  tool.Runner
	Context context.Context

	format     Format
	stagingDir string
	buildDir   string
	copied     map[linkKey]string
}

// NewPackage creates a package with the standard defaults.
func NewPackage(f Format, workdir string) *Package {
	if workdir == "" {
		workdir = os.TempDir()
	}

	p := &Package{
		Type:    f.Type(),
		Attrs:   Attributes{},
		Workdir: workdir,
		Context: context.Background(),
		format:  f,
	}
	p.Meta = defaultMeta()

	for _, option := range f.Options() {
		if option.Default != nil {
			p.Attrs[option.Key] = cloneValue(option.Default)
		}
	}

	return p
}

func defaultMeta() Meta {
	return Meta{
		Maintainer:   defaultMaintainer(),
		Architecture: "native",
		Category:     "default",
		License:      "unknown",
		Vendor:       "none",
		Description:  "no description given",
		Scripts:      map[string]string{},
	}
}

// DefaultMaintainer returns the maintainer value used when none is given.
func DefaultMaintainer() string {
	return defaultMaintainer()
}

func defaultMaintainer() string {
	if email, name := os.Getenv("DEBEMAIL"), os.Getenv("DEBFULLNAME"); email != "" && name != "" {
		return fmt.Sprintf("%s <%s>", name, email)
	}

	user := os.Getenv("USER")
	if user == "" {
		user = os.Getenv("USERNAME")
	}
	host, _ := os.Hostname()
	return fmt.Sprintf("<%s@%s>", user, host)
}

func cloneValue(v any) any {
	if s, ok := v.([]string); ok {
		return append([]string(nil), s...)
	}
	return v
}

// Format returns the package's format.
func (p *Package) Format() Format {
	return p.format
}

// SetFormat replaces the package format. It is used by conversion.
func (p *Package) SetFormat(f Format) {
	p.format = f
	p.Type = f.Type()
}

// Input adds one source argument to the package.
func (p *Package) Input(arg string) error {
	if p.format == nil {
		return fmt.Errorf("%w: %s cannot read packages", ErrUnsupported, p.Type)
	}
	return p.format.Input(p, arg)
}

// Output writes the package to path.
func (p *Package) Output(path string) error {
	if p.format == nil {
		return fmt.Errorf("%w: %s cannot write packages", ErrUnsupported, p.Type)
	}
	return p.format.Output(p, path)
}

// StagingPath returns the staging directory, creating it lazily.
//
// With no arguments it returns the root. With arguments it joins them onto the
// root.
func (p *Package) StagingPath(elem ...string) (string, error) {
	if p.stagingDir == "" {
		dir, err := os.MkdirTemp(p.Workdir, "package-"+p.Type+"-staging-")
		if err != nil {
			return "", fmt.Errorf("create staging directory: %w", err)
		}
		p.stagingDir = dir
	}
	return joinPath(p.stagingDir, elem...), nil
}

// StagingRoot returns the staging directory without creating it.
func (p *Package) StagingRoot() string {
	return p.stagingDir
}

// SetStagingRoot uses an existing directory as the staging root.
func (p *Package) SetStagingRoot(path string) {
	p.stagingDir = path
}

// BuildPath returns the build directory, creating it lazily.
func (p *Package) BuildPath(elem ...string) (string, error) {
	if p.buildDir == "" {
		dir, err := os.MkdirTemp(p.Workdir, "package-"+p.Type+"-build-")
		if err != nil {
			return "", fmt.Errorf("create build directory: %w", err)
		}
		p.buildDir = dir
	}
	return joinPath(p.buildDir, elem...), nil
}

// BuildRoot returns the build directory without creating it.
func (p *Package) BuildRoot() string {
	return p.buildDir
}

func joinPath(root string, elem ...string) string {
	if len(elem) == 0 {
		return root
	}
	parts := append([]string{root}, elem...)
	return filepath.Join(parts...)
}

// Cleanup removes staging and build directories.
func (p *Package) Cleanup() {
	p.CleanupStaging()
	p.CleanupBuild()
}

// CleanupStaging removes the staging directory if it exists.
func (p *Package) CleanupStaging() {
	if p.stagingDir != "" {
		_ = os.RemoveAll(p.stagingDir)
		p.stagingDir = ""
	}
}

// CleanupBuild removes the build directory if it exists.
func (p *Package) CleanupBuild() {
	if p.buildDir != "" {
		_ = os.RemoveAll(p.buildDir)
		p.buildDir = ""
	}
}

// HasScript reports whether a maintainer script is set.
func (p *Package) HasScript(name string) bool {
	_, ok := p.Scripts[name]
	return ok
}

// Script returns a maintainer script's contents.
//
// When --template-scripts is enabled, the script is rendered as a Go
// text/template with package metadata and --template-value entries available
// as variables. This replaces the Ruby version's ERB templating.
func (p *Package) Script(name string) (string, error) {
	script, ok := p.Scripts[name]
	if !ok {
		return "", nil
	}
	if !p.Attrs.Bool("template_scripts") {
		return script, nil
	}

	data := p.templateData()

	tmpl, err := template.New(name).Option("missingkey=zero").Parse(script)
	if err != nil {
		return "", &InvalidArgumentError{Message: fmt.Sprintf("render script %s: %v", name, err)}
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", &InvalidArgumentError{Message: fmt.Sprintf("render script %s: %v", name, err)}
	}
	return buf.String(), nil
}

func (p *Package) templateData() map[string]string {
	data := map[string]string{
		"type":         p.Type,
		"name":         p.Name,
		"version":      p.Version,
		"epoch":        p.Epoch,
		"iteration":    p.Iteration,
		"maintainer":   p.Maintainer,
		"vendor":       p.Vendor,
		"url":          p.URL,
		"category":     p.Category,
		"license":      p.License,
		"architecture": p.Architecture,
		"description":  p.Description,
	}
	if values, ok := p.Attrs["template_values"].(map[string]string); ok {
		for key, value := range values {
			data[key] = value
		}
	}
	return data
}

// WriteScripts writes maintainer scripts into the staged .scripts directory.
// It is used by formats that cannot store scripts natively (dir, tar).
func (p *Package) WriteScripts() error {
	names := []string{"before_install", "after_install", "before_remove", "after_remove"}
	present := false
	for _, name := range names {
		if p.HasScript(name) {
			present = true
			break
		}
	}
	if !present {
		return nil
	}

	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, ".scripts")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	for _, name := range names {
		if !p.HasScript(name) {
			continue
		}
		contents, err := p.Script(name)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), 0755); err != nil {
			return err
		}
	}
	return nil
}

// OutputCheck verifies that the output path can be written.
func (p *Package) OutputCheck(path string) error {
	parent := filepath.Dir(path)
	info, err := os.Stat(parent)
	if err != nil || !info.IsDir() {
		return &ParentDirectoryMissingError{Path: path}
	}

	info, err = os.Stat(path)
	if err != nil {
		return nil
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	if p.Attrs.Bool("force") {
		return os.Remove(path)
	}
	return &FileAlreadyExistsError{Path: path}
}

// ToString renders the package filename from a format string.
//
// The default format is "NAME.EXTENSION". Supported tokens:
// ARCH, NAME, FULLVERSION, VERSION, ITERATION, EPOCH, TYPE, EXTENSION.
func (p *Package) ToString(format string) string {
	if format == "" {
		format = "NAME.EXTENSION"
	}

	fullVersion := p.Version
	if p.Iteration != "" {
		fullVersion += "-" + p.Iteration
	}

	replacer := strings.NewReplacer(
		"FULLVERSION", fullVersion,
		"VERSION", p.Version,
		"ITERATION", p.Iteration,
		"EPOCH", p.Epoch,
		"ARCH", p.Architecture,
		"NAME", p.Name,
		"TYPE", p.Type,
		"EXTENSION", p.Type,
	)
	return replacer.Replace(format)
}

// CopyMetaFrom copies format-independent metadata from src.
func (p *Package) CopyMetaFrom(src *Package) {
	p.Meta = Meta{
		Name:         src.Name,
		Version:      src.Version,
		Epoch:        src.Epoch,
		Iteration:    src.Iteration,
		Maintainer:   src.Maintainer,
		Vendor:       src.Vendor,
		URL:          src.URL,
		Category:     src.Category,
		License:      src.License,
		Architecture: src.Architecture,
		Description:  src.Description,
		Dependencies: append([]string(nil), src.Dependencies...),
		Provides:     append([]string(nil), src.Provides...),
		Conflicts:    append([]string(nil), src.Conflicts...),
		Replaces:     append([]string(nil), src.Replaces...),
		ConfigFiles:  append([]string(nil), src.ConfigFiles...),
		Directories:  append([]string(nil), src.Directories...),
		Scripts:      make(map[string]string, len(src.Scripts)),
	}
	for name, script := range src.Scripts {
		p.Scripts[name] = script
	}
}

// ApplyOptions stores parsed flags in the package attributes and metadata.
func (p *Package) ApplyOptions(values *flags.Values, options []flags.Option) error {
	for _, option := range options {
		if value, ok := values.Get(option.Key); ok {
			p.Attrs[option.Key] = value
		}
		p.Attrs[option.Key+"_given"] = values.Given(option.Key)
	}

	p.Name = values.String("name")
	p.Version = values.String("version")

	if values.Given("epoch") {
		p.Epoch = values.String("epoch")
	}
	if values.Given("iteration") {
		p.Iteration = values.String("iteration")
	}
	if values.Given("maintainer") {
		p.Maintainer = values.String("maintainer")
	}
	if values.Given("vendor") {
		p.Vendor = values.String("vendor")
	}
	if values.Given("url") {
		p.URL = values.String("url")
	}
	if values.Given("category") {
		p.Category = values.String("category")
	}
	if values.Given("license") {
		p.License = values.String("license")
	}
	if values.Given("architecture") {
		p.Architecture = values.String("architecture")
	}
	if values.Given("description") {
		p.Description = values.String("description")
	}

	p.Dependencies = append(p.Dependencies, values.Strings("dependencies")...)
	p.Provides = append(p.Provides, values.Strings("provides")...)
	p.Conflicts = append(p.Conflicts, values.Strings("conflicts")...)
	p.Replaces = append(p.Replaces, values.Strings("replaces")...)
	p.ConfigFiles = append(p.ConfigFiles, values.Strings("config_files")...)
	p.Directories = append(p.Directories, values.Strings("directories")...)

	if p.URL == "" && !values.Given("url") {
		p.URL = "http://example.com/no-uri-given"
	}

	if templateValues := values.Strings("template_value"); len(templateValues) > 0 {
		parsed := map[string]string{}
		for _, item := range templateValues {
			key, value, ok := strings.Cut(item, "=")
			if !ok {
				return &InvalidArgumentError{Message: fmt.Sprintf("invalid --template-value %q (expected KEY=VALUE)", item)}
			}
			parsed[key] = value
		}
		p.Attrs["template_values"] = parsed
		p.Attrs["template_scripts"] = true
	}

	for _, name := range scriptNames {
		path := values.String(name)
		if path == "" {
			continue
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return fmt.Errorf("no such file for --%s: %s", strings.ReplaceAll(name, "_", "-"), path)
		}
		p.Scripts[name] = string(data)
	}

	return nil
}

var scriptNames = []string{
	"before_install",
	"after_install",
	"before_remove",
	"after_remove",
	"before_upgrade",
	"after_upgrade",
}
