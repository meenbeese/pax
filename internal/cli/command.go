// Package cli implements pax's command-line interface: option loading,
// validation, conversion, and help output.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
	"github.com/meenbeese/pax/internal/tool"
)

// Command implements the pax command-line interface.
type Command struct {
	Version  string
	Registry *pax.Registry
	Runner   tool.Runner

	Stdout io.Writer
	Stderr io.Writer
	Stdin  io.Reader

	Getenv    func(string) string
	LookupEnv func(string) (string, bool)
	HomeDir   func() (string, error)
}

// New creates a command with production defaults.
func New(version string, registry *pax.Registry) *Command {
	if registry == nil {
		registry = pax.NewRegistry()
	}
	return &Command{
		Version:   version,
		Registry:  registry,
		Runner:    tool.ExecRunner{},
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		Stdin:     os.Stdin,
		Getenv:    os.Getenv,
		LookupEnv: os.LookupEnv,
		HomeDir:   os.UserHomeDir,
	}
}

// Run executes pax and returns an exit code.
func (c *Command) Run(ctx context.Context, args []string) int {
	if len(args) == 1 && (args[0] == "-v" || args[0] == "--version") {
		fmt.Fprintln(c.Stdout, c.Version)
		return 0
	}

	allArgs, err := c.collectArgs(args)
	if err != nil {
		c.errorf("%v", err)
		return 1
	}

	options := append(GeneralOptions(), c.Registry.Options()...)

	parser, err := flags.NewParser(options)
	if err != nil {
		c.errorf("internal option error: %v", err)
		return 1
	}

	values, positional, err := parser.Parse(allArgs)
	if err != nil {
		c.errorf("%v", err)
		return 1
	}

	if err := c.applyEnv(values, options); err != nil {
		c.errorf("%v", err)
		return 1
	}

	if values.Bool("help") {
		c.Usage(c.Stdout, options)
		return 0
	}

	if len(args) == 0 {
		c.Usage(c.Stderr, options)
		return 1
	}

	inputType := values.String("input_type")
	outputType := values.String("output_type")

	if inputType == "" {
		c.errorf("Missing required -s flag. What package source did you want?")
		return 1
	}
	if outputType == "" {
		c.errorf("Missing required -t flag. What package output did you want?")
		return 1
	}

	inputFormat, ok := c.Registry.Get(inputType)
	if !ok {
		c.errorf("Invalid input package (-s flag) type %q. Expected one of: %s", inputType, strings.Join(c.Registry.Types(), ", "))
		return 1
	}
	outputFormat, ok := c.Registry.Get(outputType)
	if !ok {
		c.errorf("Invalid output package (-t flag) type %q. Expected one of: %s", outputType, strings.Join(c.Registry.Types(), ", "))
		return 1
	}

	for _, dependency := range values.Strings("dependencies") {
		if strings.Contains(dependency, ",") {
			c.errorf("Dependencies should not include commas. If you want to specify multiple dependencies, use the '-d' flag multiple times.")
			return 1
		}
	}

	if inputsFile := values.String("inputs"); inputsFile != "" && inputType != "dir" {
		c.errorf("--inputs is only valid with -s dir")
		return 1
	}

	workdir := values.String("workdir")
	if workdir == "" {
		workdir = os.TempDir()
	}
	info, err := os.Stat(workdir)
	if err != nil {
		c.errorf("The given workdir %q does not exist.", workdir)
		return 1
	}
	if !info.IsDir() {
		c.errorf("The given workdir %q must be a directory.", workdir)
		return 1
	}

	input := pax.NewPackage(inputFormat, workdir)
	input.Runner = c.Runner
	input.Context = ctx

	var output *pax.Package
	defer func() {
		if values.Bool("debug_workspace") {
			for _, pkg := range []*pax.Package{input, output} {
				if pkg == nil {
					continue
				}
				if root := pkg.StagingRoot(); root != "" {
					fmt.Fprintf(c.Stderr, "Staging directory: %s\n", root)
				}
				if root := pkg.BuildRoot(); root != "" {
					fmt.Fprintf(c.Stderr, "Build directory: %s\n", root)
				}
			}
			return
		}
		input.Cleanup()
		if output != nil {
			output.Cleanup()
		}
	}()

	if err := input.ApplyOptions(values, options); err != nil {
		c.handleError(err, inputType, outputType)
		return 1
	}

	inputArgs := positional
	if inputType == "dir" && len(inputArgs) == 0 && values.Given("chdir") {
		inputArgs = []string{"."}
	}

	var inputLines []string
	if inputsFile := values.String("inputs"); inputsFile != "" {
		lines, err := readLines(inputsFile)
		if err != nil {
			c.errorf("File given for --inputs does not exist (%s)", inputsFile)
			return 1
		}
		inputLines = lines
	}

	if len(inputArgs) == 0 && len(inputLines) == 0 && inputType != "empty" {
		c.errorf("No parameters given. You need to pass additional command arguments so that I know what you want to build packages from.")
		return 1
	}

	if excludeFile := values.String("exclude_file"); excludeFile != "" {
		lines, err := readLines(excludeFile)
		if err != nil {
			c.errorf("File given for --exclude-file does not exist (%s)", excludeFile)
			return 1
		}
		input.Attrs["excludes"] = append(input.Attrs.Strings("excludes"), lines...)
	}

	if multi, ok := inputFormat.(pax.MultiInput); ok {
		if err := multi.InputAll(input, inputArgs); err != nil {
			c.handleError(err, inputType, outputType)
			return 1
		}
	} else {
		for _, arg := range inputArgs {
			if err := input.Input(arg); err != nil {
				c.handleError(err, inputType, outputType)
				return 1
			}
		}
	}

	for _, line := range inputLines {
		if err := input.Input(line); err != nil {
			c.handleError(err, inputType, outputType)
			return 1
		}
	}

	if input.Name == "" {
		c.errorf("No name given for this package (set name with '-n', for example, '-n packagename')")
		return 1
	}

	output, err = pax.Convert(input, outputFormat)
	if err != nil {
		c.handleError(err, inputType, outputType)
		return 1
	}

	if preparer, ok := output.Format().(pax.Preparer); ok {
		if err := preparer.Prepare(output); err != nil {
			c.handleError(err, inputType, outputType)
			return 1
		}
	}

	packageFile := values.String("package")
	if packageFile != "" {
		if info, err := os.Stat(packageFile); err == nil && info.IsDir() {
			packageFile = filepath.Join(packageFile, defaultOutputName(output))
		} else {
			packageFile = output.ToString(packageFile)
		}
	} else {
		packageFile = defaultOutputName(output)
	}

	if err := output.Output(packageFile); err != nil {
		c.handleError(err, inputType, outputType)
		return 1
	}

	if values.Bool("verbose") || values.Bool("debug") {
		fmt.Fprintf(c.Stderr, "Created package: %s\n", packageFile)
	}

	return 0
}

func defaultOutputName(pkg *pax.Package) string {
	if namer, ok := pkg.Format().(pax.OutputNamer); ok {
		return namer.OutputName(pkg, "")
	}
	return pkg.ToString("")
}

func (c *Command) applyEnv(values *flags.Values, options []flags.Option) error {
	for _, option := range options {
		if option.Env == "" || values.Given(option.Key) {
			continue
		}
		if raw, ok := c.LookupEnv(option.Env); ok && raw != "" {
			if err := values.SetFromString(option, raw); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Command) handleError(err error, inputType, outputType string) {
	var notFound *tool.ExecutableNotFoundError
	var failed *tool.ProcessFailedError
	var invalid *pax.InvalidConfigurationError
	var argument *pax.InvalidArgumentError
	var exists *pax.FileAlreadyExistsError
	var missing *pax.ParentDirectoryMissingError

	switch {
	case errors.As(err, &notFound):
		c.errorf("Need executable %q to convert %s to %s", notFound.Program, inputType, outputType)
	case errors.As(err, &failed):
		c.errorf("Process failed: %v", failed)
	case errors.As(err, &invalid):
		c.errorf("Invalid package configuration: %v", invalid)
	case errors.As(err, &argument):
		c.errorf("Invalid package argument: %v", argument)
	case errors.As(err, &exists):
		c.errorf("%v", exists)
	case errors.As(err, &missing):
		c.errorf("%v", missing)
	default:
		c.errorf("%v", err)
	}
}

func (c *Command) errorf(format string, args ...any) {
	fmt.Fprintf(c.Stderr, "pax: "+format+"\n", args...)
}

// Usage writes command help.
func (c *Command) Usage(w io.Writer, options []flags.Option) {
	fmt.Fprintf(w, "pax %s - package building and mangling\n\n", c.Version)
	fmt.Fprintf(w, "Usage:\n  pax -s SOURCE -t TARGET [options] [ARGS] ...\n\n")

	fmt.Fprintln(w, "Package types:")
	if types := c.Registry.Types(); len(types) > 0 {
		fmt.Fprintf(w, "  %s\n", strings.Join(types, ", "))
	} else {
		fmt.Fprintln(w, "  (none registered yet; this build cannot create packages)")
	}

	fmt.Fprintln(w, "\nGeneral options:")
	for _, option := range options {
		if option.Format != "" || option.Hidden {
			continue
		}
		writeOption(w, option)
	}

	for _, format := range c.Registry.Types() {
		var formatOptions []flags.Option
		for _, option := range options {
			if option.Format == format && !option.Hidden {
				formatOptions = append(formatOptions, option)
			}
		}
		if len(formatOptions) == 0 {
			continue
		}
		fmt.Fprintf(w, "\n%s options:\n", format)
		for _, option := range formatOptions {
			writeOption(w, option)
		}
	}
}

func writeOption(w io.Writer, option flags.Option) {
	display := option.Display() + option.Param()
	fmt.Fprintf(w, "  %-34s %s\n", display, option.Usage)
}

func readLines(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines, nil
}
