package pax

import (
	"fmt"
	"sort"

	"github.com/meenbeese/pax/internal/flags"
)

// Format is a package type implementation.
//
// Formats are stateless: all per-package state lives on *Package. Registry
// keeps one instance of each format.
type Format interface {
	// Type returns the package type name, e.g. "deb".
	Type() string
	// Options returns the package-type-specific flags.
	Options() []flags.Option
	// Input adds one source argument to the package.
	Input(p *Package, arg string) error
	// Output writes the package to path.
	Output(p *Package, path string) error
	// ConvertedFrom is called after a package is converted into this format.
	ConvertedFrom(p *Package, from *Package) error
}

// NopFormat can be embedded by formats that need no conversion hook.
type NopFormat struct{}

// ConvertedFrom does nothing.
func (NopFormat) ConvertedFrom(*Package, *Package) error { return nil }

// MultiInput is implemented by formats that consume all positional arguments
// at once instead of one argument at a time (for example pleaserun).
type MultiInput interface {
	InputAll(p *Package, args []string) error
}

// Preparer is implemented by formats that normalize metadata before the output
// name is calculated. For example, deb lowercases package names and rpm
// translates native architectures.
type Preparer interface {
	Prepare(p *Package) error
}

// OutputNamer is implemented by formats with a non-default output filename
// format. The format argument follows Package.ToString's token syntax; an empty
// format means the package type's default.
type OutputNamer interface {
	OutputName(p *Package, format string) string
}

// Registry holds the known package formats.
type Registry struct {
	formats map[string]Format
}

// NewRegistry creates a registry from the given formats.
func NewRegistry(formats ...Format) *Registry {
	r := &Registry{formats: make(map[string]Format)}
	for _, format := range formats {
		if err := r.Register(format); err != nil {
			panic(err)
		}
	}
	return r
}

// Register adds a format. It rejects duplicate type names.
func (r *Registry) Register(format Format) error {
	if format == nil {
		return fmt.Errorf("cannot register nil format")
	}
	name := format.Type()
	if name == "" {
		return fmt.Errorf("cannot register format with empty type")
	}
	if _, exists := r.formats[name]; exists {
		return fmt.Errorf("duplicate package type %q", name)
	}
	r.formats[name] = format
	return nil
}

// Get looks up a format by type.
func (r *Registry) Get(name string) (Format, bool) {
	format, ok := r.formats[name]
	return format, ok
}

// Types returns the registered type names in sorted order.
func (r *Registry) Types() []string {
	names := make([]string, 0, len(r.formats))
	for name := range r.formats {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Options returns all format-specific options.
func (r *Registry) Options() []flags.Option {
	var options []flags.Option
	names := r.Types()
	for _, name := range names {
		options = append(options, r.formats[name].Options()...)
	}
	return options
}

// Convert converts from into a package of the target format.
func Convert(from *Package, to Format) (*Package, error) {
	if err := from.Exclude(); err != nil {
		return nil, err
	}

	pkg := NewPackage(to, from.Workdir)
	pkg.Runner = from.Runner
	pkg.Context = from.Context
	pkg.CopyMetaFrom(from)

	for key, value := range from.Attrs {
		pkg.Attrs[key] = value
	}
	pkg.SetStagingRoot(from.StagingRoot())

	if err := to.ConvertedFrom(pkg, from); err != nil {
		return nil, err
	}
	return pkg, nil
}
