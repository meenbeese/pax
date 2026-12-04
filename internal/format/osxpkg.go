package format

import (
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

var osxOwnershipModes = map[string]bool{
	"recommended":    true,
	"preserve":       true,
	"preserve-other": true,
}

var osxPostinstallActions = map[string]bool{
	"logout":   true,
	"restart":  true,
	"shutdown": true,
}

// OSXpkg reads and writes flat macOS installer packages.
type OSXpkg struct{ pax.NopFormat }

func (OSXpkg) Type() string { return "osxpkg" }

func (OSXpkg) Options() []flags.Option {
	return []flags.Option{
		flags.Str("osxpkg-identifier-prefix", "Reverse-domain prefix for the package identifier").WithFormat("osxpkg").WithKey("osxpkg_identifier_prefix"),
		flags.BoolOpt("osxpkg-payload-free", "Build a package with no payload", false).WithFormat("osxpkg").WithKey("osxpkg_payload_free"),
		flags.Str("osxpkg-ownership", "pkgbuild ownership mode").WithFormat("osxpkg").WithKey("osxpkg_ownership").WithDefault("recommended").WithNormalize(func(value string) (string, error) {
			if !osxOwnershipModes[value] {
				return "", fmt.Errorf("invalid osxpkg ownership %q", value)
			}
			return value, nil
		}),
		flags.Str("osxpkg-postinstall-action", "Installer action after package installation").WithFormat("osxpkg").WithKey("osxpkg_postinstall_action").WithNormalize(func(value string) (string, error) {
			if !osxPostinstallActions[value] {
				return "", fmt.Errorf("invalid osxpkg postinstall action %q", value)
			}
			return value, nil
		}),
		flags.Slice("osxpkg-dont-obsolete", "Path not to obsolete in the installer").WithFormat("osxpkg").WithKey("osxpkg_dont_obsolete"),
	}
}

func (OSXpkg) Input(p *pax.Package, path string) error {
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}
	build, err := p.BuildPath()
	if err != nil {
		return err
	}
	expanded := filepath.Join(build, "expand")
	if err := sourceRunner(p).Run(ctx, "pkgutil", "--expand", path, expanded); err != nil {
		return err
	}
	infoPath := filepath.Join(expanded, "PackageInfo")
	infoFile, err := os.Open(infoPath)
	if err != nil {
		return fmt.Errorf("open macOS PackageInfo: %w", err)
	}
	var info struct {
		Identifier string `xml:"identifier,attr"`
		Version    string `xml:"version,attr"`
	}
	decodeErr := xml.NewDecoder(infoFile).Decode(&info)
	closeErr := infoFile.Close()
	if decodeErr != nil {
		return fmt.Errorf("parse macOS PackageInfo: %w", decodeErr)
	}
	if closeErr != nil {
		return closeErr
	}
	if info.Identifier == "" || info.Version == "" {
		return &pax.InvalidConfigurationError{Message: "macOS PackageInfo is missing identifier or version"}
	}
	parts := strings.Split(info.Identifier, ".")
	p.Name = parts[len(parts)-1]
	p.Version = info.Version
	payload, err := os.Open(filepath.Join(expanded, "Payload"))
	if err != nil {
		return fmt.Errorf("open macOS package Payload: %w", err)
	}
	stream, err := compressionReader("gzip", payload)
	if err != nil {
		payload.Close()
		return err
	}
	stage, err := p.StagingPath()
	if err != nil {
		payload.Close()
		return err
	}
	extractErr := extractTar(stream, stage)
	streamCloseErr := closeReader(stream)
	payloadCloseErr := payload.Close()
	if extractErr != nil {
		return extractErr
	}
	if streamCloseErr != nil {
		return streamCloseErr
	}
	return payloadCloseErr
}

func (OSXpkg) OutputName(p *pax.Package, format string) string {
	if format == "" {
		format = "NAME-VERSION.EXTENSION"
	}
	return p.ToString(strings.ReplaceAll(format, "EXTENSION", "pkg"))
}

func (OSXpkg) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	build, err := p.BuildPath()
	if err != nil {
		return err
	}
	infoPath := filepath.Join(build, "PackageInfo")
	if err := os.WriteFile(infoPath, []byte(osxPackageInfo(p)), 0644); err != nil {
		return err
	}
	args := []string{
		"--identifier", osxIdentifier(p),
		"--info", infoPath,
		"--version", p.Version,
		"--ownership", p.Attrs.String("osxpkg_ownership"),
	}
	if p.Attrs.Bool("osxpkg_payload_free") {
		args = append(args, "--nopayload")
	} else {
		stage, err := p.StagingPath()
		if err != nil {
			return err
		}
		args = append(args, "--root", stage)
	}
	if p.HasScript("before_install") || p.HasScript("after_install") {
		scriptsPath := filepath.Join(build, "Scripts")
		if err := os.MkdirAll(scriptsPath, 0755); err != nil {
			return err
		}
		for _, script := range []struct {
			key  string
			file string
		}{{"before_install", "preinstall"}, {"after_install", "postinstall"}} {
			if !p.HasScript(script.key) {
				continue
			}
			content, err := p.Script(script.key)
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(scriptsPath, script.file), []byte(content), 0755); err != nil {
				return err
			}
		}
		args = append(args, "--scripts", scriptsPath)
	}
	if prefix := p.Attrs.String("prefix"); prefix != "" {
		args = append(args, "--install-location", prefix)
	}
	args = append(args, path)
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}
	return sourceRunner(p).Run(ctx, "pkgbuild", args...)
}

func osxIdentifier(p *pax.Package) string {
	if prefix := p.Attrs.String("osxpkg_identifier_prefix"); prefix != "" {
		return prefix + "." + p.Name
	}
	return p.Name
}

func osxPackageInfo(p *pax.Package) string {
	var out strings.Builder
	out.WriteString("<pkg-info")
	if action := p.Attrs.String("osxpkg_postinstall_action"); action != "" {
		fmt.Fprintf(&out, ` postinstall-action="%s"`, xmlEscapeAttribute(action))
	}
	obsolete := p.Attrs.Strings("osxpkg_dont_obsolete")
	if len(obsolete) == 0 {
		out.WriteString("/>\n")
		return out.String()
	}
	out.WriteString(">\n    <dont-obsolete>\n")
	for _, path := range obsolete {
		fmt.Fprintf(&out, `        <file path="%s"/>`+"\n", xmlEscapeAttribute(path))
	}
	out.WriteString("    </dont-obsolete>\n</pkg-info>\n")
	return out.String()
}

func xmlEscapeAttribute(value string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(value))
	return strings.ReplaceAll(out.String(), `"`, "&quot;")
}

func closeReader(reader any) error {
	if closer, ok := reader.(interface{ Close() error }); ok {
		return closer.Close()
	}
	return nil
}

var _ pax.OutputNamer = OSXpkg{}
