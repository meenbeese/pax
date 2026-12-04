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
)

// Solaris writes SVR4 packages using the native Solaris packaging utilities.
type Solaris struct{ pax.NopFormat }

func (Solaris) Type() string { return "solaris" }

func (Solaris) Options() []flags.Option {
	return []flags.Option{
		flags.Str("solaris-user", "Default package file owner").WithFormat("solaris").WithKey("solaris_user").WithDefault("root"),
		flags.Str("solaris-group", "Default package file group").WithFormat("solaris").WithKey("solaris_group").WithDefault("root"),
	}
}

func (Solaris) Prepare(p *pax.Package) error {
	if p.Architecture != "native" {
		return nil
	}
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}
	architecture, err := sourceRunner(p).Output(ctx, "uname", "-p")
	if err != nil {
		return err
	}
	p.Architecture = strings.TrimSpace(architecture)
	return nil
}

func (Solaris) OutputName(p *pax.Package, format string) string {
	if format == "" {
		format = "NAME_FULLVERSION_ARCH.solaris"
	}
	fullVersion := p.Version
	if p.Iteration != "" {
		fullVersion += "-" + p.Iteration
	}
	if p.Epoch != "" {
		fullVersion = p.Epoch + ":" + fullVersion
	}
	format = strings.ReplaceAll(format, "FULLVERSION", fullVersion)
	return p.ToString(format)
}

func (Solaris) Input(*pax.Package, string) error {
	return fmt.Errorf("%w: solaris cannot read packages", pax.ErrUnsupported)
}

func (Solaris) Output(p *pax.Package, path string) error {
	if p.HasScript("before_remove") || p.HasScript("after_remove") {
		return &pax.InvalidArgumentError{Message: "Solaris packages do not support pre/post-uninstall scripts"}
	}
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	if err := (Solaris{}).Prepare(p); err != nil {
		return err
	}
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}
	runner := sourceRunner(p)
	stage, err := p.StagingPath()
	if err != nil {
		return err
	}
	build, err := p.BuildPath()
	if err != nil {
		return err
	}

	prototypePath := filepath.Join(build, "Prototype")
	prototype := []string{"i pkginfo"}
	scripts := make(map[string]string)
	for _, script := range []struct {
		key  string
		file string
	}{
		{"before_install", "preinstall"},
		{"after_install", "postinstall"},
	} {
		if !p.HasScript(script.key) {
			continue
		}
		contents, err := p.Script(script.key)
		if err != nil {
			return err
		}
		scripts[script.file] = contents
		prototype = append(prototype, "i "+script.file)
	}

	prefix := strings.Trim(p.Attrs.String("prefix"), string(filepath.Separator))
	source := stage
	if prefix != "" {
		source = filepath.Join(stage, prefix)
	}
	pkgproto, err := runner.Output(ctx, "pkgproto", source+"=")
	if err != nil {
		return err
	}
	prototype = append(prototype, solarisOwners(pkgproto, p.Attrs.String("solaris_user"), p.Attrs.String("solaris_group"))...)
	if err := os.WriteFile(filepath.Join(stage, "pkginfo"), []byte(solarisPkgInfo(p)), 0644); err != nil {
		return err
	}
	for name, contents := range scripts {
		if err := os.WriteFile(filepath.Join(stage, name), []byte(contents), 0755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(prototypePath, []byte(strings.Join(prototype, "\n")+"\n"), 0644); err != nil {
		return err
	}
	if err := runSourceInDir(runner, ctx, stage, "pkgmk", "-o", "-f", prototypePath, "-d", build); err != nil {
		return err
	}
	output, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	return runner.Run(ctx, "pkgtrans", "-s", build, output, p.Name)
}

func solarisPkgInfo(p *pax.Package) string {
	version := p.Version
	if p.Iteration != "" {
		version += "-" + p.Iteration
	}
	description := strings.SplitN(p.Description, "\n", 2)[0]
	if len(description) > 256 {
		description = description[:256]
	}
	maintainer := p.Maintainer
	email := maintainer
	if start := strings.Index(maintainer, "<"); start >= 0 {
		if end := strings.Index(maintainer[start:], ">"); end >= 0 {
			email = maintainer[start+1 : start+end]
		}
	}
	return fmt.Sprintf("CLASSES=none\nTZ=PST\nPATH=/sbin:/usr/sbin:/usr/bin:/usr/sadm/install/bin\nBASEDIR=%s\nPKG=%s\nNAME=%s\nARCH=%s\nVERSION=%s\nCATEGORY=application\nDESC=%s\nVENDOR=%s\nEMAIL=%s\n",
		solarisPrefix(p.Attrs.String("prefix")), p.Name, p.Name, p.Architecture, version, description, maintainer, email)
}

func solarisPrefix(prefix string) string {
	if prefix == "" {
		return "/"
	}
	if !strings.HasPrefix(prefix, "/") {
		prefix = "/" + prefix
	}
	return filepath.ToSlash(prefix)
}

var solarisOwnerWhitespace = regexp.MustCompile(`\s+`)

func solarisOwners(text, user, group string) []string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		fields := solarisOwnerWhitespace.Split(strings.TrimSpace(line), -1)
		if len(fields) >= 6 {
			fields[len(fields)-2] = user
			fields[len(fields)-1] = group
			result = append(result, strings.Join(fields, " "))
		} else if strings.TrimSpace(line) != "" {
			result = append(result, line)
		}
	}
	return result
}

var _ pax.Preparer = Solaris{}
var _ pax.OutputNamer = Solaris{}
