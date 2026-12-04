package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/meenbeese/pax/internal/flags"
)

func testCommand(t *testing.T) *Command {
	t.Helper()
	c := New("test", nil)
	c.HomeDir = func() (string, error) { return t.TempDir(), nil }
	return c
}

func TestCollectArgsMergesPAXOPTSAndRC(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PAXOPTS", "--description from-env")

	writeFile(t, filepath.Join(dir, ".pax"), "--name from-config --version 9.9 inputA\n")

	c := testCommand(t)
	got, err := c.collectArgs([]string{"--name", "from-cli", "inputB"})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		"--description", "from-env",
		"--name", "from-config",
		"--version", "9.9",
		"--name", "from-cli",
		"inputB",
		"inputA",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("collectArgs = %#v, want %#v", got, want)
	}

	options := append(GeneralOptions(), c.Registry.Options()...)
	parser, err := flags.NewParser(options)
	if err != nil {
		t.Fatal(err)
	}
	values, positional, err := parser.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if got := values.String("name"); got != "from-cli" {
		t.Errorf("name = %q, want from-cli", got)
	}
	if got := values.String("version"); got != "9.9" {
		t.Errorf("version = %q, want 9.9", got)
	}
	if got := values.String("description"); got != "from-env" {
		t.Errorf("description = %q, want from-env", got)
	}
	if want := []string{"inputB", "inputA"}; !reflect.DeepEqual(positional, want) {
		t.Errorf("positional = %v, want %v", positional, want)
	}
}

func TestCollectArgsExpandsOptionsFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	writeFile(t, filepath.Join(dir, "extra.opts"), "--license MIT\n--name from-file\n")

	c := testCommand(t)
	got, err := c.collectArgs([]string{"--pax-options-file", "extra.opts", "--name", "cli"})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"--license", "MIT", "--name", "from-file", "--name", "cli"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("collectArgs = %#v, want %#v", got, want)
	}
}

func TestCollectArgsOptionsFileEqualsForm(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	writeFile(t, filepath.Join(dir, "extra.opts"), "--license Apache-2.0\n")

	c := testCommand(t)
	got, err := c.collectArgs([]string{"--pax-options-file=extra.opts"})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"--license", "Apache-2.0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("collectArgs = %#v, want %#v", got, want)
	}
}

func TestCollectArgsOptionsFileMissing(t *testing.T) {
	c := testCommand(t)
	if _, err := c.collectArgs([]string{"--pax-options-file", "does-not-exist.opts"}); err == nil {
		t.Error("expected error for missing options file")
	}
}

func TestCollectArgsOptionsFileCycle(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	writeFile(t, filepath.Join(dir, "a.opts"), "--pax-options-file b.opts\n")
	writeFile(t, filepath.Join(dir, "b.opts"), "--pax-options-file a.opts\n")

	c := testCommand(t)
	if _, err := c.collectArgs([]string{"--pax-options-file", "a.opts"}); err == nil {
		t.Error("expected error for recursive options files")
	}
}

func TestCollectArgsConfigValueWithoutArgument(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PAXOPTS", "--name")

	c := testCommand(t)
	if _, err := c.collectArgs(nil); err == nil {
		t.Error("expected error for option missing value")
	}
}

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0644); err != nil {
		t.Fatal(err)
	}
}
