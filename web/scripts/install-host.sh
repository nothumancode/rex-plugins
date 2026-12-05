#!/usr/bin/env bash
# install-host.sh [HOST]
#
# Installs rex-web and its kb engine on a Rex host, and adds the Web actions
# and the agent skill there. HOST is a label from `rex hosts` (a Linux server,
# Rex in WSL on a Windows PC, another Mac); without it, this machine.
#
# Pages are drawn on the machine that runs the session, so every machine that
# runs Rex sessions you'll open pages in needs this, not the machines you view
# them from: Rex for Mac, Windows and iOS only display what the host draws.
#
# Needs Go here. It reaches HOST through Rex itself (no SSH): files go over
# `rex cp`, or over a terminal's input on servers too old for it. If kb's
# release binary can't run on HOST (NixOS, Alpine and other systems without a
# standard glibc), it builds a static kb here from KittyBrowser's source,
# which needs Rust (rustup) and either cargo-zigbuild with zig, or mise.
set -euo pipefail

KB_REPO=https://github.com/graiz/KittyBrowser
KB_COMMIT=7c68d695ed57308c29190c6218ed390422e4f515 # tag v0.3.0
ZIGBUILD=cargo:cargo-zigbuild@0.23.4

web=$(cd "$(dirname "$0")/.." && pwd)
host=${1:-}
cache=${XDG_CACHE_HOME:-$HOME/.cache}/rex-web
work=$(mktemp -d)
sessions=()
cleanup() {
  for s in "${sessions[@]+"${sessions[@]}"}"; do rex -S "$host" session kill "$s" >/dev/null 2>&1 || true; done
  rm -rf "$work"
}
trap cleanup EXIT

say() { printf '%s\n' "$*" >&2; }
die() { say "install-host: $*"; exit 1; }

command -v go >/dev/null || die "needs Go to build rex-web (https://go.dev/dl, or mise use -g go)"

if [ -z "$host" ]; then
  mkdir -p "$HOME/.local/bin"
  say "Building rex-web into ~/.local/bin…"
  (cd "$web" && go build -trimpath -o "$HOME/.local/bin/rex-web" ./cmd/rex-web)
  "$HOME/.local/bin/rex-web" install || say "kb isn't working yet; see above."
  "$HOME/.local/bin/rex-web" setup
  exit 0
fi

command -v rex >/dev/null || die "needs the rex command"
command -v jq >/dev/null || die "needs jq"

# on 'COMMAND' [SECONDS]: runs COMMAND in a login shell on HOST, prints what
# it printed, and returns its status. It runs in a terminal of a new session
# there, since Rex has no remote exec; the session is removed afterwards.
on() {
  local cmd=$1 wait=${2:-120} name out b screen status
  name=rex-web-install-$$-$RANDOM
  out=$(rex -S "$host" new "$name" --json -- bash -lc "(
$cmd
); echo REX-WEB-EXIT-\$?; exec sleep 3600") ||
    die "can't start a terminal on $host: $out"
  sessions+=("$name")
  b=$(jq -r '.initial_windows[0].block_ids[0]' <<<"$out")
  for _ in $(seq 1 "$wait"); do
    screen=$(rex -S "$host" capture -b "$b" --trim --unwrap 2>/dev/null || true)
    if grep -q '^REX-WEB-EXIT-' <<<"$screen"; then break; fi
    sleep 1
  done
  rex -S "$host" session kill "$name" >/dev/null 2>&1 || true
  grep -v '^REX-WEB-EXIT-' <<<"$screen" || true
  status=$(grep -o '^REX-WEB-EXIT-[0-9]*' <<<"$screen" | tail -1 | cut -d- -f4)
  [ -n "$status" ] || { say "install-host: '$cmd' on $host didn't finish in ${wait}s"; return 124; }
  return "$status"
}

# put FILE PATH: copies an executable FILE to PATH (under the home directory)
# on HOST.
put() {
  local src=$1 dst=$2 want got
  want=$(shasum -a 256 "$src" | cut -d' ' -f1)
  if rex -S "$host" cp "$src" ":$dst.part" >/dev/null 2>&1; then
    got=$(on "chmod +x ~/$dst.part && sha256sum ~/$dst.part | cut -d' ' -f1 && mv ~/$dst.part ~/$dst" 60 | tail -1)
  else
    # Servers before `rex cp`: type the file, compressed and in base64, into
    # a terminal there that decodes it.
    gzip -9 -c "$src" | base64 | tr -d '\n' >"$work/b64"
    local size name out b chunk
    size=$(wc -c <"$work/b64" | tr -d ' ')
    name=rex-web-copy-$$-$RANDOM
    out=$(rex -S "$host" new "$name" --json -- bash -c \
      "stty raw -echo; head -c $size | base64 -d | gunzip > ~/$dst.part; stty sane; chmod +x ~/$dst.part; echo; sha256sum ~/$dst.part | cut -d' ' -f1; mv ~/$dst.part ~/$dst; echo REX-WEB-COPIED; exec sleep 3600")
    sessions+=("$name")
    b=$(jq -r '.initial_windows[0].block_ids[0]' <<<"$out")
    sleep 2
    rm -f "$work"/chunk.*
    split -b 200000 "$work/b64" "$work/chunk."
    for chunk in "$work"/chunk.*; do
      case $chunk in *.json) continue ;; esac
      jq -Rs '{data: .}' <"$chunk" >"$chunk.json"
      rex -S "$host" block call -b "$b" write @"$chunk.json" >/dev/null
    done
    got=
    for _ in $(seq 1 60); do
      out=$(rex -S "$host" capture -b "$b" --trim --unwrap 2>/dev/null || true)
      if grep -q REX-WEB-COPIED <<<"$out"; then
        got=$(grep -o '^[0-9a-f]\{64\}$' <<<"$out" | tail -1)
        break
      fi
      sleep 1
    done
    rex -S "$host" session kill "$name" >/dev/null 2>&1 || true
  fi
  [ "$got" = "$want" ] || die "copying $(basename "$src") to $host failed (checksum ${got:-missing})"
}

say "Looking at ${host}…"
facts=$(on 'echo "os=$(uname -s)"; echo "arch=$(uname -m)"; [ -e /etc/NIXOS ] && echo nixos=1; grep -qi microsoft /proc/version 2>/dev/null && echo wsl=1; mkdir -p ~/.local/bin' 60) ||
  die "can't run commands on $host"
fact() { grep -o "^$1=.*" <<<"$facts" | tail -1 | cut -d= -f2-; }
os=$(fact os)
arch=$(fact arch)
case $os in
  Linux) goos=linux ;;
  Darwin) goos=darwin ;;
  *) die "$host runs $os; rex-web needs macOS or Linux (on Windows, run Rex's server in WSL)" ;;
esac
case $arch in
  x86_64 | amd64) goarch=amd64 rust=x86_64 ;;
  aarch64 | arm64) goarch=arm64 rust=aarch64 ;;
  *) die "$host is $arch; kb has no build for it" ;;
esac
say "$host: $os $arch$([ -n "$(fact nixos)" ] && echo ', NixOS')$([ -n "$(fact wsl)" ] && echo ', WSL')"

say "Building rex-web for $goos/${goarch}…"
(cd "$web" && CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build -trimpath -ldflags='-s -w' -o "$work/rex-web" ./cmd/rex-web)
put "$work/rex-web" .local/bin/rex-web
say "ok    ~/.local/bin/rex-web on $host"

# kb_runs: succeeds when a kb that runs is where rex-web looks for it.
kb_runs() {
  on 'for k in kb ~/.local/bin/kb /opt/homebrew/bin/kb /usr/local/bin/kb ~/.cargo/bin/kb ~/.nix-profile/bin/kb; do
        command -v "$k" >/dev/null 2>&1 && "$k" --version >/dev/null 2>&1 && exit 0
      done; exit 1' 60 >/dev/null
}

say "Installing kb on ${host}…"
on '$HOME/.local/bin/rex-web install' 300 >"$work/install.log" || true
if kb_runs; then
  cat "$work/install.log" >&2
elif [ "$goos" = linux ]; then
  grep -E "^(fix|rex-web:)" "$work/install.log" >&2 || true
  say "The released kb doesn't run there; building a static one here."
  triple=$rust-unknown-linux-musl
  src=$cache/KittyBrowser
  if [ ! -d "$src/.git" ]; then
    git clone --quiet "$KB_REPO" "$src"
  fi
  git -C "$src" fetch --quiet origin "$KB_COMMIT" 2>/dev/null || git -C "$src" fetch --quiet origin
  git -C "$src" -c advice.detachedHead=false checkout --quiet "$KB_COMMIT"
  command -v rustup >/dev/null || die "building kb needs Rust: install rustup (https://rustup.rs)"
  rustup target add "$triple" >/dev/null
  if cargo-zigbuild --version >/dev/null 2>&1 && zig version >/dev/null 2>&1; then
    zigbuild=(cargo zigbuild)
  elif command -v mise >/dev/null; then
    zigbuild=(mise x "$ZIGBUILD" zig -- cargo zigbuild)
  else
    die "building kb needs cargo-zigbuild and zig, or mise"
  fi
  "${zigbuild[@]}" --release --locked --quiet --manifest-path "$src/Cargo.toml" \
    --target-dir "$cache/kb-target" --target "$triple"
  put "$cache/kb-target/$triple/release/kb" .local/bin/kb
  say "ok    ~/.local/bin/kb (static) on $host"
  on '$HOME/.local/bin/rex-web doctor' 60 >&2 || true
else
  cat "$work/install.log" >&2
  die "kb didn't install on $host"
fi

say "Adding the Web actions and the agent skill on ${host}…"
on '$HOME/.local/bin/rex-web setup' 60 >&2 || die "rex-web setup failed on $host"
say "Done. In a session on $host: Shift+Cmd+O (Ctrl+Shift+O on Windows), or rex-web URL."
