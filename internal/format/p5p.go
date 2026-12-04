package format

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

// P5P writes Solaris IPS package archives using the native IPS utilities.
type P5P struct{ pax.NopFormat }

func (P5P) Type() string { return "p5p" }

func (P5P) Options() []flags.Option {
	return []flags.Option{
		flags.Str("p5p-user", "Default package file owner").WithFormat("p5p").WithKey("p5p_user").WithDefault("root"),
		flags.Str("p5p-group", "Default package file group").WithFormat("p5p").WithKey("p5p_group").WithDefault("root"),
		flags.Str("zonetype", "Solaris zone types").WithFormat("p5p").WithKey("p5p_zonetype").WithDefault("value=global value=nonglobal").WithNormalize(normalizeP5PZone),
		flags.Str("publisher", "IPS package publisher").WithFormat("p5p").WithKey("p5p_publisher").WithDefault("PAX"),
		flags.BoolOpt("lint", "Run pkglint validation", true).WithFormat("p5p").WithKey("p5p_lint"),
		flags.BoolOpt("validate", "Validate package by installing it", true).WithFormat("p5p").WithKey("p5p_validate"),
	}
}

func normalizeP5PZone(value string) (string, error) {
	switch value {
	case "both":
		return "value=global value=nonglobal", nil
	case "global":
		return "value=global", nil
	case "nonglobal":
		return "value=nonglobal", nil
	case "value=global value=nonglobal", "value=global", "value=nonglobal":
		return value, nil
	default:
		return "", fmt.Errorf("unsupported zone type %q", value)
	}
}

func (P5P) Input(*pax.Package, string) error {
	return fmt.Errorf("%w: p5p cannot read packages", pax.ErrUnsupported)
}

func (P5P) Prepare(p *pax.Package) error {
	if p.Architecture == "native" || p.Architecture == "" {
		ctx := p.Context
		if ctx == nil {
			ctx = context.Background()
		}
		architecture, err := sourceRunner(p).Output(ctx, "uname", "-p")
		if err != nil {
			return err
		}
		p.Architecture = strings.TrimSpace(architecture)
	}
	if p.Architecture == "all" {
		p.Architecture = "i386 value=sparc"
	}
	return nil
}

func (P5P) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	if err := (P5P{}).Prepare(p); err != nil {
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
	manifest := filepath.Join(build, p.Name+".p5m")
	generated, err := runner.Output(ctx, "pkgsend", "generate", stage)
	if err != nil {
		return err
	}
	content := p5pMetadata(p) + generated
	if err := os.WriteFile(manifest, []byte(content), 0644); err != nil {
		return err
	}
	if p.Attrs.Bool("edit") {
		if err := p.EditFile(manifest); err != nil {
			return err
		}
	}
	mogrified, err := runner.Output(ctx, "pkgmogrify", manifest)
	if err != nil {
		return err
	}
	if err := os.WriteFile(manifest, []byte(mogrified), 0644); err != nil {
		return err
	}
	if !p.Attrs.Bool("no_auto_depends") {
		dependencies, err := runner.Output(ctx, "pkgdepend", "generate", "-md", stage, manifest)
		if err != nil {
			return err
		}
		dependencyManifest := filepath.Join(build, p.Name+".p5m.3")
		if err := os.WriteFile(dependencyManifest, []byte(dependencies), 0644); err != nil {
			return err
		}
		if p.Attrs.Bool("edit") {
			if err := p.EditFile(dependencyManifest); err != nil {
				return err
			}
		}
		if err := runner.Run(ctx, "pkgdepend", "resolve", "-m", dependencyManifest); err != nil {
			return err
		}
		resolved := dependencyManifest + ".res"
		if _, err := os.Stat(resolved); err != nil {
			return err
		}
		if err := os.Rename(resolved, manifest); err != nil {
			return err
		}
	}
	if err := runner.Run(ctx, "pkgfmt", manifest); err != nil {
		return err
	}
	if p.Attrs.Bool("edit") {
		if err := p.EditFile(manifest); err != nil {
			return err
		}
	}
	if p.Attrs.Bool("p5p_lint") {
		if err := runner.Run(ctx, "pkglint", manifest); err != nil {
			return err
		}
	}
	repository := filepath.Join(build, "repo")
	if err := runner.Run(ctx, "pkgrepo", "create", repository); err != nil {
		return err
	}
	if publisher := p.Attrs.String("p5p_publisher"); publisher != "" {
		if err := runner.Run(ctx, "pkgrepo", "set", "-s", repository, "publisher/prefix="+publisher); err != nil {
			return err
		}
	}
	if err := runner.Run(ctx, "pkgsend", "-s", repository, "publish", "-d", stage, manifest); err != nil {
		return err
	}
	archive := filepath.Join(build, p.Name+".p5p")
	if err := runner.Run(ctx, "pkgrecv", "-s", repository, "-a", "-d", archive, p.Name); err != nil {
		return err
	}
	if p.Attrs.Bool("p5p_validate") {
		if err := runner.Run(ctx, "pkg", "install", "-nvg", archive, p.Name); err != nil {
			return err
		}
	}
	output, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	return copyP5PArchive(archive, output)
}

func copyP5PArchive(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		_ = os.Remove(destination)
		return err
	}
	if err := output.Close(); err != nil {
		_ = os.Remove(destination)
		return err
	}
	return nil
}

func p5pMetadata(p *pax.Package) string {
	architecture := p.Architecture
	category := p.Category
	if category == "" || category == "default" {
		category = "Applications/System Utilities"
	}
	return fmt.Sprintf(
		"set name=pkg.fmri value=%s\n"+
			"set name=pkg.summary value=%s\n"+
			"set name=pkg.human-version value=%s\n"+
			"set name=pkg.description value=%s\n"+
			"set name=info.classification value=%s\n"+
			"set name=variant.opensolaris.zone %s\n"+
			"set name=variant.arch value=%s\n"+
			"<transform file dir -> set owner %s>\n"+
			"<transform file dir -> set group %s>\n"+
			"<transform dir path=opt$->drop>\n"+
			"<transform dir path=etc$->drop>\n"+
			"<transform dir path=usr(?:|/bin)$->drop>\n",
		p5pQuote(p.Name+"@"+p.Version), p5pQuote(p.Description),
		p5pQuote(p.Version), p5pQuote(p.Description), p5pQuote("org.opensolaris.category.2008:"+category),
		p.Attrs.String("p5p_zonetype"), architecture, p.Attrs.String("p5p_user"), p.Attrs.String("p5p_group"),
	)
}

func p5pQuote(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	return `"` + value + `"`
}
