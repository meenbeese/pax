package pax

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/meenbeese/pax/internal/flags"
)

type testFormat struct {
	NopFormat
	typ string
}

func (f testFormat) Type() string            { return f.typ }
func (f testFormat) Options() []flags.Option { return nil }
func (f testFormat) Input(*Package, string) error {
	return nil
}
func (f testFormat) Output(*Package, string) error { return nil }

func TestNewPackageDefaults(t *testing.T) {
	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())

	if pkg.Type != "test" {
		t.Errorf("Type = %q", pkg.Type)
	}
	if pkg.Architecture != "native" {
		t.Errorf("Architecture = %q", pkg.Architecture)
	}
	if pkg.Category != "default" {
		t.Errorf("Category = %q", pkg.Category)
	}
	if pkg.License != "unknown" {
		t.Errorf("License = %q", pkg.License)
	}
	if pkg.Description != "no description given" {
		t.Errorf("Description = %q", pkg.Description)
	}
	if pkg.Scripts == nil {
		t.Error("Scripts should be initialized")
	}
}

func TestToString(t *testing.T) {
	pkg := NewPackage(testFormat{typ: "deb"}, "")
	pkg.Name = "hello"
	pkg.Version = "1.2.3"
	pkg.Iteration = "4"
	pkg.Epoch = "1"
	pkg.Architecture = "amd64"

	if got, want := pkg.ToString(""), "hello.deb"; got != want {
		t.Errorf("ToString() = %q, want %q", got, want)
	}
	if got, want := pkg.ToString("NAME_FULLVERSION_ARCH.EXTENSION"), "hello_1.2.3-4_amd64.deb"; got != want {
		t.Errorf("ToString = %q, want %q", got, want)
	}
	if got, want := pkg.ToString("TYPE-VERSION-EPOCH"), "deb-1.2.3-1"; got != want {
		t.Errorf("ToString = %q, want %q", got, want)
	}
}

func TestStagingPathLazy(t *testing.T) {
	workdir := t.TempDir()
	pkg := NewPackage(testFormat{typ: "test"}, workdir)

	if pkg.StagingRoot() != "" {
		t.Errorf("StagingRoot = %q, want empty", pkg.StagingRoot())
	}

	root, err := pkg.StagingPath()
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		t.Fatalf("staging dir not created: %v", err)
	}

	child, err := pkg.StagingPath("usr", "bin")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "usr", "bin"); child != want {
		t.Errorf("StagingPath = %q, want %q", child, want)
	}

	build, err := pkg.BuildPath()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(build) {
		t.Errorf("BuildPath = %q, want absolute", build)
	}

	pkg.Cleanup()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("staging dir still exists after Cleanup: %v", err)
	}
	if _, err := os.Stat(build); !os.IsNotExist(err) {
		t.Errorf("build dir still exists after Cleanup: %v", err)
	}
}

func TestOutputCheck(t *testing.T) {
	dir := t.TempDir()
	pkg := NewPackage(testFormat{typ: "test"}, dir)
	pkg.Attrs["force"] = false

	missing := filepath.Join(dir, "missing", "file.deb")
	var missingErr *ParentDirectoryMissingError
	if err := pkg.OutputCheck(missing); !errors.As(err, &missingErr) {
		t.Errorf("OutputCheck(missing) = %v, want ParentDirectoryMissingError", err)
	}

	path := filepath.Join(dir, "file.deb")
	if err := os.WriteFile(path, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	var existsErr *FileAlreadyExistsError
	if err := pkg.OutputCheck(path); !errors.As(err, &existsErr) {
		t.Errorf("OutputCheck(existing) = %v, want FileAlreadyExistsError", err)
	}

	pkg.Attrs["force"] = true
	if err := pkg.OutputCheck(path); err != nil {
		t.Errorf("OutputCheck(force) = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("file still exists after forced OutputCheck")
	}
}

func TestFilesAndExclude(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "usr", "bin", "app"), "app")
	writeFile(t, filepath.Join(root, "usr", "share", "app", "debug.log"), "log")
	writeFile(t, filepath.Join(root, "usr", "share", "app", "data"), "data")
	if err := os.MkdirAll(filepath.Join(root, "var", "empty"), 0755); err != nil {
		t.Fatal(err)
	}

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	pkg.SetStagingRoot(root)
	pkg.Attrs["excludes"] = []string{"usr/share/*/*.log"}

	if err := pkg.Exclude(); err != nil {
		t.Fatal(err)
	}

	files, err := pkg.Files()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"usr/bin/app", "usr/share/app/data", "var/empty"}
	if !reflect.DeepEqual(files, want) {
		t.Errorf("Files = %v, want %v", files, want)
	}
}

func TestExcludeWithPrefix(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "opt", "app", "keep"), "keep")
	writeFile(t, filepath.Join(root, "opt", "app", "tmp", "junk"), "junk")

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	pkg.SetStagingRoot(root)
	pkg.Attrs["prefix"] = "opt/app"
	pkg.Attrs["excludes"] = []string{"tmp/*"}

	if err := pkg.Exclude(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "opt", "app", "tmp", "junk")); !os.IsNotExist(err) {
		t.Errorf("excluded file still exists")
	}
	if _, err := os.Stat(filepath.Join(root, "opt", "app", "keep")); err != nil {
		t.Errorf("non-excluded file removed: %v", err)
	}
}

func TestApplyOptions(t *testing.T) {
	options := []flags.Option{
		flags.Str("name", "").WithShort("n"),
		flags.Str("version", "").WithDefault("2.0"),
		flags.Str("description", "").WithDefault("no description"),
		flags.Slice("depends", "").WithShort("d").WithKey("dependencies"),
		flags.Slice("template-value", "").WithKey("template_value"),
		flags.Str("after-install", "").WithKey("after_install"),
	}

	parser, err := flags.NewParser(options)
	if err != nil {
		t.Fatal(err)
	}

	values, _, err := parser.Parse([]string{
		"-n", "hello", "--description", "a package", "-d", "libc6",
		"--template-value", "key=value",
	})
	if err != nil {
		t.Fatal(err)
	}

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	if err := pkg.ApplyOptions(values, options); err != nil {
		t.Fatal(err)
	}

	if pkg.Name != "hello" {
		t.Errorf("Name = %q", pkg.Name)
	}
	if pkg.Version != "2.0" {
		t.Errorf("Version = %q", pkg.Version)
	}
	if pkg.Description != "a package" {
		t.Errorf("Description = %q", pkg.Description)
	}
	if want := []string{"libc6"}; !reflect.DeepEqual(pkg.Dependencies, want) {
		t.Errorf("Dependencies = %v, want %v", pkg.Dependencies, want)
	}
	if got := pkg.Attrs["template_values"].(map[string]string)["key"]; got != "value" {
		t.Errorf("template_values[key] = %q", got)
	}
	if !pkg.Attrs.Bool("template_scripts") {
		t.Error("template_scripts should be enabled")
	}
}

func TestApplyOptionsInvalidTemplateValue(t *testing.T) {
	options := []flags.Option{
		flags.Slice("template-value", "").WithKey("template_value"),
	}
	parser, err := flags.NewParser(options)
	if err != nil {
		t.Fatal(err)
	}
	values, _, err := parser.Parse([]string{"--template-value", "missing-equals"})
	if err != nil {
		t.Fatal(err)
	}

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	var invalid *InvalidArgumentError
	if err := pkg.ApplyOptions(values, options); !errors.As(err, &invalid) {
		t.Errorf("ApplyOptions = %v, want InvalidArgumentError", err)
	}
}

func TestApplyOptionsScripts(t *testing.T) {
	script := filepath.Join(t.TempDir(), "after-install.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho hi\n"), 0755); err != nil {
		t.Fatal(err)
	}

	options := []flags.Option{
		flags.Str("after-install", "").WithKey("after_install"),
	}
	parser, err := flags.NewParser(options)
	if err != nil {
		t.Fatal(err)
	}
	values, _, err := parser.Parse([]string{"--after-install", script})
	if err != nil {
		t.Fatal(err)
	}

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	if err := pkg.ApplyOptions(values, options); err != nil {
		t.Fatal(err)
	}
	got, err := pkg.Script("after_install")
	if err != nil {
		t.Fatal(err)
	}
	if got != "#!/bin/sh\necho hi\n" {
		t.Errorf("script = %q", got)
	}
}

func TestScriptTemplating(t *testing.T) {
	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	pkg.Name = "hello"
	pkg.Version = "2.0"
	pkg.Scripts["after_install"] = "echo {{.name}} {{.version}} {{.custom}}"
	pkg.Attrs["template_scripts"] = true
	pkg.Attrs["template_values"] = map[string]string{"custom": "value"}

	got, err := pkg.Script("after_install")
	if err != nil {
		t.Fatal(err)
	}
	if want := "echo hello 2.0 value"; got != want {
		t.Errorf("script = %q, want %q", got, want)
	}
}

func TestScriptTemplatingError(t *testing.T) {
	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	pkg.Scripts["after_install"] = "echo {{.name"
	pkg.Attrs["template_scripts"] = true

	var invalid *InvalidArgumentError
	if _, err := pkg.Script("after_install"); !errors.As(err, &invalid) {
		t.Errorf("Script = %v, want InvalidArgumentError", err)
	}
}

func TestWriteScripts(t *testing.T) {
	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	pkg.Scripts["after_install"] = "echo hi"
	pkg.Scripts["before_remove"] = "echo bye"

	if err := pkg.WriteScripts(); err != nil {
		t.Fatal(err)
	}

	root := pkg.StagingRoot()
	path := filepath.Join(root, ".scripts", "after_install")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0755 {
		t.Errorf("mode = %v, want 0755", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "echo hi" {
		t.Errorf("contents = %q", data)
	}
}

func TestApplyOptionsMissingScript(t *testing.T) {
	options := []flags.Option{
		flags.Str("after-install", "").WithKey("after_install"),
	}
	parser, err := flags.NewParser(options)
	if err != nil {
		t.Fatal(err)
	}
	values, _, err := parser.Parse([]string{"--after-install", "/nonexistent/script"})
	if err != nil {
		t.Fatal(err)
	}

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	if err := pkg.ApplyOptions(values, options); err == nil {
		t.Error("expected error for missing script")
	}
}

func TestCopyEntryFileAndSymlink(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()

	src := filepath.Join(srcDir, "file")
	if err := os.WriteFile(src, []byte("hello"), 0640); err != nil {
		t.Fatal(err)
	}

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())

	dst := filepath.Join(dstDir, "nested", "file")
	if err := pkg.CopyEntry(src, dst, true, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello" {
		t.Errorf("contents = %q", data)
	}

	link := filepath.Join(dstDir, "link")
	if err := os.Symlink("nested/file", link); err != nil {
		t.Fatal(err)
	}
	copiedLink := filepath.Join(dstDir, "copied-link")
	if err := pkg.CopyEntry(link, copiedLink, false, false); err != nil {
		t.Fatal(err)
	}
	target, err := os.Readlink(copiedLink)
	if err != nil {
		t.Fatal(err)
	}
	if target != "nested/file" {
		t.Errorf("symlink target = %q", target)
	}
}

func TestCopyEntryHardlink(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()

	src := filepath.Join(srcDir, "file")
	if err := os.WriteFile(src, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(srcDir, "second")
	if err := os.Link(src, second); err != nil {
		t.Skipf("hardlinks unavailable: %v", err)
	}

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	dst1 := filepath.Join(dstDir, "one")
	dst2 := filepath.Join(dstDir, "two")
	if err := pkg.CopyEntry(src, dst1, false, false); err != nil {
		t.Fatal(err)
	}
	if err := pkg.CopyEntry(second, dst2, false, false); err != nil {
		t.Fatal(err)
	}

	info1, err := os.Stat(dst1)
	if err != nil {
		t.Fatal(err)
	}
	info2, err := os.Stat(dst2)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(info1, info2) {
		t.Error("copied files are not hardlinked")
	}
}

func TestCopyEntryRemoveDestination(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	dst := filepath.Join(dir, "dst")
	if err := os.WriteFile(src, []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	if err := pkg.CopyEntry(src, dst, false, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new" {
		t.Errorf("contents = %q", data)
	}
}

func TestEditFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "control")
	if err := os.WriteFile(path, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PAX_EDITOR", `sh -c 'printf edited > "$0"'`)

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	if err := pkg.EditFile(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "edited" {
		t.Errorf("contents = %q", data)
	}
}

func TestEditFileEmpty(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "control")
	if err := os.WriteFile(path, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PAX_EDITOR", `sh -c ': > "$0"'`)

	pkg := NewPackage(testFormat{typ: "test"}, t.TempDir())
	if err := pkg.EditFile(path); err == nil {
		t.Error("expected empty-file error")
	}
}

func TestConvert(t *testing.T) {
	from := NewPackage(testFormat{typ: "src"}, t.TempDir())
	from.Name = "hello"
	from.Version = "1.0"
	from.Dependencies = []string{"dep"}
	from.Scripts["after_install"] = "echo hi"

	to, err := Convert(from, testFormat{typ: "dst"})
	if err != nil {
		t.Fatal(err)
	}

	if to.Type != "dst" {
		t.Errorf("Type = %q", to.Type)
	}
	if to.Name != "hello" || to.Version != "1.0" {
		t.Errorf("metadata not copied: %+v", to.Meta)
	}
	if want := []string{"dep"}; !reflect.DeepEqual(to.Dependencies, want) {
		t.Errorf("Dependencies = %v", to.Dependencies)
	}
	if to.Scripts["after_install"] != "echo hi" {
		t.Errorf("scripts not copied")
	}
}

func TestRegistry(t *testing.T) {
	registry := NewRegistry(testFormat{typ: "b"}, testFormat{typ: "a"})
	if got, want := registry.Types(), []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Types = %v, want %v", got, want)
	}
	if _, ok := registry.Get("a"); !ok {
		t.Error("Get(a) failed")
	}
	if _, ok := registry.Get("missing"); ok {
		t.Error("Get(missing) should fail")
	}
	if err := registry.Register(testFormat{typ: "a"}); err == nil {
		t.Error("duplicate Register should fail")
	}
}

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
		t.Fatal(err)
	}
}
