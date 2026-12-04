// Package format implements the package formats pax can read and write.
package format

import "github.com/meenbeese/pax/internal/pax"

// All returns every format implemented by this package.
func All() []pax.Format {
	return []pax.Format{
		Dir{},
		Tar{},
		Zip{},
		Deb{},
		RPM{},
		Gem{},
		Python{},
		NPM{},
		CPAN{},
		PEAR{},
		Virtualenv{},
		Sh{},
		Empty{},
		PleaseRun{},
		Puppet{},
		Solaris{},
		P5P{},
		Snap{},
		Pkgin{},
		APK{},
		Pacman{},
		FreeBSD{},
		OSXpkg{},
	}
}

// Registry returns a registry containing all implemented formats.
func Registry() *pax.Registry {
	return pax.NewRegistry(All()...)
}
