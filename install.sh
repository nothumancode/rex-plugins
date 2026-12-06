#!/bin/sh
# Install the Rex plugins on this machine: builds t-rex and rex-dictate
# (plugins/t-rex, plugins/dictation) from source and runs their `install`
# command, which copies them into ~/.local/bin and adds their Rex actions and
# shortcuts, the shell hook, the pi extension and a config, then reloads Rex.
# rex-web installs from its release instead: see plugins/web/README.md.
#
#   ./install.sh              t-rex and rex-dictate
#   ./install.sh t-rex        t-rex alone
#   ./install.sh t-rex --no-pi    anything after the name goes to `install`
#
# Run outside a copy of the repository (piped from curl, say), it clones it
# into ~/.local/share/rex-plugins first, or updates the clone there.
#
# It needs Go 1.27 or later, and uses Nix's or mise's when Go is missing.
# rex-dictate's microphone code also needs a C compiler (on Linux, Nix's
# gcc when there is none); without one it is built without recording.
#
# Run it again to update. `t-rex uninstall` and `rex-dictate uninstall` take
# the plugins out again.
#
# Settings: BIN_DIR (default ~/.local/bin), REX_PLUGINS_REPO (the git URL to
# clone) and REX_PLUGINS_SRC (where to clone it).
set -eu

REPO=${REX_PLUGINS_REPO:-https://github.com/nothumancode/rex-plugins.git}
BIN_DIR=${BIN_DIR:-$HOME/.local/bin}

say() { printf '%s\n' "$*"; }
die() { printf 'install.sh: %s\n' "$*" >&2; exit 1; }

what=all
case "${1:-}" in
  t-rex | trex) what=t-rex; shift ;;
  dictation | rex-dictate | all | both) shift ;;
  -h | --help) sed -n '2,23p' "$0" 2>/dev/null | sed 's/^# \{0,1\}//'; exit 0 ;;
esac

# The source: this copy of the repository, or a clone kept up to date.
src=
case "$0" in
  */install.sh | install.sh)
    here=$(cd "$(dirname "$0")" && pwd)
    if grep -q '^module rex-plugins/t-rex$' "$here/plugins/t-rex/go.mod" 2>/dev/null; then src=$here; fi
    ;;
esac
if [ -z "$src" ]; then
  src=${REX_PLUGINS_SRC:-${XDG_DATA_HOME:-$HOME/.local/share}/rex-plugins}
  command -v git >/dev/null 2>&1 || die "git is needed to fetch the source"
  if [ -d "$src/.git" ]; then
    say "Updating $src"
    git -C "$src" pull --ff-only --quiet || die "could not update $src: fix it, or remove it to clone again"
  else
    say "Cloning $REPO into $src"
    mkdir -p "$(dirname "$src")"
    git clone --quiet --depth 1 "$REPO" "$src" ||
      die "could not clone $REPO (a private repository needs git to be signed in to GitHub, as \`gh auth setup-git\` does)"
  fi
fi
cd "$src"

os=$(uname -s)
exe=
case "$os" in MINGW* | MSYS* | CYGWIN*) exe=.exe ;; esac

# rex-dictate records through cgo, so it needs a C compiler; Xcode's command
# line tools on a Mac.
has_cc() {
  if [ "$os" = Darwin ]; then
    xcode-select -p >/dev/null 2>&1
  else
    command -v "${CC:-cc}" >/dev/null 2>&1 || command -v gcc >/dev/null 2>&1 || command -v clang >/dev/null 2>&1
  fi
}
has() { command -v "$1" >/dev/null 2>&1; }

# Nix supplies Go, and on Linux gcc, when they are missing, as on NixOS.
if [ -z "${REX_PLUGINS_IN_NIX:-}" ] && has nix &&
  { { ! has go && ! has mise; } || { [ "$what" = all ] && [ "$os" = Linux ] && ! has_cc; }; }; then
  say "Using Go and gcc from Nix"
  REX_PLUGINS_IN_NIX=1 exec nix --extra-experimental-features 'nix-command flakes' \
    shell nixpkgs#go nixpkgs#gcc --command sh "$src/install.sh" "$what" "$@"
fi

# Go: on PATH, else mise's.
if has go; then
  go() { command go "$@"; }
elif has mise; then
  say "Go is not installed: using mise's"
  go() { mise exec go@1.27 -- go "$@"; }
else
  die "Go 1.27 or later is needed: https://go.dev/dl/ (or brew install go, or mise use -g go)"
fi
# An older Go fetches the version go.mod asks for, even where a package
# manager turned that off.
export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"

build=$(mktemp -d "${TMPDIR:-/tmp}/rex-plugins.XXXXXX")
trap 'rm -rf "$build"' EXIT INT TERM

say "Building t-rex"
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$build/t-rex$exe" ./plugins/t-rex/cmd/t-rex

if [ "$what" = all ]; then
  if has_cc; then
    say "Building rex-dictate"
    CGO_ENABLED=1 go build -trimpath -buildvcs=false -o "$build/rex-dictate$exe" ./plugins/dictation/cmd/rex-dictate
    if [ -n "${REX_PLUGINS_IN_NIX:-}" ]; then
      # Built with Nix's gcc, rex-dictate runs on that glibc: keep it from
      # Nix's garbage collection.
      root=${XDG_STATE_HOME:-$HOME/.local/state}/rex-dictate/nix-glibc
      mkdir -p "$(dirname "$root")"
      nix --extra-experimental-features 'nix-command flakes' build nixpkgs#glibc.out --out-link "$root" ||
        say "  (could not keep Nix's glibc: if rex-dictate stops starting after a garbage collection, run this again)"
    fi
  else
    say "Building rex-dictate without recording: there is no C compiler"
    say "  (fine for a server that only Rex for iOS reaches; for the microphone, install"
    if [ "$os" = Darwin ]; then
      say "  Xcode's command line tools with xcode-select --install, and run this again)"
    else
      say "  gcc, and run this again)"
    fi
    CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$build/rex-dictate$exe" ./plugins/dictation/cmd/rex-dictate
  fi
  say ""
  # rex-dictate installs the t-rex beside it too.
  "$build/rex-dictate$exe" install --bin-dir "$BIN_DIR" "$@"
else
  say ""
  "$build/t-rex$exe" install --bin-dir "$BIN_DIR" "$@"
fi
