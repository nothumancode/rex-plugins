# 0003: install.sh installs rex-doppler here or on another Rex host, through Rex

Date: 2026-12-06
Status at creation: accepted

Rex for iOS runs an action on the session's host, from that host's config
(ADR 0001), so every host used from an iPhone needs `doppler.lua` and a block
in its `init.lua`. Doing that by hand, or by asking an agent, relies on
someone remembering how. The install has to be one line, on the host itself
or from another host, and safe to run again.

Rejected along the way:

- `rex cp` to put files on the other host: servers before it (nixos-rex ran
  Rex 0.0.1794866232, API revision 17, with no `com.superlogical.fs`) can't
  receive them.
- Reading the other host's config path from Rex: no API gives it, and
  `rex -S HOST config check` reports the config file of the machine it runs
  on, not of HOST.
- Reloading the other host's config from here: `server.config_reload`
  answers "requires the local Unix socket" over a remote connection.
- SSH: Rex hosts are often reached over Tailscale or HTTP, not SSH.

Decision: one POSIX `sh` script, `plugins/doppler/install.sh`.

- On this host (`curl … | sh`): takes `doppler.lua` from `--file`, else from
  beside the script in a checkout, else downloads it from `REX_DOPPLER_URL`
  (this repository's `main`). It writes it beside `init.lua` (`REX_CONFIG`'s
  directory, else `$XDG_CONFIG_HOME/rex` or `~/.config/rex`), and puts the
  block between `-- doppler: begin` and `-- doppler: end`, replacing an
  earlier one in place. It saves a copy of `init.lua` in the plugin's state
  directory before the first change, and writes through a symlink. Then it
  runs `rex config reload`.
- On another host (`sh -s -- HOST`): checks the platform with
  `rex -S HOST api call server.version` and refuses Windows. It sends this
  host's own `doppler.lua` (else a download), gzip-compressed and base64
  encoded, as an argument of one `rex -S HOST new … -- sh -c` session, which
  runs the on-host part of the same script: check by SHA-256, write, add the
  block, reload. It reads that session's screen with `rex capture` until it
  prints its exit line, then kills the session. The host needs `sh`,
  `base64` and `gzip`, and no GitHub.
- Either way it ends by checking `rex [-S HOST] actions` for the Doppler
  actions, and fails, naming the likely cause, when they aren't there.
- `--token` sends `{"token": …}` from `DOPPLER_TOKEN` to
  `rex [-S HOST] do doppler_token_set --args -` on standard input. The shell's
  own `printf` builds it, so the token is in no process's arguments.
  `--uninstall` removes the block and the file.

Verified (`plugins/doppler/test/install-test.sh`, Debian with dash and mawk, Rex
1.0.1, a non-root user; and by hand):

- This host: a fresh install, a second run that changes nothing, an older
  block replaced in place with the lines around it kept, `curl | sh` from a
  URL, uninstall, and refusals (`--token` without `DOPPLER_TOKEN`, a file
  that isn't `doppler.lua`, an unknown host).
- Another host, from a second Rex server over HTTP: install, a second run,
  uninstall, no session left behind. From a Mac to a Linux container's Rex:
  install with `--token` (stored in the openssl-encrypted file, no plain copy
  anywhere on the host), the host's own `doppler_inject` setting variables
  in a pane there, then Forget Token and uninstall.
- This Mac (macOS `sh` is bash 3.2, BSD awk): the older block replaced, a
  second run that changes nothing, `--token` into the Keychain.
- Not tested: a Windows host (refused), a macOS host as the other host, and
  a server as old as nixos-rex's as the other host.

Consequences:

- Rex for Mac and Windows need the plugin only on the machine they run on.
  Each host used from Rex for iOS needs it, and its own token.
- The plugin text is in the install session's command line on the other
  host while it runs. It holds no secrets.
- On a host whose Rex reads another config file (`--config`, or a
  `REX_CONFIG` the login shell doesn't have), the check fails and says so;
  the install doesn't guess.
