package format

import (
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/google/rpmpack"
	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
	"github.com/meenbeese/pax/templates"
	rpmutils "github.com/sassoftware/go-rpmutils"
)

// RPM reads and writes RPM packages.
type RPM struct {
	pax.NopFormat
}

// Type returns "rpm".
func (RPM) Type() string { return "rpm" }

// Options returns the RPM-specific flags.
func (RPM) Options() []flags.Option {
	return []flags.Option{
		flags.BoolOpt("rpm-use-file-permissions", "Use existing file permissions when defining ownership and modes.", false).WithFormat("rpm").WithKey("rpm_use_file_permissions"),
		flags.Str("rpm-user", "Set the user to USER in the %files section. Overrides the user when used with use-file-permissions setting.").WithFormat("rpm").WithKey("rpm_user"),
		flags.Str("rpm-group", "Set the group to GROUP in the %files section. Overrides the group when used with use-file-permissions setting.").WithFormat("rpm").WithKey("rpm_group"),
		flags.Str("rpm-defattrfile", "Set the default file mode (%defattr).").WithFormat("rpm").WithKey("rpm_defattrfile").WithDefault("-"),
		flags.Str("rpm-defattrdir", "Set the default dir mode (%defattr).").WithFormat("rpm").WithKey("rpm_defattrdir").WithDefault("-"),
		flags.Slice("rpm-rpmbuild-define", "Pass a --define argument to rpmbuild using the compatibility build path.").WithFormat("rpm").WithKey("rpm_rpmbuild_define"),
		flags.Str("rpm-dist", "Set the rpm distribution.").WithFormat("rpm").WithKey("rpm_dist"),
		flags.Str("rpm-digest", "Select a digest algorithm. md5 works on the most platforms.").WithFormat("rpm").WithKey("rpm_digest").WithDefault("md5").WithNormalize(func(value string) (string, error) {
			switch strings.ToLower(value) {
			case "md5", "sha1", "sha256", "sha384", "sha512":
				return strings.ToLower(value), nil
			default:
				return "", fmt.Errorf("unknown digest algorithm %q. Valid options include: md5, sha1, sha256, sha384, sha512", value)
			}
		}),
		flags.IntOpt("rpm-compression-level", "Select a compression level. 0 is store-only. 9 is max compression.", 9).WithFormat("rpm").WithKey("rpm_compression_level"),
		flags.Str("rpm-compression", "Select a compression method; bzip2 requires rpmbuild.").WithFormat("rpm").WithKey("rpm_compression").WithDefault("gzip").WithNormalize(func(value string) (string, error) {
			switch strings.ToLower(value) {
			case "none", "xz", "xzmt", "gzip", "bzip2", "zstd":
				return strings.ToLower(value), nil
			default:
				return "", fmt.Errorf("unknown compression type %q. Valid options include: none, xz, xzmt, gzip, bzip2", value)
			}
		}),
		flags.Str("rpm-os", "The operating system to target this rpm for.").WithFormat("rpm").WithKey("rpm_os"),
		flags.Str("rpm-changelog", "Add changelog from FILEPATH contents.").WithFormat("rpm").WithKey("rpm_changelog"),
		flags.Str("rpm-summary", "Set the RPM summary. Overrides the first line on the description if set.").WithFormat("rpm").WithKey("rpm_summary"),
		flags.BoolOpt("rpm-sign", "Sign RPM output using GPG.", false).WithFormat("rpm").WithKey("rpm_sign"),
		flags.BoolOpt("rpm-auto-add-directories", "Auto add directories not part of filesystem.", false).WithFormat("rpm").WithKey("rpm_auto_add_directories"),
		flags.Slice("rpm-auto-add-exclude-directories", "Additional directories ignored by '--rpm-auto-add-directories' flag.").WithFormat("rpm").WithKey("auto_add_exclude_directories"),
		flags.BoolOpt("rpm-autoreqprov", "Enable RPM's AutoReqProv option.", false).WithFormat("rpm").WithKey("rpm_autoreqprov"),
		flags.BoolOpt("rpm-autoreq", "Enable RPM's AutoReq option.", false).WithFormat("rpm").WithKey("rpm_autoreq"),
		flags.BoolOpt("rpm-autoprov", "Enable RPM's AutoProv option.", false).WithFormat("rpm").WithKey("rpm_autoprov"),
		flags.Slice("rpm-attr", "Set the attribute for a file (%attr).").WithFormat("rpm").WithKey("rpm_attrs"),
		flags.Slice("rpm-init", "Add FILEPATH as an init script.").WithFormat("rpm").WithKey("rpm_init"),
		flags.Slice("rpm-filter-from-provides", "Set %filter_from_provides to the supplied REGEX.").WithFormat("rpm").WithKey("rpm_filter_from_provides"),
		flags.Slice("rpm-filter-from-requires", "Set %filter_from_requires to the supplied REGEX.").WithFormat("rpm").WithKey("rpm_filter_from_requires"),
		flags.Slice("rpm-tag", "Adds a custom tag in the spec file as is.").WithFormat("rpm").WithKey("rpm_tag"),
		flags.BoolOpt("rpm-ignore-iteration-in-dependencies", "For '=' (equal) dependencies, allow iterations on the specified version.", false).WithFormat("rpm").WithKey("rpm_ignore_iteration_in_dependencies"),
		flags.BoolOpt("rpm-verbatim-gem-dependencies", "When converting from a gem, leave the old pax 0.4.x style dependency names.", false).WithFormat("rpm").WithKey("rpm_verbatim_gem_dependencies"),
		flags.BoolOpt("rpm-macro-expansion", "install-time macro expansion in %pre %post %preun %postun scripts.", false).WithFormat("rpm").WithKey("rpm_macro_expansion"),
		flags.Str("rpm-verifyscript", "A script to be run on verification.").WithFormat("rpm").WithKey("rpm_verifyscript"),
		flags.Str("rpm-pretrans", "pretrans script.").WithFormat("rpm").WithKey("rpm_pretrans"),
		flags.Str("rpm-posttrans", "posttrans script.").WithFormat("rpm").WithKey("rpm_posttrans"),
		flags.Slice("rpm-trigger-before-install", "Adds a rpm trigger script located in FILEPATH.").WithFormat("rpm").WithKey("rpm_trigger_before_install"),
		flags.Slice("rpm-trigger-after-install", "Adds a rpm trigger script located in FILEPATH.").WithFormat("rpm").WithKey("rpm_trigger_after_install"),
		flags.Slice("rpm-trigger-before-uninstall", "Adds a rpm trigger script located in FILEPATH.").WithFormat("rpm").WithKey("rpm_trigger_before_uninstall"),
		flags.Slice("rpm-trigger-after-target-uninstall", "Adds a rpm trigger script located in FILEPATH.").WithFormat("rpm").WithKey("rpm_trigger_after_target_uninstall"),
		flags.BoolOpt("rpm-old-perl-dependency-name", "Use older 'perl' dependency name.", false).WithFormat("rpm").WithKey("rpm_old_perl_dependency_name"),
	}
}

// Prepare normalizes RPM architecture and version values before the output
// filename is chosen.
func (RPM) Prepare(p *pax.Package) error {
	p.Architecture = rpmArchitecture(p.Architecture)
	if p.Iteration == "" {
		p.Iteration = "1"
	}
	p.Version = strings.ReplaceAll(p.Version, "-", "_")
	p.Iteration = strings.ReplaceAll(p.Iteration, "-", "_")
	return nil
}

// OutputName returns the default RPM filename.
func (RPM) OutputName(p *pax.Package, format string) string {
	if format == "" {
		if p.Attrs.String("rpm_dist") != "" {
			format = "NAME-VERSION-ITERATION.DIST.ARCH.EXTENSION"
		} else {
			format = "NAME-VERSION-ITERATION.ARCH.EXTENSION"
		}
	}
	if dist := p.Attrs.String("rpm_dist"); dist != "" {
		format = strings.ReplaceAll(format, "DIST", dist)
	} else {
		format = strings.ReplaceAll(format, ".DIST", "")
		format = strings.ReplaceAll(format, "DIST", "DIST")
	}
	return p.ToString(format)
}

// Input reads an RPM and extracts its metadata and payload.
func (RPM) Input(p *pax.Package, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot read rpm package '%s': %v", path, err)}
	}
	defer file.Close()

	rpm, err := rpmutils.ReadRpm(file)
	if err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Invalid rpm package '%s': %v", path, err)}
	}
	header := rpm.Header

	nevra, err := header.GetNEVRA()
	if err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot read rpm metadata: %v", err)}
	}

	if !p.Attrs.Bool("name_given") {
		p.Name = nevra.Name
	}
	if !p.Attrs.Bool("version_given") {
		p.Version = nevra.Version
	}
	if !p.Attrs.Bool("iteration_given") {
		p.Iteration = nevra.Release
	}
	if !p.Attrs.Bool("epoch_given") && nevra.Epoch != "" && nevra.Epoch != "0" {
		p.Epoch = nevra.Epoch
	}
	if !p.Attrs.Bool("architecture_given") {
		p.Architecture = nevra.Arch
	}
	if !p.Attrs.Bool("category_given") {
		p.Category = headerString(header, rpmutils.GROUP, p.Category)
	}
	if !p.Attrs.Bool("description_given") {
		p.Description = headerString(header, rpmutils.DESCRIPTION, p.Description)
	}
	if !p.Attrs.Bool("license_given") {
		p.License = headerString(header, rpmutils.LICENSE, p.License)
	}
	if !p.Attrs.Bool("url_given") {
		p.URL = headerString(header, rpmutils.URL, p.URL)
	}
	if !p.Attrs.Bool("vendor_given") {
		p.Vendor = headerString(header, rpmutils.VENDOR, p.Vendor)
	}

	for name, key := range map[int]string{
		rpmutils.PREIN:  "before_install",
		rpmutils.POSTIN: "after_install",
		rpmutils.PREUN:  "before_remove",
		rpmutils.POSTUN: "after_remove",
	} {
		if value, err := header.GetString(name); err == nil && value != "" {
			p.Scripts[key] = value
		}
	}
	for tag, key := range map[int]string{
		rpmutils.VERIFYSCRIPT: "rpm_verifyscript",
		1151:                  "rpm_pretrans",  // RPMTAG_PRETRANS
		1152:                  "rpm_posttrans", // RPMTAG_POSTTRANS
	} {
		if value, err := header.GetString(tag); err == nil && value != "" {
			p.Scripts[key] = value
		}
	}
	if err := rpmReadTriggers(p, header); err != nil {
		return err
	}

	if !p.Attrs.Bool("no_auto_depends") {
		p.Dependencies = append(p.Dependencies, rpmRelationsFromTags(header, rpmutils.REQUIRENAME, rpmutils.REQUIREVERSION, rpmutils.REQUIREFLAGS)...)
	}
	p.Provides = append(p.Provides, rpmRelationsFromTags(header, rpmutils.PROVIDENAME, rpmutils.PROVIDEVERSION, rpmutils.PROVIDEFLAGS)...)
	p.Conflicts = append(p.Conflicts, rpmRelationsFromTags(header, rpmutils.CONFLICTNAME, rpmutils.CONFLICTVERSION, rpmutils.CONFLICTFLAGS)...)

	if files, err := header.GetFiles(); err == nil {
		for _, file := range files {
			if file.Flags()&rpmutils.RPMFILE_CONFIG != 0 {
				p.ConfigFiles = append(p.ConfigFiles, file.Name())
			}
		}
	}

	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	return rpmExtract(rpm, root)
}

// rpmExtract writes an RPM payload to root while preserving the modes, owners,
// and timestamps recorded in the header. go-rpmutils' own extractor does not
// restore regular file permissions, so pax applies them itself.
func rpmExtract(rpm *rpmutils.Rpm, root string) error {
	reader, err := rpm.PayloadReaderExtended()
	if err != nil {
		return err
	}

	type directory struct {
		path string
		info rpmutils.FileInfo
	}
	var directories []directory
	pendingLinks := map[uint64][]string{}

	for {
		info, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("read rpm payload: %w", err)
		}

		target, err := safeJoin(root, info.Name())
		if err != nil {
			return err
		}
		rawMode := info.Mode()
		perm := os.FileMode(rawMode) & os.ModePerm
		switch rawMode & 0170000 {
		case 0040000:
			if err := os.MkdirAll(target, perm); err != nil {
				return err
			}
			directories = append(directories, directory{path: target, info: info})
		case 0120000:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(info.Linkname(), target); err != nil {
				return err
			}
		case 0010000:
			if err := makeFIFO(target, perm); err != nil {
				return err
			}
		case 0100000:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			inode := uint64(info.Inode())
			if reader.IsLink() {
				pendingLinks[inode] = append(pendingLinks[inode], target)
				continue
			}
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, reader); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
			applyRPMMetadata(target, info, rawMode)
			for _, link := range pendingLinks[inode] {
				_ = os.Remove(link)
				if err := os.Link(target, link); err != nil {
					if err := copyFileContents(target, link, perm); err != nil {
						return err
					}
				}
				applyRPMMetadata(link, info, rawMode)
			}
			delete(pendingLinks, inode)
		default:
			continue
		}
	}

	for i := len(directories) - 1; i >= 0; i-- {
		applyRPMMetadata(directories[i].path, directories[i].info, directories[i].info.Mode())
	}
	return nil
}

func applyRPMMetadata(path string, info rpmutils.FileInfo, rawMode int) {
	mode := os.FileMode(rawMode) & os.ModePerm
	if rawMode&04000 != 0 {
		mode |= os.ModeSetuid
	}
	if rawMode&02000 != 0 {
		mode |= os.ModeSetgid
	}
	if rawMode&01000 != 0 {
		mode |= os.ModeSticky
	}
	_ = os.Chmod(path, mode)
	uid, gid := -1, -1
	if name := info.UserName(); name != "" {
		if account, err := user.Lookup(name); err == nil {
			if value, err := strconv.Atoi(account.Uid); err == nil {
				uid = value
			}
		}
	}
	if name := info.GroupName(); name != "" {
		if account, err := user.LookupGroup(name); err == nil {
			if value, err := strconv.Atoi(account.Gid); err == nil {
				gid = value
			}
		}
	}
	if uid >= 0 || gid >= 0 {
		_ = os.Chown(path, uid, gid)
	}
	if info.Mtime() != 0 {
		stamp := time.Unix(int64(info.Mtime()), 0)
		_ = os.Chtimes(path, stamp, stamp)
	}
}

// ConvertedFrom translates dependency syntax and gem names for RPM.
func (RPM) ConvertedFrom(p *pax.Package, from *pax.Package) error {
	var dependencies []string
	for _, dep := range p.Dependencies {
		name, op, version := splitRPMDependency(dep)
		if op == "!=" {
			p.Conflicts = append(p.Conflicts, fmt.Sprintf("%s = %s", name, version))
			continue
		}
		if p.Attrs.Bool("rpm_ignore_iteration_in_dependencies") && op == "=" {
			dependencies = append(dependencies,
				fmt.Sprintf("%s >= %s", name, version),
				fmt.Sprintf("%s < %s", name, nextLastVersion(version)))
			continue
		}
		dependencies = append(dependencies, dep)
	}
	p.Dependencies = dependencies

	if from.Type == "gem" {
		prefix := p.Attrs.String("gem_package_name_prefix")
		if prefix == "" {
			prefix = "rubygem"
		}
		re := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `-([^\s]+)\s*(.*)$`)
		for i, provide := range p.Provides {
			if match := re.FindStringSubmatch(provide); match != nil {
				p.Provides[i] = strings.TrimSpace(fmt.Sprintf("%s(%s) %s", prefix, match[1], match[2]))
			}
		}
		if !p.Attrs.Bool("rpm_verbatim_gem_dependencies") {
			for i, dep := range p.Dependencies {
				if match := re.FindStringSubmatch(dep); match != nil {
					p.Dependencies[i] = strings.TrimSpace(fmt.Sprintf("%s(%s) %s", prefix, match[1], match[2]))
				}
			}
		}
	}
	return nil
}

// Output writes RPMs natively, using rpmbuild only for compatibility options
// that require RPM macro processing or bzip2 payload compression.
func (r RPM) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	_ = r.Prepare(p)

	root, err := p.StagingPath()
	if err != nil {
		return err
	}

	for _, init := range p.Attrs.Strings("rpm_init") {
		name := strings.TrimSuffix(filepath.Base(init), ".init")
		dest := filepath.Join(root, "etc/init.d", name)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		if err := copyFileContents(init, dest, 0755); err != nil {
			return err
		}
	}

	// --directories marks empty directories as owned by the package. Create
	// them in staging so the payload walk picks them up.
	prefix := p.Attrs.String("prefix")
	for _, dir := range p.Directories {
		if !filepath.IsAbs(dir) && prefix != "" {
			dir = filepath.Join(prefix, dir)
		}
		dest := filepath.Join(root, strings.TrimLeft(filepath.ToSlash(dir), "/"))
		if err := os.MkdirAll(dest, 0755); err != nil {
			return err
		}
	}

	configFiles, err := rpmConfigFiles(p)
	if err != nil {
		return err
	}
	if rpmNeedsRPMSpec(p) {
		return rpmBuildOutput(p, path, root, configFiles)
	}

	buildTime := time.Now()
	if epoch := sourceDateEpoch(p); !epoch.IsZero() {
		buildTime = epoch
	}

	metadata := rpmpack.RPMMetaData{
		Name:        p.Name,
		Summary:     rpmSummary(p),
		Description: p.Description,
		Version:     p.Version,
		Release:     rpmRelease(p),
		Arch:        p.Architecture,
		OS:          rpmOS(p),
		Vendor:      p.Vendor,
		URL:         p.URL,
		Packager:    p.Maintainer,
		Group:       p.Category,
		Licence:     strings.ReplaceAll(p.License, "\n", " "),
		BuildTime:   buildTime,
		Compressor:  rpmCompressor(p),
	}

	if p.Epoch != "" {
		epoch, err := strconv.ParseUint(p.Epoch, 10, 32)
		if err != nil {
			return &pax.InvalidConfigurationError{Message: fmt.Sprintf("invalid rpm epoch %q", p.Epoch)}
		}
		metadata.Epoch = uint32(epoch)
	} else {
		metadata.Epoch = rpmpack.NoEpoch
	}

	if !p.Attrs.Bool("no_depends") {
		metadata.Requires = rpmRelations(p.Dependencies)
	}
	metadata.Provides = rpmRelations(p.Provides)
	metadata.Conflicts = rpmRelations(p.Conflicts)
	metadata.Obsoletes = rpmRelations(p.Replaces)

	rpmPackage, err := rpmpack.NewRPM(metadata)
	if err != nil {
		return err
	}

	if err := rpmAddScripts(p, rpmPackage); err != nil {
		return err
	}
	if err := rpmAddTriggers(p, rpmPackage); err != nil {
		return err
	}
	if err := rpmAddChangelog(p, rpmPackage, buildTime); err != nil {
		return err
	}
	if p.Attrs.Bool("rpm_sign") {
		signer, err := rpmPGPSigner(p)
		if err != nil {
			return err
		}
		rpmPackage.SetPGPSigner(signer)
	}

	if err := rpmAddFiles(p, rpmPackage, root, configFiles); err != nil {
		return err
	}
	allowed, err := rpmDirectoryAllowList(p, root)
	if err != nil {
		return err
	}
	if p.Attrs.Bool("rpm_auto_add_directories") {
		allowed, err = rpmAllDirectories(root, p.Attrs.Strings("auto_add_exclude_directories"))
		if err != nil {
			return err
		}
	}
	rpmPackage.AllowListDirs(allowed)

	file, err := os.Create(path)
	if err != nil {
		return err
	}
	err = rpmPackage.Write(file)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func rpmAddFiles(p *pax.Package, rpmPackage *rpmpack.RPM, root string, configs map[string]bool) error {
	attrs := rpmAttrOverrides(p.Attrs.Strings("rpm_attrs"))
	userOverride := p.Attrs.String("rpm_user")
	groupOverride := p.Attrs.String("rpm_group")
	useFilePermissions := p.Attrs.Bool("rpm_use_file_permissions")

	return walkEntries(root, func(path string, entry os.DirEntry, info os.FileInfo) error {
		rel, err := relativeSlash(root, path)
		if err != nil {
			return err
		}
		name := "/" + rel
		mode := rpmFileMode(info)

		owner, group := "root", "root"
		if useFilePermissions {
			if uid, gid, ok := pax.Ownership(info); ok {
				owner = userName(uid)
				group = groupName(gid)
			}
		}
		if userOverride != "" {
			owner = userOverride
		}
		if groupOverride != "" {
			group = groupOverride
		}

		fileType := rpmpack.GenericFile
		if configs[rel] {
			// The Ruby template uses %config(noreplace).
			fileType = rpmpack.ConfigFile | rpmpack.NoReplaceFile
		}

		var body []byte
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			body = []byte(target)
		} else if info.Mode().IsRegular() {
			body, err = os.ReadFile(path)
			if err != nil {
				return err
			}
		}

		if override, ok := attrs[rel]; ok {
			if override.mode != 0 {
				mode = override.mode
			}
			if override.user != "" {
				owner = override.user
			}
			if override.group != "" {
				group = override.group
			}
		}

		rpmPackage.AddFile(rpmpack.RPMFile{
			Name:  name,
			Body:  body,
			Mode:  mode,
			Owner: owner,
			Group: group,
			MTime: uint32(info.ModTime().Unix()),
			Type:  fileType,
		})
		return nil
	})
}

// rpmDirectoryAllowList returns the directories the package owns when
// --rpm-auto-add-directories is not set: explicitly requested directories and
// the subdirectories beneath them, plus empty directories. Like rpmbuild,
// ordinary parent directories of files are not owned by the package.
func rpmDirectoryAllowList(p *pax.Package, root string) (map[string]bool, error) {
	allowed := map[string]bool{}
	prefix := p.Attrs.String("prefix")
	addTree := func(dir string) error {
		if !filepath.IsAbs(dir) && prefix != "" {
			dir = filepath.Join(prefix, dir)
		}
		path := filepath.Join(root, strings.TrimLeft(filepath.ToSlash(dir), "/"))
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return nil
		}
		if rel, err := relativeSlash(root, path); err == nil {
			allowed["/"+rel] = true
		}
		return walkEntries(path, func(entryPath string, entry os.DirEntry, info os.FileInfo) error {
			if info.IsDir() {
				rel, err := relativeSlash(root, entryPath)
				if err == nil {
					allowed["/"+rel] = true
				}
			}
			return nil
		})
	}

	for _, dir := range p.Directories {
		if err := addTree(dir); err != nil {
			return nil, err
		}
	}

	err := walkEntries(root, func(path string, entry os.DirEntry, info os.FileInfo) error {
		if !info.IsDir() {
			return nil
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			rel, err := relativeSlash(root, path)
			if err == nil {
				allowed["/"+rel] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return allowed, nil
}

// rpmAllDirectories lists directories beneath root that are not owned by the
// base filesystem package. It backs --rpm-auto-add-directories.
func rpmAllDirectories(root string, excludes []string) (map[string]bool, error) {
	filesystem := map[string]bool{}
	for _, line := range strings.Split(string(templates.RPMFilesystemList), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		filesystem[line] = true
	}
	for _, exclude := range excludes {
		filesystem[strings.TrimRight(filepath.ToSlash(exclude), "/")] = true
	}

	allowed := map[string]bool{}
	err := walkEntries(root, func(path string, entry os.DirEntry, info os.FileInfo) error {
		if !info.IsDir() || path == root {
			return nil
		}
		rel, err := relativeSlash(root, path)
		if err != nil {
			return nil
		}
		name := "/" + rel
		if !filesystem[name] {
			allowed[name] = true
		}
		return nil
	})
	return allowed, err
}

func rpmAddScripts(p *pax.Package, rpmPackage *rpmpack.RPM) error {
	hasUpgrade := p.HasScript("before_upgrade") || p.HasScript("after_upgrade")

	if hasUpgrade {
		if p.HasScript("before_install") || p.HasScript("before_upgrade") {
			rpmPackage.AddPrein(rpmUpgradeScript(p, "before"))
		}
		if p.HasScript("after_install") || p.HasScript("after_upgrade") {
			rpmPackage.AddPostin(rpmUpgradeScript(p, "after"))
		}
		if p.HasScript("before_remove") {
			rpmPackage.AddPreun(rpmRemoveScript(p, "before_remove"))
		}
		if p.HasScript("after_remove") {
			rpmPackage.AddPostun(rpmRemoveScript(p, "after_remove"))
		}
	} else {
		if text := debScriptText(p, "before_install"); text != "" {
			rpmPackage.AddPrein(text)
		}
		if text := debScriptText(p, "after_install"); text != "" {
			rpmPackage.AddPostin(text)
		}
		if text := debScriptText(p, "before_remove"); text != "" {
			rpmPackage.AddPreun(text)
		}
		if text := debScriptText(p, "after_remove"); text != "" {
			rpmPackage.AddPostun(text)
		}
	}

	for attr, add := range map[string]func(string){
		"rpm_verifyscript": rpmPackage.AddVerifyScript,
		"rpm_pretrans":     rpmPackage.AddPretrans,
		"rpm_posttrans":    rpmPackage.AddPosttrans,
	} {
		text := p.Scripts[attr]
		if text == "" {
			if path := p.Attrs.String(attr); path != "" {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				text = string(data)
			}
		}
		if text != "" {
			add(text)
		}
	}
	return nil
}

// rpmTriggerAttributes lists the trigger options in the same order the Ruby
// spec template emits them.
var rpmTriggerAttributes = []struct {
	key     string
	flag    uint32
	trigger string
}{
	{"rpm_trigger_before_install", rpmutils.RPMSENSE_TRIGGERPREIN, "before-install"},
	{"rpm_trigger_after_install", rpmutils.RPMSENSE_TRIGGERIN, "after-install"},
	{"rpm_trigger_before_uninstall", rpmutils.RPMSENSE_TRIGGERUN, "before-uninstall"},
	{"rpm_trigger_after_target_uninstall", rpmutils.RPMSENSE_TRIGGERPOSTUN, "after-target-uninstall"},
}

var rpmTriggerOption = regexp.MustCompile(`^(\[[^\]]*\])?(.*?):\s+(.*)$`)

type rpmTrigger struct {
	packages []string
	script   string
	program  string
}

// rpmAddTriggers writes trigger scripts and their conditions to the RPM
// header. Trigger options use the same "[OPT]PACKAGE: FILEPATH" syntax as the
// Ruby implementation.
func rpmAddTriggers(p *pax.Package, rpmPackage *rpmpack.RPM) error {
	var scripts, names, versions, programs []string
	var flags, indexes []uint32

	for _, spec := range rpmTriggerAttributes {
		triggers, err := rpmTriggerValues(p, spec.key, spec.trigger)
		if err != nil {
			return err
		}
		for _, trigger := range triggers {
			index := uint32(len(scripts))
			scripts = append(scripts, trigger.script)
			programs = append(programs, trigger.program)
			for _, condition := range trigger.packages {
				relation, err := rpmpack.NewRelation(condition)
				if err != nil {
					relation = &rpmpack.Relation{Name: condition}
				}
				names = append(names, relation.Name)
				versions = append(versions, relation.Version)
				flags = append(flags, uint32(relation.Sense)|spec.flag)
				indexes = append(indexes, index)
			}
		}
	}

	if len(scripts) == 0 {
		return nil
	}

	rpmPackage.AddCustomTag(1065, rpmpack.EntryStringSlice(scripts))                 // RPMTAG_TRIGGERSCRIPTS
	rpmPackage.AddCustomTag(1066, rpmpack.EntryStringSlice(names))                   // RPMTAG_TRIGGERNAME
	rpmPackage.AddCustomTag(1067, rpmpack.EntryStringSlice(versions))                // RPMTAG_TRIGGERVERSION
	rpmPackage.AddCustomTag(1068, rpmpack.EntryUint32(flags))                        // RPMTAG_TRIGGERFLAGS
	rpmPackage.AddCustomTag(1069, rpmpack.EntryUint32(indexes))                      // RPMTAG_TRIGGERINDEX
	rpmPackage.AddCustomTag(1092, rpmpack.EntryStringSlice(programs))                // RPMTAG_TRIGGERSCRIPTPROG
	rpmPackage.AddCustomTag(1102, rpmpack.EntryUint32(make([]uint32, len(scripts)))) // RPMTAG_TRIGGERSCRIPTFLAGS
	return nil
}

func rpmTriggerValues(p *pax.Package, key, trigger string) ([]rpmTrigger, error) {
	var result []rpmTrigger
	for _, value := range p.Attrs.Strings(key) {
		match := rpmTriggerOption.FindStringSubmatch(value)
		if match == nil {
			return nil, &pax.InvalidConfigurationError{Message: fmt.Sprintf("Trigger '%s' definition can't be parsed ('%s')", trigger, value)}
		}
		program := "/bin/sh"
		if match[1] != "" {
			program = strings.Trim(match[1], "[]")
		}
		path := match[3]
		script, err := os.ReadFile(path)
		if err != nil {
			return nil, &pax.InvalidConfigurationError{Message: fmt.Sprintf("File given for --trigger-%s does not exist (%s)", trigger, path)}
		}
		var packages []string
		for _, pkg := range strings.Split(match[2], ",") {
			pkg = strings.TrimSpace(pkg)
			if pkg != "" {
				packages = append(packages, pkg)
			}
		}
		result = append(result, rpmTrigger{packages: packages, script: string(script), program: program})
	}
	return result, nil
}

func rpmReadTriggers(p *pax.Package, header *rpmutils.RpmHeader) error {
	scripts, err := header.GetStrings(1065) // RPMTAG_TRIGGERSCRIPTS
	if err != nil || len(scripts) == 0 {
		return nil
	}
	names, _ := header.GetStrings(1066)    // RPMTAG_TRIGGERNAME
	versions, _ := header.GetStrings(1067) // RPMTAG_TRIGGERVERSION
	flags, _ := header.GetUint32s(1068)    // RPMTAG_TRIGGERFLAGS
	indexes, _ := header.GetUint32s(1069)  // RPMTAG_TRIGGERINDEX
	programs, _ := header.GetStrings(1092) // RPMTAG_TRIGGERSCRIPTPROG

	type condition struct {
		name    string
		version string
		flag    uint32
	}
	groups := map[uint32][]condition{}
	var order []uint32
	for i, index := range indexes {
		if int(index) >= len(scripts) {
			continue
		}
		if _, ok := groups[index]; !ok {
			order = append(order, index)
		}
		condition := condition{flag: 0}
		if i < len(flags) {
			condition.flag = flags[i]
		}
		if i < len(names) {
			condition.name = names[i]
		}
		if i < len(versions) {
			condition.version = versions[i]
		}
		groups[index] = append(groups[index], condition)
	}

	build, err := p.BuildPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(build, 0755); err != nil {
		return err
	}

	for _, index := range order {
		conditions := groups[index]
		key := rpmTriggerAttribute(conditions[0].flag)
		if key == "" {
			continue
		}
		var dependencies []string
		for _, condition := range conditions {
			text := condition.name
			if op := rpmOperator(condition.flag); op != "" && condition.version != "" {
				text = fmt.Sprintf("%s %s %s", condition.name, op, condition.version)
			}
			dependencies = append(dependencies, text)
		}
		program := "/bin/sh"
		if int(index) < len(programs) && programs[index] != "" {
			program = programs[index]
		}
		path := filepath.Join(build, fmt.Sprintf("rpm-trigger-%d", index))
		if err := os.WriteFile(path, []byte(scripts[index]), 0644); err != nil {
			return err
		}
		var value string
		if program != "/bin/sh" {
			value = fmt.Sprintf("[%s]%s: %s", program, strings.Join(dependencies, ", "), path)
		} else {
			value = fmt.Sprintf("%s: %s", strings.Join(dependencies, ", "), path)
		}
		p.Attrs[key] = append(p.Attrs.Strings(key), value)
	}
	return nil
}

func rpmTriggerAttribute(flag uint32) string {
	switch {
	case flag&rpmutils.RPMSENSE_TRIGGERPREIN != 0:
		return "rpm_trigger_before_install"
	case flag&rpmutils.RPMSENSE_TRIGGERIN != 0:
		return "rpm_trigger_after_install"
	case flag&rpmutils.RPMSENSE_TRIGGERUN != 0:
		return "rpm_trigger_before_uninstall"
	case flag&rpmutils.RPMSENSE_TRIGGERPOSTUN != 0:
		return "rpm_trigger_after_target_uninstall"
	default:
		return ""
	}
}

func rpmUpgradeScript(p *pax.Package, stage string) string {
	var b strings.Builder
	b.WriteString("upgrade() {\n    :\n")
	if text := debScriptText(p, stage+"_upgrade"); text != "" {
		b.WriteString(text)
		b.WriteString("\n")
	}
	b.WriteString("}\n_install() {\n    :\n")
	if text := debScriptText(p, stage+"_install"); text != "" {
		b.WriteString(text)
		b.WriteString("\n")
	}
	b.WriteString("}\nif [ \"${1}\" -eq 1 ]\nthen\n    _install\nelif [ \"${1}\" -gt 1 ]\nthen\n    upgrade\nfi\n")
	return b.String()
}

func rpmRemoveScript(p *pax.Package, name string) string {
	return fmt.Sprintf("if [ \"${1}\" -eq 0 ]\nthen\n    :\n%s\nfi\n", debScriptText(p, name))
}

func rpmAddChangelog(p *pax.Package, rpmPackage *rpmpack.RPM, buildTime time.Time) error {
	changelog := ""
	if path := p.Attrs.String("rpm_changelog"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		changelog = string(data)
	} else {
		changeVersion := rpmFullVersion(p)
		if dist := p.Attrs.String("rpm_dist"); dist != "" {
			changeVersion += "%{?dist}"
		}
		changelog = fmt.Sprintf("* %s  %s - %s\n- Package created with PAX\n",
			buildTime.Format("Mon Jan _2 2006"), p.Maintainer, changeVersion)
	}

	times, names, texts := parseRPMChangelog(changelog, buildTime)
	rpmPackage.AddCustomTag(rpmutils.CHANGELOGTIME, rpmpack.EntryUint32(times))
	rpmPackage.AddCustomTag(rpmutils.CHANGELOGNAME, rpmpack.EntryStringSlice(names))
	rpmPackage.AddCustomTag(rpmutils.CHANGELOGTEXT, rpmpack.EntryStringSlice(texts))
	return nil
}

// parseRPMChangelog splits a spec-style %changelog blob into the arrays rpm
// stores in its header.
func parseRPMChangelog(changelog string, fallback time.Time) ([]uint32, []string, []string) {
	var times []uint32
	var names []string
	var texts []string

	for _, line := range strings.Split(changelog, "\n") {
		if strings.HasPrefix(line, "* ") {
			fields := strings.SplitN(strings.TrimSpace(line[2:]), " ", 5)
			name := ""
			when := fallback
			if len(fields) == 5 {
				name = strings.TrimSpace(fields[4])
				if parsed, err := time.Parse("Mon Jan _2 2006", strings.Join(fields[:4], " ")); err == nil {
					when = parsed
				} else if parsed, err := time.Parse("Mon Jan 2 2006", strings.Join(fields[:4], " ")); err == nil {
					when = parsed
				}
			} else {
				name = strings.TrimSpace(line[2:])
			}
			names = append(names, name)
			times = append(times, uint32(when.Unix()))
			texts = append(texts, "")
			continue
		}
		if len(texts) > 0 {
			if texts[len(texts)-1] != "" {
				texts[len(texts)-1] += "\n"
			}
			texts[len(texts)-1] += line
		}
	}
	return times, names, texts
}

func rpmConfigFiles(p *pax.Package) (map[string]bool, error) {
	root, err := p.StagingPath()
	if err != nil {
		return nil, err
	}
	result := map[string]bool{}
	add := func(path string) error {
		rel := strings.TrimLeft(filepath.ToSlash(path), "/")
		full := filepath.Join(root, rel)
		info, err := os.Stat(full)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			result[rel] = true
			return nil
		}
		return walkEntries(full, func(path string, entry os.DirEntry, info os.FileInfo) error {
			target, err := os.Stat(path)
			if err == nil && target.Mode().IsRegular() {
				rel, err := relativeSlash(root, path)
				if err == nil {
					result[rel] = true
				}
			}
			return nil
		})
	}
	for _, path := range p.ConfigFiles {
		if err := add(path); err != nil {
			if _, statErr := os.Stat(path); statErr == nil {
				rel := strings.TrimLeft(filepath.ToSlash(path), "/")
				dest := filepath.Join(root, rel)
				if _, destErr := os.Stat(dest); os.IsNotExist(destErr) {
					if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
						return nil, err
					}
					if err := clonePath(p, path, dest, true); err != nil {
						return nil, err
					}
				}
				_ = add(path)
			} else {
				return nil, fmt.Errorf("config file path %s does not exist", path)
			}
		}
	}
	return result, nil
}

type rpmAttr struct {
	mode  uint
	user  string
	group string
}

func rpmAttrOverrides(values []string) map[string]rpmAttr {
	result := map[string]rpmAttr{}
	for _, value := range values {
		spec, path, ok := strings.Cut(value, ":")
		if !ok {
			continue
		}
		parts := strings.Split(spec, ",")
		attr := rpmAttr{}
		if len(parts) > 0 {
			if mode, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 8, 32); err == nil {
				attr.mode = uint(mode)
			}
		}
		if len(parts) > 1 {
			attr.user = strings.TrimSpace(parts[1])
		}
		if len(parts) > 2 {
			attr.group = strings.TrimSpace(parts[2])
		}
		result[strings.TrimLeft(filepath.ToSlash(path), "/")] = attr
	}
	return result
}

func rpmRelations(values []string) rpmpack.Relations {
	var result rpmpack.Relations
	for _, value := range values {
		if value == "" {
			continue
		}
		relation, err := rpmpack.NewRelation(value)
		if err != nil {
			relation = &rpmpack.Relation{Name: value}
		}
		result = append(result, relation)
	}
	return result
}

func rpmRelationsFromTags(header *rpmutils.RpmHeader, nameTag, versionTag, flagsTag int) []string {
	names, err := header.GetStrings(nameTag)
	if err != nil {
		return nil
	}
	versions, _ := header.GetStrings(versionTag)
	flags, _ := header.GetUint32s(flagsTag)

	var result []string
	for i, name := range names {
		version := ""
		if i < len(versions) {
			version = versions[i]
		}
		flag := uint32(0)
		if i < len(flags) {
			flag = flags[i]
		}
		if version == "" {
			result = append(result, name)
			continue
		}
		result = append(result, strings.TrimSpace(fmt.Sprintf("%s %s %s", name, rpmOperator(flag), version)))
	}
	return result
}

func rpmOperator(flag uint32) string {
	less := flag&rpmutils.RPMSENSE_LESS != 0
	greater := flag&rpmutils.RPMSENSE_GREATER != 0
	equal := flag&rpmutils.RPMSENSE_EQUAL != 0
	switch {
	case less && equal:
		return "<="
	case greater && equal:
		return ">="
	case less:
		return "<"
	case greater:
		return ">"
	case equal:
		return "="
	default:
		return ""
	}
}

func splitRPMDependency(dep string) (name, op, version string) {
	parts := strings.Fields(dep)
	if len(parts) == 0 {
		return "", "", ""
	}
	name = parts[0]
	if len(parts) >= 2 {
		op = parts[1]
	}
	if len(parts) >= 3 {
		version = strings.Join(parts[2:], " ")
	}
	return name, op, version
}

func rpmCompressor(p *pax.Package) string {
	compression := p.Attrs.String("rpm_compression")
	if compression == "" {
		compression = "gzip"
	}
	level := p.Attrs.Int("rpm_compression_level")
	if !p.Attrs.Bool("rpm_compression_level_given") {
		level = 9
	}
	switch compression {
	case "none":
		return "gzip:0"
	case "xz", "xzmt":
		return "xz"
	case "zstd":
		if level < 0 || level > 22 {
			level = 3
		}
		return fmt.Sprintf("zstd:%d", level)
	case "bzip2":
		return fmt.Sprintf("bzip2:%d", level)
	default:
		return fmt.Sprintf("gzip:%d", level)
	}
}

func rpmSummary(p *pax.Package) string {
	if summary := p.Attrs.String("rpm_summary"); summary != "" {
		return summary
	}
	for _, line := range strings.Split(p.Description, "\n") {
		if strings.TrimSpace(line) != "" {
			return line
		}
	}
	return "_"
}

func rpmRelease(p *pax.Package) string {
	release := p.Iteration
	if release == "" {
		release = "1"
	}
	if dist := p.Attrs.String("rpm_dist"); dist != "" {
		release += "." + dist
	}
	return release
}

func rpmOS(p *pax.Package) string {
	if osName := p.Attrs.String("rpm_os"); osName != "" {
		return osName
	}
	return "linux"
}

func rpmFullVersion(p *pax.Package) string {
	version := p.Version
	if p.Iteration != "" {
		version += "-" + p.Iteration
	}
	return version
}

func rpmArchitecture(arch string) string {
	if arch == "" || arch == "native" {
		arch = runtime.GOARCH
	}
	switch arch {
	case "amd64", "x86_64":
		return "x86_64"
	case "arm64", "aarch64":
		return "aarch64"
	case "all", "noarch":
		return "noarch"
	case "386", "i386", "i686":
		return arch
	default:
		return arch
	}
}

func rpmFileMode(info os.FileInfo) uint {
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
	switch {
	case info.IsDir():
		return mode | 040000
	case info.Mode()&os.ModeSymlink != 0:
		return mode | 0120000
	default:
		return mode | 0100000
	}
}

func headerString(header *rpmutils.RpmHeader, tag int, fallback string) string {
	value, err := header.GetString(tag)
	if err != nil || value == "" {
		return fallback
	}
	return value
}

func userName(uid int) string {
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil || u.Username == "" {
		return "root"
	}
	return u.Username
}

func groupName(gid int) string {
	g, err := user.LookupGroupId(strconv.Itoa(gid))
	if err != nil || g.Name == "" {
		return "root"
	}
	return g.Name
}

func stagingRootOrEmpty(p *pax.Package) string {
	root, _ := p.StagingPath()
	return root
}
