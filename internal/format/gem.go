package format

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
	"github.com/meenbeese/pax/internal/tool"
	"gopkg.in/yaml.v3"
)

// Gem reads RubyGems packages.
type Gem struct{ pax.NopFormat }

func (Gem) Type() string { return "gem" }

func (Gem) Options() []flags.Option {
	return []flags.Option{
		flags.Str("gem-bin-path", "The directory to install gem executables").WithFormat("gem").WithKey("gem_bin_path"),
		flags.Str("gem-package-name-prefix", "Name prefix for gem packages").WithFormat("gem").WithKey("gem_package_name_prefix").WithDefault("rubygem"),
		flags.Str("gem-package-prefix", "(Deprecated) Name prefix for gem packages").WithFormat("gem").WithKey("gem_package_prefix"),
		flags.Str("gem", "Path to the gem executable").WithFormat("gem").WithKey("gem_gem").WithDefault("gem"),
		flags.Str("gem-shebang", "Replace executable shebangs").WithFormat("gem").WithKey("gem_shebang"),
		flags.BoolOpt("gem-fix-name", "Prefix the target package name", true).WithFormat("gem").WithKey("gem_fix_name"),
		flags.BoolOpt("gem-fix-dependencies", "Prefix dependency names", true).WithFormat("gem").WithKey("gem_fix_dependencies"),
		flags.BoolOpt("gem-env-shebang", "Rewrite executable shebangs to use env", true).WithFormat("gem").WithKey("gem_env_shebang"),
		flags.BoolOpt("gem-prerelease", "Allow prerelease gem versions", false).WithFormat("gem").WithKey("gem_prerelease"),
		flags.Slice("gem-disable-dependency", "Gem dependency to omit").WithFormat("gem").WithKey("gem_disable_dependencies"),
		flags.BoolOpt("gem-embed-dependencies", "Install gem dependencies", false).WithFormat("gem").WithKey("gem_embed_dependencies"),
		flags.BoolOpt("gem-version-bins", "Append the package version to executables", false).WithFormat("gem").WithKey("gem_version_bins"),
		flags.Str("gem-stagingdir", "Temporary gem staging directory").WithFormat("gem").WithKey("gem_stagingdir"),
		flags.Str("gem-git-repo", "Git repository used instead of RubyGems").WithFormat("gem").WithKey("gem_git_repo"),
		flags.Str("gem-git-branch", "Git branch used for a gem repository").WithFormat("gem").WithKey("gem_git_branch"),
	}
}

func (Gem) Output(*pax.Package, string) error {
	return fmt.Errorf("%w: gem cannot produce output packages", pax.ErrUnsupported)
}

func (Gem) Input(p *pax.Package, arg string) error {
	runner := gemRunner(p)
	gemPath := arg
	if !fileExists(arg) {
		build, err := p.BuildPath(arg)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(build, 0755); err != nil {
			return err
		}
		args := []string{"fetch", arg}
		if p.Attrs.Bool("gem_prerelease") {
			args = append(args, "--prerelease")
		}
		if p.Version != "" {
			args = append(args, "--version", p.Version)
		}
		if err := runner.Run(p.Context, p.Attrs.String("gem_gem"), args...); err != nil {
			return err
		}
		matches, err := filepath.Glob(filepath.Join(build, "*.gem"))
		if err != nil || len(matches) != 1 {
			return &pax.InvalidConfigurationError{Message: "Unexpected gem download: expected exactly one .gem file"}
		}
		gemPath = matches[0]
	}

	meta, err := readGemMetadata(gemPath)
	if err != nil {
		return err
	}
	prefix := p.Attrs.String("gem_package_name_prefix")
	if prefix == "" {
		prefix = p.Attrs.String("gem_package_prefix")
	}
	if prefix == "" {
		prefix = "rubygem"
	}
	p.Name = meta.name
	if p.Attrs.Bool("gem_fix_name") {
		p.Name = prefix + "-" + meta.name
	}
	p.Version = normalizeGemVersion(meta.version)
	p.License = meta.license
	p.Vendor = meta.authors
	p.URL = meta.homepage
	p.Category = "Languages/Development/Ruby"
	p.Description = meta.description
	if p.Description == "" {
		p.Description = meta.summary
	}
	if p.Description == "" {
		p.Description = fmt.Sprintf("%s - no description given", meta.name)
	}
	p.Architecture = "all"
	if meta.extensions {
		p.Architecture = "native"
	}
	p.Provides = append(p.Provides, fmt.Sprintf("%s = %s", p.Name, p.Version))
	if !p.Attrs.Bool("no_auto_depends") && !p.Attrs.Bool("gem_embed_dependencies") {
		for _, dep := range meta.dependencies {
			if containsString(p.Attrs.Strings("gem_disable_dependencies"), dep.name) {
				continue
			}
			name := dep.name
			if p.Attrs.Bool("gem_fix_dependencies") {
				name = prefix + "-" + dep.name
			}
			for _, req := range dep.requirements {
				p.Dependencies = append(p.Dependencies, strings.TrimSpace(name+" "+req))
			}
		}
	}

	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	installdir := ""
	if custom := p.Attrs.String("prefix"); custom != "" {
		installdir = filepath.Join(root, strings.TrimLeft(filepath.ToSlash(custom), "/"))
	} else {
		out, err := runner.Output(p.Context, p.Attrs.String("gem_gem"), "env", "gemdir")
		if err != nil {
			out = "/var/lib/gems"
		}
		installdir = filepath.Join(root, strings.TrimLeft(strings.TrimSpace(out), "/"))
	}
	if err := os.MkdirAll(installdir, 0755); err != nil {
		return err
	}
	args := []string{"install", "--quiet", "--no-user-install", "--install-dir", installdir, "--no-document"}
	if !p.Attrs.Bool("gem_embed_dependencies") {
		args = append(args, "--ignore-dependencies")
	}
	if p.Attrs.Bool("gem_env_shebang") {
		args = append(args, "-E")
	}
	args = append(args, gemPath)
	return runner.Run(p.Context, p.Attrs.String("gem_gem"), args...)
}

type gemMetadata struct {
	name         string
	version      string
	license      string
	authors      string
	homepage     string
	description  string
	summary      string
	extensions   bool
	dependencies []gemDependency
}

type gemDependency struct {
	name         string
	requirements []string
}

func readGemMetadata(path string) (gemMetadata, error) {
	file, err := os.Open(path)
	if err != nil {
		return gemMetadata{}, &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot read gem package '%s': %v", path, err)}
	}
	defer file.Close()
	tr := tar.NewReader(file)
	var metadata []byte
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return gemMetadata{}, err
		}
		if header.Name != "metadata.gz" {
			continue
		}
		gz, err := gzip.NewReader(tr)
		if err != nil {
			return gemMetadata{}, err
		}
		metadata, err = io.ReadAll(gz)
		_ = gz.Close()
		if err != nil {
			return gemMetadata{}, err
		}
		break
	}
	if len(metadata) == 0 {
		return gemMetadata{}, &pax.InvalidConfigurationError{Message: "Gem package has no metadata.gz"}
	}
	var root yaml.Node
	if err := yaml.Unmarshal(metadata, &root); err != nil {
		return gemMetadata{}, err
	}
	doc := yamlDocument(&root)
	if doc == nil {
		return gemMetadata{}, &pax.InvalidConfigurationError{Message: "Gem metadata is empty"}
	}
	meta := gemMetadata{
		name:        yamlScalar(doc, "name"),
		license:     yamlScalar(doc, "license"),
		authors:     strings.Join(yamlStringList(doc, "authors"), ", "),
		homepage:    yamlScalar(doc, "homepage"),
		description: yamlScalar(doc, "description"),
		summary:     yamlScalar(doc, "summary"),
	}
	meta.version = yamlNestedScalar(doc, "version")
	if meta.version == "" {
		meta.version = "0"
	}
	if license := yamlScalar(doc, "licenses"); license == "" && len(yamlStringList(doc, "licenses")) > 0 {
		meta.license = strings.Join(yamlStringList(doc, "licenses"), ", ")
	}
	if meta.license == "" {
		meta.license = "unknown"
	}
	meta.extensions = len(yamlNodes(doc, "extensions")) > 0
	meta.dependencies = readGemDependencies(doc)
	if meta.name == "" {
		return gemMetadata{}, &pax.InvalidConfigurationError{Message: "Gem metadata has no name"}
	}
	return meta, nil
}

func readGemDependencies(doc *yaml.Node) []gemDependency {
	depsNode := yamlNode(doc, "runtime_dependencies")
	if depsNode == nil {
		return nil
	}
	var result []gemDependency
	for _, item := range depsNode.Content {
		name := yamlScalar(item, "name")
		if name == "" {
			continue
		}
		reqNode := yamlNode(item, "requirement")
		requirements := yamlRequirementStrings(reqNode)
		if len(requirements) == 0 {
			requirements = []string{""}
		}
		result = append(result, gemDependency{name: name, requirements: requirements})
	}
	return result
}

func yamlRequirementStrings(node *yaml.Node) []string {
	if node == nil {
		return nil
	}
	reqs := yamlNode(node, "requirements")
	if reqs == nil {
		return nil
	}
	var result []string
	for _, pair := range reqs.Content {
		if pair.Kind != yaml.SequenceNode || len(pair.Content) < 2 {
			continue
		}
		op := pair.Content[0].Value
		version := yamlNodeValue(pair.Content[1])
		result = append(result, strings.TrimSpace(op+" "+version))
	}
	return result
}

func yamlDocument(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		return node.Content[0]
	}
	return node
}

func yamlNode(node *yaml.Node, key string) *yaml.Node {
	if node == nil {
		return nil
	}
	if node.Kind == yaml.DocumentNode {
		node = yamlDocument(node)
	}
	if node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func yamlNodes(node *yaml.Node, key string) []*yaml.Node {
	n := yamlNode(node, key)
	if n == nil {
		return nil
	}
	return n.Content
}

func yamlScalar(node *yaml.Node, key string) string {
	n := yamlNode(node, key)
	if n == nil {
		return ""
	}
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	return ""
}

func yamlNestedScalar(node *yaml.Node, key string) string {
	n := yamlNode(node, key)
	if n == nil {
		return ""
	}
	if nested := yamlNode(n, "version"); nested != nil {
		return yamlNodeValue(nested)
	}
	return yamlNodeValue(n)
}

func yamlNodeValue(node *yaml.Node) string {
	if node == nil {
		return ""
	}
	if node.Kind == yaml.ScalarNode {
		return node.Value
	}
	if node.Kind == yaml.SequenceNode {
		values := make([]string, 0, len(node.Content))
		for _, child := range node.Content {
			values = append(values, yamlNodeValue(child))
		}
		return strings.Join(values, ", ")
	}
	return ""
}

func yamlStringList(node *yaml.Node, key string) []string {
	n := yamlNode(node, key)
	if n == nil {
		return nil
	}
	if n.Kind == yaml.ScalarNode {
		return []string{n.Value}
	}
	var values []string
	for _, child := range n.Content {
		values = append(values, yamlNodeValue(child))
	}
	return values
}

func normalizeGemVersion(version string) string {
	matches := regexp.MustCompile(`\d+`).FindAllString(version, -1)
	if len(matches) == 0 {
		return version
	}
	for len(matches) < 3 {
		matches = append(matches, "0")
	}
	return strings.Join(matches[:3], ".")
}

func gemRunner(p *pax.Package) tool.Runner {
	if p.Runner != nil {
		return p.Runner
	}
	return tool.ExecRunner{}
}
