package pax

import (
	"fmt"
	"os"
	"strings"

	"context"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/tool"
)

// EditFile opens path in the user's editor and waits for it to exit.
//
// PAX_EDITOR is preferred, then EDITOR, then vi. Unlike the Ruby version, the
// editor value is split into an argument vector rather than interpolated into
// a shell command.
func (p *Package) EditFile(path string) error {
	editor := os.Getenv("PAX_EDITOR")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}

	argv, err := flags.ShellSplit(editor)
	if err != nil || len(argv) == 0 {
		return fmt.Errorf("invalid editor command %q", editor)
	}

	runner := p.Runner
	if runner == nil {
		runner = tool.ExecRunner{}
	}

	args := append(append([]string(nil), argv[1:]...), path)
	ctx := p.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := runner.Run(ctx, argv[0], args...); err != nil {
		return fmt.Errorf("'%s' failed: %w", strings.Join(append(argv, path), " "), err)
	}

	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return fmt.Errorf("empty file after editing: %s", path)
	}
	return nil
}
