package tool

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestOutput(t *testing.T) {
	runner := ExecRunner{}
	out, err := runner.Output(context.Background(), "sh", "-c", "printf hello")
	if err != nil {
		t.Fatal(err)
	}
	if out != "hello" {
		t.Errorf("Output = %q, want %q", out, "hello")
	}
}

func TestRunInput(t *testing.T) {
	runner := ExecRunner{}
	var out strings.Builder
	runner.Stdout = &out

	if err := runner.RunInput(context.Background(), "hello", "cat"); err != nil {
		t.Fatal(err)
	}
	if out.String() != "hello" {
		t.Errorf("stdout = %q, want %q", out.String(), "hello")
	}
}

func TestProcessFailed(t *testing.T) {
	runner := ExecRunner{}
	err := runner.Run(context.Background(), "sh", "-c", "echo oops >&2; exit 3")

	var failed *ProcessFailedError
	if !errors.As(err, &failed) {
		t.Fatalf("error = %v, want ProcessFailedError", err)
	}
	if failed.ExitCode != 3 {
		t.Errorf("ExitCode = %d, want 3", failed.ExitCode)
	}
	if !strings.Contains(failed.Stderr, "oops") {
		t.Errorf("Stderr = %q, want it to contain oops", failed.Stderr)
	}
	if !strings.Contains(failed.Error(), "exit code 3") {
		t.Errorf("Error() = %q", failed.Error())
	}
}

func TestExecutableNotFound(t *testing.T) {
	runner := ExecRunner{}
	_, err := runner.LookPath("pax-definitely-not-installed")

	var notFound *ExecutableNotFoundError
	if !errors.As(err, &notFound) {
		t.Fatalf("error = %v, want ExecutableNotFoundError", err)
	}
	if Exists(runner, "pax-definitely-not-installed") {
		t.Error("Exists should be false")
	}
}

func TestRunMissingProgram(t *testing.T) {
	runner := ExecRunner{}
	err := runner.Run(context.Background(), "pax-definitely-not-installed")

	var notFound *ExecutableNotFoundError
	if !errors.As(err, &notFound) {
		t.Fatalf("error = %v, want ExecutableNotFoundError", err)
	}
}
