package format

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

var freeBSDScriptNames = map[string]string{
	"before_install": "pre-install",
	"after_install":  "post-install",
	"before_remove":  "pre-deinstall",
	"after_remove":   "post-deinstall",
}

// FreeBSD writes txz packages with +MANIFEST metadata.
type FreeBSD struct{ pax.NopFormat }

func (FreeBSD) Type() string { return "freebsd" }

func (FreeBSD) Options() []flags.Option {
	return []flags.Option{
		flags.Str("freebsd-origin", "FreeBSD pkg origin").WithFormat("freebsd").WithKey("freebsd_origin").WithDefault("pax/<name>"),
		flags.Str("freebsd-osversion", "FreeBSD operating system version").WithFormat("freebsd").WithKey("freebsd_osversion").WithDefault("13"),
	}
}

func (FreeBSD) Input(*pax.Package, string) error {
	return fmt.Errorf("%w: freebsd cannot read packages", pax.ErrUnsupported)
}

func (FreeBSD) Prepare(p *pax.Package) error {
	arch := p.Architecture
	switch arch {
	case "", "native":
		ctx := p.Context
		if ctx == nil {
			ctx = context.Background()
		}
		bits, err := sourceRunner(p).Output(ctx, "getconf", "LONG_BIT")
		if err != nil {
			return err
		}
		arch = strings.TrimSpace(bits)
	case "aarch64":
		arch = "arm64"
	case "x86_64":
		arch = "amd64"
	case "i686":
		arch = "i386"
	case "all", "any", "noarch":
		arch = "*"
	default:
		if arch != "arm64" && arch != "amd64" && arch != "i386" {
			ctx := p.Context
			if ctx == nil {
				ctx = context.Background()
			}
			bits, err := sourceRunner(p).Output(ctx, "getconf", "LONG_BIT")
			if err != nil {
				return err
			}
			arch = strings.TrimSpace(bits)
		}
	}
	version := p.Attrs.String("freebsd_osversion")
	if version == "" {
		version = "13"
	}
	p.Architecture = "FreeBSD:" + version + ":" + arch
	return nil
}

func (FreeBSD) OutputName(p *pax.Package, format string) string {
	if format == "" {
		format = "NAME-FULLVERSION.EXTENSION"
	}
	version := p.Version
	if iteration, err := strconv.Atoi(p.Iteration); err == nil && iteration > 0 {
		version += "_" + p.Iteration
	}
	format = strings.ReplaceAll(format, "FULLVERSION", version)
	format = strings.ReplaceAll(format, "EXTENSION", "txz")
	return p.ToString(format)
}

func (FreeBSD) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	if err := (FreeBSD{}).Prepare(p); err != nil {
		return err
	}
	files, checksums, err := freeBSDFiles(p)
	if err != nil {
		return err
	}
	origin := p.Attrs.String("freebsd_origin")
	if origin == "" || origin == "pax/<name>" {
		origin = "pax/" + p.Name
	}
	version := p.Version
	if iteration, err := strconv.Atoi(p.Iteration); err == nil && iteration > 0 {
		version += "-" + p.Iteration
	}
	pkgdata := map[string]any{
		"arch":       p.Architecture,
		"name":       p.Name,
		"version":    version,
		"comment":    p.Description,
		"desc":       p.Description,
		"origin":     origin,
		"maintainer": p.Maintainer,
		"www":        p.URL,
		"prefix":     "/",
	}
	compact, err := json.Marshal(pkgdata)
	if err != nil {
		return err
	}
	pkgdata["files"] = checksums
	scripts := make(map[string]string)
	for key, name := range freeBSDScriptNames {
		if !p.HasScript(key) {
			continue
		}
		content, err := p.Script(key)
		if err != nil {
			return err
		}
		scripts[name] = content
	}
	pkgdata["scripts"] = scripts
	manifest, err := json.Marshal(pkgdata)
	if err != nil {
		return err
	}
	compact = append(compact, '\n')
	manifest = append(manifest, '\n')

	build, err := p.BuildPath()
	if err != nil {
		return err
	}
	list := make([]string, len(files))
	for i, file := range files {
		list[i] = file.name
	}
	if err := os.WriteFile(filepath.Join(build, "file_list"), []byte(strings.Join(list, "\n")+"\n"), 0644); err != nil {
		return err
	}
	output, err := os.Create(path)
	if err != nil {
		return err
	}
	compressed, err := compressionWriter("xz", -1, output)
	if err != nil {
		_ = output.Close()
		_ = os.Remove(path)
		return err
	}
	tw := tar.NewWriter(compressed)
	err = writeTarFile(tw, "+COMPACT_MANIFEST", compact, 0644, sourceDateEpoch(p))
	if err == nil {
		err = writeTarFile(tw, "+MANIFEST", manifest, 0644, sourceDateEpoch(p))
	}
	if err == nil {
		for _, file := range files {
			err = writeTarEntry(tw, file.path, file.name, file.info, sourceDateEpoch(p), nil)
			if err != nil {
				break
			}
		}
	}
	closeTarErr := tw.Close()
	if err == nil {
		err = closeTarErr
	}
	closeCompressionErr := compressed.Close()
	if err == nil {
		err = closeCompressionErr
	}
	closeFileErr := output.Close()
	if err == nil {
		err = closeFileErr
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

type freeBSDFile struct {
	path string
	name string
	info os.FileInfo
}

func freeBSDFiles(p *pax.Package) ([]freeBSDFile, map[string]string, error) {
	root, err := p.StagingPath()
	if err != nil {
		return nil, nil, err
	}
	var files []freeBSDFile
	checksums := make(map[string]string)
	err = walkEntries(root, func(path string, _ os.DirEntry, info os.FileInfo) error {
		if !info.Mode().IsRegular() && info.Mode()&os.ModeSymlink == 0 {
			return nil
		}
		rel, err := relativeSlash(root, path)
		if err != nil {
			return err
		}
		sum := "-"
		if info.Mode()&os.ModeSymlink == 0 {
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			hash := sha256.New()
			_, copyErr := io.Copy(hash, file)
			closeErr := file.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			sum = hex.EncodeToString(hash.Sum(nil))
		}
		archiveName := "/" + strings.ReplaceAll(rel, "%", "%25")
		files = append(files, freeBSDFile{path: path, name: archiveName, info: info})
		checksums[archiveName] = sum
		return nil
	})
	return files, checksums, err
}

var _ pax.Preparer = FreeBSD{}
var _ pax.OutputNamer = FreeBSD{}
