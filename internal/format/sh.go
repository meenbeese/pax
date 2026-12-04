package format

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/meenbeese/pax/internal/flags"
	"github.com/meenbeese/pax/internal/pax"
)

// Sh writes self-extracting shell installers.
type Sh struct{ pax.NopFormat }

func (Sh) Type() string            { return "sh" }
func (Sh) Options() []flags.Option { return nil }

func (Sh) Input(*pax.Package, string) error {
	return fmt.Errorf("%w: sh cannot read packages", pax.ErrUnsupported)
}

func (Sh) OutputName(p *pax.Package, format string) string {
	if format == "" {
		return p.Name + ".sh"
	}
	return p.ToString(format)
}

func (Sh) Output(p *pax.Package, path string) (err error) {
	if err := p.OutputCheck(path); err != nil {
		return err
	}
	root, err := p.StagingPath()
	if err != nil {
		return err
	}
	if p.HasScript("after_install") {
		script, err := p.Script("after_install")
		if err != nil {
			return err
		}
		meta := filepath.Join(root, ".pax")
		if err := os.MkdirAll(meta, 0755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(meta, "after_install"), []byte(script), 0755); err != nil {
			return err
		}
	}

	beforeInstall := ""
	if p.HasScript("before_install") {
		beforeInstall, err = p.Script("before_install")
		if err != nil {
			return err
		}
	}
	output, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := output.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if _, err = io.WriteString(output, shInstaller(p.Name, beforeInstall)); err != nil {
		return err
	}
	if err = writeTarArchive(root, output, sourceDateEpoch(p), &tarOwner{UID: 0, GID: 0}); err != nil {
		return fmt.Errorf("write shell installer payload: %w", err)
	}
	return output.Chmod(0755)
}

func shInstaller(name, beforeInstall string) string {
	if beforeInstall == "" {
		beforeInstall = ":"
	}
	var b strings.Builder
	b.WriteString(`#!/bin/sh
set -eu

INSTALL_ROOT=""
UNPACK_ONLY=0

usage() {
  echo "Usage: $0 [-i DIRECTORY] [-u] [-h]"
}

while getopts "i:uh" option; do
  case "$option" in
    i) INSTALL_ROOT=$OPTARG ;;
    u) UNPACK_ONLY=1 ;;
    h) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
  esac
done

if [ -z "$INSTALL_ROOT" ]; then
  INSTALL_ROOT=$(basename "$0")
  INSTALL_ROOT=${INSTALL_ROOT%.*}
fi

INSTALL_DIR=$INSTALL_ROOT
export INSTALL_ROOT INSTALL_DIR

mkdir -p "$INSTALL_ROOT"

pre_install() {
`)
	b.WriteString(beforeInstall)
	if !strings.HasSuffix(beforeInstall, "\n") {
		b.WriteByte('\n')
	}
	b.WriteString(`}

pre_install
archive_line=$(grep -a -n -m1 '^__ARCHIVE__$' "$0" | cut -d: -f1)
if [ -z "$archive_line" ]; then
  echo "Archive marker not found" >&2
  exit 1
fi
tail -n +"$((archive_line + 1))" "$0" | tar -C "$INSTALL_ROOT" -xf -

if [ "$UNPACK_ONLY" -eq 1 ]; then
  echo "Unpacking complete"
elif [ -r "$INSTALL_ROOT/.pax/after_install" ]; then
  chmod +x "$INSTALL_ROOT/.pax/after_install"
  "$INSTALL_ROOT/.pax/after_install"
fi
exit 0

__METADATA__
`)
	if name != "" {
		fmt.Fprintf(&b, "name=%q\n", name)
	}
	b.WriteString("__ARCHIVE__\n")
	return b.String()
}
