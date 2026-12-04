//go:build !unix

package format

import (
	"errors"
	"os"
)

func makeFIFO(string, os.FileMode) error {
	return errors.New("named pipes are not supported on this platform")
}
