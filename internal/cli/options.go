package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

// GeneralOptions returns the package-independent command-line options.
func GeneralOptions() []flags.Option {
	return []flags.Option{
		flags.Str("output-type", "the type of package you want to create (deb, rpm, solaris, etc)").WithShort("t"),
		flags.Str("input-type", "the package type to use as input (gem, rpm, python, etc)").WithShort("s"),
		flags.Str("chdir", "Change directory to here before searching for files").WithShort("C"),
		flags.Str("prefix", "A path to prefix files with when building the target package. This may not be necessary for all input packages. For example, the 'gem' type will prefix with your gem directory automatically."),
		flags.Str("package", "The package file path to output.").WithShort("p"),
		flags.BoolOpt("force", "Force output even if it will overwrite an existing file", false).WithShort("f"),
		flags.Str("name", "The name to give to the package").WithShort("n"),
		flags.Str("log", "Set the log level. Values: error, warn, info, debug.").WithKey("log_level").WithNormalize(func(value string) (string, error) {
			value = strings.ToLower(value)
			switch value {
			case "error", "warn", "info", "debug":
				return value, nil
			default:
				return "", fmt.Errorf("invalid log level %q (must be error, warn, info, or debug)", value)
			}
		}),
		flags.BoolOpt("verbose", "Enable verbose output", false),
		flags.BoolOpt("debug", "Enable debug output", false),
		flags.BoolOpt("debug-workspace", "Keep package staging and build directories around for debugging", false),
		flags.Str("version", "The version to give to the package").WithShort("v").WithDefault("1.0"),
		flags.Str("iteration", "The iteration to give to the package. RPM calls this the 'release'. FreeBSD calls it 'PORTREVISION'. Debian calls this 'debian_revision'"),
		flags.Str("epoch", "The epoch value for this package. RPM and Debian calls this 'epoch'."),
		flags.Str("license", "(optional) license name for this package"),
		flags.Str("vendor", "(optional) vendor name for this package"),
		flags.Str("category", "(optional) category this package belongs to").WithDefault("none"),
		flags.Slice("depends", "A dependency. This flag can be specified multiple times.").WithShort("d").WithKey("dependencies"),
		flags.BoolOpt("no-depends", "Do not list any dependencies in this package", false),
		flags.BoolOpt("no-auto-depends", "Do not list any dependencies in this package automatically", false),
		flags.Slice("provides", "What this package provides (usually a name). This flag can be specified multiple times."),
		flags.Slice("conflicts", "Other packages/versions this package conflicts with. This flag can be specified multiple times."),
		flags.Slice("replaces", "Other packages/versions this package replaces. Equivalent of rpm's 'Obsoletes'."),
		flags.Slice("config-files", "Mark a file in the package as being a config file. This flag can be specified multiple times."),
		flags.Slice("directories", "Recursively mark a directory as being owned by the package. This flag can be specified multiple times."),
		flags.Str("architecture", "The architecture name. Usually matches 'uname -m'. Use 'all' or 'native' for automatic values.").WithShort("a"),
		flags.Str("maintainer", "The maintainer of this package.").WithShort("m").WithDefault(pax.DefaultMaintainer()),
		flags.Str("package-name-suffix", "a name suffix to append to package and dependencies.").WithShort("S"),
		flags.BoolOpt("edit", "Edit the package spec before building.", false).WithShort("e"),
		flags.Slice("exclude", "Exclude paths matching pattern (shell wildcard globs valid here).").WithShort("x").WithKey("excludes"),
		flags.Str("exclude-file", "The path to a file containing a newline-separated list of patterns to exclude from input."),
		flags.Str("description", "Add a description for this package. You can include '\\n' sequences to indicate newline breaks.").WithDefault("no description"),
		flags.Str("url", "Add a url for this package.").WithDefault("http://example.com/no-uri-given"),
		flags.Str("inputs", "The path to a file containing a newline-separated list of files and dirs to use as input."),
		flags.Str("post-install", "(DEPRECATED, use --after-install) A script to be run after package installation").WithKey("after_install").Hide(),
		flags.Str("pre-install", "(DEPRECATED, use --before-install) A script to be run before package installation").WithKey("before_install").Hide(),
		flags.Str("post-uninstall", "(DEPRECATED, use --after-remove) A script to be run after package removal").WithKey("after_remove").Hide(),
		flags.Str("pre-uninstall", "(DEPRECATED, use --before-remove) A script to be run before package removal").WithKey("before_remove").Hide(),
		flags.Str("after-install", "A script to be run after package installation"),
		flags.Str("before-install", "A script to be run before package installation"),
		flags.Str("after-remove", "A script to be run after package removal"),
		flags.Str("before-remove", "A script to be run before package removal"),
		flags.Str("after-upgrade", "A script to be run after package upgrade"),
		flags.Str("before-upgrade", "A script to be run before package upgrade"),
		flags.BoolOpt("template-scripts", "Allow scripts to be templated.", false),
		flags.Slice("template-value", "Make KEY=VALUE available as {{.KEY}} in Go text/template scripts. Implies --template-scripts.").WithKey("template_value"),
		flags.Str("workdir", "The directory you want pax to do its work in.").WithDefault(os.TempDir()),
		flags.BoolOpt("source-date-epoch-from-changelog", "Use release date from changelog as timestamp on generated files to reduce nondeterminism.", false),
		flags.Str("source-date-epoch-default", "If no release date otherwise specified, use this value as timestamp on generated files to reduce nondeterminism.").WithEnv("SOURCE_DATE_EPOCH"),
		flags.Str("pax-options-file", "A file that contains additional pax options."),
		flags.BoolOpt("help", "Show this help message.", false).WithShort("h").Hide(),
	}
}
