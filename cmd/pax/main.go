package main

import (
	"context"
	"io"
	"os"

	"github.com/meenbeese/pax/internal/cli"
	"github.com/meenbeese/pax/internal/format"
)

// version is set by the release build with -ldflags, and defaults to the
// current compatibility version for development builds.
var version = "1.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	cmd := cli.New(version, format.Registry())
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run(context.Background(), args)
}
