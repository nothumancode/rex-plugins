#!/bin/sh
# Tests install.sh on Linux with two throwaway Rex servers, each with its own
# home directory: one stands for this host, the other for another Rex host,
# reached over a plain HTTP listener on 127.0.0.1. Your own ~/.config/rex is
# not touched. Needs rex, curl, python3 (for a local download server), gzip
# and base64.
#
#   sh plugins/doppler/test/install-test.sh
# shellcheck disable=SC2015 # `test && test || fail`: fail exits, so it is if-then-else here
set -eu

here=$(cd "$(dirname "$0")/.." && pwd)
root=$(mktemp -d)
port=${REX_DOPPLER_TEST_PORT:-17398}
far=http://127.0.0.1:$port
passed=0

note() { printf '\n== %s\n' "$*"; }
ok() { passed=$((passed + 1)); printf 'pass  %s\n' "$*"; }
fail() { printf 'FAIL  %s\n' "$*"; exit 1; }

as_a() { HOME=$root/a XDG_RUNTIME_DIR=$root/a/run XDG_CONFIG_HOME='' XDG_STATE_HOME='' "$@"; }
as_b() { HOME=$root/b XDG_RUNTIME_DIR=$root/b/run XDG_CONFIG_HOME='' XDG_STATE_HOME='' "$@"; }

cleanup() {
	as_a rex server stop >/dev/null 2>&1 || true
	as_b rex server stop >/dev/null 2>&1 || true
	[ -z "${web:-}" ] || kill "$web" 2>/dev/null || true
	rm -rf "$root"
}
trap cleanup EXIT

mkdir -p "$root/a/run" "$root/b/run"
chmod 700 "$root/a/run" "$root/b/run"
as_b rex server start --extra-listen "127.0.0.1:$port" --allow-anonymous >/dev/null
for _ in 1 2 3 4 5 6 7 8 9 10; do rex -S "$far" api call server.version >/dev/null 2>&1 && break; sleep 1; done

ia=$root/a/.config/rex/init.lua
ib=$root/b/.config/rex/init.lua

note "this host: fresh"
as_a sh "$here/install.sh" | tee "$root/out"
grep -q '^ok    actions on this host: 6 Doppler actions' "$root/out" || fail "no actions after installing"
cmp -s "$here/doppler.lua" "$root/a/.config/rex/doppler.lua" || fail "installed doppler.lua differs"
[ "$(grep -c '^-- doppler: begin' "$ia")" = 1 ] || fail "init.lua should have one block"
ok "installs on a fresh host"

note "this host: again"
as_a sh "$here/install.sh" >"$root/out"
grep -q 'doppler.lua (unchanged)' "$root/out" && grep -q 'loads doppler.lua already' "$root/out" || fail "second run changed something"
[ ! -d "$root/a/.local/state/rex-doppler" ] || [ -z "$(ls "$root/a/.local/state/rex-doppler")" ] || fail "second run made a backup"
ok "a second run changes nothing"

note "this host: init.lua with other lines and an older block"
printf -- '-- mine\nlocal mine = 1\n-- doppler: begin (an older block)\nold = true\n-- doppler: end\n-- after\n' >"$ia"
as_a sh "$here/install.sh" >"$root/out"
[ "$(grep -c '^-- doppler: begin' "$ia")" = 1 ] || fail "should replace the older block, not add one"
! grep -q '^old = true' "$ia" || fail "the older block's lines are still there"
[ "$(sed -n 1p "$ia")" = '-- mine' ] && [ "$(sed -n 2p "$ia")" = 'local mine = 1' ] && [ "$(tail -n 1 "$ia")" = '-- after' ] || fail "lines around the block changed"
ls "$root/a/.local/state/rex-doppler"/init.lua.before-doppler-* >/dev/null 2>&1 || fail "no copy of init.lua saved"
ok "replaces an older block in place, keeps other lines, saves a copy"

note "this host: curl | sh from a URL"
rm "$root/a/.config/rex/doppler.lua"
(cd "$here" && exec python3 -m http.server 18799 --bind 127.0.0.1) >/dev/null 2>&1 &
web=$!
for _ in 1 2 3 4 5; do curl -fsS http://127.0.0.1:18799/install.sh >/dev/null 2>&1 && break; sleep 1; done
(cd "$root" && curl -fsSL http://127.0.0.1:18799/install.sh | as_a env REX_DOPPLER_URL=http://127.0.0.1:18799 sh) >"$root/out"
cmp -s "$here/doppler.lua" "$root/a/.config/rex/doppler.lua" || fail "downloaded doppler.lua differs"
grep -q '^ok    actions on this host: 6' "$root/out" || fail "no actions after curl | sh"
ok "curl | sh downloads and installs"

note "refusals"
if as_a env -u DOPPLER_TOKEN sh "$here/install.sh" --token >"$root/out" 2>&1; then fail "--token without DOPPLER_TOKEN succeeded"; fi
grep -q "DOPPLER_TOKEN from this shell, and it isn't set" "$root/out" || fail "--token: wrong message"
echo 'print(1)' >"$root/x.lua"
if as_a sh "$here/install.sh" --file "$root/x.lua" >"$root/out" 2>&1; then fail "installed a file that isn't doppler.lua"; fi
if as_a sh "$here/install.sh" no-such-host >"$root/out" 2>&1; then fail "installed on a host that isn't there"; fi
grep -q "can't reach no-such-host" "$root/out" || fail "unknown host: wrong message"
ok "refuses --token without DOPPLER_TOKEN, a wrong --file, an unknown host"

note "another host: from this one"
as_a sh "$here/install.sh" "$far" | tee "$root/out"
grep -q "^ok    actions on $far: 6 Doppler actions" "$root/out" || fail "no actions on the other host"
cmp -s "$here/doppler.lua" "$root/b/.config/rex/doppler.lua" || fail "doppler.lua on the other host differs"
[ "$(rex -S "$far" ls 2>/dev/null | grep -c doppler-install || true)" = 0 ] || fail "install session left on the other host"
ok "installs on another host through Rex, and closes its session"

note "another host: again"
as_a sh "$here/install.sh" "$far" >"$root/out"
grep -q 'doppler.lua (unchanged)' "$root/out" || fail "second remote run changed doppler.lua"
ok "a second remote run changes nothing"

note "uninstall: another host, then this one"
printf -- '-- theirs\n' >"$root/theirs"
cat "$root/theirs" "$ib" >"$root/ib" && cat "$root/ib" >"$ib"
as_a sh "$here/install.sh" "$far" --uninstall >"$root/out"
[ ! -e "$root/b/.config/rex/doppler.lua" ] || fail "doppler.lua still on the other host"
! grep -q doppler "$ib" || fail "block still in the other host's init.lua"
[ "$(sed -n 1p "$ib")" = '-- theirs' ] || fail "other lines on the other host changed"
! rex -S "$far" actions 2>/dev/null | grep -q '^doppler_' || fail "actions still on the other host"
as_a sh "$here/install.sh" --uninstall >"$root/out"
[ ! -e "$root/a/.config/rex/doppler.lua" ] && ! grep -q doppler "$ia" || fail "still installed here"
[ "$(cat "$ia")" = "$(printf -- '-- mine\nlocal mine = 1\n-- after')" ] || fail "uninstall changed other lines here"
ok "uninstalls on both, other lines kept"

printf '\n%s passed\n' "$passed"
