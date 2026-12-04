package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"--version"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if got, want := strings.TrimSpace(stdout.String()), version; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

func TestShortVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"-v"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if got, want := strings.TrimSpace(stdout.String()), version; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"--help"}, &stdout, &stderr)

	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if !strings.Contains(stdout.String(), "Usage:") {
		t.Errorf("help output missing usage: %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "{{.KEY}}") {
		t.Errorf("help output does not document Go template syntax")
	}
}

func TestMissingSourceFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer

	code := run([]string{"bogus"}, &stdout, &stderr)

	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "Missing required -s flag") {
		t.Errorf("stderr = %q, want missing -s message", stderr.String())
	}
}
