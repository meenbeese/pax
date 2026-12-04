package format

import (
	"fmt"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

// Empty is a metadata-only package target.
type Empty struct{ pax.NopFormat }

func (Empty) Type() string            { return "empty" }
func (Empty) Options() []flags.Option { return nil }
func (Empty) Input(*pax.Package, string) error {
	return fmt.Errorf("%w: empty cannot read packages", pax.ErrUnsupported)
}
func (Empty) Output(*pax.Package, string) error { return nil }

func (Empty) OutputName(*pax.Package, string) string { return "" }

func (Empty) Prepare(p *pax.Package) error {
	if !p.Attrs.Bool("architecture_given") {
		p.Architecture = "all"
	}
	return nil
}
