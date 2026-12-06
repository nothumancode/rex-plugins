# 0002: Rex keeps the Doppler token on each host, in its keyring or an encrypted file

Date: 2026-12-06
Status at creation: accepted

The Doppler actions (ADR 0001) run in a Rex server: Rex.app's own server on
a Mac, the session's server for Rex for iOS. That process does not get the
shell environment where `DOPPLER_TOKEN` is set (from a secrets manager or a
shell profile); on the Mac this was built on, its environment had no
`DOPPLER_TOKEN` and `PATH` was `/usr/bin:/bin:/usr/sbin:/sbin`.
The token has to live on each Rex host, safely, without root, on macOS,
Windows, Linux and sandboxes that have no keyring.

Rejected along the way:

- `launchctl setenv DOPPLER_TOKEN`: every app launched afterwards gets the
  token, and Rex's server has to restart after each login (which restarts
  every pane's shell).
- Reading the token from the doppler CLI or a secrets manager's CLI: an extra dependency, and
  the user asked for REST plus a token only.
- A plain file with mode 0600 as the last resort: anything that reads or
  copies the file has the token.
- Encrypting in Lua: Rex's Lua is 5.1 with no bit operations.

Decision: action `doppler_token_set` ("Doppler: Set Token…") checks a token
with `GET /v3/me`, then keeps it in the first store that works on the host:

| Host | Store | How the token gets there |
| --- | --- | --- |
| macOS | login Keychain, service `rex-doppler`, account `token` | `security -i`, the command on stdin |
| Windows | `%LOCALAPPDATA%\rex-doppler\token.dpapi`, DPAPI for the user | PowerShell `ConvertFrom-SecureString`, token on stdin |
| Linux with a keyring | Secret Service, `service rex-doppler account token` | `secret-tool store`, token on stdin |
| else | `rex-doppler/token.enc` under the state directory, AES-256-CBC with PBKDF2 by `openssl enc`, key from `openssl rand` in `rex-doppler/key`; directory 0700, files 0600 | `openssl`, token on stdin |

It reads the token back to confirm, and removes copies from other stores.
With no keyring and no openssl it refuses and names what's missing; it never
writes plain text. `DOPPLER_TOKEN`, when set, still wins. `doppler_token_status`
and `doppler_token_forget` complete the set. The token never goes into a
process's arguments.

Ways to set it: the palette input (Rex has no masked field, so it shows
while pasted); `rex do ~/.config/rex/doppler.lua --action doppler_token_set from_env=true`
from a shell on the host; or `{"token": …}` on stdin with
`rex -S HOST do doppler_token_set --args -`.

Verified:

- macOS (Rex 1.0.1-snapshot.2308): Keychain and, forced, the file store
  (LibreSSL 3.3.6 has `-pbkdf2`); 0700/0600, no plain text in the file;
  Rex.app's server, with no `DOPPLER_TOKEN`, lists names and injects
  secrets from the Keychain token; forget, then set again; a fake token sent
  through `--args -` is rejected by Doppler and appears in neither the
  server log nor Rex's state.
- Linux (Debian, Rex 1.0.1, a non-root user, in a container): no keyring →
  encrypted file; `secret-tool` without D-Bus → encrypted file; gnome-keyring
  on a D-Bus session → Secret Service, no file; no keyring and no openssl →
  refused with what to install.
- Windows: not tested.

Consequences:

- The encrypted file keeps the token out of plain text (backups, sync,
  searches, agents grepping for `dp.`) but not from a program running as the
  user, which can read the key too. A keyring is better wherever one runs.
- A bare Alpine or similar host with no keyring and no openssl can't store
  the token; installing openssl or setting `DOPPLER_TOKEN` for its Rex server
  fixes that.
- Each Rex host keeps its own token: set it once per host.
