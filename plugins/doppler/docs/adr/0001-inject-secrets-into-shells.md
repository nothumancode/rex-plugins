# 0001: Rex injects Doppler secrets into shells instead of copying them

Date: 2026-12-06
Status at creation: accepted; the token's source is settled by ADR 0002

Doppler secrets should be usable from every Rex client (Mac, Windows, iPhone)
without the value ever being shown. `doppler/doppler.lua` talks to
Doppler's REST API with a token only (kept per host, ADR 0002); the doppler
CLI was tried as a token fallback and dropped as an extra dependency.

Rejected along the way:

- Copying a value to the clipboard. Rex's Lua has no clipboard API, and
  `pane.copy` copies only text visible in a pane. The one route to a client's
  clipboard is a program in a pane writing OSC 52. Rex captured such a write
  (`terminal.clipboard_written`, readable later with the terminal's
  `clipboard_read` by any API client) but Rex for Mac 1.0.1-snapshot.2308 did
  not put it on the macOS clipboard, and the copy stays readable on the server.
- Starting a pane with the secrets in its environment (`--env`, layout
  options). Rex saves those with the terminal, which its docs say is not for
  secrets.
- Typing `export NAME=value` at the prompt. The line editor echoes it and the
  shell saves it to history.

Decision: action `doppler_inject` ("Doppler: Inject Secrets…", also
`rex do doppler_inject names=A,B target=pane|split|tab`) sets secrets as
environment variables in the focused shell, a new pane or a new tab:

1. It fetches the values first (`/v3/configs/config/secrets/download`,
   token on curl's stdin), so a Doppler error leaves the pane untouched.
2. It requires a zsh or bash at its prompt (foreground process is the shell,
   input raw), clears the line (^E ^U), and pastes a receiver command that
   holds no values: it saves the tty mode, turns echo off and reads lines
   until a `.` line.
3. Only when that same shell process is reading with echo off (canonical,
   no echo) does it type the payload: base64 of `export NAME='value'` lines,
   in 512-character lines because macOS caps a canonical line at 1024 bytes.
   Base64 also keeps control characters away from the tty's line discipline.
4. The shell decodes, evals, restores the tty and prints only the names set.

`doppler_secrets` returns names only when run from the CLI. No action
returns a value.

Project and config: `doppler_use` ("Doppler: Switch Project and Config…")
picks a project, then one of its configs, checks with Doppler that the token
can read it, and keeps the pair per Rex host in `rex-doppler/use.json` under
the state directory (names only, not a secret). The secrets actions read that
pair unless a call passes `project=`/`config=`; with nothing saved they read
`default / dev`. A `project=` other than the saved one falls back to `dev`
rather than the saved config, which may exist only in the saved project.
`reset=true` deletes the file.

Verified on macOS with Rex 1.0.1-snapshot.2308, zsh, via
`rex do ./doppler.lua --action …` (the CLI process has `DOPPLER_TOKEN`):

- Two variables into a new split, read back correctly, overriding the values
  the shell had; tty `echo` and `icanon` restored afterwards.
- Seven hostile values byte-exact by SHA-256: quotes, `$(…)` and backticks
  (nothing executed), newlines and a PEM-like block, ^C ^D ^U ^W DEL and ESC,
  a 6000-character value, unicode, the empty string.
- A real secret by hash, and all 33 secrets into a new tab in about 1 s.
- Refused, sending nothing, when the pane runs another program.
- With `set -x` on in the shell: values set, nothing traced, `xtrace`
  restored afterwards (the receiver turns it off while it runs).
- No value or payload fragment in the panes' screen and scrollback, in
  `~/.zsh_history`, or in Rex's terminal snapshots.
- On Linux (Debian, bash, Rex 1.0.1, in a container): the same seven hostile
  values byte-exact, nothing executed, nothing on screen.

Consequences:

- Palette actions run in a Rex server, which does not inherit the shell
  environment where `DOPPLER_TOKEN` is usually set; ADR 0002 keeps the token
  on each host instead.
- The receiver command is visible in the pane and saved in shell history; it
  holds no values.
- Not supported: fish and other shells, and panes running ssh or any other
  program.
- Remote hosts: Rex for Mac and Windows run the action from the local
  config, so the plugin, token and curl stay on the client and only
  keystrokes reach the remote pane; a remote host needs bash or zsh, stty and
  base64, nothing else. Rex for iOS runs actions from the session's server,
  so each host used from the iPhone needs doppler.lua in its own Rex config
  and its own token. Verified from this Mac (Lua on the Mac, token from the
  Keychain, API calls to the remote server, as `rex -S HOST do` does) on
  nixos-rex (NixOS) and spaces-mise-01 (Linux), neither with the plugin:
  this pane, a new split, and the seven hostile values byte-exact, nothing
  executed, nothing on screen.
- Pickers: "Doppler: Secrets…" (pick one name, then where) and "Doppler:
  Inject Secrets…" (tick several or all, then where). Their flows were run
  with `rex.ui` replaced by recorded answers, against real panes and
  Doppler; how the Rex apps draw them was not checked.
