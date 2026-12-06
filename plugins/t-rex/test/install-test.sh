#!/bin/sh
# Tests install.sh piped from curl, then PROGRAM install HOST and uninstall
# HOST, on Linux with Rex: two throwaway Rex servers, each with its own home
# directory, one for this machine and one for another Rex host, reached over
# a plain HTTP listener on 127.0.0.1. The programs come from DIST (make dist)
# served as a release over HTTP, and Go is off PATH, as on a user's
# machine. Your own ~/.config/rex is not touched. Needs rex, curl and
# python3. CI runs it (.github/workflows/t-rex.yml, dictation.yml).
#
#   sh plugins/t-rex/test/install-test.sh t-rex DIST
#   sh plugins/t-rex/test/install-test.sh rex-dictate DIST
# shellcheck disable=SC2015 # `test && test || fail`: fail exits, so it is if-then-else here
set -eu

[ "$(uname -s)" = Linux ] || { echo "install-test.sh runs on Linux"; exit 2; }
prog=${1:-} dist=$(cd "${2:-.}" && pwd)
repo=$(cd "$(dirname "$0")/../../.." && pwd)
case $prog in
  t-rex) tag=t-rex-v$(cat "$repo/plugins/t-rex/VERSION") action=t_rex what=t-rex ;;
  rex-dictate) tag=rex-dictate-v$(cat "$repo/plugins/dictation/VERSION") action=dictate what=all ;;
  *) echo "usage: install-test.sh t-rex|rex-dictate DIST" >&2; exit 2 ;;
esac
root=$(mktemp -d)
port=${REX_PLUGINS_TEST_PORT:-17399}
web=${REX_PLUGINS_TEST_WEB:-18798}
far=http://127.0.0.1:$port
rel=http://127.0.0.1:$web
passed=0

note() { printf '\n== %s\n' "$*"; }
ok() { passed=$((passed + 1)); printf 'pass  %s\n' "$*"; }
fail() { printf 'FAIL  %s\n' "$*"; exit 1; }
# step NAME COMMAND...: run it, show what it printed, and fail if it does.
step() {
  msg=$1
  shift
  if "$@" >"$root/out" 2>&1; then cat "$root/out"; else cat "$root/out"; fail "$msg"; fi
}
curl_sh() { (cd "$root" && curl -fsSL "$rel/install.sh" | as a env REX_PLUGINS_TAG="$1" sh -s -- "$what"); }

# The system's programs, less Go.
mkdir -p "$root/sysbin"
for f in /usr/local/bin/* /usr/bin/* /bin/*; do
  case ${f##*/} in go | gofmt) continue ;; esac
  [ -e "$root/sysbin/${f##*/}" ] || [ -L "$root/sysbin/${f##*/}" ] || ln -s "$f" "$root/sysbin/"
done
nogo=$root/sysbin:/usr/sbin:/sbin

as() {
  who=$1
  shift
  env -u REX_SERVER -u REX_BLOCK -u REX_SESSION HOME="$root/$who" XDG_RUNTIME_DIR="$root/$who/run" \
    XDG_CONFIG_HOME='' XDG_STATE_HOME='' XDG_DATA_HOME='' SHELL=/bin/bash PATH="$nogo" \
    REX_PLUGINS_RELEASES="$rel" "$@"
}

cleanup() {
  as a rex server stop >/dev/null 2>&1 || true
  as b rex server stop >/dev/null 2>&1 || true
  [ -z "${srv:-}" ] || kill "$srv" 2>/dev/null || true
  rm -rf "$root"
}
trap cleanup EXIT

# The release, and a copy with a wrong checksum.
mkdir -p "$root/rel/$tag" "$root/rel/$tag-bad"
cp "$dist"/* "$root/rel/$tag/"
(cd "$root/rel/$tag" && rm -f SHA256SUMS && chmod +x ./* && sha256sum ./* | sed 's| \./| |' > SHA256SUMS)
cp "$root/rel/$tag"/* "$root/rel/$tag-bad/"
sed 's/^[0-9a-f]\{64\}/0000000000000000000000000000000000000000000000000000000000000000/' "$root/rel/$tag/SHA256SUMS" > "$root/rel/$tag-bad/SHA256SUMS"
cp "$repo/install.sh" "$root/rel/install.sh"
python3 -m http.server "$web" --bind 127.0.0.1 --directory "$root/rel" >/dev/null 2>&1 &
srv=$!

mkdir -p "$root/a/run" "$root/b/run"
chmod 700 "$root/a/run" "$root/b/run"
as a rex server start >/dev/null
as b rex server start --extra-listen "127.0.0.1:$port" --allow-anonymous >/dev/null
for _ in 1 2 3 4 5 6 7 8 9 10; do
  rex -S "$far" api call server.version >/dev/null 2>&1 && curl -fsS "$rel/install.sh" >/dev/null 2>&1 && break
  sleep 1
done
! as a sh -c 'command -v go' >/dev/null || fail "Go is on PATH"

bin_a=$root/a/.local/bin bin_b=$root/b/.local/bin

note "this machine: curl | sh"
step "install.sh failed" curl_sh "$tag"
grep -q "^Downloading .* from the release $tag" "$root/out" || fail "didn't download from the release"
! grep -q "Building" "$root/out" || fail "built from source"
as a "$bin_a/$prog" version | grep -q "^$prog " || fail "$prog isn't in ~/.local/bin"
as a rex actions | grep -q "^$action " || fail "no $action action here"
if [ "$prog" = rex-dictate ]; then
  as a "$bin_a/t-rex" version >/dev/null && as a rex actions | grep -q '^t_rex ' || fail "no t-rex beside rex-dictate"
fi
[ ! -e "$root/a/.local/share/rex-plugins" ] || fail "cloned the repository"
ok "installs from the release, without Go"

note "this machine: a checksum that doesn't match"
if curl_sh "$tag-bad" >"$root/out" 2>&1; then
  fail "installed a file that doesn't match its checksum"
fi
grep -q "doesn't match its checksum" "$root/out" || fail "wrong message: $(cat "$root/out")"
! grep -q "Building" "$root/out" || fail "fell back to building"
ok "refuses a file that doesn't match its checksum, and doesn't build instead"

note "another host: $prog install HOST"
step "$prog install HOST failed" as a "$bin_a/$prog" install "$far"
as b "$bin_b/$prog" version | grep -q "^$prog " || fail "$prog isn't in the other host's ~/.local/bin"
rex -S "$far" actions 2>/dev/null | grep -q "^$action " || fail "no $action action on the other host"
if [ "$prog" = rex-dictate ]; then
  as b "$bin_b/t-rex" version >/dev/null && rex -S "$far" actions | grep -q '^t_rex ' || fail "no t-rex on the other host"
fi
[ "$(rex -S "$far" ls 2>/dev/null | grep -c rex-plugins-install || true)" = 0 ] || fail "install session left on the other host"
ok "installs on another host through Rex, and closes its sessions"

note "another host: again"
step "a second install failed" as a "$bin_a/$prog" install "$far"
ok "a second install on the other host works"

note "uninstall: another host, then this machine"
step "$prog uninstall HOST failed" as a "$bin_a/$prog" uninstall "$far"
[ ! -e "$bin_b/$prog" ] || fail "$prog still on the other host"
! rex -S "$far" actions 2>/dev/null | grep -q "^$action " || fail "$action still on the other host"
step "$prog uninstall failed" as a "$bin_a/$prog" uninstall
[ ! -e "$bin_a/$prog" ] || fail "$prog still here"
! as a rex actions | grep -q "^$action " || fail "$action still here"
ok "uninstalls on both"

printf '\n%s passed\n' "$passed"
