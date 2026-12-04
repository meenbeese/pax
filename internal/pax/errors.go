package pax

import (
	"errors"
	"fmt"
	"path/filepath"
)

// ErrUnsupported is wrapped by operations a package type does not implement.
var ErrUnsupported = errors.New("unsupported package operation")

// InvalidArgumentError indicates an invalid package setting.
type InvalidArgumentError struct {
	Message string
}

func (e *InvalidArgumentError) Error() string { return e.Message }

// InvalidConfigurationError indicates a package cannot be configured as asked.
type InvalidConfigurationError struct {
	Message string
}

func (e *InvalidConfigurationError) Error() string { return e.Message }

// FileAlreadyExistsError indicates that an output path already exists.
type FileAlreadyExistsError struct {
	Path string
}

func (e *FileAlreadyExistsError) Error() string {
	return "File already exists, refusing to continue: " + e.Path
}

// ParentDirectoryMissingError indicates that an output path's parent is absent.
type ParentDirectoryMissingError struct {
	Path string
}

func (e *ParentDirectoryMissingError) Error() string {
	return fmt.Sprintf("Parent directory does not exist: %s - cannot write to %s", filepath.Dir(e.Path), e.Path)
}

// NamedPipeCannotBeCopiedError indicates that a FIFO cannot be staged.
type NamedPipeCannotBeCopiedError struct {
	Path string
}

func (e *NamedPipeCannotBeCopiedError) Error() string {
	return "unable to copy named pipe (mkfifo is unavailable): " + e.Path
}

// UnsupportedSpecialFileError indicates that a device node or other special
// file cannot be staged.
type UnsupportedSpecialFileError struct {
	Path string
	Mode string
}

func (e *UnsupportedSpecialFileError) Error() string {
	return fmt.Sprintf("file is a special file pax cannot copy (%s): %s", e.Mode, e.Path)
}
