# rex-doppler

Doppler secrets in [Rex](https://www.superlogical.com/rex/docs.md): browse your
secret names in the command palette and set the ones you pick as environment
variables in a pane or tab, without their values ever showing. One Lua file,
`doppler.lua`, talking to Doppler's REST API with a token kept encrypted on
each host. It needs no Doppler CLI.

## Install

### Quick start

On your Mac, in a terminal (on Linux the same):

```sh
curl -fsSL https://raw.githubusercontent.com/nothumancode/rex-plugins/main/plugins/doppler/install.sh | sh -s -- --token
```

That puts `doppler.lua` beside Rex's `init.lua`, adds a block to `init.lua`
that loads it, reloads Rex, checks the actions are there and, with `--token`,
stores `DOPPLER_TOKEN` from your shell as this host's Doppler token. On a Mac,
run from a checkout (`sh plugins/doppler/install.sh --token`; from the line
above the first line names a downloaded copy), it printed:

```
Installing rex-doppler on this host from ./doppler.lua…
ok    /Users/you/.config/rex/doppler.lua (sha256 e43f3f5d5111…)
ok    /Users/you/.config/rex/init.lua: loads doppler.lua already
ok    reloaded Rex's config (generation: 55)
ok    actions on this host: 6 Doppler actions
ok    Doppler token stored on this host in the macOS Keychain
Done. Doppler: Secrets… is in the command palette.
```

Without `--token`, set the token later with **Doppler: Set Token…** in the
palette. Running the line again updates `doppler.lua` and changes nothing
else.

### Another Rex host

From any host that has the plugin, by the other host's label in `rex hosts`:

```sh
curl -fsSL https://raw.githubusercontent.com/nothumancode/rex-plugins/main/plugins/doppler/install.sh | sh -s -- nixos-rex --token
```

It installs this host's own copy of `doppler.lua` there (a download when this
host has none), through Rex itself, so it needs no SSH. The other host needs a
POSIX shell with `base64` and `gzip`, and no access to GitHub. `--token` stores
your shell's `DOPPLER_TOKEN` there too, sent on standard input and never in a
command line. From a Mac to a Linux test host, by its address, it printed:

```
http://127.0.0.1:17397: Rex on linux_arm64
Installing rex-doppler on http://127.0.0.1:17397 from ./doppler.lua…
      ok    /home/u/.config/rex/doppler.lua (sha256 e43f3f5d5111…)
      ok    /home/u/.config/rex/init.lua: loads doppler.lua
      ok    reloaded Rex's config (generation: 2)
ok    actions on http://127.0.0.1:17397: 6 Doppler actions
ok    Doppler token stored on http://127.0.0.1:17397 in the openssl-encrypted file
Done. In Rex for iOS, sessions on http://127.0.0.1:17397 now have Doppler: Secrets… in the palette (Rex for Mac and Windows use their own copy).
```

**Which hosts need it.** Rex for Mac and Rex for Windows run every action
from their own host's configuration, even in a session on another host. Once
the plugin is on your Mac, it works in every session you open from the Mac,
on any host, with nothing installed there. Rex for iOS runs an action on the
session's host, so install the plugin on each host you use from an iPhone.

**How it gets there.** The installer opens one short-lived Rex session on
the host. The plugin, compressed and in base64, goes in that session's
command, and the host checks it by SHA-256 and puts it in place. The session
also reloads Rex there, because Rex accepts a config reload only from the
host itself. Then the installer checks, from here, that the host now offers
the Doppler actions, and closes the session.

### Options

| | |
| --- | --- |
| `HOST` | Install on that Rex host, by its label in `rex hosts` or its address. Without it, this host. |
| `--token` | Also store `DOPPLER_TOKEN` from this shell as the Doppler token there. |
| `--uninstall` | Remove the block from `init.lua` and `doppler.lua`. The token and project choice stay, so run **Doppler: Forget Token** first to remove the token. |
| `--file PATH` | Install this `doppler.lua` instead. |
| `REX_DOPPLER_URL` | Where to download from (default: this repository's `main`). |

With `sh install.sh` from a checkout, it installs the `doppler.lua` beside
it. Before it first changes `init.lua`, it saves a copy in the plugin's state
directory, not beside `init.lua`, which may be in a git repository.

### Windows

The installer doesn't install on Windows hosts. By hand: put `doppler.lua` in
`%AppData%\rex`, add the block below to `%AppData%\rex\init.lua`, and run
`rex config reload`. Not tested on Windows.

```lua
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
```

## Use

| Palette | Action | What it does |
| --- | --- | --- |
| Doppler: Secrets… | `doppler_secrets` | Lists the secret names. Pick one, then This pane, New pane or New tab. From the CLI it returns the names, never values. |
| Doppler: Inject Secrets… | `doppler_inject` | Tick several, or All, then where. `rex do doppler_inject names=A,B target=split` |
| Doppler: Switch Project and Config… | `doppler_use` | Pick the project, then the config, that the actions above read on this host (default `default / dev`). `rex do doppler_use project=vault config=prd`; `reset=true` goes back. |
| Doppler: Set Token… | `doppler_token_set` | Checks a token with Doppler and keeps it on this host. |
| Doppler: Token Status | `doppler_token_status` | Says where the token comes from and what Doppler says it is. |
| Doppler: Forget Token | `doppler_token_forget` | Removes the stored token. |

After a pick, the pane shows only the names it set:

```
doppler: set 2 from vault / prd: DOPPLER_PROJECT DOPPLER_CONFIG
```

The pane has to be zsh or bash at its prompt. A pane that is running
something else is listed last, as **not now: it is running claude**, and
nothing is sent to it.

## The token

The actions run in a Rex server, which doesn't get your shell's environment,
so each host keeps its own token, in the first of these that works:

| Host | Store |
| --- | --- |
| macOS | the login Keychain |
| Windows | a file encrypted with DPAPI for your user (not tested) |
| Linux with a keyring | the Secret Service (`secret-tool`) |
| anything else, such as a sandbox | a file encrypted with AES-256 by `openssl`, with its key in a second file; both readable only by you |

The encrypted file keeps the token out of backups, sync and searches, but not
from a program running as you, which can read the key too. With neither a
keyring nor `openssl`, Set Token refuses and says what to install. It never
writes plain text. `DOPPLER_TOKEN` in the server's environment, when set,
wins over the stored token.

## How a value reaches the shell unseen

The action pastes a short receiver command at the prompt, which holds no
values and turns the terminal's echo off. Only when that same shell is
reading with echo off does Rex type the secrets, as base64 of
`export NAME='value'` lines. The shell decodes them, restores the terminal
and prints the names. No value goes to the screen, the scrollback, the
shell's history, Rex's saved layout or any process's arguments.

The decisions behind this are in [docs/adr](docs/adr).

## Troubleshooting

| You see | Do |
| --- | --- |
| `no Doppler token on this Rex host` | **Doppler: Set Token…**, or the install line with `--token` |
| `the pane isn't at a zsh or bash prompt` | Pick **New pane** or **New tab** |
| `could not store the token here: … needs …` | Install `openssl` (or run a keyring), or set `DOPPLER_TOKEN` for that Rex server |
| `the configuration file defines no action "doppler_names"` | An old palette entry: use **Doppler: Secrets…** |
| `can't reach HOST` | Check `rex hosts`, and that the host is connected |
| `HOST runs Windows` | Install by hand, as [Windows](#windows) says |
| `the Doppler actions aren't on HOST` | That host's Rex didn't reload (the lines above say why), or it reads a config file other than `~/.config/rex/init.lua` (`REX_CONFIG` or `--config`) |

## Test

```sh
sh plugins/doppler/test/install-test.sh
```

It runs on Linux with Rex installed, with two throwaway Rex servers, so your
own `~/.config/rex` isn't touched. CI runs it on every change under
`plugins/doppler/`.
