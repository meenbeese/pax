package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

type fakeFormat struct {
	pax.NopFormat
}

func (fakeFormat) Type() string            { return "fake" }
func (fakeFormat) Options() []flags.Option { return nil }

func (fakeFormat) Input(p *pax.Package, arg string) error {
	dir, err := p.StagingPath("files")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "input"), []byte(arg), 0644)
}

func (fakeFormat) Output(p *pax.Package, path string) error {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(p.Name+" "+p.Version+" "+strings.Join(p.Dependencies, ",")), 0644)
}

func newTestCommand(t *testing.T) *Command {
	t.Helper()
	cmd := New("test", pax.NewRegistry(fakeFormat{}))
	cmd.Getenv = func(string) string { return "" }
	cmd.HomeDir = func() (string, error) { return t.TempDir(), nil }
	cmd.Stdout = &strings.Builder{}
	cmd.Stderr = &strings.Builder{}
	return cmd
}

func TestRunBuildsPackage(t *testing.T) {
	t.Chdir(t.TempDir())
	outDir := t.TempDir()

	cmd := newTestCommand(t)
	code := cmd.Run(context.Background(), []string{
		"-s", "fake", "-t", "fake", "-n", "example", "-d", "dep",
		"--description", "desc", "-p", outDir, "input",
	})
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", code, cmd.Stderr)
	}

	path := filepath.Join(outDir, "example.fake")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("output package missing: %v", err)
	}
	if got, want := string(data), "example 1.0 dep"; got != want {
		t.Errorf("package contents = %q, want %q", got, want)
	}
}

func TestRunRefusesExistingOutput(t *testing.T) {
	t.Chdir(t.TempDir())
	outDir := t.TempDir()
	path := filepath.Join(outDir, "example.fake")
	if err := os.WriteFile(path, []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := newTestCommand(t)
	code := cmd.Run(context.Background(), []string{
		"-s", "fake", "-t", "fake", "-n", "example", "-p", outDir, "input",
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(cmd.Stderr.(*strings.Builder).String(), "File already exists") {
		t.Errorf("stderr = %q", cmd.Stderr)
	}
}

func TestRunForceOverwritesOutput(t *testing.T) {
	t.Chdir(t.TempDir())
	outDir := t.TempDir()
	path := filepath.Join(outDir, "example.fake")
	if err := os.WriteFile(path, []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}

	cmd := newTestCommand(t)
	code := cmd.Run(context.Background(), []string{
		"-s", "fake", "-t", "fake", "-n", "example", "--force", "-p", outDir, "input",
	})
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", code, cmd.Stderr)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "existing" {
		t.Error("package was not overwritten")
	}
}

func TestRunRequiresName(t *testing.T) {
	t.Chdir(t.TempDir())

	cmd := newTestCommand(t)
	code := cmd.Run(context.Background(), []string{"-s", "fake", "-t", "fake", "input"})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(cmd.Stderr.(*strings.Builder).String(), "No name given") {
		t.Errorf("stderr = %q", cmd.Stderr)
	}
}

func TestRunRejectsUnknownType(t *testing.T) {
	t.Chdir(t.TempDir())

	cmd := newTestCommand(t)
	code := cmd.Run(context.Background(), []string{"-s", "bogus", "-t", "fake", "-n", "x", "input"})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(cmd.Stderr.(*strings.Builder).String(), "Invalid input package") {
		t.Errorf("stderr = %q", cmd.Stderr)
	}
}

func TestRunRejectsCommaDependency(t *testing.T) {
	t.Chdir(t.TempDir())

	cmd := newTestCommand(t)
	code := cmd.Run(context.Background(), []string{
		"-s", "fake", "-t", "fake", "-n", "x", "-d", "a,b", "input",
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(cmd.Stderr.(*strings.Builder).String(), "should not include commas") {
		t.Errorf("stderr = %q", cmd.Stderr)
	}
}

type failingFormat struct {
	fakeFormat
}

func (failingFormat) Type() string { return "fail" }

func (failingFormat) Output(*pax.Package, string) error {
	return errors.New("output failed")
}

func TestRunCleansUpOnFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	workdir := t.TempDir()

	cmd := New("test", pax.NewRegistry(fakeFormat{}, failingFormat{}))
	cmd.Getenv = func(string) string { return "" }
	cmd.HomeDir = func() (string, error) { return t.TempDir(), nil }
	cmd.Stdout = &strings.Builder{}
	cmd.Stderr = &strings.Builder{}

	code := cmd.Run(context.Background(), []string{
		"-s", "fake", "-t", "fail", "-n", "example", "--workdir", workdir, "input",
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}

	entries, err := os.ReadDir(workdir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("workdir not cleaned up: %v", entries)
	}
}
