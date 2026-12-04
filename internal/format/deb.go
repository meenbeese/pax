package format

import (
	"bytes"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	osuser "os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

var (
	debVersionPattern = regexp.MustCompile(`^(?:[0-9]+:)?[A-Za-z0-9+~.-]+(?:-[A-Za-z0-9+~.]+)?$`)
	debRelationship   = regexp.MustCompile(`^([A-z0-9][A-z0-9_.-]+)(?:\s*\(([<>=]+)\s([A-Za-z0-9+~.:-]+)\))?$`)
	debDependency     = regexp.MustCompile(`^([^ ]+)(?: \(([>=<]+) ([^)]+)\))?$`)
	debProvides       = regexp.MustCompile(`^([A-Za-z0-9_-]+)\s*=\s*(\d+.*)$`)
)

// Deb reads and writes Debian packages.
type Deb struct {
	pax.NopFormat
}

// Type returns "deb".
func (Deb) Type() string { return "deb" }

// Options returns the Debian-specific flags.
func (Deb) Options() []flags.Option {
	return []flags.Option{
		flags.BoolOpt("deb-ignore-iteration-in-dependencies", "For '=' (equal) dependencies, allow iterations on the specified version. Default is to be specific.", false).WithFormat("deb").WithKey("deb_ignore_iteration_in_dependencies"),
		flags.Slice("deb-build-depends", "Add DEPENDENCY as a Build-Depends").WithFormat("deb").WithKey("deb_build_depends"),
		flags.Slice("deb-pre-depends", "Add DEPENDENCY as a Pre-Depends").WithFormat("deb").WithKey("deb_pre_depends"),
		flags.Str("deb-compression", "The compression type to use, must be one of gz, bzip2, xz, zst, none.").WithFormat("deb").WithKey("deb_compression").WithDefault("gz").WithNormalize(func(value string) (string, error) {
			switch strings.ToLower(value) {
			case "gz", "bzip2", "xz", "zst", "none":
				return strings.ToLower(value), nil
			default:
				return "", fmt.Errorf("deb compression value of %q is invalid. Must be one of gz, bzip2, xz, zst, none", value)
			}
		}),
		flags.IntOpt("deb-compression-level", "Select a compression level. 0 is none or minimal. 9 is max compression.", 0).WithFormat("deb").WithKey("deb_compression_level"),
		flags.Str("deb-dist", "Set the deb distribution.").WithFormat("deb").WithKey("deb_dist").WithDefault("unstable"),
		flags.Str("deb-custom-control", "Custom version of the Debian control file.").WithFormat("deb").WithKey("deb_custom_control"),
		flags.Str("deb-config", "Add SCRIPTPATH as debconf config file.").WithFormat("deb").WithKey("deb_config"),
		flags.Str("deb-templates", "Add FILEPATH as debconf templates file.").WithFormat("deb").WithKey("deb_templates"),
		flags.IntOpt("deb-installed-size", "The installed size, in kilobytes. If omitted, this will be calculated automatically.", 0).WithFormat("deb").WithKey("deb_installed_size"),
		flags.Str("deb-priority", "The debian package 'priority' value.").WithFormat("deb").WithKey("deb_priority").WithDefault("optional"),
		flags.BoolOpt("deb-use-file-permissions", "Use existing file permissions when defining ownership and modes.", false).WithFormat("deb").WithKey("deb_use_file_permissions"),
		flags.Str("deb-user", "The owner of files in this package.").WithFormat("deb").WithKey("deb_user").WithDefault("root"),
		flags.Str("deb-group", "The group owner of files in this package.").WithFormat("deb").WithKey("deb_group").WithDefault("root"),
		flags.Str("deb-changelog", "Add FILEPATH as debian changelog.").WithFormat("deb").WithKey("deb_changelog"),
		flags.BoolOpt("deb-generate-changes", "Generate PACKAGENAME.changes file.", false).WithFormat("deb").WithKey("deb_generate_changes"),
		flags.Str("deb-upstream-changelog", "Add FILEPATH as upstream changelog.").WithFormat("deb").WithKey("deb_upstream_changelog"),
		flags.Slice("deb-recommends", "Add PACKAGE to Recommends").WithFormat("deb").WithKey("deb_recommends"),
		flags.Slice("deb-suggests", "Add PACKAGE to Suggests").WithFormat("deb").WithKey("deb_suggests"),
		flags.Slice("deb-meta-file", "Add FILEPATH to DEBIAN directory").WithFormat("deb").WithKey("deb_meta_file"),
		flags.Slice("deb-interest", "Package is interested in EVENT trigger").WithFormat("deb").WithKey("deb_interest"),
		flags.Slice("deb-activate", "Package activates EVENT trigger").WithFormat("deb").WithKey("deb_activate"),
		flags.Slice("deb-interest-noawait", "Package is interested in EVENT trigger without awaiting").WithFormat("deb").WithKey("deb_interest_noawait"),
		flags.Slice("deb-activate-noawait", "Package activates EVENT trigger").WithFormat("deb").WithKey("deb_activate_noawait"),
		flags.Slice("deb-field", "Add custom field to the control file").WithFormat("deb").WithKey("deb_field"),
		flags.BoolOpt("deb-no-default-config-files", "Do not add all files in /etc as configuration files by default for Debian packages.", false).WithFormat("deb").WithKey("deb_no_default_config_files"),
		flags.BoolOpt("deb-auto-config-files", "Init script and default configuration files will be labeled as configuration files for Debian packages.", true).WithFormat("deb").WithKey("deb_auto_config_files"),
		flags.Str("deb-shlibs", "Include control/shlibs content.").WithFormat("deb").WithKey("deb_shlibs"),
		flags.Slice("deb-init", "Add FILEPATH as an init script").WithFormat("deb").WithKey("deb_init"),
		flags.Slice("deb-default", "Add FILEPATH as /etc/default configuration").WithFormat("deb").WithKey("deb_default"),
		flags.Slice("deb-upstart", "Add FILEPATH as an upstart script").WithFormat("deb").WithKey("deb_upstart"),
		flags.Slice("deb-systemd", "Add FILEPATH as a systemd script").WithFormat("deb").WithKey("deb_systemd_list"),
		flags.Str("deb-systemd-path", "Relative path to the systemd service directory").WithFormat("deb").WithKey("deb_systemd_path").WithDefault("lib/systemd/system").WithNormalize(func(value string) (string, error) {
			return strings.TrimLeft(value, "/"), nil
		}),
		flags.BoolOpt("deb-systemd-enable", "Enable service on install or upgrade.", false).WithFormat("deb").WithKey("deb_systemd_enable"),
		flags.BoolOpt("deb-systemd-auto-start", "Start service after install or upgrade.", false).WithFormat("deb").WithKey("deb_systemd_auto_start"),
		flags.BoolOpt("deb-systemd-restart-after-upgrade", "Restart service after upgrade.", true).WithFormat("deb").WithKey("deb_systemd_restart_after_upgrade"),
		flags.Str("deb-after-purge", "A script to be run after package removal to purge remaining (config) files.").WithFormat("deb").WithKey("deb_after_purge"),
		flags.BoolOpt("deb-maintainerscripts-force-errorchecks", "Activate errexit shell option according to lintian.", false).WithFormat("deb").WithKey("deb_maintainerscripts_force_errorchecks"),
	}
}

// Prepare normalizes Debian naming and architecture values before the output
// filename is chosen.
func (Deb) Prepare(p *pax.Package) error {
	p.Name = debName(p.Name)
	p.Architecture = debArchitecture(p.Architecture)

	if p.Version != "" {
		if strings.HasPrefix(p.Version, "v") {
			stripped := strings.TrimPrefix(p.Version, "v")
			if debVersionPattern.MatchString(stripped) {
				p.Version = stripped
			}
		}
		if !debVersionPattern.MatchString(p.Version) {
			return &pax.InvalidConfigurationError{Message: fmt.Sprintf("The version looks invalid for Debian packages. Debian version field must contain only alphanumerics and . (period), + (plus), - (hyphen) or ~ (tilde). I have '%s' which isn't valid.", p.Version)}
		}
	}
	return nil
}

// OutputName returns the default Debian filename.
func (Deb) OutputName(p *pax.Package, format string) string {
	if format == "" {
		format = "NAME_FULLVERSION_ARCH.EXTENSION"
	}
	return p.ToString(format)
}

// Input reads a .deb file, its control metadata, and its data payload.
func (Deb) Input(p *pax.Package, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Cannot read deb package '%s': %v", path, err)}
	}
	archive, err := readAr(data)
	if err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Invalid deb package '%s': %v", path, err)}
	}

	controlName, controlData, ok := archive.get("control.tar")
	if !ok {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Missing control.tar in deb source package %s", path)}
	}
	controlCompression := compressionFromPath(controlName)
	controlReader, err := compressionReader(controlCompression, bytes.NewReader(controlData))
	if err != nil {
		return err
	}
	controlFiles, err := readTarFiles(controlReader)
	if err != nil {
		return fmt.Errorf("unpack control archive: %w", err)
	}

	control, err := parseControl(controlFiles["control"])
	if err != nil {
		return err
	}

	if !p.Attrs.Bool("name_given") {
		p.Name = control["Package"]
	}
	if !p.Attrs.Bool("architecture_given") {
		p.Architecture = control["Architecture"]
	}
	if !p.Attrs.Bool("category_given") {
		p.Category = control["Section"]
	}
	if !p.Attrs.Bool("description_given") {
		p.Description = control["Description"]
	}
	if !p.Attrs.Bool("license_given") && control["License"] != "" {
		p.License = control["License"]
	}
	if !p.Attrs.Bool("maintainer_given") {
		p.Maintainer = control["Maintainer"]
	}
	if !p.Attrs.Bool("url_given") {
		p.URL = control["Homepage"]
	}
	if !p.Attrs.Bool("vendor_given") && control["Vendor"] != "" {
		p.Vendor = control["Vendor"]
	}
	if !p.Attrs.Bool("version_given") || !p.Attrs.Bool("iteration_given") || !p.Attrs.Bool("epoch_given") {
		epoch, version, iteration := parseDebVersion(control["Version"])
		if !p.Attrs.Bool("epoch_given") {
			p.Epoch = epoch
		}
		if !p.Attrs.Bool("version_given") {
			p.Version = version
		}
		if !p.Attrs.Bool("iteration_given") {
			p.Iteration = iteration
		}
	}

	if !p.Attrs.Bool("no_auto_depends") {
		p.Dependencies = append(p.Dependencies, parseDebDepends(control["Depends"])...)
	}
	if provides := control["Provides"]; provides != "" {
		p.Provides = append(p.Provides, splitDebList(provides)...)
	}
	if conffiles := controlFiles["conffiles"]; len(conffiles) > 0 {
		for _, line := range strings.Split(string(conffiles), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				p.ConfigFiles = append(p.ConfigFiles, line)
			}
		}
	}

	scriptMap := map[string]string{
		"preinst":  "before_install",
		"postinst": "after_install",
		"prerm":    "before_remove",
		"postrm":   "after_remove",
	}
	for member, name := range scriptMap {
		if contents, ok := controlFiles[member]; ok {
			p.Scripts[name] = string(contents)
		}
	}

	dataName, dataData, ok := archive.get("data.tar")
	if !ok {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Missing data.tar in deb source package %s", path)}
	}
	dataCompression := compressionFromPath(dataName)
	dataReader, err := compressionReader(dataCompression, bytes.NewReader(dataData))
	if err != nil {
		return err
	}
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	return extractTar(dataReader, root)
}

// ConvertedFrom fixes dependency and provides syntax for Debian packages.
func (Deb) ConvertedFrom(p *pax.Package, from *pax.Package) error {
	var dependencies []string
	for _, dep := range p.Dependencies {
		dependencies = append(dependencies, debFixDependency(p, dep)...)
	}
	p.Dependencies = dependencies

	var provides []string
	for _, provide := range p.Provides {
		fixed := debFixProvides(provide)
		if fixed != "" {
			provides = append(provides, fixed)
		}
	}
	p.Provides = provides

	if from.Type == "gem" {
		prefix := p.Attrs.String("gem_package_name_prefix")
		if prefix == "" {
			prefix = "rubygem"
		}
		for i, provide := range p.Provides {
			re := regexp.MustCompile(`^` + regexp.QuoteMeta(prefix) + `-([^\s]+)\s*=\s*(.*)$`)
			if match := re.FindStringSubmatch(provide); match != nil {
				p.Provides[i] = fmt.Sprintf("%s-%s (= %s)", prefix, match[1], match[2])
			}
		}
	}

	if from.Type == "deb" {
		// Preserve debian changelogs across conversions.
		if root := from.StagingRoot(); root != "" {
			changelog := filepath.Join(root, "usr/share/doc", p.Name, "changelog.Debian.gz")
			if data, err := readGzipFile(changelog); err == nil {
				path, err := p.BuildPath("deb_changelog")
				if err == nil {
					if err := os.WriteFile(path, data, 0644); err == nil {
						p.Attrs["deb_changelog"] = path
						os.Remove(changelog)
					}
				}
			}
			upstream := filepath.Join(root, "usr/share/doc", p.Name, "changelog.gz")
			if data, err := readGzipFile(upstream); err == nil {
				path, err := p.BuildPath("deb_upstream_changelog")
				if err == nil {
					if err := os.WriteFile(path, data, 0644); err == nil {
						p.Attrs["deb_upstream_changelog"] = path
						os.Remove(upstream)
					}
				}
			}
		}
	}

	return nil
}

// Output writes a complete .deb package.
func (d Deb) Output(p *pax.Package, path string) error {
	if err := d.Prepare(p); err != nil {
		return err
	}

	// Fix and validate provides.
	var provides []string
	for _, provide := range p.Provides {
		fixed := debFixProvides(provide)
		if fixed == "" {
			continue
		}
		if !debValidProvides(fixed) {
			return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Found invalid Provides field values (%q). This is not valid in a Debian package.", fixed)}
		}
		provides = append(provides, fixed)
	}
	p.Provides = provides

	if err := p.OutputCheck(path); err != nil {
		return err
	}

	build, err := p.BuildPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(build, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(build, "debian-binary"), []byte("2.0\n"), 0644); err != nil {
		return err
	}

	if p.Attrs.String("deb_shlibs") != "" {
		if !p.HasScript("after_install") {
			p.Scripts["after_install"] = debLdconfigScript
		}
		if !p.HasScript("after_remove") {
			p.Scripts["after_remove"] = debLdconfigScript
		}
	}

	mtime := sourceDateEpoch(p)

	if err := d.preparePayloadFiles(p, build); err != nil {
		return err
	}
	if err := d.writeUpgradeScripts(p); err != nil {
		return err
	}
	if err := d.writeChangelogs(p, mtime); err != nil {
		return err
	}
	if err := d.copyServiceFiles(p); err != nil {
		return err
	}

	controlDir := filepath.Join(build, "control")
	if err := os.MkdirAll(controlDir, 0755); err != nil {
		return err
	}
	if err := d.writeControlFiles(p, controlDir, mtime); err != nil {
		return err
	}

	controlTar, dataTar, controlCompression, dataCompression, err := d.writeTarballs(p, build, controlDir, mtime)
	if err != nil {
		return err
	}

	members := []arMember{
		{Name: "debian-binary", Data: []byte("2.0\n")},
		{Name: "control" + tarExtension(controlCompression), Data: controlTar},
		{Name: "data" + tarExtension(dataCompression), Data: dataTar},
	}

	output, err := os.Create(path)
	if err != nil {
		return err
	}
	arTime := time.Now().Unix()
	if !mtime.IsZero() {
		arTime = mtime.Unix()
	}
	err = writeAr(output, members, arTime)
	if closeErr := output.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
		return err
	}

	if p.Attrs.Bool("deb_generate_changes") {
		if err := writeDebChanges(p, path, mtime); err != nil {
			return err
		}
	}
	return nil
}

func (d Deb) preparePayloadFiles(p *pax.Package, build string) error {
	if err := os.MkdirAll(filepath.Join(build, "control"), 0755); err != nil {
		return err
	}
	root, err := p.StagingPath()
	if err != nil {
		return err
	}

	// systemd unit files are copied into the staging tree first.
	for _, unit := range p.Attrs.Strings("deb_systemd_list") {
		name := filepath.Base(unit)
		ext := filepath.Ext(name)
		if ext == "" {
			name += ".service"
		} else if !debSystemdExtensions[ext] {
			return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Invalid systemd unit file extension: %s", ext)}
		}
		dest := filepath.Join(root, p.Attrs.String("deb_systemd_path"), name)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		if err := copyFileContents(unit, dest, 0644); err != nil {
			return err
		}
	}

	for _, init := range p.Attrs.Strings("deb_init") {
		name := strings.TrimSuffix(filepath.Base(init), ".init")
		dest := filepath.Join(root, "etc/init.d", name)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		if err := copyFileContents(init, dest, 0755); err != nil {
			return err
		}
	}
	for _, def := range p.Attrs.Strings("deb_default") {
		name := strings.TrimSuffix(filepath.Base(def), ".default")
		dest := filepath.Join(root, "etc/default", name)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		if err := copyFileContents(def, dest, 0644); err != nil {
			return err
		}
	}
	for _, upstart := range p.Attrs.Strings("deb_upstart") {
		name := strings.TrimSuffix(filepath.Base(upstart), ".upstart")
		dest := filepath.Join(root, "etc/init", name+".conf")
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		if err := copyFileContents(upstart, dest, 0644); err != nil {
			return err
		}
		initDest := filepath.Join(root, "etc/init.d", name)
		if err := os.MkdirAll(filepath.Dir(initDest), 0755); err != nil {
			return err
		}
		_ = os.Remove(initDest)
		if err := os.Symlink("/lib/init/upstart-job", initDest); err != nil {
			return err
		}
	}
	return nil
}

var debSystemdExtensions = map[string]bool{
	".service": true, ".socket": true, ".device": true, ".mount": true,
	".automount": true, ".swap": true, ".target": true, ".path": true,
	".timer": true, ".slice": true, ".scope": true,
}

func (d Deb) writeUpgradeScripts(p *pax.Package) error {
	services := p.Attrs.Strings("deb_systemd_list")
	for i, service := range services {
		services[i] = filepath.Base(service)
		if filepath.Ext(services[i]) == "" {
			services[i] += ".service"
		}
	}
	hasUpgrade := p.HasScript("before_upgrade") || p.HasScript("after_upgrade") || len(services) > 0
	if !hasUpgrade {
		return nil
	}

	if p.HasScript("before_install") || p.HasScript("before_upgrade") {
		p.Scripts["before_install"] = d.preinstScript(p)
	}
	if p.HasScript("before_remove") || len(services) > 0 {
		p.Scripts["before_remove"] = d.prermScript(p, services)
	}
	if p.HasScript("after_install") || p.HasScript("after_upgrade") || len(services) > 0 {
		p.Scripts["after_install"] = d.postinstScript(p, services)
	}
	if p.HasScript("after_remove") {
		p.Scripts["after_remove"] = d.postrmScript(p)
	}
	if p.HasScript("after_purge") {
		p.Scripts["after_purge"] = d.postrmScript(p)
	}
	return nil
}

func debScriptText(p *pax.Package, name string) string {
	text, err := p.Script(name)
	if err != nil {
		return ""
	}
	return text
}

func debErrorChecks(p *pax.Package) string {
	if p.Attrs.Bool("deb_maintainerscripts_force_errorchecks") {
		return "set -e\n\n"
	}
	return ""
}

func (d Deb) preinstScript(p *pax.Package) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n\n")
	b.WriteString(debErrorChecks(p))
	b.WriteString("before_upgrade() {\n    :\n")
	if text := debScriptText(p, "before_upgrade"); text != "" {
		b.WriteString(text)
		b.WriteString("\n")
	}
	b.WriteString("}\n\nbefore_install() {\n    :\n")
	if text := debScriptText(p, "before_install"); text != "" {
		b.WriteString(text)
		b.WriteString("\n")
	}
	b.WriteString("}\n")
	b.WriteString(`
if [ "${1}" = "install" -a -z "${2}" ]
then
    before_install
elif [ "${1}" = "upgrade" -a -n "${2}" ]
then
    upgradeFromVersion="${2}"
    before_upgrade "${upgradeFromVersion}"
elif [ "${1}" = "install" -a -n "${2}" ]
then
    upgradeFromVersion="${2}"
    before_upgrade "${upgradeFromVersion}"
elif echo "${1}" | grep -E -q '(fail|abort)'
then
    echo "Failed to install before the pre-installation script was run." >&2
    exit 1
fi
`)
	return b.String()
}

func (d Deb) postinstScript(p *pax.Package, services []string) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n\n")
	b.WriteString(debErrorChecks(p))
	b.WriteString("after_upgrade() {\n    :\n")
	if text := debScriptText(p, "after_upgrade"); text != "" {
		b.WriteString(text)
		b.WriteString("\n")
	}
	writeDebSystemdStart(&b, p, services)
	b.WriteString("}\n\nafter_install() {\n    :\n")
	if text := debScriptText(p, "after_install"); text != "" {
		b.WriteString(text)
		b.WriteString("\n")
	}
	writeDebSystemdStart(&b, p, services)
	b.WriteString("}\n")
	b.WriteString(`
if [ "${1}" = "configure" -a -z "${2}" ] || \
   [ "${1}" = "abort-remove" ]
then
    after_install
elif [ "${1}" = "configure" -a -n "${2}" ]
then
    upgradeFromVersion="${2}"
    after_upgrade "${2}"
elif echo "${1}" | grep -E -q "(abort|fail)"
then
    echo "Failed to install before the post-installation script was run." >&2
    exit 1
fi
`)
	return b.String()
}

func writeDebSystemdStart(b *strings.Builder, p *pax.Package, services []string) {
	if len(services) == 0 {
		return
	}
	b.WriteString("systemctl --system daemon-reload >/dev/null || true\n")
	b.WriteString("debsystemctl=$(command -v deb-systemd-invoke || echo systemctl)\n")
	for _, service := range services {
		if p.Attrs.Bool("deb_systemd_enable") {
			fmt.Fprintf(b, "systemctl enable %s >/dev/null || true\n", service)
		}
		if p.Attrs.Bool("deb_systemd_auto_start") {
			fmt.Fprintf(b, "$debsystemctl start %s >/dev/null || true\n", service)
		}
	}
}

func (d Deb) prermScript(p *pax.Package, services []string) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n\n")
	b.WriteString(debErrorChecks(p))
	b.WriteString("before_remove() {\n    :\n")
	if text := debScriptText(p, "before_remove"); text != "" {
		b.WriteString(text)
		b.WriteString("\n")
	}
	if len(services) > 0 {
		b.WriteString("debsystemctl=$(command -v deb-systemd-invoke || echo systemctl)\n")
		for _, service := range services {
			fmt.Fprintf(&b, "$debsystemctl stop %s >/dev/null || true\n", service)
			fmt.Fprintf(&b, "systemctl disable %s >/dev/null || true\n", service)
		}
		b.WriteString("systemctl --system daemon-reload >/dev/null || true\n")
	}
	b.WriteString("}\n\ndummy() {\n    :\n}\n")
	b.WriteString(`
if [ "${1}" = "remove" -a -z "${2}" ]
then
    before_remove
elif [ "${1}" = "upgrade" ]
then
    dummy
elif echo "${1}" | grep -E -q "(fail|abort)"
then
    echo "Failed to install before the pre-removal script was run." >&2
    exit 1
fi
`)
	return b.String()
}

func (d Deb) postrmScript(p *pax.Package) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n\n")
	b.WriteString(debErrorChecks(p))
	b.WriteString("after_remove() {\n    :\n")
	if text := debScriptText(p, "after_remove"); text != "" {
		b.WriteString(text)
		b.WriteString("\n")
	}
	b.WriteString("}\n\nafter_purge() {\n    :\n")
	if text := debScriptText(p, "after_purge"); text != "" {
		b.WriteString(text)
		b.WriteString("\n")
	}
	b.WriteString("}\n\ndummy() {\n    :\n}\n")
	b.WriteString(`
if [ "${1}" = "remove" -o "${1}" = "abort-install" ]
then
    after_remove
elif [ "${1}" = "purge" -a -z "${2}" ]
then
    after_purge
elif [ "${1}" = "upgrade" ]
then
    dummy
elif echo "${1}" | grep -E -q '(fail|abort)'
then
    echo "Failed to install before the post-removal script was run." >&2
    exit 1
fi
`)
	return b.String()
}

func (d Deb) writeChangelogs(p *pax.Package, mtime time.Time) error {
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "usr/share/doc", p.Name)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	debianPath := filepath.Join(dir, "changelog.Debian.gz")
	var data []byte
	if path := p.Attrs.String("deb_changelog"); path != "" {
		data, err = os.ReadFile(path)
		if err != nil {
			return err
		}
	} else {
		stamp := time.Now()
		if !mtime.IsZero() {
			stamp = mtime
		}
		data = []byte(fmt.Sprintf("%s (%s) %s; urgency=medium\n\n  * Package created with PAX.\n\n -- %s  %s\n",
			p.Name, debFullVersion(p), p.Attrs.String("deb_dist"), p.Maintainer,
			stamp.Format("Mon, 02 Jan 2006 15:04:05 -0700")))
	}
	if err := writeGzip(debianPath, data, mtime, 0644); err != nil {
		return err
	}

	upstreamPath := filepath.Join(dir, "changelog.gz")
	upstream := p.Attrs.String("deb_upstream_changelog")
	if upstream != "" {
		data, err := os.ReadFile(upstream)
		if err != nil {
			return err
		}
		if err := writeGzip(upstreamPath, data, mtime, 0644); err != nil {
			return err
		}
	} else {
		if err := os.Rename(debianPath, upstreamPath); err != nil {
			return err
		}
	}
	return nil
}

func (d Deb) copyServiceFiles(p *pax.Package) error {
	return nil
}

func (d Deb) writeControlFiles(p *pax.Package, controlDir string, mtime time.Time) error {
	if err := d.writeControl(p, controlDir); err != nil {
		return err
	}
	if shlibs := p.Attrs.String("deb_shlibs"); shlibs != "" {
		if err := os.WriteFile(filepath.Join(controlDir, "shlibs"), []byte(shlibs), 0644); err != nil {
			return err
		}
	}
	for script, filename := range map[string]string{
		"before_install": "preinst",
		"after_install":  "postinst",
		"before_remove":  "prerm",
		"after_remove":   "postrm",
		"after_purge":    "postrm",
	} {
		if !p.HasScript(script) {
			continue
		}
		contents := debScriptText(p, script)
		if err := os.WriteFile(filepath.Join(controlDir, filename), []byte(contents), 0755); err != nil {
			return err
		}
	}
	if err := d.writeConffiles(p, controlDir); err != nil {
		return err
	}
	if config := p.Attrs.String("deb_config"); config != "" {
		if err := copyFileContents(config, filepath.Join(controlDir, "config"), 0755); err != nil {
			return err
		}
	}
	if templates := p.Attrs.String("deb_templates"); templates != "" {
		if err := copyFileContents(templates, filepath.Join(controlDir, "templates"), 0644); err != nil {
			return err
		}
	}
	for _, meta := range p.Attrs.Strings("deb_meta_file") {
		if err := copyFileContents(meta, filepath.Join(controlDir, filepath.Base(meta)), 0644); err != nil {
			return err
		}
	}
	if err := d.writeTriggers(p, controlDir); err != nil {
		return err
	}
	return d.writeMD5Sums(p, controlDir)
}

func (d Deb) writeControl(p *pax.Package, controlDir string) error {
	if custom := p.Attrs.String("deb_custom_control"); custom != "" {
		data, err := os.ReadFile(custom)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(controlDir, "control"), data, 0644)
	}

	size := p.Attrs.Int("deb_installed_size")
	if !p.Attrs.Bool("deb_installed_size_given") {
		total, err := installedSize(p)
		if err != nil {
			return err
		}
		size = int(total / 1024)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Package: %s\n", p.Name)
	fmt.Fprintf(&b, "Version: %s\n", debFullVersion(p))
	fmt.Fprintf(&b, "License: %s\n", p.License)
	if p.Vendor != "" {
		fmt.Fprintf(&b, "Vendor: %s\n", p.Vendor)
	}
	fmt.Fprintf(&b, "Architecture: %s\n", p.Architecture)
	fmt.Fprintf(&b, "Maintainer: %s\n", p.Maintainer)
	fmt.Fprintf(&b, "Installed-Size: %d\n", size)

	if len(p.Dependencies) > 0 && !p.Attrs.Bool("no_depends") {
		fmt.Fprintf(&b, "Depends: %s\n", strings.Join(debFixAll(p, p.Dependencies), ", "))
	}
	if len(p.Conflicts) > 0 {
		fmt.Fprintf(&b, "Conflicts: %s\n", strings.Join(debFixAll(p, p.Conflicts), ", "))
	}
	if breaks := p.Attrs.Strings("deb_breaks"); len(breaks) > 0 {
		fmt.Fprintf(&b, "Breaks: %s\n", strings.Join(debFixAll(p, breaks), ", "))
	}
	if pre := p.Attrs.Strings("deb_pre_depends"); len(pre) > 0 {
		fmt.Fprintf(&b, "Pre-Depends: %s\n", strings.Join(debFixAll(p, pre), ", "))
	}
	if build := p.Attrs.Strings("deb_build_depends"); len(build) > 0 {
		fmt.Fprintf(&b, "Build-Depends: %s\n", strings.Join(debFixAll(p, build), ", "))
	}
	if len(p.Provides) > 0 {
		fmt.Fprintf(&b, "Provides: %s\n", strings.Join(p.Provides, ", "))
	}
	if len(p.Replaces) > 0 {
		fmt.Fprintf(&b, "Replaces: %s\n", strings.Join(debFixAll(p, p.Replaces), ", "))
	}
	if recommends := p.Attrs.Strings("deb_recommends"); len(recommends) > 0 {
		fmt.Fprintf(&b, "Recommends: %s\n", strings.Join(debFixAll(p, recommends), ", "))
	}
	if suggests := p.Attrs.Strings("deb_suggests"); len(suggests) > 0 {
		fmt.Fprintf(&b, "Suggests: %s\n", strings.Join(debFixAll(p, suggests), ", "))
	}
	fmt.Fprintf(&b, "Section: %s\n", p.Category)
	fmt.Fprintf(&b, "Priority: %s\n", p.Attrs.String("deb_priority"))
	fmt.Fprintf(&b, "Homepage: %s\n", p.URL)
	fmt.Fprintf(&b, "Description: %s\n", debDescription(p.Description))

	for _, field := range p.Attrs.Strings("deb_field") {
		key, value, ok := strings.Cut(field, ":")
		if ok {
			fmt.Fprintf(&b, "%s: %s\n", strings.TrimSpace(key), strings.TrimSpace(value))
		}
	}

	controlPath := filepath.Join(controlDir, "control")
	if err := os.WriteFile(controlPath, []byte(b.String()), 0644); err != nil {
		return err
	}
	if p.Attrs.Bool("edit") {
		return p.EditFile(controlPath)
	}
	return nil
}

func (d Deb) writeConffiles(p *pax.Package, controlDir string) error {
	root, err := p.StagingPath()
	if err != nil {
		return err
	}

	configs := map[string]bool{}
	addPath := func(path string) error {
		path = strings.TrimLeft(filepath.ToSlash(path), "/")
		full := filepath.Join(root, path)
		info, err := os.Stat(full)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			configs[path] = true
			return nil
		}
		return walkEntries(full, func(entryPath string, entry os.DirEntry, info os.FileInfo) error {
			target, err := os.Stat(entryPath)
			if err == nil && target.Mode().IsRegular() {
				rel, err := relativeSlash(root, entryPath)
				if err != nil {
					return err
				}
				configs[rel] = true
			}
			return nil
		})
	}

	if !p.Attrs.Bool("deb_no_default_config_files") {
		if _, err := os.Stat(filepath.Join(root, "etc")); err == nil {
			_ = addPath("/etc")
		}
	}
	for _, path := range p.ConfigFiles {
		if err := addPath(path); err != nil {
			local := strings.TrimLeft(filepath.ToSlash(path), "/")
			if _, statErr := os.Stat(path); statErr == nil {
				dest := filepath.Join(root, local)
				if _, destErr := os.Stat(dest); os.IsNotExist(destErr) {
					if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
						return err
					}
					if err := clonePath(p, path, dest, true); err != nil {
						return err
					}
				}
				_ = addPath(path)
			} else {
				return &pax.InvalidConfigurationError{Message: fmt.Sprintf("Error trying to use '%s' as a config file in the package. Does it exist?", path)}
			}
		}
	}

	if p.Attrs.Bool("deb_auto_config_files") {
		for _, init := range p.Attrs.Strings("deb_init") {
			configs["etc/init.d/"+strings.TrimSuffix(filepath.Base(init), ".init")] = true
		}
		for _, def := range p.Attrs.Strings("deb_default") {
			configs["etc/default/"+strings.TrimSuffix(filepath.Base(def), ".default")] = true
		}
		for _, upstart := range p.Attrs.Strings("deb_upstart") {
			configs["etc/init/"+strings.TrimSuffix(filepath.Base(upstart), ".upstart")+".conf"] = true
		}
	}

	if len(configs) == 0 {
		return nil
	}
	paths := make([]string, 0, len(configs))
	for path := range configs {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	var b strings.Builder
	for _, path := range paths {
		fmt.Fprintf(&b, "/%s\n", path)
	}
	return os.WriteFile(filepath.Join(controlDir, "conffiles"), []byte(b.String()), 0644)
}

func (d Deb) writeTriggers(p *pax.Package, controlDir string) error {
	var b strings.Builder
	for _, item := range []struct {
		label string
		key   string
	}{
		{"interest", "deb_interest"},
		{"activate", "deb_activate"},
		{"interest-noawait", "deb_interest_noawait"},
		{"activate-noawait", "deb_activate_noawait"},
	} {
		for _, event := range p.Attrs.Strings(item.key) {
			fmt.Fprintf(&b, "%s %s\n", item.label, event)
		}
	}
	if b.Len() == 0 {
		return nil
	}
	return os.WriteFile(filepath.Join(controlDir, "triggers"), []byte(b.String()), 0644)
}

func (d Deb) writeMD5Sums(p *pax.Package, controlDir string) error {
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	sums := map[string]string{}
	err = walkEntries(root, func(path string, entry os.DirEntry, info os.FileInfo) error {
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := relativeSlash(root, path)
		if err != nil {
			return err
		}
		sums[rel] = fmt.Sprintf("%x", md5.Sum(data))
		return nil
	})
	if err != nil {
		return err
	}
	if len(sums) == 0 {
		return nil
	}

	paths := make([]string, 0, len(sums))
	for path := range sums {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	var b strings.Builder
	for _, path := range paths {
		fmt.Fprintf(&b, "%s  %s\n", sums[path], path)
	}
	return os.WriteFile(filepath.Join(controlDir, "md5sums"), []byte(b.String()), 0644)
}

func (d Deb) writeTarballs(p *pax.Package, build, controlDir string, mtime time.Time) (controlTar, dataTar []byte, controlCompression, dataCompression string, err error) {
	dataCompression, _ = debCompression(p)
	controlCompression = dataCompression
	if dataCompression == "bzip2" || dataCompression == "gzip" {
		controlCompression = "gzip"
	}

	root, err := p.StagingPath()
	if err != nil {
		return nil, nil, "", "", err
	}

	dataTar, err = tarBytes(root, dataCompression, debCompressionLevel(p), mtime, debDataOwner(p))
	if err != nil {
		return nil, nil, "", "", err
	}

	controlTar, err = tarBytes(controlDir, controlCompression, debCompressionLevel(p), mtime, &tarOwner{UName: "root", GName: "root"})
	if err != nil {
		return nil, nil, "", "", err
	}
	return controlTar, dataTar, controlCompression, dataCompression, nil
}

// debDataOwner implements the --deb-user/--deb-group defaults. Debian data
// tarballs are owned by root unless --deb-use-file-permissions is set.
func debDataOwner(p *pax.Package) *tarOwner {
	if p.Attrs.Bool("deb_use_file_permissions") {
		return nil
	}
	owner := &tarOwner{}
	user := p.Attrs.String("deb_user")
	if user == "" {
		user = "root"
	}
	group := p.Attrs.String("deb_group")
	if group == "" {
		group = "root"
	}
	owner.UName = user
	owner.GName = group
	if account, err := osuser.Lookup(user); err == nil {
		if uid, err := strconv.Atoi(account.Uid); err == nil {
			owner.UID = uid
		}
	}
	if groupAccount, err := osuser.LookupGroup(group); err == nil {
		if gid, err := strconv.Atoi(groupAccount.Gid); err == nil {
			owner.GID = gid
		}
	}
	return owner
}

func tarBytes(root, compression string, level int, mtime time.Time, owner *tarOwner) ([]byte, error) {
	var out bytes.Buffer
	writer, err := compressionWriter(compression, level, &out)
	if err != nil {
		return nil, err
	}
	if err := writeTarArchive(root, writer, mtime, owner); err != nil {
		writer.Close()
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func debCompression(p *pax.Package) (string, int) {
	compression := p.Attrs.String("deb_compression")
	if compression == "" {
		compression = "gz"
	}
	return normalizeCompression(compression), debCompressionLevel(p)
}

func debCompressionLevel(p *pax.Package) int {
	def := 9
	if normalizeCompression(p.Attrs.String("deb_compression")) == "xz" || normalizeCompression(p.Attrs.String("deb_compression")) == "zstd" {
		def = 3
	}
	return compressionLevel(p.Attrs.Int("deb_compression_level"), p.Attrs.Bool("deb_compression_level_given"), def)
}

func installedSize(p *pax.Package) (int64, error) {
	root, err := p.StagingPath()
	if err != nil {
		return 0, err
	}
	var total int64
	err = walkEntries(root, func(path string, entry os.DirEntry, info os.FileInfo) error {
		if !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total, err
}

func debFullVersion(p *pax.Package) string {
	version := p.Version
	if p.Epoch != "" {
		version = p.Epoch + ":" + version
	}
	if p.Iteration != "" {
		version += "-" + p.Iteration
	}
	return version
}

func debDescription(description string) string {
	lines := strings.Split(description, "\n")
	if len(lines) == 0 {
		return "no description given"
	}
	var b strings.Builder
	b.WriteString(lines[0])
	if len(lines) > 1 {
		b.WriteString("\n")
		for i, line := range lines[1:] {
			if i > 0 {
				b.WriteString("\n")
			}
			if strings.TrimSpace(line) == "" {
				b.WriteString(" .")
			} else {
				b.WriteString(" " + line)
			}
		}
	}
	return b.String()
}

func debName(name string) string {
	name = strings.ToLower(name)
	name = strings.ReplaceAll(name, "_", "-")
	name = strings.ReplaceAll(name, " ", "-")
	return name
}

func debArchitecture(arch string) string {
	if arch == "" || arch == "native" {
		arch = runtime.GOARCH
	}
	switch arch {
	case "x86_64":
		return "amd64"
	case "aarch64":
		return "arm64"
	case "noarch":
		return "all"
	case "ppc64le":
		return "ppc64el"
	default:
		return arch
	}
}

func debFixAll(p *pax.Package, values []string) []string {
	var result []string
	for _, value := range values {
		result = append(result, debFixDependency(p, value)...)
	}
	return result
}

func debFixDependency(p *pax.Package, dep string) []string {
	if !strings.ContainsAny(dep, "(,|") {
		name, op, version := splitDebDependency(dep)
		if version != "" {
			dep = fmt.Sprintf("%s (%s %s)", name, debianizeOperator(op), version)
		}
	}

	if strings.HasPrefix(dep, "/") || strings.Contains(dep, "rpmlib") {
		return nil
	}

	fields := strings.SplitN(dep, " ", 2)
	if len(fields) > 0 && strings.ToLower(fields[0]) != fields[0] {
		fields[0] = strings.ToLower(fields[0])
		dep = strings.Join(fields, " ")
	}
	dep = strings.ReplaceAll(dep, "_", "-")

	if strings.Contains(dep, "(~>") {
		name, version := "", ""
		parts := strings.Fields(strings.NewReplacer("(", " ", ")", " ", "~", " ", ">", " ").Replace(dep))
		if len(parts) >= 2 {
			name, version = parts[0], parts[1]
		}
		if name != "" {
			return []string{fmt.Sprintf("%s (>= %s)", name, version), fmt.Sprintf("%s (<< %s)", name, nextVersion(version))}
		}
	}

	if match := regexp.MustCompile(`^(\S+)\s+\(!= (.+)\)$`).FindStringSubmatch(dep); match != nil {
		breaks := p.Attrs.Strings("deb_breaks")
		p.Attrs["deb_breaks"] = append(breaks, fmt.Sprintf("%s (= %s)", match[1], match[2]))
		return nil
	}

	if match := regexp.MustCompile(`^(\S+)\s+\(= (.+)\)$`).FindStringSubmatch(dep); match != nil && p.Attrs.Bool("deb_ignore_iteration_in_dependencies") {
		return []string{fmt.Sprintf("%s (>= %s)", match[1], match[2]), fmt.Sprintf("%s (<< %s)", match[1], nextLastVersion(match[2]))}
	}
	if match := regexp.MustCompile(`^(\S+)\s+\(> (.+)\)$`).FindStringSubmatch(dep); match != nil {
		return []string{fmt.Sprintf("%s (>> %s)", match[1], match[2])}
	}

	return []string{strings.TrimSpace(dep)}
}

func splitDebDependency(dep string) (name, op, version string) {
	parts := strings.Fields(dep)
	if len(parts) == 0 {
		return "", "", ""
	}
	name = parts[0]
	if len(parts) >= 3 {
		return name, parts[1], parts[2]
	}
	return name, "", ""
}

func debianizeOperator(op string) string {
	switch op {
	case "<":
		return "<<"
	case ">":
		return ">>"
	default:
		return op
	}
}

// nextVersion implements the pessimistic constraint expansion used for gem
// "~>" dependencies.
func nextVersion(version string) string {
	parts := strings.Split(version, ".")
	numbers := make([]int, len(parts))
	for i, part := range parts {
		fmt.Sscanf(part, "%d", &numbers[i])
	}
	if len(numbers) > 1 {
		numbers[len(numbers)-2]++
		numbers[len(numbers)-1] = 0
	} else if len(numbers) == 1 {
		numbers[0]++
	}
	out := make([]string, len(numbers))
	for i, number := range numbers {
		out[i] = fmt.Sprintf("%d", number)
	}
	return strings.Join(out, ".")
}

// nextLastVersion increments the final version component.
func nextLastVersion(version string) string {
	parts := strings.Split(version, ".")
	numbers := make([]int, len(parts))
	for i, part := range parts {
		fmt.Sscanf(part, "%d", &numbers[i])
	}
	if len(numbers) > 0 {
		numbers[len(numbers)-1]++
	}
	out := make([]string, len(numbers))
	for i, number := range numbers {
		out[i] = fmt.Sprintf("%d", number)
	}
	return strings.Join(out, ".")
}

func debFixProvides(provide string) string {
	name := provide
	if index := strings.IndexAny(provide, " ("); index >= 0 {
		name = provide[:index]
	}
	if strings.ToLower(name) != name {
		provide = strings.ToLower(name) + provide[len(name):]
	}
	provide = strings.ReplaceAll(provide, "_", "-")
	if strings.Contains(provide, "(") && !strings.Contains(provide, "(=") {
		return ""
	}
	if match := debProvides.FindStringSubmatch(provide); match != nil {
		provide = fmt.Sprintf("%s (= %s)", match[1], match[2])
	}
	return strings.TrimSpace(provide)
}

func debValidProvides(provide string) bool {
	match := debRelationship.FindStringSubmatch(provide)
	if match == nil {
		return false
	}
	return match[2] == "" || match[2] == "="
}

func parseDebVersion(version string) (epoch, upstream, iteration string) {
	match := regexp.MustCompile(`^(?:([0-9]+):)?(.+?)(?:-(.*))?$`).FindStringSubmatch(version)
	if match == nil {
		return "", version, ""
	}
	return match[1], match[2], match[3]
}

func parseDebDepends(data string) []string {
	if data == "" {
		return nil
	}
	var result []string
	for _, dep := range strings.Split(data, ",") {
		dep = strings.TrimSpace(dep)
		if dep == "" {
			continue
		}
		match := debDependency.FindStringSubmatch(dep)
		if match == nil {
			result = append(result, dep)
			continue
		}
		if match[2] == "" {
			result = append(result, match[1])
			continue
		}
		op := match[2]
		if op == "<<" {
			op = "<"
		} else if op == ">>" {
			op = ">"
		}
		result = append(result, fmt.Sprintf("%s %s %s", match[1], op, match[3]))
	}
	return result
}

func splitDebList(data string) []string {
	var result []string
	for _, item := range strings.Split(data, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			result = append(result, item)
		}
	}
	return result
}

type controlMap map[string]string

func parseControl(data []byte) (controlMap, error) {
	if len(data) == 0 {
		return nil, &pax.InvalidConfigurationError{Message: "deb control file is missing"}
	}
	result := controlMap{}
	lines := strings.Split(string(data), "\n")
	current := ""
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			if current != "" {
				result[current] += "\n" + line
			}
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		current = key
		result[key] = strings.TrimSpace(value)
	}

	if description := result["Description"]; description != "" {
		lines := strings.Split(description, "\n")
		for i := 1; i < len(lines); i++ {
			lines[i] = strings.TrimPrefix(lines[i], " ")
			lines[i] = strings.TrimPrefix(lines[i], "\t")
			if lines[i] == "." {
				lines[i] = ""
			}
		}
		result["Description"] = strings.Join(lines, "\n")
	}
	return result, nil
}

func readTarFiles(reader io.Reader) (map[string][]byte, error) {
	tr := tarReader(reader)
	files := map[string][]byte{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != 0 && hdr.Typeflag != '0' {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, err
		}
		files[filepath.ToSlash(strings.TrimPrefix(hdr.Name, "./"))] = data
	}
	return files, nil
}

func readGzipFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	reader, err := compressionReader("gzip", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if closer, ok := reader.(io.Closer); ok {
		defer closer.Close()
	}
	return io.ReadAll(reader)
}

func writeGzip(path string, data []byte, mtime time.Time, mode os.FileMode) error {
	var buf bytes.Buffer
	writer, err := compressionWriter("gzip", 9, &buf)
	if err != nil {
		return err
	}
	if gz, ok := writer.(interface{ SetMtime(time.Time) }); ok && !mtime.IsZero() {
		gz.SetMtime(mtime)
	}
	if _, err := writer.Write(data); err != nil {
		writer.Close()
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), mode)
}

func copyFileContents(src, dst string, mode os.FileMode) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, mode); err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}

func writeDebChanges(p *pax.Package, path string, mtime time.Time) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	stamp := time.Now()
	if !mtime.IsZero() {
		stamp = mtime
	}
	md5sum := md5.Sum(data)
	sha1sum := sha1.Sum(data)
	sha256sum := sha256.Sum256(data)
	name, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	// The Ruby implementation writes the changes file in the working
	// directory, not necessarily beside the package.
	changes := strings.TrimSuffix(filepath.Base(path), ".deb") + ".changes"
	contents := fmt.Sprintf(`Format: 1.8
Date: %s
Source: %s
Binary: %s
Architecture: %s
Version: %s
Distribution: %s
Urgency: medium
Maintainer: %s
Description: %s
Changes:
 %s (%s) %s; urgency=medium
  * Package created with PAX.
Checksums-Sha1:
 %x %d %s
Checksums-Sha256:
 %x %d %s
Files:
 %x %d default %s %s
`,
		stamp.Format("Mon, 02 Jan 2006 15:04:05 -0700"),
		p.Name, p.Name, p.Architecture, debFullVersion(p), p.Attrs.String("deb_dist"),
		p.Maintainer, debDescription(p.Description), p.Name, debFullVersion(p), p.Attrs.String("deb_dist"),
		sha1sum, info.Size(), name, sha256sum, info.Size(), name,
		md5sum, info.Size(), p.Attrs.String("deb_priority"), name,
	)
	return os.WriteFile(changes, []byte(contents), 0644)
}

const debLdconfigScript = `#!/bin/sh
# This script is automatically added by pax when you specify
# conditions that usually require running ldconfig upon
# package installation and removal.
set -e

case $1 in
  configure|remove) ldconfig ;;
esac
`
