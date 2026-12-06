#!/bin/sh
# Install t-rex and rex-dictate on this machine: puts the programs in
# ~/.local/bin and runs their `install` command, which adds their Rex
# actions and shortcuts, the shell hook, the pi extension and a config, then
# reloads Rex. rex-web and rex-doppler have installers of their own: see
# plugins/web/README.md and plugins/doppler/README.md.
#
#   curl -fsSL https://raw.githubusercontent.com/nothumancode/rex-plugins/main/install.sh | sh
#   curl -fsSL …/install.sh | sh -s -- t-rex        t-rex alone
#   ./install.sh                     from a copy of the repository: builds it
#   ./install.sh t-rex --no-pi       anything after the name goes to `install`
#   ./install.sh --from-source       build, even piped from curl
#
# Piped from curl, it downloads the programs for this machine from the
# newest release on GitHub (rex-dictate-v… has both, t-rex-v… has t-rex),
# checks them against the release's SHA256SUMS and installs them: no Go or
# C compiler needed. On Linux, the released rex-dictate has no microphone
# support, which a Linux machine doesn't need with Rex (it is a server, and
# Rex for Mac, Windows and iOS hear you where you are); --from-source on a
# Linux machine with a C compiler builds it with the microphone.
#
# From a copy of the repository, with --from-source, or where there is no
# release for this machine, it builds them: from that copy, or from a clone
# it keeps in ~/.local/share/rex-plugins. That needs Go 1.27 or later (it
# uses Nix's or mise's when Go is missing); rex-dictate's microphone code
# also needs a C compiler (on Linux, Nix's gcc when there is none), without
# which it is built without recording.
#
# Run it again to update. `t-rex uninstall` and `rex-dictate uninstall` take
# the plugins out again.
#
# Settings: BIN_DIR (default ~/.local/bin), REX_PLUGINS_TAG (the release to
# install, such as rex-dictate-v0.1.0; default the newest), and for a mirror
# or a test REX_PLUGINS_RELEASES (where the release files are), and
# REX_PLUGINS_REPO and REX_PLUGINS_SRC (the git URL to clone, and where).
set -eu

REPO=${REX_PLUGINS_REPO:-https://github.com/nothumancode/rex-plugins.git}
RELEASES=${REX_PLUGINS_RELEASES:-https://github.com/nothumancode/rex-plugins/releases/download}
API=https://api.github.com/repos/nothumancode/rex-plugins/releases

say() { printf '%s\n' "$*"; }
die() { printf 'install.sh: %s\n' "$*" >&2; exit 1; }
has() { command -v "$1" >/dev/null 2>&1; }

# --from-source, wherever it is, is this script's; the rest goes on.
from_source=
for a in "$@"; do
  shift
  case $a in
    --from-source) from_source=1 ;;
    *) set -- "$@" "$a" ;;
  esac
done

what=all
case "${1:-}" in
  t-rex | trex) what=t-rex; shift ;;
  dictation | rex-dictate | all | both) shift ;;
  -h | --help)
    if [ -f "$0" ]; then awk 'NR > 1 && /^#/ { sub(/^# ?/, ""); print; next } NR > 1 { exit }' "$0"; else say "See https://github.com/nothumancode/rex-plugins#install"; fi
    exit 0 ;;
esac

# BIN_DIR, when set, goes to `install`; otherwise it uses ~/.local/bin.
if [ -n "${BIN_DIR:-}" ]; then set -- --bin-dir "$BIN_DIR" "$@"; fi

os=$(uname -s)
exe=
case "$os" in MINGW* | MSYS* | CYGWIN*) exe=.exe ;; esac

work=$(mktemp -d "${TMPDIR:-/tmp}/rex-plugins.XXXXXX")
trap 'rm -rf "$work"' EXIT INT TERM

# A copy of the repository, when this script is in one.
checkout=
case "$0" in
  */install.sh | install.sh)
    here=$(cd "$(dirname "$0")" && pwd)
    if grep -q '^module rex-plugins/t-rex$' "$here/plugins/t-rex/go.mod" 2>/dev/null; then checkout=$here; fi
    ;;
esac

sha256() {
  if has sha256sum; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1
}

# from_release downloads the programs for this machine from the release
# into $work and prints the one to run. It returns 1 when there is no
# release for this machine, and 3 when a download fails or doesn't match
# its checksum, which stops the install.
from_release() {
  case "$os" in
    Darwin) goos=darwin ;;
    Linux) goos=linux ;;
    MINGW* | MSYS* | CYGWIN*) goos=windows ;;
    *) return 1 ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) goarch=amd64 ;;
    arm64 | aarch64) goarch=arm64 ;;
    *) return 1 ;;
  esac
  has curl || return 1
  main=rex-dictate names="rex-dictate t-rex"
  [ "$what" = t-rex ] && main=t-rex names=t-rex
  tag=${REX_PLUGINS_TAG:-}
  if [ -z "$tag" ]; then
    # The highest version among $main's releases (rex-web's are listed too,
    # and the list isn't in release order).
    v=$(curl -fsSL "$API?per_page=100" 2>/dev/null | grep -o "\"tag_name\": *\"$main-v[0-9][^\"]*\"" |
      sed "s/.*\"$main-v\\([^\"]*\\)\"\$/\\1/" | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1) || true
    [ -n "$v" ] || { say "No release of $main found at $API" >&2; return 1; }
    tag=$main-v$v
  fi
  curl -fsSL -o "$work/SHA256SUMS" "$RELEASES/$tag/SHA256SUMS" 2>/dev/null || { say "Can't get $tag's SHA256SUMS from $RELEASES" >&2; return 1; }
  for n in $names; do
    f=$n-$goos-$goarch$exe
    grep -q "[ *]$f\$" "$work/SHA256SUMS" || { say "$tag has no $f" >&2; return 1; }
  done
  say "Downloading $names for $goos/$goarch from the release $tag" >&2
  for n in $names; do
    f=$n-$goos-$goarch$exe
    curl -fsSL -o "$work/$f" "$RELEASES/$tag/$f" || { say "install.sh: could not download $f from $RELEASES/$tag" >&2; return 3; }
    want=$(grep "[ *]$f\$" "$work/SHA256SUMS" | cut -d' ' -f1)
    [ "$(sha256 "$work/$f")" = "$want" ] ||
      { say "install.sh: $f from $tag doesn't match its checksum: not installing it" >&2; return 3; }
    chmod +x "$work/$f"
  done
  printf '%s\n' "$work/$main-$goos-$goarch$exe"
}

if [ -z "$checkout" ] && [ -z "$from_source" ]; then
  status=0
  prog=$(from_release) || status=$?
  if [ "$status" = 0 ]; then
    say ""
    # rex-dictate installs the t-rex beside it too. Not exec: the trap
    # removes the downloads afterwards.
    status=0
    "$prog" install "$@" || status=$?
    exit "$status"
  fi
  [ "$status" = 1 ] || exit 1
  say "Building from source instead"
fi

# The source: this copy of the repository, or a clone kept up to date.
src=$checkout
if [ -z "$src" ]; then
  src=${REX_PLUGINS_SRC:-${XDG_DATA_HOME:-$HOME/.local/share}/rex-plugins}
  has git || die "git is needed to fetch the source"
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

# rex-dictate records through cgo, so it needs a C compiler; Xcode's command
# line tools on a Mac.
has_cc() {
  if [ "$os" = Darwin ]; then
    xcode-select -p >/dev/null 2>&1
  else
    command -v "${CC:-cc}" >/dev/null 2>&1 || command -v gcc >/dev/null 2>&1 || command -v clang >/dev/null 2>&1
  fi
}

# Nix supplies Go, and on Linux gcc, when they are missing, as on NixOS.
if [ -z "${REX_PLUGINS_IN_NIX:-}" ] && has nix &&
  { { ! has go && ! has mise; } || { [ "$what" = all ] && [ "$os" = Linux ] && ! has_cc; }; }; then
  say "Using Go and gcc from Nix"
  REX_PLUGINS_IN_NIX=1 exec nix --extra-experimental-features 'nix-command flakes' \
    shell nixpkgs#go nixpkgs#gcc --command sh "$src/install.sh" --from-source "$what" "$@"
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

build=$work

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
  "$build/rex-dictate$exe" install "$@"
else
  say ""
  "$build/t-rex$exe" install "$@"
fi
