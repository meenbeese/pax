package format

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
	"github.com/meenbeese/pax/internal/tool"
)

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

// NPM reads npm packages using npm install and npm ls.
type NPM struct{ pax.NopFormat }

func (NPM) Type() string { return "npm" }

func (NPM) Options() []flags.Option {
	return []flags.Option{
		flags.Str("npm-bin", "npm executable").WithFormat("npm").WithKey("npm_bin").WithDefault("npm"),
		flags.Str("npm-package-name-prefix", "Package name prefix").WithFormat("npm").WithKey("npm_package_name_prefix").WithDefault("node"),
		flags.Str("npm-registry", "npm registry").WithFormat("npm").WithKey("npm_registry"),
	}
}

func (NPM) Output(*pax.Package, string) error {
	return fmt.Errorf("%w: npm cannot produce output packages", pax.ErrUnsupported)
}

func (NPM) Input(p *pax.Package, arg string) error {
	runner := sourceRunner(p)
	npm := p.Attrs.String("npm_bin")
	prefix := p.Attrs.String("prefix")
	if prefix == "" {
		out, err := runner.Output(p.Context, npm, "prefix", "-g")
		if err != nil {
			return err
		}
		prefix = strings.TrimSpace(out)
		p.Attrs["prefix"] = prefix
		p.Attrs["prefix_given"] = true
	}
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	installPrefix := filepath.Join(root, strings.TrimLeft(filepath.ToSlash(prefix), "/"))
	if err := os.MkdirAll(installPrefix, 0755); err != nil {
		return err
	}
	want := arg
	if p.Version != "" && p.Version != "1.0" {
		want += "@" + p.Version
	}
	args := []string{"install", want, "--cache", filepath.Join(p.Workdir, "npm_cache"), "--loglevel", "warn", "--global", "--prefix", installPrefix}
	if registry := p.Attrs.String("npm_registry"); registry != "" {
		args = append(args, "--registry", registry)
	}
	if err := runner.Run(p.Context, npm, args...); err != nil {
		return err
	}
	listArgs := []string{"ls", "--json", "--long", "--global", "--prefix", installPrefix}
	if registry := p.Attrs.String("npm_registry"); registry != "" {
		listArgs = append(listArgs, "--registry", registry)
	}
	out, err := runner.Output(p.Context, npm, listArgs...)
	if err != nil {
		return err
	}
	var result struct {
		Dependencies map[string]struct {
			Version     string `json:"version"`
			Description string `json:"description"`
			Homepage    string `json:"homepage"`
			Repository  any    `json:"repository"`
			Author      any    `json:"author"`
		} `json:"dependencies"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		return &pax.InvalidConfigurationError{Message: "Could not parse npm ls JSON"}
	}
	name := result.Name
	info := struct {
		Version     string
		Description string
		Homepage    string
		Repository  any
		Author      any
	}{}
	for depName, dep := range result.Dependencies {
		name = depName
		info.Version = dep.Version
		info.Description = dep.Description
		info.Homepage = dep.Homepage
		info.Repository = dep.Repository
		info.Author = dep.Author
		break
	}
	if name == "" {
		return &pax.InvalidConfigurationError{Message: "npm ls returned no package"}
	}
	prefixName := p.Attrs.String("npm_package_name_prefix")
	p.Name = prefixName + "-" + name
	p.Version = info.Version
	if p.Version == "" {
		p.Version = "0.0.0"
	}
	p.Description = info.Description
	p.URL = npmRepositoryURL(info.Repository)
	if p.URL == "" {
		p.URL = info.Homepage
	}
	if p.URL == "" {
		p.URL = "https://npmjs.org/package/" + p.Name
	}
	p.Vendor = npmAuthor(info.Author)
	p.Category = "Libraries"
	p.Architecture = "all"
	return nil
}

func npmRepositoryURL(repository any) string {
	switch value := repository.(type) {
	case string:
		return value
	case map[string]any:
		if url, ok := value["url"].(string); ok {
			return url
		}
	}
	return ""
}

func npmAuthor(author any) string {
	switch value := author.(type) {
	case string:
		if value != "" {
			return value
		}
	case map[string]any:
		name, _ := value["name"].(string)
		email, _ := value["email"].(string)
		if name == "" {
			name = "unknown"
		}
		if email == "" {
			email = "unknown@unknown.unknown"
		}
		return fmt.Sprintf("%s <%s>", name, email)
	}
	return "Unknown <unknown@unknown.unknown>"
}

// CPAN resolves, reads, and stages Perl distributions.
type CPAN struct{ pax.NopFormat }

func (CPAN) Type() string { return "cpan" }

func (CPAN) Options() []flags.Option {
	return []flags.Option{
		flags.Str("cpan-perl-bin", "Perl executable").WithFormat("cpan").WithKey("cpan_perl_bin").WithDefault("perl"),
		flags.Str("cpan-cpanm-bin", "cpanm executable").WithFormat("cpan").WithKey("cpan_cpanm_bin").WithDefault("cpanm"),
		flags.Str("cpan-mirror", "CPAN mirror").WithFormat("cpan").WithKey("cpan_mirror"),
		flags.BoolOpt("cpan-mirror-only", "Only use the specified mirror", false).WithFormat("cpan").WithKey("cpan_mirror_only"),
		flags.Str("cpan-package-name-prefix", "Package name prefix").WithFormat("cpan").WithKey("cpan_package_name_prefix").WithDefault("perl"),
		flags.Slice("cpan-disable-dependency", "Perl dependency to omit").WithFormat("cpan").WithKey("cpan_disable_dependencies").WithDefault([]string{"vars", "warnings", "strict", "Config"}),
		flags.BoolOpt("cpan-test", "Run module tests", true).WithFormat("cpan").WithKey("cpan_test"),
		flags.BoolOpt("cpan-verbose", "Produce verbose cpanm output", false).WithFormat("cpan").WithKey("cpan_verbose"),
		flags.Str("cpan-perl-lib-path", "Target Perl library path").WithFormat("cpan").WithKey("cpan_perl_lib_path"),
		flags.BoolOpt("cpan-sandbox-non-core", "Sandbox non-core modules", true).WithFormat("cpan").WithKey("cpan_sandbox_non_core"),
		flags.BoolOpt("cpan-cpanm-force", "Pass --force to cpanm", false).WithFormat("cpan").WithKey("cpan_cpanm_force"),
		flags.Str("cpan-metacpan-api-url", "MetaCPAN API URL").WithFormat("cpan").WithKey("cpan_metacpan_api_url").WithDefault("https://fastapi.metacpan.org"),
	}
}

func (CPAN) Output(*pax.Package, string) error {
	return fmt.Errorf("%w: cpan cannot produce output packages", pax.ErrUnsupported)
}

func (CPAN) Input(p *pax.Package, arg string) error {
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}
	requestedVersion := p.Version
	var dir string
	var meta map[string]any
	var err error
	if isDir(arg) || fileExists(arg) {
		dir, err = cpanSourceDir(p, arg)
	} else {
		var archive string
		meta, archive, err = downloadCPANModule(ctx, p, arg, requestedVersion)
		if err == nil {
			dir, err = cpanSourceDir(p, archive)
		}
	}
	if err != nil {
		return err
	}
	localMetadata, err := readCPANMetadata(dir)
	if err != nil {
		return err
	}
	if meta == nil {
		meta = make(map[string]any)
	}
	for key, value := range localMetadata {
		meta[key] = value
	}
	if len(meta) == 0 {
		return &pax.InvalidConfigurationError{Message: "Could not find CPAN metadata (META.json/META.yml/MYMETA)"}
	}
	p.Version = cpanString(meta["version"])
	p.Description = cpanString(meta["abstract"])
	p.License = cpanLicense(meta["license"])
	p.Category = "Libraries/Perl"
	p.Architecture = "all"
	name := cpanString(meta["name"])
	release := cpanString(meta["release"])
	if release == "" {
		release = cpanString(meta["distribution"])
	}
	if release != "" {
		name = release
		if version := p.Version; version != "" {
			name = strings.TrimSuffix(release, "-"+version)
		}
	}
	prefix := p.Attrs.String("cpan_package_name_prefix")
	p.Name = prefix + "-" + strings.ReplaceAll(name, "::", "-")
	p.Vendor = cpanAuthor(meta["author"])
	p.URL = cpanURL(meta["resources"])
	if !p.Attrs.Bool("no_auto_depends") {
		requires := cpanRequires(meta)
		for dep, version := range requires {
			if containsString(p.Attrs.Strings("cpan_disable_dependencies"), dep) {
				continue
			}
			if dep == "perl" {
				p.Dependencies = append(p.Dependencies, "perl >= "+cpanPerlVersion(version))
			} else {
				name := "perl(" + strings.ReplaceAll(dep, "-", "::") + ")"
				if version != "" && version != "0" {
					p.Dependencies = append(p.Dependencies, name+" >= "+version)
				} else {
					p.Dependencies = append(p.Dependencies, name)
				}
			}
		}
	}
	runner := sourceRunner(p)
	cpanm := p.Attrs.String("cpan_cpanm_bin")
	dependenciesDir, err := p.BuildPath("cpan")
	if err != nil {
		return err
	}
	args := []string{"-l", dependenciesDir, dir}
	if p.Attrs.Bool("cpan_sandbox_non_core") {
		args = []string{"-L", dependenciesDir, dir}
	}
	args = append(args, "--installdeps")
	if !p.Attrs.Bool("cpan_test") {
		args = append(args, "-n")
	}
	if mirror := p.Attrs.String("cpan_mirror"); mirror != "" {
		args = append(args, "--mirror", mirror)
		if p.Attrs.Bool("cpan_mirror_only") {
			args = append(args, "--mirror-only")
		}
	}
	if p.Attrs.Bool("cpan_cpanm_force") {
		args = append(args, "--force")
	}
	if p.Attrs.Bool("cpan_verbose") {
		args = append(args, "--verbose")
	}
	if err := runner.Run(ctx, cpanm, args...); err != nil {
		return err
	}
	if err := installCPANDistribution(p, runner, ctx, dir, dependenciesDir); err != nil {
		return err
	}
	if err := removeCPANBuildArtifacts(p); err != nil {
		return err
	}
	return setCPANArchitecture(p)
}

func downloadCPANModule(ctx context.Context, p *pax.Package, module, version string) (map[string]any, string, error) {
	if strings.TrimSpace(module) == "" {
		return nil, "", &pax.InvalidConfigurationError{Message: "CPAN module name must not be empty"}
	}
	apiURL := strings.TrimRight(p.Attrs.String("cpan_metacpan_api_url"), "/")
	if apiURL == "" {
		return nil, "", &pax.InvalidConfigurationError{Message: "MetaCPAN API URL must not be empty"}
	}
	moduleQuery := map[string]any{
		"query": map[string]any{
			"bool": map[string]any{
				"must": []any{
					map[string]any{"term": map[string]string{"module.name": module}},
					map[string]any{"term": map[string]string{"maturity": "released"}},
					map[string]any{"term": map[string]string{versionField(version): versionValue(version)}},
				},
			},
		},
		"size": 1,
	}
	moduleMetadata, err := searchCPANMeta(ctx, apiURL+"/v1/module/_search", moduleQuery)
	if err != nil {
		return nil, "", err
	}
	moduleVersion := cpanString(moduleMetadata["version"])
	if moduleVersion == "" {
		if details, ok := moduleMetadata["module"].(map[string]any); ok {
			moduleVersion = cpanString(details["version"])
		}
	}
	if version != "" {
		moduleVersion = version
	}
	distribution := cpanString(moduleMetadata["distribution"])
	if distribution == "" {
		release := cpanString(moduleMetadata["release"])
		if suffix := "-" + moduleVersion; moduleVersion != "" && strings.HasSuffix(release, suffix) {
			distribution = strings.TrimSuffix(release, suffix)
		}
	}
	if distribution == "" || moduleVersion == "" {
		return nil, "", &pax.InvalidConfigurationError{Message: fmt.Sprintf("MetaCPAN returned incomplete release metadata for module %q", module)}
	}

	releaseQuery := map[string]any{
		"query":   map[string]any{"term": map[string]string{"name": distribution + "-" + moduleVersion}},
		"_source": []string{"download_url"},
		"size":    1,
	}
	releaseMetadata, err := searchCPANMeta(ctx, apiURL+"/v1/release/_search?_source=download_url", releaseQuery)
	if err != nil {
		return nil, "", err
	}
	downloadURL := cpanString(releaseMetadata["download_url"])
	if downloadURL == "" {
		return nil, "", &pax.InvalidConfigurationError{Message: fmt.Sprintf("MetaCPAN did not provide a download URL for %s-%s", distribution, moduleVersion)}
	}
	downloadURL, err = cpanDownloadURL(downloadURL, p.Attrs.String("cpan_mirror"))
	if err != nil {
		return nil, "", err
	}
	archive, err := fetchCPANArchive(ctx, p, downloadURL)
	if err != nil {
		return nil, "", err
	}
	if moduleMetadata["version"] == nil {
		moduleMetadata["version"] = moduleVersion
	}
	if moduleMetadata["distribution"] == nil {
		moduleMetadata["distribution"] = distribution
	}
	return moduleMetadata, archive, nil
}

func versionField(version string) string {
	if version == "" {
		return "status"
	}
	return "module.version"
}

func versionValue(version string) string {
	if version == "" {
		return "latest"
	}
	return version
}

func searchCPANMeta(ctx context.Context, endpoint string, query map[string]any) (map[string]any, error) {
	data, err := json.Marshal(query)
	if err != nil {
		return nil, err
	}
	body, err := cpanHTTPRequest(ctx, http.MethodPost, endpoint, data)
	if err != nil {
		return nil, err
	}
	var result struct {
		Hits struct {
			Hits []struct {
				Source map[string]any `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse MetaCPAN response from %s: %w", endpoint, err)
	}
	if len(result.Hits.Hits) == 0 || result.Hits.Hits[0].Source == nil {
		return nil, &pax.InvalidConfigurationError{Message: fmt.Sprintf("MetaCPAN returned no results for %s", endpoint)}
	}
	return result.Hits.Hits[0].Source, nil
}

func cpanHTTPRequest(ctx context.Context, method, endpoint string, body []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create MetaCPAN request: %w", err)
	}
	request.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 2 * time.Minute}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("MetaCPAN request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		details, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("MetaCPAN request %s returned %s: %s", endpoint, response.Status, strings.TrimSpace(string(details)))
	}
	return io.ReadAll(response.Body)
}

func cpanDownloadURL(downloadURL, mirror string) (string, error) {
	download, err := url.Parse(downloadURL)
	if err != nil || (download.Scheme != "http" && download.Scheme != "https") || download.Host == "" {
		return "", &pax.InvalidConfigurationError{Message: fmt.Sprintf("MetaCPAN returned an invalid download URL %q", downloadURL)}
	}
	if mirror == "" {
		return download.String(), nil
	}
	mirrorURL, err := url.Parse(strings.TrimRight(mirror, "/") + download.EscapedPath())
	if err != nil || (mirrorURL.Scheme != "http" && mirrorURL.Scheme != "https") || mirrorURL.Host == "" {
		return "", &pax.InvalidConfigurationError{Message: fmt.Sprintf("Invalid CPAN mirror URL %q", mirror)}
	}
	return mirrorURL.String(), nil
}

func fetchCPANArchive(ctx context.Context, p *pax.Package, downloadURL string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return "", fmt.Errorf("create CPAN archive request: %w", err)
	}
	response, err := (&http.Client{Timeout: 5 * time.Minute}).Do(request)
	if err != nil {
		return "", fmt.Errorf("download CPAN archive: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		details, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return "", fmt.Errorf("download CPAN archive returned %s: %s", response.Status, strings.TrimSpace(string(details)))
	}
	parsedURL, err := url.Parse(downloadURL)
	if err != nil {
		return "", err
	}
	filename := path.Base(parsedURL.Path)
	if filename == "." || filename == "/" || filename == "" {
		filename = "cpan-module.tar.gz"
	}
	archive, err := p.BuildPath("cpan-downloads", filename)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(archive), 0755); err != nil {
		return "", err
	}
	output, err := os.Create(archive)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(output, response.Body); err != nil {
		_ = output.Close()
		return "", err
	}
	if err := output.Close(); err != nil {
		return "", err
	}
	return archive, nil
}

func cpanSourceDir(p *pax.Package, arg string) (string, error) {
	if isDir(arg) {
		return locateCPANModuleDir(arg)
	}
	if !fileExists(arg) {
		return "", &pax.InvalidConfigurationError{Message: fmt.Sprintf("CPAN input %q is not a local directory or distribution archive", arg)}
	}

	build, err := p.BuildPath("cpan-module")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(build, 0755); err != nil {
		return "", err
	}
	file, err := os.Open(arg)
	if err != nil {
		return "", &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot read CPAN archive %q: %v", arg, err)}
	}
	compression, reader := sniffCompression(file)
	if compression == "none" {
		if fromPath := compressionFromPath(arg); fromPath != "none" {
			compression = fromPath
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				file.Close()
				return "", err
			}
			reader = file
		}
	}
	stream, err := compressionReader(compression, reader)
	if err != nil {
		file.Close()
		return "", err
	}
	if err := extractTar(stream, build); err != nil {
		_ = closeReader(stream)
		_ = file.Close()
		return "", err
	}
	if err := closeReader(stream); err != nil {
		_ = file.Close()
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	return locateCPANModuleDir(build)
}

func locateCPANModuleDir(root string) (string, error) {
	metadataFiles := []string{"META.json", "MYMETA.json", "META.yml", "MYMETA.yml"}
	hasMetadata := func(dir string) bool {
		for _, name := range metadataFiles {
			if fileExists(filepath.Join(dir, name)) {
				return true
			}
		}
		return false
	}
	if hasMetadata(root) {
		return root, nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	var candidates []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name())
		if hasMetadata(path) {
			candidates = append(candidates, path)
		}
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	if len(candidates) > 1 {
		return "", &pax.InvalidConfigurationError{Message: fmt.Sprintf("CPAN archive %q contains multiple module metadata files", root)}
	}
	return "", &pax.InvalidConfigurationError{Message: fmt.Sprintf("Could not find CPAN metadata (META.json/META.yml/MYMETA) in %q", root)}
}

func readCPANMetadata(dir string) (map[string]any, error) {
	for _, name := range []string{"META.json", "MYMETA.json", "META.yml", "MYMETA.yml"} {
		path := filepath.Join(dir, name)
		if !fileExists(path) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if strings.HasSuffix(name, ".json") {
			var metadata map[string]any
			if err := json.Unmarshal(data, &metadata); err != nil {
				return nil, fmt.Errorf("parse CPAN metadata %q: %w", path, err)
			}
			return metadata, nil
		}
		return parseSimpleCPANYAML(string(data)), nil
	}
	return nil, nil
}

func installCPANDistribution(p *pax.Package, runner tool.Runner, ctx context.Context, moduleDir, dependenciesDir string) error {
	perl := p.Attrs.String("cpan_perl_bin")
	prefix := p.Attrs.String("prefix")
	if prefix == "" {
		prefix = "/usr/local"
	}
	stage, err := p.StagingPath()
	if err != nil {
		return err
	}
	perlLocalLib := "-Mlocal::lib=" + dependenciesDir
	customLibPath := p.Attrs.String("cpan_perl_lib_path")

	if fileExists(filepath.Join(moduleDir, "Build.PL")) {
		if err := runSourceInDir(runner, ctx, moduleDir, perl, perlLocalLib, "Build.PL"); err != nil {
			return err
		}
		if err := runSourceInDir(runner, ctx, moduleDir, perl, perlLocalLib, "./Build"); err != nil {
			return err
		}
		if p.Attrs.Bool("cpan_test") {
			if err := runSourceInDir(runner, ctx, moduleDir, perl, perlLocalLib, "./Build", "test"); err != nil {
				return err
			}
		}
		installArgs := []string{"./Build", "install"}
		if customLibPath != "" {
			installArgs = append(installArgs, "--install_path", "lib="+customLibPath)
		}
		installArgs = append(installArgs, "--prefix", prefix, "--destdir", stage, "--install_base", "")
		return runSourceInDir(runner, ctx, moduleDir, perl, append([]string{perlLocalLib}, installArgs...)...)
	}

	if !fileExists(filepath.Join(moduleDir, "Makefile.PL")) {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot build CPAN distribution %q: neither Makefile.PL nor Build.PL exists", moduleDir)}
	}
	makefileArgs := []string{perlLocalLib, "Makefile.PL", "PREFIX=" + prefix}
	if customLibPath != "" {
		makefileArgs = append(makefileArgs, "LIB="+customLibPath)
	}
	makefileArgs = append(makefileArgs, "INSTALL_BASE=")
	if err := runSourceInDir(runner, ctx, moduleDir, perl, makefileArgs...); err != nil {
		return err
	}

	perl5lib := filepath.Join(dependenciesDir, "lib", "perl5")
	runMake := func(args ...string) error {
		envArgs := append([]string{"PERL5LIB=" + perl5lib, "make"}, args...)
		return runSourceInDir(runner, ctx, moduleDir, "env", envArgs...)
	}
	if err := runMake(); err != nil {
		return err
	}
	if p.Attrs.Bool("cpan_test") {
		if err := runMake("test"); err != nil {
			return err
		}
	}
	return runMake("DESTDIR="+stage, "install")
}

func removeCPANBuildArtifacts(p *pax.Package) error {
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	var remove []string
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && (entry.Name() == ".packlist" || entry.Name() == "perllocal.pod") {
			remove = append(remove, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, path := range remove {
		if err := os.Remove(path); err != nil {
			return err
		}
		for parent := filepath.Dir(path); parent != root && strings.HasPrefix(parent, root+string(filepath.Separator)); parent = filepath.Dir(parent) {
			entries, err := os.ReadDir(parent)
			if err != nil {
				return err
			}
			if len(entries) != 0 {
				break
			}
			if err := os.Remove(parent); err != nil {
				return err
			}
		}
	}
	return nil
}

func setCPANArchitecture(p *pax.Package) error {
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".so") {
			p.Architecture = "native"
			return filepath.SkipAll
		}
		return nil
	})
}

func cpanString(value any) string {
	if value == nil {
		return ""
	}
	switch value := value.(type) {
	case string:
		return value
	case float64:
		return fmt.Sprintf("%.0f", value)
	default:
		return fmt.Sprintf("%v", value)
	}
}

func cpanLicense(value any) string {
	switch value := value.(type) {
	case []any:
		if len(value) > 0 {
			return cpanString(value[0])
		}
	case []string:
		if len(value) > 0 {
			return value[0]
		}
	case nil:
		return "unknown"
	default:
		return cpanString(value)
	}
	return "unknown"
}

func cpanAuthor(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case []any:
		values := make([]string, 0, len(value))
		for _, item := range value {
			values = append(values, cpanString(item))
		}
		return strings.Join(values, ", ")
	}
	return "No Vendor Or Author Provided"
}

func cpanURL(resources any) string {
	resource, ok := resources.(map[string]any)
	if !ok {
		return "unknown"
	}
	homepage := cpanString(resource["homepage"])
	if homepage != "" {
		return homepage
	}
	return "unknown"
}

func cpanRequires(meta map[string]any) map[string]string {
	result := map[string]string{}
	if runtime, ok := meta["prereqs"].(map[string]any); ok {
		if runtimeSection, ok := runtime["runtime"].(map[string]any); ok {
			if requires, ok := runtimeSection["requires"].(map[string]any); ok {
				for name, version := range requires {
					result[name] = cpanString(version)
				}
			}
		}
	}
	if requires, ok := meta["requires"].(map[string]any); ok {
		for name, version := range requires {
			result[name] = cpanString(version)
		}
	}
	return result
}

func cpanPerlVersion(version string) string {
	release := strings.TrimSpace(version)
	if len(release) == 7 && release[0] >= '0' && release[0] <= '9' {
		return release[:1] + "." + strings.TrimLeft(release[1:4], "0") + "." + strings.TrimLeft(release[4:], "0")
	}
	return release
}

func parseSimpleCPANYAML(text string) map[string]any {
	result := map[string]any{}
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(strings.Trim(value, `"' `))
		if key != "" {
			result[key] = value
		}
	}
	return result
}

// PEAR reads PHP PEAR packages.
type PEAR struct{ pax.NopFormat }

func (PEAR) Type() string { return "pear" }

func (PEAR) Options() []flags.Option {
	return []flags.Option{
		flags.Str("pear-package-name-prefix", "Package name prefix").WithFormat("pear").WithKey("pear_package_name_prefix").WithDefault("php-pear"),
		flags.Str("pear-channel", "PEAR channel URL").WithFormat("pear").WithKey("pear_channel"),
		flags.BoolOpt("pear-channel-update", "Run pear channel-update", false).WithFormat("pear").WithKey("pear_channel_update"),
		flags.Str("pear-bin-dir", "Directory for PEAR executables").WithFormat("pear").WithKey("pear_bin_dir"),
		flags.Str("pear-php-bin", "PHP executable").WithFormat("pear").WithKey("pear_php_bin"),
		flags.Str("pear-php-dir", "PHP library directory").WithFormat("pear").WithKey("pear_php_dir"),
		flags.Str("pear-data-dir", "PEAR data directory").WithFormat("pear").WithKey("pear_data_dir"),
	}
}

func (PEAR) Output(*pax.Package, string) error {
	return fmt.Errorf("%w: pear cannot produce output packages", pax.ErrUnsupported)
}

func (PEAR) Input(p *pax.Package, arg string) error {
	runner := sourceRunner(p)
	if _, err := runner.LookPath("pear"); err != nil {
		return err
	}
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	prefix := p.Attrs.String("prefix")
	if prefix == "" {
		prefix = "/usr/share"
	}
	installRoot := filepath.Join(root, strings.TrimLeft(filepath.ToSlash(prefix), "/"))
	config, err := p.BuildPath("pear.config")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(config), 0755); err != nil {
		return err
	}
	if err := runner.Run(p.Context, "pear", "config-create", installRoot, config); err != nil {
		return err
	}
	if dir := p.Attrs.String("pear_php_dir"); dir != "" {
		if err := runner.Run(p.Context, "pear", "-c", config, "config-set", "php_dir", filepath.Join(installRoot, dir)); err != nil {
			return err
		}
	}
	if dir := p.Attrs.String("pear_data_dir"); dir != "" {
		if err := runner.Run(p.Context, "pear", "-c", config, "config-set", "data_dir", filepath.Join(installRoot, dir)); err != nil {
			return err
		}
	}
	binDir := p.Attrs.String("pear_bin_dir")
	if binDir == "" {
		binDir = "usr/bin"
	}
	if err := runner.Run(p.Context, "pear", "-c", config, "config-set", "bin_dir", binDir); err != nil {
		return err
	}
	phpBin := p.Attrs.String("pear_php_bin")
	if phpBin == "" {
		phpBin = "/usr/bin/php"
	}
	if err := runner.Run(p.Context, "pear", "-c", config, "config-set", "php_bin", phpBin); err != nil {
		return err
	}
	if p.Attrs.Bool("pear_channel_update") {
		channel := p.Attrs.String("pear_channel")
		if channel == "" {
			channel = "pear"
		}
		if err := runner.Run(p.Context, "pear", "-c", config, "channel-update", channel); err != nil {
			return err
		}
	}
	inputPackage := arg
	if channel := p.Attrs.String("pear_channel"); channel != "" {
		inputPackage = channel + "/" + arg
	}
	if err := runner.Run(p.Context, "pear", "-c", config, "install", "-n", "-f", inputPackage); err != nil {
		return err
	}
	out, err := runner.Output(p.Context, "pear", "-c", config, "remote-info", inputPackage)
	if err != nil {
		return err
	}
	fields := parsePEARRemoteInfo(out)
	p.Name = p.Attrs.String("pear_package_name_prefix") + "-" + fields["Package"]
	p.Version = fields["Installed"]
	p.Description = fields["Summary"]
	p.URL = fields["Homepage"]
	p.Architecture = "all"
	return nil
}

func parsePEARRemoteInfo(text string) map[string]string {
	result := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		result[key] = strings.TrimSpace(value)
	}
	return result
}

func downloadSourceURL(url, destination string) error {
	response, err := http.Get(url)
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
