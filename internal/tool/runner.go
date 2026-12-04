// Package tool provides a small, argv-based subprocess runner.
//
// pax never builds shell command strings for external tools; it always passes
// an argument vector. This avoids quoting bugs and makes error messages
// predictable.
package tool

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// ExecutableNotFoundError indicates that a program is not available.
type ExecutableNotFoundError struct {
	Program string
}

func (e *ExecutableNotFoundError) Error() string {
	return fmt.Sprintf("executable not found: %s", e.Program)
}

// ProcessFailedError indicates that a program ran and exited non-zero.
type ProcessFailedError struct {
	Program  string
	Args     []string
	ExitCode int
	Stderr   string
}

func (e *ProcessFailedError) Error() string {
	cmd := strings.Join(append([]string{e.Program}, e.Args...), " ")
	if e.Stderr != "" {
		return fmt.Sprintf("%s failed (exit code %d):\n%s", cmd, e.ExitCode, e.Stderr)
	}
	return fmt.Sprintf("%s failed (exit code %d)", cmd, e.ExitCode)
}

// Runner executes external programs.
type Runner interface {
	LookPath(name string) (string, error)
	Run(ctx context.Context, name string, args ...string) error
	RunInput(ctx context.Context, input string, name string, args ...string) error
	Output(ctx context.Context, name string, args ...string) (string, error)
}

// DirRunner executes programs with a specific working directory.
type DirRunner interface {
	RunDir(ctx context.Context, dir, name string, args ...string) error
}

// ExecRunner runs programs with os/exec.
type ExecRunner struct {
	// Stdout, when set, receives the program's standard output.
	Stdout io.Writer
	// Stderr, when set, receives the program's standard error. It is always
	// captured for error reporting.
	Stderr io.Writer
}

// LookPath resolves a program name.
func (r ExecRunner) LookPath(name string) (string, error) {
	if strings.ContainsRune(name, os.PathSeparator) {
		if info, err := os.Stat(name); err == nil && !info.IsDir() && info.Mode()&0111 != 0 {
			return name, nil
		}
		return "", &ExecutableNotFoundError{Program: name}
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", &ExecutableNotFoundError{Program: name}
	}
	return path, nil
}

// Run executes a program, discarding its standard output.
func (r ExecRunner) Run(ctx context.Context, name string, args ...string) error {
	_, err := r.run(ctx, "", name, args...)
	return err
}

// RunDir executes a program from dir, discarding its standard output.
func (r ExecRunner) RunDir(ctx context.Context, dir, name string, args ...string) error {
	return r.runWithDir(ctx, "", name, args, nil, dir)
}

// RunInput executes a program with the given standard input.
func (r ExecRunner) RunInput(ctx context.Context, input, name string, args ...string) error {
	_, err := r.run(ctx, input, name, args...)
	return err
}

// Output executes a program and returns its standard output.
func (r ExecRunner) Output(ctx context.Context, name string, args ...string) (string, error) {
	var stdout bytes.Buffer
	err := r.runWith(ctx, "", name, args, &stdout)
	return stdout.String(), err
}

func (r ExecRunner) run(ctx context.Context, input, name string, args ...string) (string, error) {
	var stdout bytes.Buffer
	var writer io.Writer = &stdout
	if r.Stdout != nil {
		writer = r.Stdout
	}
	err := r.runWith(ctx, input, name, args, writer)
	return stdout.String(), err
}

func (r ExecRunner) runWith(ctx context.Context, input, name string, args []string, stdout io.Writer) error {
	return r.runWithDir(ctx, input, name, args, stdout, "")
}

func (r ExecRunner) runWithDir(ctx context.Context, input, name string, args []string, stdout io.Writer, dir string) error {
	if _, err := r.LookPath(name); err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir

	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	if stdout != nil {
		cmd.Stdout = stdout
	}
	if r.Stdout != nil && stdout == nil {
		cmd.Stdout = r.Stdout
	}

	var stderr bytes.Buffer
	if r.Stderr != nil {
		cmd.Stderr = io.MultiWriter(&stderr, r.Stderr)
	} else {
		cmd.Stderr = &stderr
	}

	err := cmd.Run()
	if err == nil {
		return nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return &ProcessFailedError{
			Program:  name,
			Args:     append([]string(nil), args...),
			ExitCode: exitErr.ExitCode(),
			Stderr:   strings.TrimSpace(stderr.String()),
		}
	}
	return err
}

// Exists reports whether a program can be found.
func Exists(r Runner, name string) bool {
	_, err := r.LookPath(name)
	return err == nil
}
