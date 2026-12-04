// Package templates exposes the data files used to build packages to Go code.
package templates

import _ "embed"

// RPMFilesystemList is the list of directories owned by the base filesystem
// package. RPM's --auto-add-directories skips these directories.
//
//go:embed rpm/filesystem_list
var RPMFilesystemList []byte
