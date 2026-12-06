#!/bin/sh
# install.sh: install rex-doppler, the Doppler actions for Rex, on this host or
# on another Rex host.
#
#   curl -fsSL https://raw.githubusercontent.com/nothumancode/rex-plugins/main/plugins/doppler/install.sh | sh
#   curl -fsSL …/install.sh | sh -s -- nixos-rex      another Rex host, by its label in `rex hosts`
#   sh install.sh [HOST] [--token] [--uninstall] [--file PATH]
#
# It puts doppler.lua beside Rex's config file (init.lua), adds a block to
# init.lua that loads it, reloads Rex's config and checks that the actions are
# there. Run again, it changes nothing that is already right.
#
# HOST is installed on through Rex itself, no SSH: this script copies the
# plugin it would install here (this host's copy, else a download) into a
# short-lived Rex session on HOST, which writes it in place. HOST needs a POSIX
# shell with base64 and gzip, and no access to GitHub. Not for Windows hosts:
# see the README.
#
# --token     also store DOPPLER_TOKEN from this shell as the Doppler token on
#             HOST (or here), through Doppler: Set Token… there. Never in argv.
# --uninstall remove the block and doppler.lua. The token and the project
#             choice stay: run Doppler: Forget Token first to remove the token.
# --file PATH install this doppler.lua instead.
# REX_DOPPLER_URL  where to download from (default: this repository's main).

set -eu

URL=${REX_DOPPLER_URL:-https://raw.githubusercontent.com/nothumancode/rex-plugins/main/plugins/doppler}
MARK=DOPPLER-INSTALL-EXIT

die() {
	printf 'fail  %s\n' "$*" >&2
	exit 1
}

usage() {
	case $0 in
	*install.sh) sed -n '2,24p' "$0" | sed 's/^# \{0,1\}//' ;;
	*) printf 'Usage: install.sh [HOST] [--token] [--uninstall] [--file PATH]\nSee https://github.com/nothumancode/rex-plugins/tree/main/plugins/doppler\n' ;;
	esac
}

# The part that runs on the host that gets the plugin: this one, or HOST in a
# short-lived Rex session. Arguments: install FILE SHA256, install-b64 DATA
# SHA256 (gzip, then base64), or uninstall.
onhost() {
	cat <<'ONHOST_END'
set -eu
say() { printf '%s\n' "$*"; }
if [ -n "${REX_CONFIG:-}" ]; then
	init=$REX_CONFIG
	dir=$(dirname "$init")
else
	dir=${XDG_CONFIG_HOME:-$HOME/.config}/rex
	init=$dir/init.lua
fi
case $(uname -s) in
Darwin) state="$HOME/Library/Application Support/rex-doppler" ;;
*) state=${XDG_STATE_HOME:-$HOME/.local/state}/rex-doppler ;;
esac
begin='-- doppler: begin'
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

cat >"$work/block" <<'LUA'
-- doppler: begin (rex-doppler: Doppler secrets; added by its install.sh, see doppler.lua)
do
  local dir = debug.getinfo(1, "S").source:gsub("^@", ""):match("^(.*)[/\\]") or "."
  local path = dir .. "/doppler.lua"
  local file = io.open(path, "r")
  if file ~= nil then
    file:close()
    local ok, err = pcall(dofile, path)
    if not ok then
      rex.action{
        name = "doppler_load_error", title = "Doppler: Failed to Load", category = "Doppler",
        run = function() error("doppler.lua: " .. tostring(err), 0) end,
      }
    end
  end
end
-- doppler: end
LUA

# init.lua with the block put in place of an earlier one, else appended; or,
# with no block file, with the block taken out.
edited() {
	src=$init
	[ -f "$src" ] || src=/dev/null
	awk -v b="$begin" -v blk="$1" '
		index($0, b) == 1 { skip = 1; if (blk != "" && !done) { while ((getline l < blk) > 0) print l; done = 1 } }
		!skip { print }
		skip && $0 == "-- doppler: end" { skip = 0 }
		END { if (blk != "" && !done) { if (NR > 0) print ""; while ((getline l < blk) > 0) print l } }
	' "$src"
}

# Writes init.lua when it changes, after a copy of it goes to the state
# directory (not beside init.lua, which may be in a git repository). Writing
# through keeps init.lua a symbolic link when it is one.
put_init() {
	edited "$1" >"$work/init.lua"
	if [ -f "$init" ] && cmp -s "$work/init.lua" "$init"; then
		say "ok    $init: $2 already"
		return
	fi
	if [ -f "$init" ]; then
		mkdir -p "$state"
		copy="$state/init.lua.before-doppler-$(date +%Y%m%d-%H%M%S)"
		cp "$init" "$copy"
		say "ok    saved a copy of init.lua as $copy"
	fi
	mkdir -p "$dir"
	cat "$work/init.lua" >"$init"
	say "ok    $init: $2"
}

sha256() {
	{ sha256sum "$1" 2>/dev/null || shasum -a 256 "$1"; } | cut -d' ' -f1
}

# Rex reloads its config only when asked on the host itself (its local
# socket), so this runs here, not from the machine that started the install.
reload() {
	if ! command -v rex >/dev/null 2>&1; then
		say "note  no rex command here: Rex loads the change when it next starts"
	elif out=$(rex config reload 2>&1); then
		say "ok    reloaded Rex's config ($(printf '%s' "$out" | tail -n 1))"
	else
		say "note  rex config reload: $(printf '%s' "$out" | tail -n 1)"
	fi
}

case $1 in
install | install-b64)
	if [ "$1" = install-b64 ]; then
		if ! command -v base64 >/dev/null || ! command -v gzip >/dev/null; then
			say "fail  this host needs base64 and gzip"
			exit 1
		fi
		printf '%s' "$2" | base64 -d | gzip -dc >"$work/doppler.lua"
		src=$work/doppler.lua
	else
		src=$2
	fi
	head -n 1 "$src" | grep -q '^-- doppler.lua' || { say "fail  $src isn't doppler.lua"; exit 1; }
	got=$(sha256 "$src")
	[ "$got" = "$3" ] || { say "fail  doppler.lua arrived changed (sha256 $got, sent $3)"; exit 1; }
	mkdir -p "$dir"
	if [ -f "$dir/doppler.lua" ] && cmp -s "$src" "$dir/doppler.lua"; then
		say "ok    $dir/doppler.lua (unchanged)"
	else
		cp "$src" "$dir/doppler.lua.part"
		mv "$dir/doppler.lua.part" "$dir/doppler.lua"
		say "ok    $dir/doppler.lua (sha256 ${got%"${got#????????????}"}…)"
	fi
	put_init "$work/block" "loads doppler.lua"
	reload
	;;
uninstall)
	put_init "" "doesn't load doppler.lua"
	if [ -f "$dir/doppler.lua" ]; then
		rm -f "$dir/doppler.lua"
		say "ok    removed $dir/doppler.lua"
	fi
	say "note  the Doppler token and project choice on this host stay: Doppler: Forget Token removes the token"
	reload
	;;
*)
	say "fail  unknown step $1"
	exit 1
	;;
esac
ONHOST_END
}
ONHOST=$(onhost)

host='' mode=install token=0 file=''
while [ $# -gt 0 ]; do
	case $1 in
	--token) token=1 ;;
	--uninstall) mode=uninstall ;;
	--file) [ $# -gt 1 ] || die "--file needs a path"; file=$2; shift ;;
	--file=*) file=${1#--file=} ;;
	-h | --help) usage; exit 0 ;;
	-*) die "unknown option $1 (see --help)" ;;
	*) [ -z "$host" ] || die "one host at a time"; host=$1 ;;
	esac
	shift
done
[ "$mode" = install ] || [ "$token" = 0 ] || die "--token is for installing"
if [ "$token" = 1 ]; then
	[ -n "${DOPPLER_TOKEN:-}" ] || die "--token copies DOPPLER_TOKEN from this shell, and it isn't set"
	case $DOPPLER_TOKEN in *[!A-Za-z0-9._]* | [!d]*) die "DOPPLER_TOKEN doesn't look like a Doppler token (dp.…)" ;; esac
fi
command -v rex >/dev/null || die "needs the rex command: Rex's CLI, from the Rex app or Rex's server"

work=$(mktemp -d)
session=''
cleanup() {
	if [ -n "$session" ]; then rex -S "$host" session kill "$session" >/dev/null 2>&1 || true; fi
	rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 130' INT TERM HUP

on() { # rex for the host being installed on
	if [ -n "$host" ]; then rex -S "$host" "$@"; else rex "$@"; fi
}
where=${host:-this host}

sha256() {
	{ sha256sum "$1" 2>/dev/null || shasum -a 256 "$1"; } | cut -d' ' -f1
}

is_plugin() {
	[ -f "$1" ] && head -n 1 "$1" | grep -q '^-- doppler.lua'
}

# The doppler.lua to install: --file; the one beside this script in a
# checkout; for another host, this host's own copy; else a download.
source_plugin() {
	here_dir=${XDG_CONFIG_HOME:-$HOME/.config}/rex
	[ -z "${REX_CONFIG:-}" ] || here_dir=$(dirname "$REX_CONFIG")
	if [ -n "$file" ]; then
		is_plugin "$file" || die "$file isn't doppler.lua"
		printf '%s\n' "$file"
	elif case $0 in *install.sh) true ;; *) false ;; esac && is_plugin "$(dirname "$0")/doppler.lua"; then
		printf '%s\n' "$(dirname "$0")/doppler.lua"
	elif [ -n "$host" ] && is_plugin "$here_dir/doppler.lua"; then
		printf '%s\n' "$here_dir/doppler.lua"
	else
		command -v curl >/dev/null || die "needs curl to download doppler.lua (or --file PATH)"
		curl -fsSL "$URL/doppler.lua" -o "$work/doppler.lua" || die "can't download $URL/doppler.lua"
		is_plugin "$work/doppler.lua" || die "$URL/doppler.lua isn't doppler.lua"
		printf '%s\n' "$work/doppler.lua"
	fi
}

# Runs the host part on HOST, as the program of a new session there whose
# screen is read until it prints its exit line, and removes the session.
remote() {
	session=doppler-install-$$-$(date +%s)
	# shellcheck disable=SC2016 # $0 and $@ are for the shell on HOST
	out=$(rex -S "$host" new "$session" --json -- sh -c \
		'(sh -c "$0" doppler-install "$@"); echo '"$MARK"'-$?; exec sleep 3600' "$ONHOST" "$@") ||
		die "can't open a terminal on $host"
	block=$(printf '%s' "$out" | tr -d '\n ' | grep -o '"block_ids":\["[^"]*"' | head -n 1 | sed 's/.*\["//; s/"$//')
	[ -n "$block" ] || die "rex new on $host: unexpected answer"
	screen='' i=0
	while [ $i -lt 90 ]; do
		screen=$(rex -S "$host" capture -b "$block" --trim --unwrap 2>/dev/null || true)
		printf '%s\n' "$screen" | grep -q "^$MARK-[0-9]*\$" && break
		sleep 1
		i=$((i + 1))
	done
	rex -S "$host" session kill "$session" >/dev/null 2>&1 || true
	session=''
	status=$(printf '%s\n' "$screen" | sed -n "s/^$MARK-\([0-9]*\)\$/\1/p" | tail -n 1)
	printf '%s\n' "$screen" | grep -v "^$MARK-" | grep -v '^[[:space:]]*$' | sed 's/^/      /' || true
	[ -n "$status" ] || die "the install on $host didn't finish in 90 seconds"
	return "$status"
}

if [ -n "$host" ]; then
	platform=$(rex -S "$host" api call server.version 2>/dev/null | sed -n 's/.*"platform": *"\([^"]*\)".*/\1/p' | head -n 1)
	[ -n "$platform" ] || die "can't reach $host: is it in \`rex hosts\`, and connected?"
	case $platform in
	windows*) die "$host runs Windows: install there by hand, as the README says" ;;
	esac
	printf '%s: Rex on %s\n' "$host" "$platform"
fi

if [ "$mode" = install ]; then
	plugin=$(source_plugin)
	sum=$(sha256 "$plugin")
	printf 'Installing rex-doppler on %s from %s…\n' "$where" "$plugin"
	if [ -n "$host" ]; then
		data=$(gzip -9c "$plugin" | base64 | tr -d '\n')
		remote install-b64 "$data" "$sum" || die "installing on $host failed"
	else
		sh -c "$ONHOST" doppler-install install "$plugin" "$sum" || die "installing failed"
	fi
else
	printf 'Removing rex-doppler from %s…\n' "$where"
	if [ -n "$host" ]; then remote uninstall || die "removing from $host failed"; else sh -c "$ONHOST" doppler-install uninstall; fi
fi

# Check what the server now offers.
actions=$(on actions 2>/dev/null || true)
if [ "$mode" = uninstall ]; then
	if printf '%s\n' "$actions" | grep -q '^doppler_'; then
		die "the Doppler actions are still on $where: its Rex didn't reload (see above), or reads another config file"
	fi
	printf 'Done. rex-doppler is gone from %s.\n' "$where"
	exit 0
fi
if printf '%s\n' "$actions" | grep -q '^doppler_load_error'; then
	die "doppler.lua failed to load on $where: $(on "do" doppler_load_error 2>&1 | tail -n 1)"
fi
printf '%s\n' "$actions" | grep -q '^doppler_secrets' ||
	die "the Doppler actions aren't on $where: its Rex didn't reload (see above), or reads another config file (REX_CONFIG or --config)"
printf 'ok    actions on %s: %s\n' "$where" "$(printf '%s\n' "$actions" | grep -c '^doppler_') Doppler actions"

if [ "$token" = 1 ]; then
	# printf is the shell's own, so the token is in no process's arguments.
	if res=$(printf '{"token":"%s"}' "$DOPPLER_TOKEN" | on "do" doppler_token_set --args - --json 2>&1); then
		printf 'ok    Doppler token stored on %s in the %s\n' "$where" \
			"$(printf '%s' "$res" | sed -n 's/.*"stored_in": *"\([^"]*\)".*/\1/p' | head -n 1)"
	else
		die "storing the token on $where: $(printf '%s' "$res" | tail -n 1)"
	fi
elif ! on "do" doppler_token_status >/dev/null 2>&1; then
	if [ -n "$host" ]; then
		printf 'note  no Doppler token on %s yet: run this again with --token, or Doppler: Set Token… in a session there from Rex for iOS\n' "$host"
	else
		printf 'note  no Doppler token here yet: run this again with --token (it reads DOPPLER_TOKEN), or Doppler: Set Token… in the palette\n'
	fi
fi
if [ -n "$host" ]; then
	printf 'Done. In Rex for iOS, sessions on %s now have Doppler: Secrets… in the palette (Rex for Mac and Windows use their own copy).\n' "$host"
else
	printf 'Done. Doppler: Secrets… is in the command palette.\n'
fi
