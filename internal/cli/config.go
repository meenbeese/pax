package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
)

// optionsFileLimit is the maximum size of a --pax-options-file.
const optionsFileLimit = 100 * 1024

// collectArgs merges PAXOPTS, .pax configuration files, --pax-options-file
// contents, and command-line arguments into a single argument list.
//
// Configuration flags come before command-line flags so that the command line
// wins for single-valued options. Configuration positional arguments come after
// command-line arguments, matching the Ruby implementation.
func (c *Command) collectArgs(args []string) ([]string, error) {
	options := append(GeneralOptions(), c.Registry.Options()...)
	parser, err := flags.NewParser(options)
	if err != nil {
		return nil, err
	}

	rcArgs, err := c.configArgs()
	if err != nil {
		return nil, err
	}

	merged, err := splitConfigArgs(rcArgs, parser)
	if err != nil {
		return nil, err
	}

	combined := make([]string, 0, len(merged.flags)+len(args)+len(merged.positional))
	combined = append(combined, merged.flags...)
	combined = append(combined, args...)
	combined = append(combined, merged.positional...)

	return c.expandOptionsFiles(combined, map[string]bool{})
}

// configArgs returns arguments from PAXOPTS and the .pax files.
func (c *Command) configArgs() ([]string, error) {
	var result []string

	if raw := c.Getenv("PAXOPTS"); raw != "" {
		parts, err := flags.ShellSplit(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid PAXOPTS: %w", err)
		}
		result = append(result, parts...)
	}

	rcFiles := []string{".pax"}
	if home, err := c.HomeDir(); err == nil && home != "" {
		rcFiles = append(rcFiles, filepath.Join(home, ".pax"))
	}

	for _, rcFile := range rcFiles {
		data, err := os.ReadFile(rcFile)
		if err != nil {
			continue
		}
		parts, err := flags.ShellSplit(string(data))
		if err != nil {
			return nil, fmt.Errorf("invalid options in %s: %w", rcFile, err)
		}
		result = append(result, parts...)
	}

	return result, nil
}

type configSplit struct {
	flags      []string
	positional []string
}

// splitConfigArgs separates configuration arguments into flags (and their
// values) and positional arguments.
func splitConfigArgs(args []string, parser *flags.Parser) (configSplit, error) {
	var result configSplit

	for i := 0; i < len(args); i++ {
		arg := args[i]

		option, known := parser.Lookup(arg)
		switch {
		case known && option.Kind != flags.Bool && !strings.Contains(arg, "="):
			result.flags = append(result.flags, arg)
			if i+1 >= len(args) {
				return result, fmt.Errorf("option %s requires a value", arg)
			}
			i++
			result.flags = append(result.flags, args[i])
		case known || strings.HasPrefix(arg, "-"):
			result.flags = append(result.flags, arg)
		default:
			result.positional = append(result.positional, arg)
		}
	}

	return result, nil
}

// expandOptionsFiles replaces --pax-options-file arguments with the flags from
// the referenced files.
func (c *Command) expandOptionsFiles(args []string, loaded map[string]bool) ([]string, error) {
	var result []string

	for i := 0; i < len(args); i++ {
		arg := args[i]

		path := ""
		matched := false

		switch {
		case arg == "--pax-options-file":
			if i+1 >= len(args) {
				return nil, fmt.Errorf("option --pax-options-file requires a value")
			}
			i++
			path = args[i]
			matched = true
		case strings.HasPrefix(arg, "--pax-options-file="):
			path = strings.TrimPrefix(arg, "--pax-options-file=")
			matched = true
		}

		if !matched {
			result = append(result, arg)
			continue
		}

		expanded, err := c.loadOptionsFile(path, loaded)
		if err != nil {
			return nil, err
		}
		result = append(result, expanded...)
	}

	return result, nil
}

func (c *Command) loadOptionsFile(path string, loaded map[string]bool) ([]string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	if loaded[abs] {
		return nil, fmt.Errorf("options file already loaded once: %s", path)
	}

	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("cannot load options from file because the file doesn't exist: %s", path)
	}
	if info.Size() > optionsFileLimit {
		return nil, fmt.Errorf("options file is too large (maximum %d bytes): %s", optionsFileLimit, path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read options file %s: %w", path, err)
	}

	loaded[abs] = true

	var result []string
	for _, line := range strings.Split(string(data), "\n") {
		parts, err := flags.ShellSplit(line)
		if err != nil {
			return nil, fmt.Errorf("invalid options in %s: %w", path, err)
		}
		result = append(result, parts...)
	}

	return c.expandOptionsFiles(result, loaded)
}
