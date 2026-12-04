package format

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/meenbeese/pax/internal/pax"
	"github.com/meenbeese/pax/internal/tool"
)

func rpmNeedsRPMSpec(p *pax.Package) bool {
	return len(p.Attrs.Strings("rpm_rpmbuild_define")) > 0 ||
		strings.EqualFold(p.Attrs.String("rpm_compression"), "bzip2")
}

func rpmBuildOutput(p *pax.Package, output, root string, configFiles map[string]bool) error {
	buildRoot, err := p.BuildPath()
	if err != nil {
		return err
	}
	topDir, err := os.MkdirTemp(buildRoot, "rpmbuild-")
	if err != nil {
		return err
	}
	rpmDir := filepath.Join(topDir, "RPMS")
	specDir := filepath.Join(topDir, "SPECS")
	for _, dir := range []string{
		rpmDir,
		specDir,
		filepath.Join(topDir, "BUILD"),
		filepath.Join(topDir, "SOURCES"),
		filepath.Join(topDir, "SRPMS"),
	} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	buildroot := filepath.Join(topDir, "BUILDROOT", fmt.Sprintf("%s-%s-%s.%s", p.Name, p.Version, rpmRelease(p), p.Architecture))
	specPath := filepath.Join(specDir, p.Name+".spec")
	spec, err := rpmBuildSpec(p, root, configFiles)
	if err != nil {
		return err
	}
	if err := os.WriteFile(specPath, []byte(spec), 0644); err != nil {
		return err
	}

	args := []string{"-bb", "--buildroot", buildroot}
	hostArch := rpmArchitecture(runtime.GOARCH)
	if p.Architecture != hostArch {
		args = append(args, "--target", p.Architecture)
	}
	defines := [][2]string{
		{"buildroot", buildroot},
		{"_topdir", topDir},
		{"_sourcedir", filepath.Join(topDir, "SOURCES")},
		{"_rpmdir", rpmDir},
		{"_tmppath", p.Workdir},
	}
	payload, err := rpmBuildPayload(p)
	if err != nil {
		return err
	}
	defines = append(defines, [2]string{"_binary_payload", payload})
	digest := rpmBuildDigest(p.Attrs.String("rpm_digest"))
	if digest != "" {
		defines = append(defines,
			[2]string{"_binary_filedigest_algorithm", digest},
			[2]string{"_build_binary_file_digest_algo", digest},
		)
	}
	if dist := p.Attrs.String("rpm_dist"); dist != "" {
		defines = append(defines, [2]string{"dist", "." + dist})
	}
	for _, define := range defines {
		args = append(args, "--define", define[0]+" "+define[1])
	}
	if p.Attrs.Bool("rpm_sign") {
		args = append(args, "--sign")
	}
	for _, define := range p.Attrs.Strings("rpm_rpmbuild_define") {
		args = append(args, "--define", define)
	}
	args = append(args, specPath)

	runner := p.Runner
	if runner == nil {
		runner = tool.ExecRunner{}
	}
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}
	outputRPMDir, err := rpmBuildOutputDir(ctx, runner, rpmDir, defines, p.Attrs.Strings("rpm_rpmbuild_define"))
	if err != nil {
		return err
	}
	if err := runner.Run(ctx, "rpmbuild", args...); err != nil {
		return err
	}

	var packages []string
	err = filepath.WalkDir(outputRPMDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && strings.HasSuffix(strings.ToLower(entry.Name()), ".rpm") {
			packages = append(packages, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(packages) != 1 {
		return fmt.Errorf("rpmbuild produced %d RPM packages; expected exactly one", len(packages))
	}
	source, err := os.Open(packages[0])
	if err != nil {
		return err
	}
	defer source.Close()
	destination, err := os.Create(output)
	if err != nil {
		return err
	}
	if _, err := io.Copy(destination, source); err != nil {
		_ = destination.Close()
		_ = os.Remove(output)
		return err
	}
	if err := destination.Close(); err != nil {
		_ = os.Remove(output)
		return err
	}
	return nil
}

func rpmBuildOutputDir(ctx context.Context, runner tool.Runner, defaultDir string, baseDefines [][2]string, userDefines []string) (string, error) {
	needsExpansion := false
	for _, define := range userDefines {
		fields := strings.Fields(define)
		if len(fields) > 0 && (fields[0] == "_rpmdir" || fields[0] == "_topdir") {
			needsExpansion = true
			break
		}
	}
	if !needsExpansion {
		return defaultDir, nil
	}
	args := make([]string, 0, (len(baseDefines)+len(userDefines))*2+2)
	for _, define := range baseDefines {
		args = append(args, "--define", define[0]+" "+define[1])
	}
	for _, define := range userDefines {
		args = append(args, "--define", define)
	}
	args = append(args, "--eval", "%{_rpmdir}")
	value, err := runner.Output(ctx, "rpmbuild", args...)
	if err != nil {
		return "", err
	}
	outputDir := strings.TrimSpace(value)
	if outputDir == "" || strings.Contains(outputDir, "%{") {
		return "", fmt.Errorf("rpmbuild could not resolve its output directory: %q", outputDir)
	}
	if !filepath.IsAbs(outputDir) {
		outputDir, err = filepath.Abs(outputDir)
		if err != nil {
			return "", err
		}
	}
	return outputDir, nil
}

func rpmBuildSpec(p *pax.Package, stagingRoot string, configFiles map[string]bool) (string, error) {
	var spec strings.Builder
	for _, step := range []string{"prep", "build", "install", "clean"} {
		fmt.Fprintf(&spec, "%%define __spec_%s_pre true\n%%define __spec_%s_post true\n", step, step)
	}
	spec.WriteString("%define _binaries_in_noarch_packages_terminate_build 0\n\n")
	fmt.Fprintf(&spec, "Name: %s\nVersion: %s\n", p.Name, p.Version)
	if p.Epoch != "" {
		fmt.Fprintf(&spec, "Epoch: %s\n", p.Epoch)
	}
	release := p.Iteration
	if release == "" {
		release = "1"
	}
	if p.Attrs.String("rpm_dist") != "" {
		release += "%{?dist}"
	}
	fmt.Fprintf(&spec, "Release: %s\nSummary: %s\n", release, rpmSummary(p))
	if p.Attrs.Bool("rpm_autoreqprov") {
		spec.WriteString("AutoReqProv: yes\n")
	} else {
		spec.WriteString("AutoReqProv: no\n")
	}
	if p.Attrs.Bool("rpm_autoreq") {
		spec.WriteString("AutoReq: yes\n")
	}
	if p.Attrs.Bool("rpm_autoprov") {
		spec.WriteString("AutoProv: yes\n")
	}
	spec.WriteString("BuildRoot: %{buildroot}\n")
	if prefix := p.Attrs.String("prefix"); prefix != "" && prefix != "/" {
		fmt.Fprintf(&spec, "Prefix: %s\n", prefix)
	}
	fmt.Fprintf(&spec, "Group: %s\nLicense: %s\n", p.Category, strings.ReplaceAll(p.License, "\n", " "))
	if p.Vendor != "" {
		fmt.Fprintf(&spec, "Vendor: %s\n", p.Vendor)
	}
	if p.URL != "" {
		fmt.Fprintf(&spec, "URL: %s\n", p.URL)
	} else {
		spec.WriteString("URL: http://nourlgiven.example.com/\n")
	}
	fmt.Fprintf(&spec, "Packager: %s\n", p.Maintainer)
	if p.Architecture == "noarch" {
		spec.WriteString("BuildArch: noarch\n")
	}
	if !p.Attrs.Bool("no_depends") {
		for _, dependency := range p.Dependencies {
			fmt.Fprintf(&spec, "Requires: %s\n", dependency)
		}
		for _, tag := range p.Attrs.Strings("rpm_tag") {
			fmt.Fprintf(&spec, "%s\n", tag)
		}
	}
	for _, dependency := range p.Provides {
		fmt.Fprintf(&spec, "Provides: %s\n", dependency)
	}
	for _, dependency := range p.Conflicts {
		fmt.Fprintf(&spec, "Conflicts: %s\n", dependency)
	}
	for _, dependency := range p.Replaces {
		fmt.Fprintf(&spec, "Obsoletes: %s\n", dependency)
	}
	for _, filter := range p.Attrs.Strings("rpm_filter_from_requires") {
		fmt.Fprintf(&spec, "%%filter_from_requires %s\n", filter)
	}
	for _, filter := range p.Attrs.Strings("rpm_filter_from_provides") {
		fmt.Fprintf(&spec, "%%filter_from_provides %s\n", filter)
	}
	if len(p.Attrs.Strings("rpm_filter_from_requires"))+len(p.Attrs.Strings("rpm_filter_from_provides")) > 0 {
		spec.WriteString("%filter_setup\n")
	}
	spec.WriteString("\n%description\n")
	description := strings.Split(p.Description, "\n")
	for i, line := range description {
		if strings.TrimSpace(line) == "" {
			description[i] = " ."
		}
	}
	spec.WriteString(strings.Join(description, "\n"))
	spec.WriteString("\n\n%prep\n# noop\n\n%build\n# noop\n\n%install\n")
	fmt.Fprintf(&spec, "mkdir -p \"%%{buildroot}\"\ncp -a %s/. \"%%{buildroot}/\"\n", rpmBuildShellQuote(stagingRoot))
	spec.WriteString("\n%clean\n# noop\n")
	if err := rpmBuildScriptlets(&spec, p); err != nil {
		return "", err
	}
	if err := rpmBuildTriggers(&spec, p); err != nil {
		return "", err
	}
	if err := rpmBuildFiles(&spec, p, stagingRoot, configFiles); err != nil {
		return "", err
	}
	spec.WriteString("\n%changelog\n")
	if changelog := p.Attrs.String("rpm_changelog"); changelog != "" {
		data, err := os.ReadFile(changelog)
		if err != nil {
			return "", err
		}
		spec.Write(data)
	} else {
		buildTime := time.Now()
		if epoch := sourceDateEpoch(p); !epoch.IsZero() {
			buildTime = epoch
		}
		changeVersion := rpmFullVersion(p)
		if dist := p.Attrs.String("rpm_dist"); dist != "" {
			changeVersion += "%{?dist}"
		}
		fmt.Fprintf(&spec, "* %s  %s - %s\n- Package created with PAX\n",
			buildTime.Format("Mon Jan _2 2006"), p.Maintainer, changeVersion)
	}
	return spec.String(), nil
}

func rpmBuildScriptlets(spec *strings.Builder, p *pax.Package) error {
	macroExpansion := ""
	if p.Attrs.Bool("rpm_macro_expansion") {
		macroExpansion = " -e"
	}
	hasUpgrade := p.HasScript("before_upgrade") || p.HasScript("after_upgrade")
	if hasUpgrade {
		if p.HasScript("before_install") || p.HasScript("before_upgrade") {
			fmt.Fprintf(spec, "\n%%pre%s\n%s\n", macroExpansion, rpmUpgradeScript(p, "before"))
		}
		if p.HasScript("after_install") || p.HasScript("after_upgrade") {
			fmt.Fprintf(spec, "\n%%post%s\n%s\n", macroExpansion, rpmUpgradeScript(p, "after"))
		}
		if p.HasScript("before_remove") {
			fmt.Fprintf(spec, "\n%%preun%s\n%s\n", macroExpansion, rpmRemoveScript(p, "before_remove"))
		}
		if p.HasScript("after_remove") {
			fmt.Fprintf(spec, "\n%%postun%s\n%s\n", macroExpansion, rpmRemoveScript(p, "after_remove"))
		}
	} else {
		for _, script := range []struct {
			name string
			kind string
		}{
			{"before_install", "pre"},
			{"after_install", "post"},
			{"before_remove", "preun"},
			{"after_remove", "postun"},
		} {
			if text := debScriptText(p, script.name); text != "" {
				fmt.Fprintf(spec, "\n%%%s%s\n%s\n", script.kind, macroExpansion, text)
			}
		}
	}
	for _, script := range []struct {
		attr string
		kind string
	}{
		{"rpm_verifyscript", "verifyscript"},
		{"rpm_pretrans", "pretrans"},
		{"rpm_posttrans", "posttrans"},
	} {
		text := p.Scripts[script.attr]
		if text == "" {
			if path := p.Attrs.String(script.attr); path != "" {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				text = string(data)
			}
		}
		if text != "" {
			fmt.Fprintf(spec, "\n%%%s%s\n%s\n", script.kind, macroExpansion, text)
		}
	}
	return nil
}

func rpmBuildTriggers(spec *strings.Builder, p *pax.Package) error {
	section := map[string]string{
		"before-install":         "triggerprein",
		"after-install":          "triggerin",
		"before-uninstall":       "triggerun",
		"after-target-uninstall": "triggerpostun",
	}
	for _, attribute := range rpmTriggerAttributes {
		triggers, err := rpmTriggerValues(p, attribute.key, attribute.trigger)
		if err != nil {
			return err
		}
		for _, trigger := range triggers {
			fmt.Fprintf(spec, "\n%%%s %s -- %s\n%s\n",
				section[attribute.trigger], trigger.program, strings.Join(trigger.packages, ", "), trigger.script)
		}
	}
	return nil
}

func rpmBuildFiles(spec *strings.Builder, p *pax.Package, root string, configs map[string]bool) error {
	directories, err := rpmDirectoryAllowList(p, root)
	if err != nil {
		return err
	}
	if p.Attrs.Bool("rpm_auto_add_directories") {
		directories, err = rpmAllDirectories(root, p.Attrs.Strings("auto_add_exclude_directories"))
		if err != nil {
			return err
		}
	}
	fmt.Fprintf(spec, "\n%%files\n%%defattr(%s,%s,%s,%s)\n",
		p.Attrs.String("rpm_defattrfile"), rpmDefault(p.Attrs.String("rpm_user"), "root"),
		rpmDefault(p.Attrs.String("rpm_group"), "root"), p.Attrs.String("rpm_defattrdir"))
	directoryNames := make([]string, 0, len(directories))
	for name := range directories {
		directoryNames = append(directoryNames, name)
	}
	sort.Strings(directoryNames)
	attrs := rpmAttrOverrides(p.Attrs.Strings("rpm_attrs"))
	usePermissions := p.Attrs.Bool("rpm_use_file_permissions")
	for _, name := range directoryNames {
		rel := strings.TrimLeft(name, "/")
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		fmt.Fprintf(spec, "%%dir %s\n", rpmBuildFileEntry(p, rel, info, attrs, usePermissions))
	}
	var files []string
	err = walkEntries(root, func(path string, entry os.DirEntry, info os.FileInfo) error {
		if info.IsDir() {
			return nil
		}
		rel, err := relativeSlash(root, path)
		if err != nil {
			return err
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, rel := range files {
		info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		entry := rpmBuildFileEntry(p, rel, info, attrs, usePermissions)
		if configs[rel] {
			fmt.Fprintf(spec, "%%config(noreplace) %s\n", entry)
		} else {
			fmt.Fprintf(spec, "%s\n", entry)
		}
	}
	return nil
}

func rpmBuildFileEntry(p *pax.Package, rel string, info os.FileInfo, attrs map[string]rpmAttr, usePermissions bool) string {
	override, hasOverride := attrs[rel]
	var attr string
	if usePermissions || hasOverride {
		mode := uint(info.Mode().Perm())
		if info.Mode()&os.ModeSetuid != 0 {
			mode |= 04000
		}
		if info.Mode()&os.ModeSetgid != 0 {
			mode |= 02000
		}
		if info.Mode()&os.ModeSticky != 0 {
			mode |= 01000
		}
		owner, group := "root", "root"
		if usePermissions {
			if uid, gid, ok := pax.Ownership(info); ok {
				owner, group = userName(uid), groupName(gid)
			}
		}
		if p.Attrs.String("rpm_user") != "" {
			owner = p.Attrs.String("rpm_user")
		}
		if p.Attrs.String("rpm_group") != "" {
			group = p.Attrs.String("rpm_group")
		}
		if override.mode != 0 {
			mode = override.mode
		}
		if override.user != "" {
			owner = override.user
		}
		if override.group != "" {
			group = override.group
		}
		attr = fmt.Sprintf("%%attr(%04o,%s,%s) ", mode&07777, owner, group)
	}
	return attr + rpmBuildFileName("/"+rel)
}

func rpmBuildFileName(name string) string {
	name = strings.NewReplacer(
		"%", "[%]",
		"$", "[$]",
		"?", "[?]",
		"*", "[*]",
		"[", "[\\[]",
		"]", "[\\]]",
		"{", "?",
		"}", "?",
	).Replace(name)
	if strings.ContainsAny(name, " \t'\"\\") {
		name = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
	}
	return name
}

func rpmBuildShellQuote(value string) string {
	value = strings.ReplaceAll(value, "%", "%%")
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func rpmBuildPayload(p *pax.Package) (string, error) {
	compression := strings.ToLower(p.Attrs.String("rpm_compression"))
	level := p.Attrs.Int("rpm_compression_level")
	if !p.Attrs.Bool("rpm_compression_level_given") {
		level = 9
	}
	if compression == "none" {
		return "w0.gzdio", nil
	}
	maxLevel := 9
	if compression == "zstd" {
		maxLevel = 22
	}
	if level < 0 || level > maxLevel {
		return "", &pax.InvalidConfigurationError{Message: fmt.Sprintf("invalid rpm compression level %d for %s", level, compression)}
	}
	switch compression {
	case "bzip2":
		return fmt.Sprintf("w%d.bzdio", level), nil
	case "xzmt":
		return fmt.Sprintf("w%dT.xzdio", level), nil
	case "xz":
		return fmt.Sprintf("w%d.xzdio", level), nil
	case "zstd":
		return fmt.Sprintf("w%d.zstdio", level), nil
	case "", "gzip":
		return fmt.Sprintf("w%d.gzdio", level), nil
	default:
		return "", &pax.InvalidConfigurationError{Message: fmt.Sprintf("unknown rpm compression %q", compression)}
	}
}

func rpmBuildDigest(name string) string {
	switch strings.ToLower(name) {
	case "md5":
		return "1"
	case "sha1":
		return "2"
	case "sha256":
		return "8"
	case "sha384":
		return "9"
	case "sha512":
		return "10"
	default:
		return ""
	}
}

func rpmDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func rpmPGPSigner(p *pax.Package) (func([]byte) ([]byte, error), error) {
	buildDir, err := p.BuildPath()
	if err != nil {
		return nil, err
	}
	runner := p.Runner
	if runner == nil {
		runner = tool.ExecRunner{}
	}
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}
	return func(data []byte) ([]byte, error) {
		input, err := os.CreateTemp(buildDir, "rpm-sign-input-")
		if err != nil {
			return nil, err
		}
		inputPath := input.Name()
		defer os.Remove(inputPath)
		if _, err := input.Write(data); err != nil {
			_ = input.Close()
			return nil, err
		}
		if err := input.Close(); err != nil {
			return nil, err
		}
		signature, err := os.CreateTemp(buildDir, "rpm-signature-")
		if err != nil {
			return nil, err
		}
		signaturePath := signature.Name()
		if err := signature.Close(); err != nil {
			_ = os.Remove(signaturePath)
			return nil, err
		}
		defer os.Remove(signaturePath)
		args := []string{"--batch", "--yes", "--no-armor", "--detach-sign", "--output", signaturePath, inputPath}
		if err := runner.Run(ctx, "gpg", args...); err != nil {
			return nil, err
		}
		return os.ReadFile(signaturePath)
	}, nil
}
