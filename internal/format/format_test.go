package format

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/meenbeese/pax/internal/pax"
	"github.com/meenbeese/pax/internal/tool"
	rpmutils "github.com/sassoftware/go-rpmutils"
)

func writeTestFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// sourcePackage builds a dir package containing a small tree, with the
// directory contents staged at the package root.
func sourcePackage(t *testing.T) *pax.Package {
	t.Helper()
	src := t.TempDir()
	writeTestFile(t, filepath.Join(src, "usr", "bin", "hello"), "hello world\n")
	writeTestFile(t, filepath.Join(src, "etc", "hello.conf"), "greeting=hello\n")
	if err := os.Symlink("hello", filepath.Join(src, "usr", "bin", "hi")); err != nil {
		t.Fatal(err)
	}

	p := pax.NewPackage(Dir{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Name = "Hello_World"
	p.Version = "1.2.3"
	p.Iteration = "4"
	p.Architecture = "native"
	p.Description = "A test package.\nWith two lines."
	p.URL = "https://example.com/hello"
	p.Maintainer = "Test <test@example.com>"
	p.License = "MIT"
	p.Vendor = "Example"
	p.Scripts["after_install"] = "#!/bin/sh\necho installed\n"
	p.ConfigFiles = []string{"/etc/hello.conf"}
	p.Attrs["chdir"] = src
	if err := p.Input("."); err != nil {
		t.Fatal(err)
	}
	return p
}

func convertTo(t *testing.T, from *pax.Package, to pax.Format) *pax.Package {
	t.Helper()
	pkg, err := pax.Convert(from, to)
	if err != nil {
		t.Fatal(err)
	}
	if preparer, ok := pkg.Format().(pax.Preparer); ok {
		if err := preparer.Prepare(pkg); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(pkg.Cleanup)
	return pkg
}

func TestDirInputOutput(t *testing.T) {
	p := sourcePackage(t)
	out := filepath.Join(t.TempDir(), "tree")
	if err := p.Output(out); err != nil {
		t.Fatal(err)
	}

	if got := readTestFile(t, filepath.Join(out, "usr/bin/hello")); got != "hello world\n" {
		t.Fatalf("hello = %q", got)
	}
	if target, err := os.Readlink(filepath.Join(out, "usr/bin/hi")); err != nil || target != "hello" {
		t.Fatalf("symlink target = %q, %v", target, err)
	}
	if _, err := os.Lstat(filepath.Join(out, ".scripts")); !os.IsNotExist(err) {
		t.Fatalf("directory output unexpectedly contains .scripts: %v", err)
	}
	staged, err := p.StagingPath(".scripts/after_install")
	if err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, staged); !strings.Contains(got, "echo installed") {
		t.Fatalf("script = %q", got)
	}
}

func TestDirSourceDestination(t *testing.T) {
	base := t.TempDir()
	writeTestFile(t, filepath.Join(base, "local", "hello"), "binary\n")

	p := pax.NewPackage(Dir{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Name = "hello"
	p.Version = "1.0"
	p.Attrs["chdir"] = base
	if err := p.Input("local/hello=/usr/bin/hello"); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(t.TempDir(), "tree")
	if err := p.Output(out); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(out, "usr/bin/hello")); got != "binary\n" {
		t.Fatalf("mapped file = %q", got)
	}
}

func TestTarRoundTrip(t *testing.T) {
	p := convertTo(t, sourcePackage(t), Tar{})
	archive := filepath.Join(t.TempDir(), "hello.tar.gz")
	if err := p.Output(archive); err != nil {
		t.Fatal(err)
	}

	file, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	found := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Name == "usr/bin/hello" {
			found = true
		}
	}
	gz.Close()
	file.Close()
	if !found {
		t.Fatal("usr/bin/hello missing from tar")
	}

	read := pax.NewPackage(Tar{}, t.TempDir())
	t.Cleanup(read.Cleanup)
	if err := read.Input(archive); err != nil {
		t.Fatal(err)
	}
	if read.Name != "hello" {
		t.Fatalf("name = %q", read.Name)
	}
	root, err := read.StagingPath()
	if err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(root, "usr/bin/hello")); got != "hello world\n" {
		t.Fatalf("staged file = %q", got)
	}
}

func TestZipRoundTrip(t *testing.T) {
	p := convertTo(t, sourcePackage(t), Zip{})
	archive := filepath.Join(t.TempDir(), "hello.zip")
	if err := p.Output(archive); err != nil {
		t.Fatal(err)
	}

	read := pax.NewPackage(Zip{}, t.TempDir())
	t.Cleanup(read.Cleanup)
	if err := read.Input(archive); err != nil {
		t.Fatal(err)
	}
	if read.Name != "zip" {
		t.Fatalf("name = %q", read.Name)
	}
	root, err := read.StagingPath()
	if err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(root, "usr/bin/hello")); got != "hello world\n" {
		t.Fatalf("staged file = %q", got)
	}
	if target, err := os.Readlink(filepath.Join(root, "usr/bin/hi")); err != nil || target != "hello" {
		t.Fatalf("symlink target = %q, %v", target, err)
	}
}

func TestDebOutput(t *testing.T) {
	p := convertTo(t, sourcePackage(t), Deb{})
	if p.Name != "hello-world" {
		t.Fatalf("name = %q", p.Name)
	}
	if want := debArchitecture("native"); p.Architecture != want {
		t.Fatalf("architecture = %q, want %q", p.Architecture, want)
	}
	if name := (&Deb{}).OutputName(p, ""); !strings.HasPrefix(name, "hello-world_1.2.3-4_") || !strings.HasSuffix(name, ".deb") {
		t.Fatalf("output name = %q", name)
	}

	out := filepath.Join(t.TempDir(), "hello.deb")
	if err := p.Output(out); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := readAr(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := archive.get("control.tar.gz"); !ok {
		t.Fatalf("control.tar.gz missing: %v", archive.order)
	}
	dataName, dataTar, ok := archive.get("data.tar.gz")
	if !ok {
		t.Fatalf("data.tar.gz missing: %v", archive.order)
	}
	_ = dataName
	reader, err := compressionReader("gzip", bytes.NewReader(dataTar))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(reader)
	files := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag == tar.TypeReg {
			body, _ := io.ReadAll(tr)
			files[hdr.Name] = string(body)
		}
	}
	if files["usr/bin/hello"] != "hello world\n" {
		t.Fatalf("data files = %v", files)
	}
	if !strings.Contains(filesText(files, "changelog"), "Package created with PAX") {
		t.Fatalf("changelog missing: %v", files)
	}

	control := readControl(t, archive)
	if control["Package"] != "hello-world" {
		t.Fatalf("control package = %q", control["Package"])
	}
	if control["Version"] != "1.2.3-4" {
		t.Fatalf("control version = %q", control["Version"])
	}
	if control["Provides"] != "" && !strings.Contains(control["Provides"], "hello-world") {
		t.Fatalf("provides = %q", control["Provides"])
	}
	if control["Depends"] != "" {
		t.Fatalf("unexpected depends %q", control["Depends"])
	}
}

func filesText(files map[string]string, fragment string) string {
	for name, body := range files {
		if !strings.Contains(name, fragment) {
			continue
		}
		if strings.HasSuffix(name, ".gz") {
			reader, err := gzip.NewReader(strings.NewReader(body))
			if err == nil {
				data, _ := io.ReadAll(reader)
				reader.Close()
				return string(data)
			}
		}
		return body
	}
	return ""
}

func readControl(t *testing.T, archive *arArchive) controlMap {
	t.Helper()
	_, controlTar, ok := archive.get("control.tar")
	if !ok {
		t.Fatal("control.tar missing")
	}
	name, _, _ := archive.get("control.tar")
	reader, err := compressionReader(compressionFromPath(name), bytes.NewReader(controlTar))
	if err != nil {
		t.Fatal(err)
	}
	files, err := readTarFiles(reader)
	if err != nil {
		t.Fatal(err)
	}
	control, err := parseControl(files["control"])
	if err != nil {
		t.Fatal(err)
	}
	return control
}

func TestDebCompressions(t *testing.T) {
	for _, compression := range []string{"gz", "bzip2", "xz", "zst", "none"} {
		t.Run(compression, func(t *testing.T) {
			p := convertTo(t, sourcePackage(t), Deb{})
			p.Attrs["deb_compression"] = compression

			out := filepath.Join(t.TempDir(), "hello.deb")
			if err := p.Output(out); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			archive, err := readAr(data)
			if err != nil {
				t.Fatal(err)
			}
			expected := "data" + tarExtension(normalizeCompressionNameForTest(compression))
			if _, _, ok := archive.get(expected); !ok {
				t.Fatalf("missing %s, have %v", expected, archive.order)
			}

			read := pax.NewPackage(Deb{}, t.TempDir())
			t.Cleanup(read.Cleanup)
			if err := read.Input(out); err != nil {
				t.Fatal(err)
			}
			if read.Name != "hello-world" || read.Version != "1.2.3" || read.Iteration != "4" {
				t.Fatalf("metadata = %s %s %s", read.Name, read.Version, read.Iteration)
			}
			root, err := read.StagingPath()
			if err != nil {
				t.Fatal(err)
			}
			if got := readTestFile(t, filepath.Join(root, "usr/bin/hello")); got != "hello world\n" {
				t.Fatalf("staged file = %q", got)
			}
		})
	}
}

func normalizeCompressionNameForTest(value string) string {
	switch value {
	case "gz":
		return "gzip"
	case "zst":
		return "zstd"
	default:
		return value
	}
}

func TestDebConffilesAndScripts(t *testing.T) {
	p := convertTo(t, sourcePackage(t), Deb{})
	out := filepath.Join(t.TempDir(), "hello.deb")
	if err := p.Output(out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := readAr(data)
	if err != nil {
		t.Fatal(err)
	}
	name, controlTar, _ := archive.get("control.tar")
	reader, err := compressionReader(compressionFromPath(name), bytes.NewReader(controlTar))
	if err != nil {
		t.Fatal(err)
	}
	files, err := readTarFiles(reader)
	if err != nil {
		t.Fatal(err)
	}
	conffiles := string(files["conffiles"])
	if !strings.Contains(conffiles, "/etc/hello.conf") {
		t.Fatalf("conffiles = %q", conffiles)
	}
	if !strings.Contains(string(files["postinst"]), "echo installed") {
		t.Fatalf("postinst = %q", files["postinst"])
	}
}

func TestRPMOutput(t *testing.T) {
	p := convertTo(t, sourcePackage(t), RPM{})
	if p.Architecture != "aarch64" && p.Architecture != "x86_64" && p.Architecture != "noarch" {
		t.Fatalf("unexpected architecture %q", p.Architecture)
	}
	if name := (&RPM{}).OutputName(p, ""); !strings.HasSuffix(name, ".rpm") || !strings.Contains(name, "-4.") {
		t.Fatalf("output name = %q", name)
	}

	out := filepath.Join(t.TempDir(), "hello.rpm")
	if err := p.Output(out); err != nil {
		t.Fatal(err)
	}

	file, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	rpm, err := rpmutils.ReadRpm(file)
	if err != nil {
		file.Close()
		t.Fatal(err)
	}
	nevra, err := rpm.Header.GetNEVRA()
	if err != nil {
		file.Close()
		t.Fatal(err)
	}
	if nevra.Name != "Hello_World" || nevra.Version != "1.2.3" || nevra.Release != "4" {
		t.Fatalf("nevra = %+v", nevra)
	}
	if nevra.Arch != p.Architecture {
		t.Fatalf("arch = %q, want %q", nevra.Arch, p.Architecture)
	}
	if value, err := rpm.Header.GetString(rpmutils.LICENSE); err != nil || value != "MIT" {
		t.Fatalf("license = %q, %v", value, err)
	}
	if value, err := rpm.Header.GetString(rpmutils.PREIN); err == nil && value != "" {
		t.Fatalf("unexpected prein %q", value)
	}
	if value, err := rpm.Header.GetString(rpmutils.POSTIN); err != nil || !strings.Contains(value, "echo installed") {
		t.Fatalf("postin = %q, %v", value, err)
	}

	files, err := rpm.Header.GetFiles()
	if err != nil {
		file.Close()
		t.Fatal(err)
	}
	var config bool
	for _, entry := range files {
		if entry.Name() == "/etc/hello.conf" && entry.Flags()&rpmutils.RPMFILE_CONFIG != 0 && entry.Flags()&rpmutils.RPMFILE_NOREPLACE != 0 {
			config = true
		}
		if entry.Name() == "/usr" || entry.Name() == "/usr/bin" {
			t.Fatalf("ordinary parent directory unexpectedly owned: %s", entry.Name())
		}
	}
	if !config {
		t.Fatalf("config file not flagged: %+v", files)
	}

	dest := t.TempDir()
	if err := rpm.ExpandPayload(dest); err != nil {
		file.Close()
		t.Fatal(err)
	}
	file.Close()
	if got := readTestFile(t, filepath.Join(dest, "usr/bin/hello")); got != "hello world\n" {
		t.Fatalf("payload file = %q", got)
	}
	if target, err := os.Readlink(filepath.Join(dest, "usr/bin/hi")); err != nil || target != "hello" {
		t.Fatalf("payload symlink = %q, %v", target, err)
	}
	if runtime.GOOS == "linux" {
		if value, err := rpm.Header.GetString(rpmutils.OS); err != nil || value != "linux" {
			t.Fatalf("os = %q, %v", value, err)
		}
	}
}

func TestRPMCompatibilityBackend(t *testing.T) {
	tests := []struct {
		name        string
		compression string
		defines     []string
		wantPayload string
		outputDir   string
	}{
		{name: "bzip2", compression: "bzip2", wantPayload: "_binary_payload w9.bzdio"},
		{name: "rpmbuild define", compression: "gzip", defines: []string{"_custom_macro enabled"}, wantPayload: "_binary_payload w9.gzdio"},
		{name: "custom rpmdir", compression: "gzip", defines: []string{"_custom_macro enabled"}, wantPayload: "_binary_payload w9.gzdio", outputDir: filepath.Join(t.TempDir(), "custom-rpms")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			p := convertTo(t, sourcePackage(t), RPM{})
			p.Attrs["rpm_compression"] = test.compression
			defines := append([]string(nil), test.defines...)
			if test.outputDir != "" {
				defines = append(defines, "_rpmdir "+test.outputDir)
			}
			p.Attrs["rpm_rpmbuild_define"] = defines
			var outputDir string
			runner := &formatCommandRunner{
				run: func(name string, args []string) error {
					if name != "rpmbuild" {
						return fmt.Errorf("unexpected command %q", name)
					}
					var specPath string
					for i, arg := range args {
						if arg == "--define" && i+1 < len(args) {
							define := args[i+1]
							if strings.HasPrefix(define, "_rpmdir ") {
								outputDir = strings.TrimPrefix(define, "_rpmdir ")
							}
						}
					}
					if len(args) == 0 {
						t.Fatal("rpmbuild did not receive arguments")
					}
					specPath = args[len(args)-1]
					spec := readTestFile(t, specPath)
					if !strings.Contains(spec, "%files") || !strings.Contains(spec, "cp -a") {
						t.Fatalf("compatibility spec is incomplete:\n%s", spec)
					}
					if !containsString(args, test.wantPayload) {
						t.Fatalf("rpmbuild args missing payload definition %q: %v", test.wantPayload, args)
					}
					for _, define := range defines {
						if !containsString(args, define) {
							t.Fatalf("rpmbuild args missing custom define %q: %v", define, args)
						}
					}
					archDir := filepath.Join(outputDir, p.Architecture)
					if err := os.MkdirAll(archDir, 0755); err != nil {
						return err
					}
					return os.WriteFile(filepath.Join(archDir, "compat.rpm"), []byte("compat rpm"), 0644)
				},
				output: func(name string, args []string) (string, error) {
					if name == "rpmbuild" && test.outputDir != "" && containsString(args, "%{_rpmdir}") {
						return test.outputDir, nil
					}
					return "", nil
				},
			}
			p.Runner = runner
			out := filepath.Join(t.TempDir(), "compat.rpm")
			if err := p.Output(out); err != nil {
				t.Fatal(err)
			}
			if got := readTestFile(t, out); got != "compat rpm" {
				t.Fatalf("copied output = %q", got)
			}
		})
	}
}

func TestRPMNativeSigning(t *testing.T) {
	p := convertTo(t, sourcePackage(t), RPM{})
	p.Attrs["rpm_sign"] = true
	runner := &formatCommandRunner{
		run: func(name string, args []string) error {
			if name != "gpg" {
				return fmt.Errorf("unexpected command %q", name)
			}
			for i, arg := range args {
				if arg == "--output" && i+1 < len(args) {
					return os.WriteFile(args[i+1], []byte("test signature"), 0600)
				}
			}
			return fmt.Errorf("gpg command has no output path: %v", args)
		},
	}
	p.Runner = runner
	out := filepath.Join(t.TempDir(), "signed.rpm")
	if err := p.Output(out); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 2 || !strings.HasPrefix(runner.calls[0], "gpg ") || !strings.HasPrefix(runner.calls[1], "gpg ") {
		t.Fatalf("native signing commands = %v", runner.calls)
	}
	file, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rpmutils.ReadRpm(file); err != nil {
		file.Close()
		t.Fatalf("signed RPM is invalid: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRPMInputRoundTrip(t *testing.T) {
	p := convertTo(t, sourcePackage(t), RPM{})
	p.Dependencies = []string{"bash >= 4.0", "coreutils"}
	p.Provides = []string{"hello-api = 1"}
	p.Conflicts = []string{"oldhello < 1.0"}
	p.Replaces = []string{"hello-old <= 0.9"}
	p.Attrs["rpm_dist"] = "el9"

	out := filepath.Join(t.TempDir(), "hello.rpm")
	if err := p.Output(out); err != nil {
		t.Fatal(err)
	}

	read := pax.NewPackage(RPM{}, t.TempDir())
	t.Cleanup(read.Cleanup)
	if err := read.Input(out); err != nil {
		t.Fatal(err)
	}
	if read.Name != "Hello_World" || read.Version != "1.2.3" || read.Iteration != "4.el9" {
		t.Fatalf("metadata = %s %s %s", read.Name, read.Version, read.Iteration)
	}
	if !containsPrefix(read.Dependencies, "bash") || !containsPrefix(read.Dependencies, "coreutils") {
		t.Fatalf("dependencies = %v", read.Dependencies)
	}
	if !containsPrefix(read.Provides, "hello-api") {
		t.Fatalf("provides = %v", read.Provides)
	}
	if !containsPrefix(read.Conflicts, "oldhello") {
		t.Fatalf("conflicts = %v", read.Conflicts)
	}
	if !containsPrefix(read.ConfigFiles, "/etc/hello.conf") {
		t.Fatalf("config files = %v", read.ConfigFiles)
	}
	if !strings.Contains(read.Scripts["after_install"], "echo installed") {
		t.Fatalf("after_install = %q", read.Scripts["after_install"])
	}
	root, err := read.StagingPath()
	if err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(root, "usr/bin/hello")); got != "hello world\n" {
		t.Fatalf("staged file = %q", got)
	}
}

func TestRPMDirectories(t *testing.T) {
	t.Run("explicit", func(t *testing.T) {
		p := convertTo(t, sourcePackage(t), RPM{})
		p.Directories = []string{"/var/lib/hello"}
		out := filepath.Join(t.TempDir(), "dirs.rpm")
		if err := p.Output(out); err != nil {
			t.Fatal(err)
		}
		names := rpmFileNames(t, out)
		if !names["/var/lib/hello"] {
			t.Fatalf("explicit directory missing: %v", names)
		}
		if names["/usr"] || names["/usr/bin"] {
			t.Fatalf("ordinary directories owned: %v", names)
		}
	})

	t.Run("auto-add", func(t *testing.T) {
		p := convertTo(t, sourcePackage(t), RPM{})
		p.Attrs["rpm_auto_add_directories"] = true
		p.Attrs["auto_add_exclude_directories"] = []string{"/usr/bin"}
		out := filepath.Join(t.TempDir(), "dirs.rpm")
		if err := p.Output(out); err != nil {
			t.Fatal(err)
		}
		names := rpmFileNames(t, out)
		if names["/usr"] {
			t.Fatalf("filesystem directory unexpectedly owned: %v", names)
		}
		if names["/usr/bin"] {
			t.Fatalf("excluded directory owned: %v", names)
		}
		if names["/etc"] {
			t.Fatalf("filesystem directory unexpectedly owned: %v", names)
		}
	})
}

func rpmFileNames(t *testing.T, path string) map[string]bool {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rpm, err := rpmutils.ReadRpm(file)
	if err != nil {
		t.Fatal(err)
	}
	files, err := rpm.Header.GetFiles()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, entry := range files {
		names[entry.Name()] = true
	}
	return names
}

func TestRPMTriggers(t *testing.T) {
	dir := t.TempDir()
	installTrigger := filepath.Join(dir, "install.sh")
	removeTrigger := filepath.Join(dir, "remove.sh")
	writeTestFile(t, installTrigger, "#!/bin/sh\necho installed-trigger\n")
	writeTestFile(t, removeTrigger, "#!/bin/bash\necho removed-trigger\n")

	p := convertTo(t, sourcePackage(t), RPM{})
	p.Attrs["rpm_trigger_after_install"] = []string{"[bash]hello-api >= 1: " + installTrigger}
	p.Attrs["rpm_trigger_before_uninstall"] = []string{"hello-old: " + removeTrigger}

	out := filepath.Join(t.TempDir(), "triggers.rpm")
	if err := p.Output(out); err != nil {
		t.Fatal(err)
	}

	scripts, flags, indexes, programs := readRPMTriggers(t, out)
	if len(scripts) != 2 || !strings.Contains(scripts[0], "installed-trigger") || !strings.Contains(scripts[1], "removed-trigger") {
		t.Fatalf("trigger scripts = %v", scripts)
	}
	if len(flags) != 2 || flags[0]&rpmutils.RPMSENSE_TRIGGERIN == 0 || flags[1]&rpmutils.RPMSENSE_TRIGGERUN == 0 {
		t.Fatalf("trigger flags = %v", flags)
	}
	if len(indexes) != 2 || indexes[0] != 0 || indexes[1] != 1 {
		t.Fatalf("trigger indexes = %v", indexes)
	}
	if len(programs) != 2 || programs[0] != "bash" || programs[1] != "/bin/sh" {
		t.Fatalf("trigger programs = %v", programs)
	}

	read := pax.NewPackage(RPM{}, t.TempDir())
	t.Cleanup(read.Cleanup)
	if err := read.Input(out); err != nil {
		t.Fatal(err)
	}
	values := read.Attrs.Strings("rpm_trigger_after_install")
	if len(values) != 1 || !strings.Contains(values[0], "hello-api >= 1") {
		t.Fatalf("after-install triggers = %v", values)
	}
	values = read.Attrs.Strings("rpm_trigger_before_uninstall")
	if len(values) != 1 || !strings.Contains(values[0], "hello-old") {
		t.Fatalf("before-uninstall triggers = %v", values)
	}
}

func readRPMTriggers(t *testing.T, path string) (scripts []string, flags, indexes []uint32, programs []string) {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rpm, err := rpmutils.ReadRpm(file)
	if err != nil {
		t.Fatal(err)
	}
	scripts, _ = rpm.Header.GetStrings(1065)
	flags, _ = rpm.Header.GetUint32s(1068)
	indexes, _ = rpm.Header.GetUint32s(1069)
	programs, _ = rpm.Header.GetStrings(1092)
	return scripts, flags, indexes, programs
}

func containsPrefix(values []string, prefix string) bool {
	for _, value := range values {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

func TestDebConvertedFromFixesDependencies(t *testing.T) {
	from := pax.NewPackage(Dir{}, t.TempDir())
	t.Cleanup(from.Cleanup)
	from.Name = "deps"
	from.Version = "1.0"
	from.Dependencies = []string{"foo_bar >= 1.0", "/bin/sh", "baz != 2.0", "qux ~> 3.0"}
	from.Provides = []string{"Foo_Bar = 1.0"}

	p := convertTo(t, from, Deb{})
	if !containsPrefix(p.Dependencies, "foo-bar") {
		t.Fatalf("dependencies = %v", p.Dependencies)
	}
	for _, dep := range p.Dependencies {
		if strings.Contains(dep, "/bin/sh") {
			t.Fatalf("path dependency kept: %v", p.Dependencies)
		}
	}
	if !containsPrefix(p.Provides, "foo-bar") {
		t.Fatalf("provides = %v", p.Provides)
	}
}

func TestSourceDateEpoch(t *testing.T) {
	p := sourcePackage(t)
	p.Attrs["source_date_epoch_default"] = "1700000000"
	pkg := convertTo(t, p, Tar{})
	out := filepath.Join(t.TempDir(), "epoch.tar")
	if err := pkg.Output(out); err != nil {
		t.Fatal(err)
	}

	file, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	tr := tar.NewReader(file)
	hdr, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	expected := time.Unix(1700000000, 0)
	if !hdr.ModTime.Equal(expected) {
		t.Fatalf("mtime = %v, want %v", hdr.ModTime, expected)
	}
}

func TestEmptyOutput(t *testing.T) {
	p := pax.NewPackage(Empty{}, t.TempDir())
	if err := (Empty{}).Prepare(p); err != nil {
		t.Fatal(err)
	}
	if p.Architecture != "all" {
		t.Fatalf("architecture = %q, want all", p.Architecture)
	}
	if name := (Empty{}).OutputName(p, ""); name != "" {
		t.Fatalf("output name = %q, want empty", name)
	}
	if err := p.Output(""); err != nil {
		t.Fatal(err)
	}
}

func TestShOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("generated installer is a POSIX shell script")
	}
	p := convertTo(t, sourcePackage(t), Sh{})
	p.Scripts["before_install"] = "echo before > \"$INSTALL_ROOT/before-install-ran\""
	p.Scripts["after_install"] = "#!/bin/sh\necho after > \"$INSTALL_ROOT/after-install-ran\"\n"
	out := filepath.Join(t.TempDir(), "hello.sh")
	if err := p.Output(out); err != nil {
		t.Fatal(err)
	}
	if mode, err := os.Stat(out); err != nil || mode.Mode().Perm()&0111 == 0 {
		t.Fatalf("installer is not executable: mode=%v err=%v", mode, err)
	}
	contents, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contents[:min(len(contents), 4096)]), "__METADATA__\n") ||
		!strings.Contains(string(contents[:min(len(contents), 4096)]), "__ARCHIVE__\n") {
		t.Fatal("installer segment markers missing")
	}
	installRoot := filepath.Join(t.TempDir(), "install")
	cmd := exec.Command(out, "-i", installRoot)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run installer: %v\n%s", err, output)
	}
	if got := readTestFile(t, filepath.Join(installRoot, "usr/bin/hello")); got != "hello world\n" {
		t.Fatalf("installed payload = %q", got)
	}
	for _, name := range []string{"before-install-ran", "after-install-ran"} {
		if _, err := os.Stat(filepath.Join(installRoot, name)); err != nil {
			t.Fatalf("%s script did not run: %v", name, err)
		}
	}
}

func TestPleaseRunInput(t *testing.T) {
	p := pax.NewPackage(PleaseRun{}, t.TempDir())
	p.Attrs["chdir"] = "/srv/example"
	p.Attrs["pleaserun_user"] = "service-user"
	p.Attrs["prefix"] = "/opt/services/demo"
	if err := (PleaseRun{}).InputAll(p, []string{"/usr/bin/demo", "--config", "/etc/demo.conf"}); err != nil {
		t.Fatal(err)
	}
	systemdPath, err := p.StagingPath("opt", "services", "demo", "systemd", "default", "files", "etc", "systemd", "system", "demo.service")
	if err != nil {
		t.Fatal(err)
	}
	service := readTestFile(t, systemdPath)
	for _, expected := range []string{"ExecStart=/usr/bin/demo --config /etc/demo.conf", "WorkingDirectory=/srv/example", "User=service-user"} {
		if !strings.Contains(service, expected) {
			t.Fatalf("systemd service missing %q:\n%s", expected, service)
		}
	}
	if !strings.Contains(p.Scripts["after_install"], `source='/opt/services/demo'`) ||
		!strings.Contains(p.Scripts["after_install"], `"$source/install.sh"`) {
		t.Fatalf("after-install script = %q", p.Scripts["after_install"])
	}
}

func TestPuppetOutput(t *testing.T) {
	p := convertTo(t, sourcePackage(t), Puppet{})
	out := filepath.Join(t.TempDir(), "hello-world")
	if err := p.Output(out); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(out, "files", "usr", "bin", "hello")); got != "hello world\n" {
		t.Fatalf("puppet module payload = %q", got)
	}
	manifest := readTestFile(t, filepath.Join(out, "manifests", "package.pp"))
	if !strings.Contains(manifest, `class Hello_World::package`) ||
		!strings.Contains(manifest, `"/usr/bin/hello"`) ||
		!strings.Contains(manifest, "puppet:///modules/Hello_World/usr/bin/hello") {
		t.Fatalf("puppet manifest missing package file resource:\n%s", manifest)
	}
	remove := readTestFile(t, filepath.Join(out, "manifests", "package", "remove.pp"))
	if !strings.Contains(remove, `ensure => absent`) {
		t.Fatalf("remove manifest missing file removal:\n%s", remove)
	}
}

type sourceTestRunner struct{}

func (sourceTestRunner) LookPath(name string) (string, error) {
	return name, nil
}

func (sourceTestRunner) Run(context.Context, string, ...string) error {
	return nil
}

func (sourceTestRunner) RunInput(context.Context, string, string, ...string) error {
	return nil
}

func (sourceTestRunner) Output(context.Context, string, ...string) (string, error) {
	return "", nil
}

type formatCommandRunner struct {
	calls  []string
	run    func(string, []string) error
	output func(string, []string) (string, error)
}

func (r *formatCommandRunner) LookPath(name string) (string, error) { return name, nil }

func (r *formatCommandRunner) Run(_ context.Context, name string, args ...string) error {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if r.run != nil {
		return r.run(name, args)
	}
	return nil
}

func (r *formatCommandRunner) RunInput(_ context.Context, _ string, name string, args ...string) error {
	return r.Run(context.Background(), name, args...)
}

func (r *formatCommandRunner) Output(_ context.Context, name string, args ...string) (string, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if r.output != nil {
		return r.output(name, args)
	}
	return "", nil
}

func (r *formatCommandRunner) RunDir(_ context.Context, dir, name string, args ...string) error {
	r.calls = append(r.calls, "("+dir+") "+name+" "+strings.Join(args, " "))
	if r.run != nil {
		return r.run(name, args)
	}
	return nil
}

func TestSnapRoundTripWithCommandRunner(t *testing.T) {
	runner := &formatCommandRunner{
		run: func(name string, args []string) error {
			switch name {
			case "mksquashfs":
				return os.WriteFile(args[1], []byte("snap image"), 0644)
			case "unsquashfs":
				root := args[2]
				writeTestFile(t, filepath.Join(root, "meta", "snap.yaml"), `name: demo
version: "1.2"
summary: Demo
description: A snap
architectures: [all]
confinement: strict
grade: stable
apps:
  demo:
    command: bin/demo
`)
				return nil
			}
			return nil
		},
	}
	p := pax.NewPackage(Snap{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Runner = runner
	p.Name = "demo"
	p.Version = "1.2"
	p.Architecture = "all"
	p.Description = "Demo\nA snap"
	p.Attrs["snap_confinement"] = "strict"
	p.Attrs["snap_grade"] = "stable"
	p.Attrs["snap_apps"] = map[string]any{"demo": map[string]any{"command": "bin/demo"}}
	if got := (Snap{}).OutputName(p, ""); got != "demo_1.2_all.snap" {
		t.Fatalf("Snap output name = %q", got)
	}
	target := filepath.Join(t.TempDir(), "demo.snap")
	if err := p.Output(target); err != nil {
		t.Fatal(err)
	}
	data := readTestFile(t, filepath.Join(p.StagingRoot(), "meta", "snap.yaml"))
	if !strings.Contains(data, "name: demo") || !strings.Contains(data, "confinement: strict") {
		t.Fatalf("snap metadata = %q", data)
	}
	if err := p.Input("input.snap"); err != nil {
		t.Fatal(err)
	}
	if p.Name != "demo" || p.Version != "1.2" || p.Description != "Demo\nA snap" || p.Architecture != "all" {
		t.Fatalf("snap metadata round trip = %#v", p.Meta)
	}
	apps, ok := p.Attrs["snap_apps"].(map[string]any)
	if !ok || apps["demo"] == nil {
		t.Fatalf("snap apps = %#v", p.Attrs["snap_apps"])
	}
}

func TestSolarisOutputUsesNativeTools(t *testing.T) {
	runner := &formatCommandRunner{
		output: func(name string, _ []string) (string, error) {
			if name == "pkgproto" {
				return "f none usr/bin/demo 0755 root root\n", nil
			}
			return "", nil
		},
		run: func(name string, args []string) error {
			if name == "pkgtrans" {
				return os.WriteFile(args[2], []byte("solaris package"), 0644)
			}
			return nil
		},
	}
	p := pax.NewPackage(Solaris{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Runner = runner
	p.Name, p.Version, p.Iteration, p.Epoch, p.Architecture = "demo", "1.2", "3", "4", "all"
	p.Description = "Demo package\nMore details"
	p.Maintainer = "Demo <demo@example.com>"
	if got := (Solaris{}).OutputName(p, ""); got != "demo_4:1.2-3_all.solaris" {
		t.Fatalf("Solaris output name = %q", got)
	}
	target := filepath.Join(t.TempDir(), "demo.solaris")
	if err := p.Output(target); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readTestFile(t, filepath.Join(p.StagingRoot(), "pkginfo")), "VERSION=1.2-3") {
		t.Fatal("Solaris pkginfo did not include version/iteration")
	}
	prototype := readTestFile(t, filepath.Join(p.BuildRoot(), "Prototype"))
	if !strings.Contains(prototype, "f none usr/bin/demo 0755 root root") {
		t.Fatalf("Solaris prototype = %q", prototype)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("Solaris output not created: %v", err)
	}
}

func TestP5POutputUsesIPSUtilities(t *testing.T) {
	runner := &formatCommandRunner{
		output: func(name string, _ []string) (string, error) {
			switch name {
			case "pkgsend":
				return "file path=usr/bin/demo mode=0555 owner=root group=bin\n", nil
			case "pkgmogrify":
				return "mogrified manifest\n", nil
			case "pkgdepend":
				return "dependency manifest\n", nil
			}
			return "", nil
		},
		run: func(name string, args []string) error {
			switch name {
			case "pkgdepend":
				return os.WriteFile(args[2]+".res", []byte("resolved manifest\n"), 0644)
			case "pkgrecv":
				for i, arg := range args {
					if arg == "-d" && i+1 < len(args) {
						return os.WriteFile(args[i+1], []byte("p5p archive"), 0644)
					}
				}
			}
			return nil
		},
	}
	p := pax.NewPackage(P5P{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Runner = runner
	p.Name, p.Version, p.Architecture = "demo", "1.2", "all"
	p.Description = "Demo package"
	if err := (P5P{}).Prepare(p); err != nil {
		t.Fatal(err)
	}
	metadata := p5pMetadata(p)
	if !strings.Contains(metadata, `pkg.fmri value="demo@1.2"`) ||
		!strings.Contains(metadata, "variant.arch value=i386 value=sparc") {
		t.Fatalf("P5P metadata = %q", metadata)
	}
	p.Attrs["p5p_lint"] = false
	p.Attrs["p5p_validate"] = false
	target := filepath.Join(t.TempDir(), "demo.p5p")
	if err := p.Output(target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("P5P output not created: %v", err)
	}
	if !strings.Contains(strings.Join(runner.calls, "\n"), "pkgdepend generate -md") {
		t.Fatalf("pkgdepend generation missing: %v", runner.calls)
	}
}

func TestPkginOutputCreatesPackageFromSortedPacklist(t *testing.T) {
	runner := &formatCommandRunner{
		output: func(name string, _ []string) (string, error) {
			if name == "pkg_info" {
				return "MACHINE_ARCH=x86_64\nOPSYS=NetBSD\nOS_VERSION=10.0\nPKGTOOLS_VERSION=20240101\n", nil
			}
			return "", nil
		},
		run: func(name string, args []string) error {
			if name == "pkg_create" {
				for i, arg := range args {
					if arg == "-U" && i+1 < len(args) {
						return os.WriteFile(args[i+1], []byte("pkgin archive"), 0644)
					}
				}
			}
			return nil
		},
	}
	p := pax.NewPackage(Pkgin{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Runner = runner
	p.Name, p.Version, p.Architecture = "demo", "1.2", "x86_64"
	p.Description = "Demo package"
	if got := (Pkgin{}).OutputName(p, ""); got != "demo-1.2-1.tgz" {
		t.Fatalf("pkgin output name = %q", got)
	}
	stage, err := p.StagingPath()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(stage, "usr", "bin", "z"), "z")
	writeTestFile(t, filepath.Join(stage, "usr", "bin", "a"), "a")
	target := filepath.Join(t.TempDir(), "demo-1.2-1.tgz")
	if err := p.Output(target); err != nil {
		t.Fatal(err)
	}
	packlist := readTestFile(t, filepath.Join(p.BuildRoot(), "packlist"))
	if packlist != "./usr/bin/a\n./usr/bin/z\n" {
		t.Fatalf("pkgin packlist = %q", packlist)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("pkgin output not created: %v", err)
	}
}

func TestSourceFormatRegistry(t *testing.T) {
	registry := Registry()
	for _, name := range []string{"gem", "python", "npm", "cpan", "pear", "virtualenv", "sh", "empty", "pleaserun", "puppet", "solaris", "p5p", "snap", "pkgin", "apk", "pacman", "freebsd", "osxpkg"} {
		if _, ok := registry.Get(name); !ok {
			t.Fatalf("missing source format %q", name)
		}
	}
}

func TestPythonWheelInput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo-1.2.0-py3-none-any.whl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(file)
	metadata, err := zw.Create("demo-1.2.0.dist-info/METADATA")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = metadata.Write([]byte("Metadata-Version: 2.1\nName: Demo\nVersion: 1.2.0\nSummary: Demo package\nRequires-Dist: requests>=2.0\nRequires-Dist: urllib3\n"))
	wheel, err := zw.Create("demo-1.2.0.dist-info/WHEEL")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = wheel.Write([]byte("Wheel-Version: 1.0\nRoot-Is-Purelib: true\n"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	p := pax.NewPackage(Python{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Runner = sourceTestRunner{}
	if err := p.Input(path); err != nil {
		t.Fatal(err)
	}
	if p.Name != "python-demo" || p.Version != "1.2.0" {
		t.Fatalf("python metadata = %s %s", p.Name, p.Version)
	}
	if p.Architecture != "all" {
		t.Fatalf("architecture = %q", p.Architecture)
	}
	if !containsPrefix(p.Dependencies, "python-requests >= 2.0") {
		t.Fatalf("dependencies = %v", p.Dependencies)
	}
}

func TestCPANLocalMetadataInput(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "META.json"), `{
		"name": "Example::Module",
		"abstract": "Example Perl module",
		"version": "2.3",
		"license": ["perl_5"],
		"author": ["Example Author"],
		"distribution": "Example-Module-2.3"
	}`)
	writeTestFile(t, filepath.Join(dir, "Makefile.PL"), "use ExtUtils::MakeMaker;\n")

	var stage string
	p := pax.NewPackage(CPAN{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Runner = &formatCommandRunner{
		run: func(name string, args []string) error {
			if name != "env" || len(args) < 3 || args[1] != "make" {
				return nil
			}
			for _, arg := range args[2:] {
				if strings.HasPrefix(arg, "DESTDIR=") {
					stage = strings.TrimPrefix(arg, "DESTDIR=")
					payload := filepath.Join(stage, "usr", "local", "lib", "perl5", "Example", "Module.pm")
					writeTestFile(t, payload, "package Example::Module;\n")
					writeTestFile(t, filepath.Join(stage, "usr", "local", "lib", "perl5", "auto", ".packlist"), "generated")
					writeTestFile(t, filepath.Join(stage, "usr", "local", "lib", "perl5", "perllocal.pod"), "generated")
					writeTestFile(t, filepath.Join(stage, "usr", "local", "lib", "perl5", "Example", "Module.so"), "native")
				}
			}
			return nil
		},
	}
	if err := p.Input(dir); err != nil {
		t.Fatal(err)
	}
	if p.Name != "perl-Example-Module" || p.Version != "2.3" {
		t.Fatalf("cpan metadata = %s %s", p.Name, p.Version)
	}
	if p.Description != "Example Perl module" || p.License != "perl_5" {
		t.Fatalf("cpan metadata = %q %q", p.Description, p.License)
	}
	if p.Architecture != "native" {
		t.Fatalf("architecture = %q, want native for staged shared objects", p.Architecture)
	}
	if stage == "" {
		t.Fatal("CPAN install did not receive a staging directory")
	}
	if _, err := os.Stat(filepath.Join(stage, "usr", "local", "lib", "perl5", "Example", "Module.pm")); err != nil {
		t.Fatalf("staged module file missing: %v", err)
	}
	for _, path := range []string{
		filepath.Join(stage, "usr", "local", "lib", "perl5", "auto", ".packlist"),
		filepath.Join(stage, "usr", "local", "lib", "perl5", "perllocal.pod"),
	} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("generated CPAN artifact was not removed: %s (stat error %v)", path, err)
		}
	}
}

func TestCPANBuildPLDistributionStagesFiles(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "META.json"), `{
		"name": "Example::BuildModule",
		"version": "1.0",
		"distribution": "Example-BuildModule-1.0"
	}`)
	writeTestFile(t, filepath.Join(dir, "Build.PL"), "use Module::Build;\n")

	var stage string
	runner := &formatCommandRunner{
		run: func(name string, args []string) error {
			if name != "perl" || !containsString(args, "install") {
				return nil
			}
			for i, arg := range args {
				if arg == "--destdir" && i+1 < len(args) {
					stage = args[i+1]
					writeTestFile(t, filepath.Join(stage, "usr", "local", "lib", "perl5", "Example", "BuildModule.pm"), "package Example::BuildModule;\n")
				}
			}
			return nil
		},
	}
	p := pax.NewPackage(CPAN{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Runner = runner
	if err := p.Input(dir); err != nil {
		t.Fatal(err)
	}
	if stage == "" {
		t.Fatal("Build.PL install did not receive a staging directory")
	}
	if _, err := os.Stat(filepath.Join(stage, "usr", "local", "lib", "perl5", "Example", "BuildModule.pm")); err != nil {
		t.Fatalf("staged Build.PL module file missing: %v", err)
	}
}

func TestCPANMetaCPANModuleInput(t *testing.T) {
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	tarWriter := tar.NewWriter(compressed)
	files := map[string]string{
		"Remote-Demo-1.2/META.json": `{
			"name": "Remote::Demo",
			"abstract": "Remote Perl module",
			"version": "1.2",
			"license": ["perl_5"],
			"distribution": "Remote-Demo"
		}`,
		"Remote-Demo-1.2/Makefile.PL": "use ExtUtils::MakeMaker;\n",
	}
	for name, contents := range files {
		header := &tar.Header{Name: name, Mode: 0644, Size: int64(len(contents))}
		if err := tarWriter.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := tarWriter.Write([]byte(contents)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}

	var moduleQuery, releaseQuery []byte
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/module/_search":
			moduleQuery, _ = io.ReadAll(r.Body)
			_ = json.NewEncoder(w).Encode(map[string]any{"hits": map[string]any{"hits": []any{
				map[string]any{"_source": map[string]any{
					"name": "Remote::Demo", "distribution": "Remote-Demo",
					"version": "1.2", "abstract": "Remote Perl module",
				}},
			}}})
		case "/v1/release/_search":
			releaseQuery, _ = io.ReadAll(r.Body)
			_ = json.NewEncoder(w).Encode(map[string]any{"hits": map[string]any{"hits": []any{
				map[string]any{"_source": map[string]any{"download_url": server.URL + "/authors/id/R/RE/REMOTE/Remote-Demo-1.2.tar.gz"}},
			}}})
		case "/authors/id/R/RE/REMOTE/Remote-Demo-1.2.tar.gz":
			_, _ = w.Write(archive.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var stage string
	p := pax.NewPackage(CPAN{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Version = "1.2"
	p.Attrs["cpan_metacpan_api_url"] = server.URL
	p.Runner = &formatCommandRunner{
		run: func(name string, args []string) error {
			if name == "env" && len(args) >= 3 && args[1] == "make" {
				for _, arg := range args[2:] {
					if strings.HasPrefix(arg, "DESTDIR=") {
						stage = strings.TrimPrefix(arg, "DESTDIR=")
						writeTestFile(t, filepath.Join(stage, "usr", "local", "lib", "perl5", "Remote", "Demo.pm"), "package Remote::Demo;\n")
					}
				}
			}
			return nil
		},
	}
	if err := p.Input("Remote::Demo"); err != nil {
		t.Fatal(err)
	}
	if p.Name != "perl-Remote-Demo" || p.Version != "1.2" || p.Description != "Remote Perl module" {
		t.Fatalf("CPAN metadata = %q %q %q", p.Name, p.Version, p.Description)
	}
	if !strings.Contains(string(moduleQuery), `"module.name":"Remote::Demo"`) ||
		!strings.Contains(string(moduleQuery), `"module.version":"1.2"`) {
		t.Fatalf("unexpected MetaCPAN module query: %s", moduleQuery)
	}
	if !strings.Contains(string(releaseQuery), `"name":"Remote-Demo-1.2"`) {
		t.Fatalf("unexpected MetaCPAN release query: %s", releaseQuery)
	}
	if stage == "" {
		t.Fatal("downloaded CPAN distribution was not installed into staging")
	}
	if _, err := os.Stat(filepath.Join(stage, "usr", "local", "lib", "perl5", "Remote", "Demo.pm")); err != nil {
		t.Fatalf("staged MetaCPAN module file missing: %v", err)
	}
}

type virtualenvTestRunner struct {
	calls []struct {
		name string
		args []string
	}
}

func (r *virtualenvTestRunner) LookPath(name string) (string, error) {
	return name, nil
}

func (r *virtualenvTestRunner) Run(_ context.Context, name string, args ...string) error {
	r.calls = append(r.calls, struct {
		name string
		args []string
	}{name: name, args: append([]string(nil), args...)})
	if name == "virtualenv" {
		root := args[len(args)-1]
		for path, contents := range map[string]string{
			filepath.Join(root, "bin", "activate"):                                "VIRTUAL_ENV=/temporary/build/path\nexport VIRTUAL_ENV\n",
			filepath.Join(root, "lib", "python3.12", "site-packages", "demo.pyc"): "bytecode",
		} {
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *virtualenvTestRunner) RunInput(context.Context, string, string, ...string) error {
	return nil
}

func (r *virtualenvTestRunner) Output(_ context.Context, name string, args ...string) (string, error) {
	r.calls = append(r.calls, struct {
		name string
		args []string
	}{name: name, args: append([]string(nil), args...)})
	return "demo==2.1.0\n", nil
}

func TestVirtualenvInput(t *testing.T) {
	p := pax.NewPackage(Virtualenv{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	runner := &virtualenvTestRunner{}
	p.Runner = runner
	p.Attrs["prefix"] = "/opt/demo"
	p.Attrs["virtualenv_system_site_packages"] = true
	p.Attrs["virtualenv_pypi"] = "https://packages.example/simple"
	p.Attrs["virtualenv_pypi_extra_index_urls"] = []string{"https://extra.example/simple"}
	p.Attrs["virtualenv_find_links_urls"] = []string{"/wheels"}

	if err := p.Input("demo==2.1.0"); err != nil {
		t.Fatal(err)
	}
	if p.Name != "virtualenv-demo" || p.Version != "2.1.0" {
		t.Fatalf("virtualenv metadata = %s %s", p.Name, p.Version)
	}
	activatePath, err := p.StagingPath("opt", "demo", "bin", "activate")
	if err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, activatePath); !strings.Contains(got, "VIRTUAL_ENV='/temporary/build/path'") {
		t.Fatalf("activate script not updated: %q", got)
	}
	bytecode, err := p.StagingPath("opt", "demo", "lib", "python3.12", "site-packages", "demo.pyc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bytecode); !os.IsNotExist(err) {
		t.Fatalf("compiled bytecode remains in staged environment: %v", err)
	}

	foundIndex, foundLinks, foundSitePackages := false, false, false
	for _, call := range runner.calls {
		for i, arg := range call.args {
			if arg == "--extra-index-url" && i+1 < len(call.args) && call.args[i+1] == "https://extra.example/simple" {
				foundIndex = true
			}
			if arg == "--find-links" && i+1 < len(call.args) && call.args[i+1] == "/wheels" {
				foundLinks = true
			}
			if arg == "--system-site-packages" {
				foundSitePackages = true
			}
		}
	}
	if !foundIndex || !foundLinks || !foundSitePackages {
		t.Fatalf("virtualenv options not passed: calls = %+v", runner.calls)
	}
}

func TestAPKOutputHashAndConcatenatedStreams(t *testing.T) {
	p := pax.NewPackage(APK{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Name, p.Version, p.Iteration, p.Architecture = "Demo_Pkg", "1.2", "3", "native"
	p.Description, p.URL, p.Dependencies = "Demo package", "https://example.test", []string{"libc"}
	p.Scripts["before_install"] = "echo installing\n"
	if got := (APK{}).OutputName(p, ""); got != "demo-pkg_1.2-3_noarch.apk" {
		t.Fatalf("APK output name = %q", got)
	}
	stage, err := p.StagingPath()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(stage, "usr", "bin", "demo"), "apk payload\n")
	target := filepath.Join(t.TempDir(), "demo.apk")
	if err := p.Output(target); err != nil {
		t.Fatal(err)
	}
	if p.Name != "demo-pkg" || p.Architecture != "noarch" {
		t.Fatalf("APK normalized metadata = %q %q", p.Name, p.Architecture)
	}
	archive, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	archiveReader := bytes.NewReader(archive)
	controlReader, err := gzip.NewReader(archiveReader)
	if err != nil {
		t.Fatal(err)
	}
	controlReader.Multistream(false)
	controlTar, err := io.ReadAll(controlReader)
	if err != nil {
		t.Fatal(err)
	}
	if err := controlReader.Close(); err != nil {
		t.Fatal(err)
	}
	compressedData := archive[len(archive)-archiveReader.Len():]
	hash := sha256.Sum256(compressedData)
	if !bytes.Contains(controlTar, []byte("pkgname = demo-pkg")) ||
		!bytes.Contains(controlTar, []byte("datahash = "+hex.EncodeToString(hash[:]))) ||
		!bytes.Contains(controlTar, []byte(".pre-install")) {
		t.Fatalf("APK control tar missing expected metadata: %q", controlTar)
	}
	dataReader, err := gzip.NewReader(bytes.NewReader(compressedData))
	if err != nil {
		t.Fatal(err)
	}
	dataTar, err := io.ReadAll(dataReader)
	if err != nil {
		t.Fatal(err)
	}
	if err := dataReader.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(dataTar, []byte("APK-TOOLS.checksum.SHA1=")) {
		t.Fatal("APK data tar has no per-file SHA1 extension")
	}
	foundPayload := false
	for offset := 0; offset+512 <= len(dataTar); {
		header := dataTar[offset : offset+512]
		if apkZeroBlock(header) {
			break
		}
		size, err := apkTarSize(header)
		if err != nil {
			t.Fatal(err)
		}
		dataLength := ((size + 511) / 512) * 512
		offset += 512
		if header[156] != 'x' && strings.TrimLeft(apkTarName(header), "./") == "usr/bin/demo" {
			foundPayload = bytes.Contains(dataTar[offset:offset+int(dataLength)], []byte("apk payload\n"))
		}
		offset += int(dataLength)
	}
	if !foundPayload {
		t.Fatal("APK payload did not round-trip from data tar")
	}
}

func TestPacmanRoundTrip(t *testing.T) {
	p := pax.NewPackage(Pacman{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Name, p.Version, p.Iteration, p.Epoch, p.Architecture = "demo", "1.2", "2", "5", "all"
	p.Description, p.Maintainer, p.URL, p.License = "Demo package", "Demo <demo@example.test>", "https://example.test", "MIT"
	p.Dependencies = []string{"libc>=1", "/invalid/path"}
	p.ConfigFiles = []string{"/etc/demo.conf"}
	p.Scripts["before_install"] = "echo installing\n"
	p.Attrs["pacman_optional_depends"] = []string{"optional>=2"}
	stage, err := p.StagingPath()
	if err != nil {
		t.Fatal(err)
	}
	payload := filepath.Join(stage, "usr", "bin", "demo")
	writeTestFile(t, payload, "pacman payload\n")
	if err := os.Chmod(payload, 0755); err != nil {
		t.Fatal(err)
	}
	build, err := p.BuildPath()
	if err != nil {
		t.Fatal(err)
	}
	runner := &formatCommandRunner{
		output: func(name string, _ []string) (string, error) {
			if name == "du" {
				return "12\t" + build + "\n", nil
			}
			return "", nil
		},
		run: func(name string, _ []string) error {
			if name == "bsdtar" {
				return os.WriteFile(filepath.Join(build, ".MTREE"), []byte("mtree\n"), 0644)
			}
			return nil
		},
	}
	p.Runner = runner
	if err := (Pacman{}).Prepare(p); err != nil {
		t.Fatal(err)
	}
	if got := (Pacman{}).OutputName(p, ""); got != "demo-1.2-2-any.pkg.tar.zst" {
		t.Fatalf("Pacman output name = %q", got)
	}
	target := filepath.Join(t.TempDir(), "demo.pkg.tar.zst")
	if err := p.Output(target); err != nil {
		t.Fatal(err)
	}
	converted := pax.NewPackage(Pacman{}, t.TempDir())
	t.Cleanup(converted.Cleanup)
	if err := converted.Input(target); err != nil {
		t.Fatal(err)
	}
	if converted.Name != p.Name || converted.Version != p.Version || converted.Iteration != p.Iteration ||
		converted.Epoch != p.Epoch || converted.Architecture != "any" {
		t.Fatalf("Pacman metadata = %#v", converted.Meta)
	}
	if got := readTestFile(t, filepath.Join(converted.StagingRoot(), "usr", "bin", "demo")); got != "pacman payload\n" {
		t.Fatalf("Pacman payload = %q", got)
	}
	if !strings.Contains(converted.Scripts["before_install"], "echo installing") {
		t.Fatalf("Pacman install script = %q", converted.Scripts["before_install"])
	}
	if len(converted.ConfigFiles) != 1 || converted.ConfigFiles[0] != "/etc/demo.conf" {
		t.Fatalf("Pacman backup files = %v", converted.ConfigFiles)
	}
	if got := converted.Attrs.Strings("pacman_optional_depends"); len(got) != 1 || got[0] != "optional>=2" {
		t.Fatalf("Pacman optional dependencies = %v", got)
	}
}

func TestFreeBSDOutputManifestAndPaths(t *testing.T) {
	p := pax.NewPackage(FreeBSD{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Name, p.Version, p.Iteration, p.Architecture = "demo", "1.2", "2", "all"
	p.Description, p.Maintainer, p.URL = "Demo package", "Demo <demo@example.test>", "https://example.test"
	stage, err := p.StagingPath()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(stage, "usr", "bin", "demo"), "FreeBSD payload\n")
	target := filepath.Join(t.TempDir(), "demo.txz")
	if got := (FreeBSD{}).OutputName(p, ""); got != "demo-1.2_2.txz" {
		t.Fatalf("FreeBSD output name = %q", got)
	}
	if err := p.Output(target); err != nil {
		t.Fatal(err)
	}
	archive, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := compressionReader("xz", bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	tarBytes, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	manifestReader := tar.NewReader(bytes.NewReader(tarBytes))
	var manifest map[string]any
	for {
		header, err := manifestReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(manifestReader)
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == "+MANIFEST" {
			if err := json.Unmarshal(content, &manifest); err != nil {
				t.Fatal(err)
			}
		}
	}
	if manifest == nil || manifest["arch"] != "FreeBSD:13:*" || manifest["origin"] != "pax/demo" {
		t.Fatalf("FreeBSD manifest = %#v", manifest)
	}
	files, ok := manifest["files"].(map[string]any)
	if !ok || files["/usr/bin/demo"] == nil {
		t.Fatalf("FreeBSD files manifest = %#v", manifest["files"])
	}
	if !bytes.Contains(tarBytes, []byte("/usr/bin/demo")) {
		t.Fatal("FreeBSD archive path was not prefixed with slash")
	}
}

func TestOSXpkgInputOutputWithCommandRunner(t *testing.T) {
	payloadRoot := t.TempDir()
	writeTestFile(t, filepath.Join(payloadRoot, "Applications", "demo"), "macOS payload\n")
	payloadTar, err := tarContentsBytes(payloadRoot, time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	payloadGzip, err := compressBytes("gzip", payloadTar)
	if err != nil {
		t.Fatal(err)
	}
	runner := &formatCommandRunner{
		run: func(name string, args []string) error {
			switch name {
			case "pkgutil":
				expanded := args[2]
				if err := os.MkdirAll(expanded, 0755); err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(expanded, "PackageInfo"), []byte(`<pkg-info identifier="org.example.demo" version="4.2"/>`), 0644); err != nil {
					return err
				}
				return os.WriteFile(filepath.Join(expanded, "Payload"), payloadGzip, 0644)
			case "pkgbuild":
				return os.WriteFile(args[len(args)-1], []byte("pkg archive"), 0644)
			}
			return nil
		},
	}
	p := pax.NewPackage(OSXpkg{}, t.TempDir())
	t.Cleanup(p.Cleanup)
	p.Runner = runner
	p.Name, p.Version = "demo", "4.2"
	p.Attrs["osxpkg_identifier_prefix"] = "org.example"
	p.Attrs["osxpkg_postinstall_action"] = "restart"
	p.Attrs["osxpkg_dont_obsolete"] = []string{"/opt/demo&tools"}
	p.Scripts["before_install"] = "#!/bin/sh\necho install\n"
	target := filepath.Join(t.TempDir(), "demo.pkg")
	if got := (OSXpkg{}).OutputName(p, ""); got != "demo-4.2.pkg" {
		t.Fatalf("OSXpkg output name = %q", got)
	}
	if err := p.Output(target); err != nil {
		t.Fatal(err)
	}
	info := readTestFile(t, filepath.Join(p.BuildRoot(), "PackageInfo"))
	if !strings.Contains(info, `postinstall-action="restart"`) ||
		!strings.Contains(info, `path="/opt/demo&amp;tools"`) {
		t.Fatalf("macOS PackageInfo = %q", info)
	}
	script := filepath.Join(p.BuildRoot(), "Scripts", "preinstall")
	if mode, err := os.Stat(script); err != nil || mode.Mode().Perm()&0111 == 0 {
		t.Fatalf("macOS preinstall script mode=%v err=%v", mode, err)
	}
	input := pax.NewPackage(OSXpkg{}, t.TempDir())
	t.Cleanup(input.Cleanup)
	input.Runner = runner
	if err := input.Input("source.pkg"); err != nil {
		t.Fatal(err)
	}
	if input.Name != "demo" || input.Version != "4.2" {
		t.Fatalf("macOS package metadata = %s %s", input.Name, input.Version)
	}
	if got := readTestFile(t, filepath.Join(input.StagingRoot(), "Applications", "demo")); got != "macOS payload\n" {
		t.Fatalf("macOS payload = %q", got)
	}
}

var _ tool.Runner = sourceTestRunner{}
