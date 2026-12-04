# Command-line reference

Generated from the Go CLI. Run `make docs` after changing CLI options.

```text
pax 1.0 - package building and mangling

Usage:
  pax -s SOURCE -t TARGET [options] [ARGS] ...

Package types:
  apk, cpan, deb, dir, empty, freebsd, gem, npm, osxpkg, p5p, pacman, pear, pkgin, pleaserun, puppet, python, rpm, sh, snap, solaris, tar, virtualenv, zip

General options:
  -t, --output-type VALUE            the type of package you want to create (deb, rpm, solaris, etc)
  -s, --input-type VALUE             the package type to use as input (gem, rpm, python, etc)
  -C, --chdir VALUE                  Change directory to here before searching for files
  --prefix VALUE                     A path to prefix files with when building the target package. This may not be necessary for all input packages. For example, the 'gem' type will prefix with your gem directory automatically.
  -p, --package VALUE                The package file path to output.
  -f, --[no-]force                   Force output even if it will overwrite an existing file
  -n, --name VALUE                   The name to give to the package
  --log VALUE                        Set the log level. Values: error, warn, info, debug.
  --[no-]verbose                     Enable verbose output
  --[no-]debug                       Enable debug output
  --[no-]debug-workspace             Keep package staging and build directories around for debugging
  -v, --version VALUE                The version to give to the package
  --iteration VALUE                  The iteration to give to the package. RPM calls this the 'release'. FreeBSD calls it 'PORTREVISION'. Debian calls this 'debian_revision'
  --epoch VALUE                      The epoch value for this package. RPM and Debian calls this 'epoch'.
  --license VALUE                    (optional) license name for this package
  --vendor VALUE                     (optional) vendor name for this package
  --category VALUE                   (optional) category this package belongs to
  -d, --depends VALUE                A dependency. This flag can be specified multiple times.
  --no-depends                       Do not list any dependencies in this package
  --no-auto-depends                  Do not list any dependencies in this package automatically
  --provides VALUE                   What this package provides (usually a name). This flag can be specified multiple times.
  --conflicts VALUE                  Other packages/versions this package conflicts with. This flag can be specified multiple times.
  --replaces VALUE                   Other packages/versions this package replaces. Equivalent of rpm's 'Obsoletes'.
  --config-files VALUE               Mark a file in the package as being a config file. This flag can be specified multiple times.
  --directories VALUE                Recursively mark a directory as being owned by the package. This flag can be specified multiple times.
  -a, --architecture VALUE           The architecture name. Usually matches 'uname -m'. Use 'all' or 'native' for automatic values.
  -m, --maintainer VALUE             The maintainer of this package.
  -S, --package-name-suffix VALUE    a name suffix to append to package and dependencies.
  -e, --[no-]edit                    Edit the package spec before building.
  -x, --exclude VALUE                Exclude paths matching pattern (shell wildcard globs valid here).
  --exclude-file VALUE               The path to a file containing a newline-separated list of patterns to exclude from input.
  --description VALUE                Add a description for this package. You can include '\n' sequences to indicate newline breaks.
  --url VALUE                        Add a url for this package.
  --inputs VALUE                     The path to a file containing a newline-separated list of files and dirs to use as input.
  --after-install VALUE              A script to be run after package installation
  --before-install VALUE             A script to be run before package installation
  --after-remove VALUE               A script to be run after package removal
  --before-remove VALUE              A script to be run before package removal
  --after-upgrade VALUE              A script to be run after package upgrade
  --before-upgrade VALUE             A script to be run before package upgrade
  --[no-]template-scripts            Allow scripts to be templated.
  --template-value VALUE             Make KEY=VALUE available as {{.KEY}} in Go text/template scripts. Implies --template-scripts.
  --workdir VALUE                    The directory you want pax to do its work in.
  --[no-]source-date-epoch-from-changelog Use release date from changelog as timestamp on generated files to reduce nondeterminism.
  --source-date-epoch-default VALUE  If no release date otherwise specified, use this value as timestamp on generated files to reduce nondeterminism.
  --pax-options-file VALUE           A file that contains additional pax options.

cpan options:
  --cpan-perl-bin VALUE              Perl executable
  --cpan-cpanm-bin VALUE             cpanm executable
  --cpan-mirror VALUE                CPAN mirror
  --[no-]cpan-mirror-only            Only use the specified mirror
  --cpan-package-name-prefix VALUE   Package name prefix
  --cpan-disable-dependency VALUE    Perl dependency to omit
  --[no-]cpan-test                   Run module tests
  --[no-]cpan-verbose                Produce verbose cpanm output
  --cpan-perl-lib-path VALUE         Target Perl library path
  --[no-]cpan-sandbox-non-core       Sandbox non-core modules
  --[no-]cpan-cpanm-force            Pass --force to cpanm
  --cpan-metacpan-api-url VALUE      MetaCPAN API URL

deb options:
  --[no-]deb-ignore-iteration-in-dependencies For '=' (equal) dependencies, allow iterations on the specified version. Default is to be specific.
  --deb-build-depends VALUE          Add DEPENDENCY as a Build-Depends
  --deb-pre-depends VALUE            Add DEPENDENCY as a Pre-Depends
  --deb-compression VALUE            The compression type to use, must be one of gz, bzip2, xz, zst, none.
  --deb-compression-level N          Select a compression level. 0 is none or minimal. 9 is max compression.
  --deb-dist VALUE                   Set the deb distribution.
  --deb-custom-control VALUE         Custom version of the Debian control file.
  --deb-config VALUE                 Add SCRIPTPATH as debconf config file.
  --deb-templates VALUE              Add FILEPATH as debconf templates file.
  --deb-installed-size N             The installed size, in kilobytes. If omitted, this will be calculated automatically.
  --deb-priority VALUE               The debian package 'priority' value.
  --[no-]deb-use-file-permissions    Use existing file permissions when defining ownership and modes.
  --deb-user VALUE                   The owner of files in this package.
  --deb-group VALUE                  The group owner of files in this package.
  --deb-changelog VALUE              Add FILEPATH as debian changelog.
  --[no-]deb-generate-changes        Generate PACKAGENAME.changes file.
  --deb-upstream-changelog VALUE     Add FILEPATH as upstream changelog.
  --deb-recommends VALUE             Add PACKAGE to Recommends
  --deb-suggests VALUE               Add PACKAGE to Suggests
  --deb-meta-file VALUE              Add FILEPATH to DEBIAN directory
  --deb-interest VALUE               Package is interested in EVENT trigger
  --deb-activate VALUE               Package activates EVENT trigger
  --deb-interest-noawait VALUE       Package is interested in EVENT trigger without awaiting
  --deb-activate-noawait VALUE       Package activates EVENT trigger
  --deb-field VALUE                  Add custom field to the control file
  --[no-]deb-no-default-config-files Do not add all files in /etc as configuration files by default for Debian packages.
  --[no-]deb-auto-config-files       Init script and default configuration files will be labeled as configuration files for Debian packages.
  --deb-shlibs VALUE                 Include control/shlibs content.
  --deb-init VALUE                   Add FILEPATH as an init script
  --deb-default VALUE                Add FILEPATH as /etc/default configuration
  --deb-upstart VALUE                Add FILEPATH as an upstart script
  --deb-systemd VALUE                Add FILEPATH as a systemd script
  --deb-systemd-path VALUE           Relative path to the systemd service directory
  --[no-]deb-systemd-enable          Enable service on install or upgrade.
  --[no-]deb-systemd-auto-start      Start service after install or upgrade.
  --[no-]deb-systemd-restart-after-upgrade Restart service after upgrade.
  --deb-after-purge VALUE            A script to be run after package removal to purge remaining (config) files.
  --[no-]deb-maintainerscripts-force-errorchecks Activate errexit shell option according to lintian.

freebsd options:
  --freebsd-origin VALUE             FreeBSD pkg origin
  --freebsd-osversion VALUE          FreeBSD operating system version

gem options:
  --gem-bin-path VALUE               The directory to install gem executables
  --gem-package-name-prefix VALUE    Name prefix for gem packages
  --gem-package-prefix VALUE         (Deprecated) Name prefix for gem packages
  --gem VALUE                        Path to the gem executable
  --gem-shebang VALUE                Replace executable shebangs
  --[no-]gem-fix-name                Prefix the target package name
  --[no-]gem-fix-dependencies        Prefix dependency names
  --[no-]gem-env-shebang             Rewrite executable shebangs to use env
  --[no-]gem-prerelease              Allow prerelease gem versions
  --gem-disable-dependency VALUE     Gem dependency to omit
  --[no-]gem-embed-dependencies      Install gem dependencies
  --[no-]gem-version-bins            Append the package version to executables
  --gem-stagingdir VALUE             Temporary gem staging directory
  --gem-git-repo VALUE               Git repository used instead of RubyGems
  --gem-git-branch VALUE             Git branch used for a gem repository

npm options:
  --npm-bin VALUE                    npm executable
  --npm-package-name-prefix VALUE    Package name prefix
  --npm-registry VALUE               npm registry

osxpkg options:
  --osxpkg-identifier-prefix VALUE   Reverse-domain prefix for the package identifier
  --[no-]osxpkg-payload-free         Build a package with no payload
  --osxpkg-ownership VALUE           pkgbuild ownership mode
  --osxpkg-postinstall-action VALUE  Installer action after package installation
  --osxpkg-dont-obsolete VALUE       Path not to obsolete in the installer

p5p options:
  --p5p-user VALUE                   Default package file owner
  --p5p-group VALUE                  Default package file group
  --zonetype VALUE                   Solaris zone types
  --publisher VALUE                  IPS package publisher
  --[no-]lint                        Run pkglint validation
  --[no-]validate                    Validate package by installing it

pacman options:
  --pacman-optional-depends VALUE    Optional Pacman dependency
  --[no-]pacman-use-file-permissions Preserve staged file ownership in the archive
  --pacman-user VALUE                Default Pacman archive owner
  --pacman-group VALUE               Default Pacman archive group
  --pacman-compression VALUE         Pacman archive compression (gz, bzip2, xz, zstd, or none)

pear options:
  --pear-package-name-prefix VALUE   Package name prefix
  --pear-channel VALUE               PEAR channel URL
  --[no-]pear-channel-update         Run pear channel-update
  --pear-bin-dir VALUE               Directory for PEAR executables
  --pear-php-bin VALUE               PHP executable
  --pear-php-dir VALUE               PHP library directory
  --pear-data-dir VALUE              PEAR data directory

pleaserun options:
  --pleaserun-name VALUE             Service name
  --user VALUE                       User to run the service as
  --pleaserun-group VALUE            Group to run the service as

python options:
  --python-bin VALUE                 Python executable
  --python-pip VALUE                 pip executable
  --python-pypi VALUE                PyPI index URL
  --python-trusted-host VALUE        Trusted PyPI host
  --python-package-name-prefix VALUE Package name prefix
  --[no-]python-fix-name             Prefix package names
  --[no-]python-fix-dependencies     Prefix dependency names
  --[no-]python-downcase-name        Lowercase package names
  --[no-]python-downcase-dependencies Lowercase dependency names
  --[no-]python-dependencies         Include Python requirements
  --[no-]python-obey-requirements-txt Use requirements.txt instead of metadata
  --python-disable-dependency VALUE  Python dependency to omit
  --[no-]python-internal-pip         Use python -m pip
  --python-setup-py-arguments VALUE  Deprecated setup.py arguments

rpm options:
  --[no-]rpm-use-file-permissions    Use existing file permissions when defining ownership and modes.
  --rpm-user VALUE                   Set the user to USER in the %files section. Overrides the user when used with use-file-permissions setting.
  --rpm-group VALUE                  Set the group to GROUP in the %files section. Overrides the group when used with use-file-permissions setting.
  --rpm-defattrfile VALUE            Set the default file mode (%defattr).
  --rpm-defattrdir VALUE             Set the default dir mode (%defattr).
  --rpm-rpmbuild-define VALUE        Pass a --define argument to rpmbuild using the compatibility build path.
  --rpm-dist VALUE                   Set the rpm distribution.
  --rpm-digest VALUE                 Select a digest algorithm. md5 works on the most platforms.
  --rpm-compression-level N          Select a compression level. 0 is store-only. 9 is max compression.
  --rpm-compression VALUE            Select a compression method; bzip2 requires rpmbuild.
  --rpm-os VALUE                     The operating system to target this rpm for.
  --rpm-changelog VALUE              Add changelog from FILEPATH contents.
  --rpm-summary VALUE                Set the RPM summary. Overrides the first line on the description if set.
  --[no-]rpm-sign                    Sign RPM output using GPG.
  --[no-]rpm-auto-add-directories    Auto add directories not part of filesystem.
  --rpm-auto-add-exclude-directories VALUE Additional directories ignored by '--rpm-auto-add-directories' flag.
  --[no-]rpm-autoreqprov             Enable RPM's AutoReqProv option.
  --[no-]rpm-autoreq                 Enable RPM's AutoReq option.
  --[no-]rpm-autoprov                Enable RPM's AutoProv option.
  --rpm-attr VALUE                   Set the attribute for a file (%attr).
  --rpm-init VALUE                   Add FILEPATH as an init script.
  --rpm-filter-from-provides VALUE   Set %filter_from_provides to the supplied REGEX.
  --rpm-filter-from-requires VALUE   Set %filter_from_requires to the supplied REGEX.
  --rpm-tag VALUE                    Adds a custom tag in the spec file as is.
  --[no-]rpm-ignore-iteration-in-dependencies For '=' (equal) dependencies, allow iterations on the specified version.
  --[no-]rpm-verbatim-gem-dependencies When converting from a gem, leave the old pax 0.4.x style dependency names.
  --[no-]rpm-macro-expansion         install-time macro expansion in %pre %post %preun %postun scripts.
  --rpm-verifyscript VALUE           A script to be run on verification.
  --rpm-pretrans VALUE               pretrans script.
  --rpm-posttrans VALUE              posttrans script.
  --rpm-trigger-before-install VALUE Adds a rpm trigger script located in FILEPATH.
  --rpm-trigger-after-install VALUE  Adds a rpm trigger script located in FILEPATH.
  --rpm-trigger-before-uninstall VALUE Adds a rpm trigger script located in FILEPATH.
  --rpm-trigger-after-target-uninstall VALUE Adds a rpm trigger script located in FILEPATH.
  --[no-]rpm-old-perl-dependency-name Use older 'perl' dependency name.

snap options:
  --yaml VALUE                       Custom snap.yaml file
  --confinement VALUE                Snap confinement mode
  --grade VALUE                      Snap grade

solaris options:
  --solaris-user VALUE               Default package file owner
  --solaris-group VALUE              Default package file group

virtualenv options:
  --virtualenv-pypi VALUE            PyPI index URL
  --virtualenv-package-name-prefix VALUE Package name prefix
  --virtualenv-install-location VALUE Deprecated default virtualenv install location
  --[no-]virtualenv-fix-name         Prefix the target package name
  --virtualenv-other-files-dir VALUE Directory with additional files to include
  --virtualenv-pypi-extra-url VALUE  Additional PyPI index URL
  --[no-]virtualenv-setup-install    Run setup.py install after creating the virtualenv
  --[no-]virtualenv-system-site-packages Allow access to global site-packages
  --virtualenv-find-links VALUE      Additional pip find-links URL or directory
```
