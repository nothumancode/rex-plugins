# Rex plugins

Plugins for [Rex](https://www.superlogical.com/rex/docs), one folder each in
`plugins/`:

- [rex-web](plugins/web/README.md) shows web pages, and the HTML agents
  write, in Rex panes: a real Chrome you click, scroll and sign in to.
- [t-rex](plugins/t-rex/README.md) rewrites what you just typed in a pane,
  in place: a rough request becomes a command, a prompt, an email or SQL.
  <kbd>⌥⌘R</kbd>.
- [rex-dictate](plugins/dictation/README.md) types what you say into a pane,
  cleaned up the same way. <kbd>⌥⌘D</kbd>. It builds on t-rex.
- [rex-doppler](plugins/doppler/README.md) sets Doppler secrets as
  environment variables in a pane, from the command palette, without their
  values ever showing.

## Install

rex-web, on each machine that runs your Rex sessions (no Go or Rust needed):

```sh
d=$(mktemp -d) && curl -fLo "$d/rex-web" https://github.com/nothumancode/rex-plugins/releases/latest/download/rex-web-$(uname -s)-$(uname -m) && chmod +x "$d/rex-web" && "$d/rex-web" install; rm -rf "$d"
```

or with Nix, `nix profile install github:nothumancode/rex-plugins`, then
`rex-web install`. Its [README](plugins/web/README.md#install) has the rest.

t-rex and rex-dictate, from source:

```sh
git clone https://github.com/nothumancode/rex-plugins.git
rex-plugins/install.sh          # both
rex-plugins/install.sh t-rex    # or t-rex alone
```

`install.sh` builds the programs (with Go 1.27 or later; it uses Nix's or
mise's when Go is missing) and runs their `install` command. That copies
them into `~/.local/bin`, adds their actions and shortcuts to Rex (in the
command palette under **T-Rex** and **Dictation**), and adds t-rex's shell
hook, its pi extension and a config. Run it again to update.

rex-doppler, on any Rex host (`--token` also stores `DOPPLER_TOKEN` from
your shell as that host's Doppler token):

```sh
curl -fsSL https://raw.githubusercontent.com/nothumancode/rex-plugins/main/plugins/doppler/install.sh | sh -s -- --token
```

Its [README](plugins/doppler/README.md#install) has the rest, including
installing on another Rex host from this one.

On Windows, which has no `sh`, build with `make dist` on another machine and
run `.\rex-dictate-windows-amd64.exe install` there, with the t-rex `.exe`
beside it.

To take them out again, `rex-web uninstall`, `rex-dictate uninstall`,
`t-rex uninstall` and `sh plugins/doppler/install.sh --uninstall`. The
config, history and saved keys stay.

## Layout

```
plugins/
  web/          rex-web             module rex-plugins/web
  t-rex/        t-rex               module rex-plugins/t-rex
  dictation/    rex-dictate         module rex-plugins/dictation (requires t-rex)
  doppler/      rex-doppler         doppler.lua and its install.sh (no Go)
references/     notes on things the plugins depend on (KittyBrowser, speech to text…)
go.work         joins the modules for gopls and `go test rex-plugins/...`
Makefile        runs each plugin's Makefile
install.sh      builds and installs t-rex and rex-dictate
flake.nix       Nix packages: rex-web and its kb
.github/        CI, one workflow per plugin
```

Each Go plugin is its own Go module and builds on its own: releases, Nix and
CI build it outside `go.work` (`GOWORK=off`). rex-dictate reaches t-rex through
a `replace` to `../t-rex` in its `go.mod`.

## Develop

```sh
make test           # every plugin's tests (rex-doppler's need Linux and rex)
make vet-all        # go vet for every system the plugins run on, shellcheck for rex-doppler
make build          # the programs, in bin/
make dist           # for other machines, in dist/ (rex-dictate needs zig)
make -C plugins/t-rex test    # one plugin
```

Every plugin's `Makefile` has the targets `build`, `test`, `vet`, `vet-all`,
`dist` and `clean`, which the top `Makefile` runs for each plugin in
`PLUGINS`.

To add a plugin: put it in `plugins/<name>` with a `Makefile` with those
targets and a `README.md`; add it to `PLUGINS` in the `Makefile`, to the
list above and in `AGENTS.md`, and give it a workflow in
`.github/workflows/` whose paths are its folder. A Go plugin also gets its
own `go.mod` (module `rex-plugins/<name>`) and a line in `go.work`
(`go work use ./plugins/<name>`).
