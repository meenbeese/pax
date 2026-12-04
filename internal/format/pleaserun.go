package format

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

// PleaseRun creates service manifests and installer scripts.
type PleaseRun struct{ pax.NopFormat }

func (PleaseRun) Type() string { return "pleaserun" }

func (PleaseRun) Options() []flags.Option {
	return []flags.Option{
		flags.Str("pleaserun-name", "Service name").WithFormat("pleaserun").WithKey("pleaserun_name"),
		flags.Str("user", "User to run the service as").WithFormat("pleaserun").WithKey("pleaserun_user"),
		flags.Str("pleaserun-group", "Group to run the service as").WithFormat("pleaserun").WithKey("pleaserun_group"),
	}
}

func (PleaseRun) Input(*pax.Package, string) error {
	return fmt.Errorf("%w: pleaserun requires command arguments", pax.ErrUnsupported)
}

func (PleaseRun) Output(*pax.Package, string) error {
	return fmt.Errorf("%w: pleaserun cannot produce output packages", pax.ErrUnsupported)
}

func (PleaseRun) InputAll(p *pax.Package, command []string) error {
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return &pax.InvalidConfigurationError{Message: "pleaserun requires a command"}
	}
	serviceName := p.Attrs.String("pleaserun_name")
	if serviceName == "" {
		if p.Attrs.Bool("name_given") && p.Name != "" {
			serviceName = p.Name
		} else {
			serviceName = filepath.Base(command[0])
		}
	}
	if !pleaserunServiceName.MatchString(serviceName) || serviceName == "." || serviceName == ".." {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("invalid pleaserun service name %q", serviceName)}
	}
	if p.Name == "" {
		p.Name = serviceName
	}
	p.Attrs["pleaserun_name"] = serviceName
	prefix := p.Attrs.String("prefix")
	if prefix == "" {
		prefix = filepath.Join("/usr/share/pleaserun", serviceName)
		p.Attrs["prefix"] = prefix
	}
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	base, err := safeJoin(root, prefix)
	if err != nil {
		return &pax.InvalidConfigurationError{Message: fmt.Sprintf("invalid pleaserun prefix %q", prefix)}
	}
	description := serviceName
	if p.Attrs.Bool("description_given") && p.Description != "" {
		description = p.Description
	}

	platforms := []struct {
		platform string
		version  string
		path     string
		contents string
		mode     os.FileMode
	}{
		{"systemd", "default", "etc/systemd/system/" + serviceName + ".service", systemdService(command, description, p), 0644},
		{"upstart", "1.5", "etc/init/" + serviceName + ".conf", upstartService(command, description, p), 0644},
		{"upstart", "0.6.5", "etc/init/" + serviceName + ".conf", upstartService(command, description, p), 0644},
		{"launchd", "10.9", "Library/LaunchDaemons/" + serviceName + ".plist", launchdService(command, serviceName, description), 0644},
		{"sysv", "lsb-3.1", "etc/init.d/" + serviceName, sysvService(command, serviceName, description), 0755},
	}
	for _, platform := range platforms {
		platformRoot := filepath.Join(base, platform.platform, platform.version)
		files := filepath.Join(platformRoot, "files", filepath.FromSlash(platform.path))
		if err := os.MkdirAll(filepath.Dir(files), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(files, []byte(platform.contents), platform.mode); err != nil {
			return err
		}
		if err := os.Chmod(files, platform.mode); err != nil {
			return err
		}
		actions := filepath.Join(platformRoot, "install_actions.sh")
		if err := os.WriteFile(actions, []byte("#!/bin/sh\n"), 0755); err != nil {
			return err
		}
	}
	for name, contents := range map[string]string{
		"install.sh":          pleaserunInstallScript(prefix, serviceName),
		"install-path.sh":     pleaserunInstallPathScript(),
		"generate-cleanup.sh": pleaserunGenerateCleanupScript(),
	} {
		path := filepath.Join(base, name)
		if err := os.WriteFile(path, []byte(contents), 0755); err != nil {
			return err
		}
		if err := os.Chmod(path, 0755); err != nil {
			return err
		}
	}
	p.Scripts["after_install"] = "#!/bin/sh\nsource=" + shellSingleQuote(prefix) + "\nexec sh \"$source/install.sh\"\n"
	p.Scripts["before_remove"] = "#!/bin/sh\nsource=" + shellSingleQuote(prefix) + "\nif [ -f \"$source/cleanup.sh\" ]; then\n  sh \"$source/cleanup.sh\"\n  rm -f \"$source/cleanup.sh\"\nfi\n"
	return nil
}

var pleaserunServiceName = regexp.MustCompile(`^[A-Za-z0-9_.@-]+$`)

func systemdService(command []string, description string, p *pax.Package) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[Unit]\nDescription=%s\n\n[Service]\nType=simple\nExecStart=%s\nRestart=on-failure\n", systemdEscape(description), systemdCommand(command))
	if chdir := p.Attrs.String("chdir"); chdir != "" {
		fmt.Fprintf(&b, "WorkingDirectory=%s\n", systemdEscape(chdir))
	}
	if user := p.Attrs.String("pleaserun_user"); user != "" {
		fmt.Fprintf(&b, "User=%s\n", systemdEscape(user))
	}
	if group := p.Attrs.String("pleaserun_group"); group != "" {
		fmt.Fprintf(&b, "Group=%s\n", systemdEscape(group))
	}
	fmt.Fprintf(&b, "\n[Install]\nWantedBy=multi-user.target\n")
	return b.String()
}

func upstartService(command []string, description string, p *pax.Package) string {
	var b strings.Builder
	fmt.Fprintf(&b, "description %q\nstart on runlevel [2345]\nstop on runlevel [!2345]\nrespawn\n", description)
	if chdir := p.Attrs.String("chdir"); chdir != "" {
		fmt.Fprintf(&b, "chdir %q\n", chdir)
	}
	if user := p.Attrs.String("pleaserun_user"); user != "" {
		fmt.Fprintf(&b, "setuid %q\n", user)
	}
	if group := p.Attrs.String("pleaserun_group"); group != "" {
		fmt.Fprintf(&b, "setgid %q\n", group)
	}
	fmt.Fprintf(&b, "exec %s\n", shellCommand(command))
	return b.String()
}

func launchdService(command []string, name, description string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + html.EscapeString(name) + `</string>
  <key>Comment</key><string>` + html.EscapeString(description) + `</string>
  <key>ProgramArguments</key>
  <array>
`)
	for _, arg := range command {
		fmt.Fprintf(&b, "    <string>%s</string>\n", html.EscapeString(arg))
	}
	b.WriteString(`  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
</dict>
</plist>
`)
	return b.String()
}

func sysvService(command []string, name, description string) string {
	description = strings.NewReplacer("\n", " ", "\r", " ").Replace(description)
	return fmt.Sprintf(`#!/bin/sh
### BEGIN INIT INFO
# Provides:          %s
# Required-Start:    $remote_fs $network
# Required-Stop:     $remote_fs $network
# Default-Start:     2 3 4 5
# Default-Stop:      0 1 6
# Short-Description: %s
### END INIT INFO

case "$1" in
  start)
    %s >/dev/null 2>&1 &
    echo $! > /var/run/%s.pid
    ;;
  stop)
    if [ -f /var/run/%s.pid ]; then
      kill "$(cat /var/run/%s.pid)" 2>/dev/null || true
      rm -f /var/run/%s.pid
    fi
    ;;
  restart) "$0" stop; "$0" start ;;
  *) echo "Usage: $0 {start|stop|restart}" >&2; exit 2 ;;
esac
exit 0
`, name, description, shellCommand(command), name, name, name, name)
}

func systemdCommand(command []string) string {
	parts := make([]string, len(command))
	for i, arg := range command {
		parts[i] = systemdEscape(arg)
	}
	return strings.Join(parts, " ")
}

func systemdEscape(value string) string {
	if !strings.ContainsAny(value, " \t\"\\%") {
		return value
	}
	value = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "\n", `\n`, "\t", `\t`).Replace(value)
	return `"` + value + `"`
}

func shellCommand(command []string) string {
	parts := make([]string, len(command))
	for i, arg := range command {
		parts[i] = shellSingleQuote(arg)
	}
	return strings.Join(parts, " ")
}

func shellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func pleaserunInstallScript(prefix, name string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `#!/bin/sh
set -eu
source=%s
name=%s
detect_platform() {
  if command -v systemctl >/dev/null 2>&1; then echo systemd; return; fi
  if command -v initctl >/dev/null 2>&1; then echo upstart; return; fi
  if [ -d /Library/LaunchDaemons ]; then echo launchd; return; fi
  if [ -d /etc/init.d ]; then echo sysv; return; fi
  return 1
}
platform=$(detect_platform) || {
  echo "No supported service manager detected; manifests are in $source" >&2
  exit 1
}
case "$platform" in
  systemd) version=default ;;
  upstart)
    version=1.5
    if initctl --version 2>/dev/null | grep -q '0.6.5'; then version=0.6.5; fi
    ;;
  launchd) version=10.9 ;;
  sysv) version=lsb-3.1 ;;
esac
files="$source/$platform/$version/files"
if [ ! -d "$files" ]; then
  echo "Service files not found: $files" >&2
  exit 1
fi
cp -R "$files/." /
cleanup="$source/cleanup.sh"
: > "$cleanup"
`, shellSingleQuote(prefix), shellSingleQuote(name))
	for _, path := range []string{
		"etc/systemd/system/" + name + ".service",
		"etc/init/" + name + ".conf",
		"Library/LaunchDaemons/" + name + ".plist",
		"etc/init.d/" + name,
	} {
		fmt.Fprintf(&b, "printf 'rm -f %%s\\n' %s >> \"$cleanup\"\n", shellSingleQuote("/"+path))
	}
	b.WriteString(`chmod +x "$cleanup"
case "$platform" in
  systemd) systemctl daemon-reload; echo "To start this service, use: systemctl start $name" ;;
  upstart) echo "To start this service, use: initctl start $name" ;;
  launchd) echo "To start this service, use: launchctl start $name" ;;
  sysv) echo "To start this service, use: /etc/init.d/$name start" ;;
esac
`)
	return b.String()
}

func pleaserunInstallPathScript() string {
	return `#!/bin/sh
set -eu
for source in "$@"; do
  target="/${source#./}"
  if [ -d "$source" ]; then
    mkdir -p "$target"
  elif [ -f "$source" ]; then
    mkdir -p "$(dirname "$target")"
    cp -p "$source" "$target"
  fi
done
`
}

func pleaserunGenerateCleanupScript() string {
	return `#!/bin/sh
set -eu
for source in "$@"; do
  target="/${source#./}"
  if [ -f "$source" ]; then
    printf 'rm -f %s\n' "$(printf '%s' "$target" | sed "s/'/'\\\\''/g")"
  elif [ -d "$source" ]; then
    printf 'rmdir %s 2>/dev/null || true\n' "$(printf '%s' "$target" | sed "s/'/'\\\\''/g")"
  fi
done
`
}
