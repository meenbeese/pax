package format

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

var pacmanDependencyPattern = regexp.MustCompile(`^[\sA-Za-z0-9><=+._@-]+$`)
var pacmanFunctionPattern = regexp.MustCompile(`^\s*(\w+)\s*\(\s*\)\s*\{\s*(.*?)\s*\}?\s*$`)

// Pacman reads and writes Arch Linux package archives.
type Pacman struct{ pax.NopFormat }

func (Pacman) Type() string { return "pacman" }

func (Pacman) Options() []flags.Option {
	return []flags.Option{
		flags.Slice("pacman-optional-depends", "Optional Pacman dependency").WithFormat("pacman").WithKey("pacman_optional_depends"),
		flags.BoolOpt("pacman-use-file-permissions", "Preserve staged file ownership in the archive", false).WithFormat("pacman").WithKey("pacman_use_file_permissions"),
		flags.Str("pacman-user", "Default Pacman archive owner").WithFormat("pacman").WithKey("pacman_user").WithDefault("root"),
		flags.Str("pacman-group", "Default Pacman archive group").WithFormat("pacman").WithKey("pacman_group").WithDefault("root"),
		flags.Str("pacman-compression", "Pacman archive compression (gz, bzip2, xz, zstd, or none)").WithFormat("pacman").WithKey("pacman_compression").WithDefault("zstd").WithNormalize(normalizePacmanCompression),
	}
}

func pacmanCompressionEnding(compression string) string {
	switch compression {
	case "", "zstd":
		return ".zst"
	case "gz":
		return ".gz"
	case "bzip2":
		return ".bz2"
	case "xz":
		return ".xz"
	default:
		return ""
	}
}

func normalizePacmanCompression(value string) (string, error) {
	switch value {
	case "gz", "bzip2", "xz", "zstd", "none":
		return value, nil
	default:
		return "", fmt.Errorf("invalid Pacman compression %q (must be gz, bzip2, xz, zstd, or none)", value)
	}
}

func (Pacman) Prepare(p *pax.Package) error {
	switch p.Architecture {
	case "", "native":
		ctx := p.Context
		if ctx == nil {
			ctx = context.Background()
		}
		architecture, err := sourceRunner(p).Output(ctx, "uname", "-m")
		if err != nil {
			return err
		}
		p.Architecture = strings.TrimSpace(architecture)
	case "amd64":
		p.Architecture = "x86_64"
	case "arm64":
		p.Architecture = "aarch64"
	case "armhf":
		p.Architecture = "arm7hf"
	case "all", "noarch":
		p.Architecture = "any"
	}
	return nil
}

func (Pacman) OutputName(p *pax.Package, format string) string {
	if format == "" {
		format = "NAME-FULLVERSION-ARCH.EXTENSION"
	}
	if p.Iteration == "" {
		format = strings.ReplaceAll(format, "FULLVERSION", p.Version+"-1")
	} else {
		format = strings.ReplaceAll(format, "FULLVERSION", p.Version+"-"+p.Iteration)
	}
	format = strings.ReplaceAll(format, "EXTENSION", "pkg.tar"+pacmanCompressionEnding(p.Attrs.String("pacman_compression")))
	return p.ToString(format)
}

func (Pacman) Input(p *pax.Package, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open Pacman package %q: %w", path, err)
	}
	defer file.Close()
	compression, reader := sniffCompression(file)
	stream, err := compressionReader(compression, reader)
	if err != nil {
		return err
	}
	if closer, ok := stream.(interface{ Close() error }); ok {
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
	pkgInfoPath := filepath.Join(build, ".PKGINFO")
	data, err := os.ReadFile(pkgInfoPath)
	if err != nil {
		return fmt.Errorf("Pacman package has no .PKGINFO: %w", err)
	}
	fields, err := parsePacmanInfo(string(data))
	if err != nil {
		return fmt.Errorf("parse Pacman .PKGINFO: %w", err)
	}
	if err := readPacmanInfo(p, fields); err != nil {
		return err
	}

	stage, err := p.StagingPath()
	if err != nil {
		return err
	}
	if err := cloneContents(p, build, stage, true); err != nil {
		return err
	}
	for _, control := range []string{".PKGINFO", ".MTREE", ".INSTALL"} {
		if err := os.Remove(filepath.Join(stage, control)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if install, err := os.ReadFile(filepath.Join(build, ".INSTALL")); err == nil {
		for name, contents := range parsePacmanInstall(string(install)) {
			p.Scripts[name] = contents
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if p.Attrs.Bool("no_auto_depends") {
		p.Dependencies = nil
	}
	return nil
}

func (Pacman) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	if err := (Pacman{}).Prepare(p); err != nil {
		return err
	}
	if p.Iteration == "" {
		p.Iteration = "1"
	}
	stage, err := p.StagingPath()
	if err != nil {
		return err
	}
	build, err := p.BuildPath()
	if err != nil {
		return err
	}
	if err := cloneContents(p, stage, build, true); err != nil {
		return err
	}
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}
	runner := sourceRunner(p)
	sizeOutput, err := runner.Output(ctx, "du", "-sk", build)
	if err != nil {
		return err
	}
	sizeFields := strings.Fields(sizeOutput)
	if len(sizeFields) == 0 {
		return fmt.Errorf("du returned no size for Pacman build directory")
	}
	sizeKB, err := strconv.ParseInt(sizeFields[0], 10, 64)
	if err != nil || sizeKB < 0 {
		return fmt.Errorf("invalid du output %q", sizeOutput)
	}
	info := pacmanPackageInfo(p, sizeKB*1024)
	if err := os.WriteFile(filepath.Join(build, ".PKGINFO"), []byte(info), 0644); err != nil {
		return err
	}
	install, err := pacmanInstallScript(p)
	if err != nil {
		return err
	}
	if install != "" {
		if err := os.WriteFile(filepath.Join(build, ".INSTALL"), []byte(install), 0644); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(build)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	options := "!all,use-set,type,uid,gid,mode,time,size,md5,sha256,link"
	mtreeArgs := append([]string{"-czf", ".MTREE", "--format=mtree", "--options", options, "--"}, names...)
	if err := runSourceInDir(runner, ctx, build, "bsdtar", mtreeArgs...); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(build, ".MTREE")); err != nil {
		return fmt.Errorf("bsdtar did not create .MTREE: %w", err)
	}

	var owner *tarOwner
	if !p.Attrs.Bool("pacman_use_file_permissions") {
		owner, err = pacmanOwner(p)
		if err != nil {
			return err
		}
	}
	compression := p.Attrs.String("pacman_compression")
	if compression == "" {
		compression = "zstd"
	}
	archive, err := os.Create(path)
	if err != nil {
		return err
	}
	writer, err := compressionWriter(compression, -1, archive)
	if err != nil {
		_ = archive.Close()
		_ = os.Remove(path)
		return err
	}
	err = writeTarContents(build, writer, sourceDateEpoch(p), owner)
	closeErr := writer.Close()
	if err == nil {
		err = closeErr
	}
	if closeErr := archive.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

func pacmanOwner(p *pax.Package) (*tarOwner, error) {
	userName := p.Attrs.String("pacman_user")
	groupName := p.Attrs.String("pacman_group")
	if userName == "" {
		userName = "root"
	}
	if groupName == "" {
		groupName = "root"
	}
	owner := &tarOwner{UName: userName, GName: groupName}
	if userName != "root" {
		account, err := user.Lookup(userName)
		if err != nil {
			return nil, fmt.Errorf("lookup Pacman owner %q: %w", userName, err)
		}
		if uid, err := strconv.Atoi(account.Uid); err == nil {
			owner.UID = uid
		} else {
			return nil, fmt.Errorf("invalid UID %q for Pacman owner %q", account.Uid, userName)
		}
	}
	if groupName != "root" {
		account, err := user.LookupGroup(groupName)
		if err != nil {
			return nil, fmt.Errorf("lookup Pacman group %q: %w", groupName, err)
		}
		if gid, err := strconv.Atoi(account.Gid); err == nil {
			owner.GID = gid
		} else {
			return nil, fmt.Errorf("invalid GID %q for Pacman group %q", account.Gid, groupName)
		}
	}
	return owner, nil
}

func pacmanPackageInfo(p *pax.Package, size int64) string {
	var out strings.Builder
	version := p.Version + "-" + p.Iteration
	if p.Epoch != "" {
		version = p.Epoch + ":" + version
	}
	url := p.URL
	if url == "" {
		url = "http://nourlgiven.example.com/"
	}
	fmt.Fprintf(&out, "# Generated by pax\n# Hello packaging friend!\n#\n# If you find yourself using this '--edit' feature frequently, it is a sign that pax is missing a feature!\n# ------------------------------------------------------------------------\n#\npkgname = %s\npkgver = %s\npkgdesc = %s\nurl = %s\nbuilddate = %d\npackager = %s\nsize = %d\narch = %s\nlicense = %s\n",
		p.Name, version, p.Description, url, pacmanBuildDate(p), p.Maintainer, size, p.Architecture, p.License)
	for _, value := range p.Replaces {
		fmt.Fprintf(&out, "replaces = %s\n", value)
	}
	if p.Category != "" {
		fmt.Fprintf(&out, "group = %s\n", p.Category)
	}
	for _, value := range p.Conflicts {
		fmt.Fprintf(&out, "conflict = %s\n", value)
	}
	for _, value := range p.Provides {
		fmt.Fprintf(&out, "provides = %s\n", value)
	}
	for _, value := range p.ConfigFiles {
		fmt.Fprintf(&out, "backup = %s\n", strings.TrimLeft(value, "/"))
	}
	for _, value := range p.Dependencies {
		if pacmanDependencyPattern.MatchString(value) {
			fmt.Fprintf(&out, "depend = %s\n", value)
		}
	}
	for _, value := range p.Attrs.Strings("pacman_optional_depends") {
		fmt.Fprintf(&out, "optdepend = %s\n", value)
	}
	return out.String()
}

func pacmanBuildDate(p *pax.Package) int64 {
	timestamp := sourceDateEpoch(p)
	if timestamp.IsZero() {
		timestamp = time.Now()
	}
	return timestamp.Unix()
}

func pacmanInstallScript(p *pax.Package) (string, error) {
	var out strings.Builder
	for _, entry := range []struct {
		function string
		script   string
	}{
		{"pre_install", "before_install"},
		{"post_install", "after_install"},
		{"pre_upgrade", "before_upgrade"},
		{"post_upgrade", "after_upgrade"},
		{"pre_remove", "before_remove"},
		{"post_remove", "after_remove"},
	} {
		if !p.HasScript(entry.script) {
			continue
		}
		script, err := p.Script(entry.script)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "%s() {\n    :\n%s", entry.function, script)
		if !strings.HasSuffix(script, "\n") {
			out.WriteByte('\n')
		}
		out.WriteString("}\n")
	}
	return out.String(), nil
}

func parsePacmanInfo(contents string) (map[string][]string, error) {
	fields := make(map[string][]string)
	scanner := bufio.NewScanner(strings.NewReader(contents))
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), " = ")
		if ok {
			fields[key] = append(fields[key], value)
		}
	}
	return fields, scanner.Err()
}

func readPacmanInfo(p *pax.Package, fields map[string][]string) error {
	value := func(key string) string {
		if values := fields[key]; len(values) > 0 {
			return values[0]
		}
		return ""
	}
	if value("pkgname") == "" || value("pkgver") == "" {
		return &pax.InvalidConfigurationError{Message: "Pacman package .PKGINFO is missing pkgname or pkgver"}
	}
	p.Name = value("pkgname")
	version := value("pkgver")
	if epoch, rest, found := strings.Cut(version, ":"); found {
		p.Epoch = epoch
		version = rest
	}
	if separator := strings.LastIndex(version, "-"); separator >= 0 {
		p.Version, p.Iteration = version[:separator], version[separator+1:]
	} else {
		p.Version, p.Iteration = version, ""
	}
	p.Maintainer = value("packager")
	p.URL = value("url")
	p.Category = value("group")
	p.License = value("license")
	p.Architecture = value("arch")
	p.Description = value("pkgdesc")
	p.Dependencies = append([]string(nil), fields["depend"]...)
	p.Provides = append([]string(nil), fields["provides"]...)
	p.Conflicts = append([]string(nil), fields["conflict"]...)
	p.Replaces = append([]string(nil), fields["replaces"]...)
	p.ConfigFiles = nil
	for _, file := range fields["backup"] {
		p.ConfigFiles = append(p.ConfigFiles, "/"+strings.TrimLeft(file, "/"))
	}
	p.Attrs["pacman_optional_depends"] = append([]string(nil), fields["optdepend"]...)
	return nil
}

func parsePacmanInstall(contents string) map[string]string {
	functionNames := map[string]string{
		"pre_install":  "before_install",
		"post_install": "after_install",
		"pre_upgrade":  "before_upgrade",
		"post_upgrade": "after_upgrade",
		"pre_remove":   "before_remove",
		"post_remove":  "after_remove",
	}
	global := make([]string, 0)
	functions := make(map[string][]string)
	lines := strings.Split(contents, "\n")
	for i := 0; i < len(lines); i++ {
		match := pacmanFunctionPattern.FindStringSubmatch(lines[i])
		if match == nil {
			global = append(global, strings.TrimRight(lines[i], "\r"))
			continue
		}
		name := match[1]
		if _, ok := functionNames[name]; !ok {
			global = append(global, lines[i])
			continue
		}
		depth := strings.Count(lines[i], "{") - strings.Count(lines[i], "}")
		body := make([]string, 0)
		if inline := strings.TrimSpace(match[2]); inline != "" {
			body = append(body, inline)
		}
		for depth > 0 && i+1 < len(lines) {
			i++
			line := lines[i]
			depth += strings.Count(line, "{") - strings.Count(line, "}")
			if depth > 0 {
				body = append(body, strings.TrimRight(line, "\r"))
			} else if trailing := strings.TrimSpace(strings.TrimSuffix(line, "}")); trailing != "" {
				body = append(body, trailing)
			}
		}
		functions[name] = body
	}
	result := make(map[string]string)
	for function, key := range functionNames {
		body, ok := functions[function]
		if !ok {
			continue
		}
		all := append(append([]string(nil), global...), body...)
		result[key] = strings.Join(all, "\n")
	}
	return result
}

var _ pax.Preparer = Pacman{}
var _ pax.OutputNamer = Pacman{}
