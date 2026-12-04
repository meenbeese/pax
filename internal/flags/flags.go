// Package flags implements pax's command-line option registry and parser.
//
// It is deliberately small and dependency-free. Options are declared once and
// can be reused to build help text, parse arguments, and validate values.
package flags

import "strings"

// Kind is the value type of an option.
type Kind int

const (
	// String options take a single string value.
	String Kind = iota
	// Bool options take no value and may be negated with --no-<name>.
	Bool
	// Int options take a single integer value.
	Int
	// StringSlice options may be repeated; each occurrence appends a value.
	StringSlice
)

// Option describes one command-line flag.
type Option struct {
	// Key is the canonical attribute name, e.g. "output_type".
	Key string
	// Long contains long names without leading dashes, e.g. "output-type".
	Long []string
	// Short contains single-character names without leading dashes, e.g. "t".
	Short []string
	// Kind is the option's value type.
	Kind Kind
	// Usage is the one-line help text.
	Usage string
	// Default is applied when the option is not given. It must match Kind.
	Default any
	// Format is the package type this option belongs to, or "" for general
	// options.
	Format string
	// Env is an environment variable used as a fallback when the flag is not
	// given.
	Env string
	// Normalize optionally rewrites or validates a string value.
	Normalize func(string) (string, error)
	// Hidden hides the option from help output.
	Hidden bool
}

// Key converts a flag name into its canonical attribute key.
//
//	--[no-]deb-user => deb_user
func Key(name string) string {
	name = strings.TrimLeft(name, "-")
	name = strings.TrimPrefix(name, "[no-]")
	return strings.ReplaceAll(name, "-", "_")
}

func clean(name string) string {
	return strings.TrimLeft(name, "-")
}

// Str declares a string option.
func Str(long, usage string) Option {
	return Option{Key: Key(long), Long: []string{clean(long)}, Kind: String, Usage: usage}
}

// BoolOpt declares a boolean option.
func BoolOpt(long, usage string, def bool) Option {
	return Option{Key: Key(long), Long: []string{clean(long)}, Kind: Bool, Usage: usage, Default: def}
}

// IntOpt declares an integer option.
func IntOpt(long, usage string, def int) Option {
	return Option{Key: Key(long), Long: []string{clean(long)}, Kind: Int, Usage: usage, Default: def}
}

// Slice declares a repeatable string option.
func Slice(long, usage string) Option {
	return Option{Key: Key(long), Long: []string{clean(long)}, Kind: StringSlice, Usage: usage, Default: []string{}}
}

// WithShort adds short aliases, e.g. "t" for -t.
func (o Option) WithShort(short ...string) Option {
	o.Short = append([]string(nil), short...)
	return o
}

// WithKey overrides the canonical attribute key.
func (o Option) WithKey(key string) Option {
	o.Key = key
	return o
}

// WithDefault sets the default value.
func (o Option) WithDefault(v any) Option {
	o.Default = v
	return o
}

// WithFormat marks the option as belonging to a package type.
func (o Option) WithFormat(format string) Option {
	o.Format = format
	return o
}

// WithEnv sets an environment-variable fallback.
func (o Option) WithEnv(env string) Option {
	o.Env = env
	return o
}

// WithNormalize sets a value normalizer/validator.
func (o Option) WithNormalize(fn func(string) (string, error)) Option {
	o.Normalize = fn
	return o
}

// Hide excludes the option from help output.
func (o Option) Hide() Option {
	o.Hidden = true
	return o
}

// Param returns a short description of the option's parameter for help output.
func (o Option) Param() string {
	switch o.Kind {
	case String, StringSlice:
		return " VALUE"
	case Int:
		return " N"
	default:
		return ""
	}
}

// Display returns the option names as they appear in help output.
func (o Option) Display() string {
	var names []string
	for _, s := range o.Short {
		names = append(names, "-"+s)
	}
	for _, l := range o.Long {
		switch {
		case o.Kind != Bool:
			names = append(names, "--"+l)
		case strings.HasPrefix(l, "no-"):
			names = append(names, "--"+l)
		default:
			names = append(names, "--[no-]"+l)
		}
	}
	return strings.Join(names, ", ")
}
