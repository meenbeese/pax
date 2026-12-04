# Pax

Pax builds and converts software packages. The Go CLI is the sole
implementation; format-specific external tool requirements are listed below.

## Install

Download a platform archive from the
[GitHub Releases](https://github.com/meenbeese/pax/releases) page, extract it,
and place `pax` (or `pax.exe`) on your `PATH`. Release archives include the
CLI reference and license.

Or build from source with Go 1.24 or newer:

```sh
make build
./build/pax --help
```

On supported Ruby platforms, install the prebuilt CLI from RubyGems:

```sh
gem install pax-cli
pax --help
```

The gem includes a native CLI binary for Linux, macOS, and Windows on amd64
and arm64. Release tags publish the platform gems to RubyGems; repository
maintainers must configure the `RUBYGEMS_API_KEY` GitHub Actions secret.

`make install` installs the binary into Go's configured `GOBIN` (or
`GOPATH/bin`). To build a container image, run `make docker-build`.
The image runs as a non-root user; when mounting local files, pass your host
UID/GID with `--user "$(id -u):$(id -g)"` to make output files editable.

## Usage

Create a Debian package from a directory:

```sh
pax -s dir -t deb -n my-package -v 1.0 path/to/files
```

Convert an existing RPM to a tar archive:

```sh
pax -s rpm -t tar path/to/package.rpm
```

Use `pax --help` for all options. The generated
[CLI reference](docs/CLI.md) lists the current flags. `PAXOPTS`, `.pax`
configuration files, `--pax-options-file`, and `PAX_EDITOR` are supported.

## Format support

### Input formats

| Format | Notes |
| --- | --- |
| `cpan` | Local Perl distributions or module names resolved through MetaCPAN; builds and stages distributions using cpanm and Perl build tools. |
| `deb` | Debian packages. |
| `dir` | Directory trees. |
| `gem` | RubyGems packages. |
| `npm` | npm packages. |
| `osxpkg` | Flat macOS installer packages; requires macOS `pkgutil`. |
| `pacman` | Arch Linux package archives. |
| `pear` | PEAR packages. |
| `pleaserun` | A command and arguments used to generate service manifests. |
| `python` | Wheels, source distributions, and source directories. |
| `rpm` | RPM packages; bzip2 payloads and `--rpm-rpmbuild-define` require `rpmbuild`, while `--rpm-sign` requires GPG. |
| `snap` | Snap packages; requires `unsquashfs`. |
| `tar` | Tar archives, including supported compressed tar formats. |
| `virtualenv` | Python environments built from package specifications or requirements files. |
| `zip` | ZIP archives. |

### Output formats

| Format | Notes |
| --- | --- |
| `apk` | Alpine packages; package signing is not performed. |
| `deb` | Debian packages. |
| `dir` | Directory trees. |
| `empty` | Metadata-only output. |
| `freebsd` | FreeBSD txz package archives. |
| `osxpkg` | Flat macOS packages; requires macOS `pkgbuild`. |
| `p5p` | Solaris IPS package archives; requires IPS tools. |
| `pacman` | Arch Linux package archives; requires `bsdtar` and `du`. |
| `pkgin` | NetBSD pkgin archives; requires `pkg_info` and `pkg_create`. |
| `puppet` | Puppet module directories. |
| `rpm` | RPM packages. |
| `sh` | Self-extracting shell installers. |
| `snap` | Snap packages; requires `mksquashfs`. |
| `solaris` | Solaris SVR4 packages; requires `pkgproto`, `pkgmk`, and `pkgtrans`. |
| `tar` | Tar archives. |
| `zip` | ZIP archives. |

Some input formats also need their ecosystem tools: `gem` uses RubyGems,
`python` uses pip, `npm` uses npm, `cpan` uses cpanm and Perl build tools,
`pear` uses PEAR, and `virtualenv` uses virtualenv-related tooling. The Docker
image includes common Linux ecosystem tools; Solaris, NetBSD, and macOS package
tools are platform specific and must be run on their supported systems.
RPM output is native by default. `rpmbuild` is used only for bzip2 payloads or
custom `--rpm-rpmbuild-define` values; native `--rpm-sign` uses GPG.

## Script templates

With `--template-scripts`, script contents are rendered as Go
`text/template`, not Ruby ERB. For example, replace `<%= name %>` with
`{{.name}}`. Values passed with `--template-value KEY=VALUE` are available as
`{{.KEY}}`; keys that are not valid Go identifiers can be accessed with
`{{index . "key-with-dashes"}}`.

## Development

```sh
make test
make vet
make check
make docs
```

`make docs` regenerates the CLI reference from the Go command. GitHub Actions
runs tests and vet on Linux and macOS, builds the container image, and creates
cross-platform release archives when a `v*` tag is pushed. A release tag
publishes GitHub release artifacts and the platform gems to RubyGems when the
`RUBYGEMS_API_KEY` secret is configured.

The Go CLI is the only implementation shipped by this repository. Some formats
require ecosystem or platform tools at runtime, as noted in the format tables.
