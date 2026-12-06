# Rex Plugins

This is a repository for `Rex` plugins.

## Knowledge Sources

- Superlogical Rex (official docs - Agent Ready) - https://www.superlogical.com/rex/docs.md
- Ghostty (potentially relevant as libghostty powers Rex VT) - https://github.com/ghostty-org/ghostty

Consult (and keep updated) './references/' for other sources of information that are not directly related to Rex but hold relevance for the plugins built.

## Plugins

A monorepo: each plugin is a folder in `plugins/` with its own `Makefile` and `README.md`, and, for the Go ones, its own Go module. See README.md, Layout and Develop.

- `plugins/web/` - rex-web: web pages and agent-made HTML in Rex panes (kb: headless Chrome). Released from CI (`.github/workflows/rex-web.yml`, tag `rex-web-v<plugins/web/VERSION>`) and in `flake.nix`. See plugins/web/README.md.
- `plugins/t-rex/` - rewrites the text you just typed in a pane, in place, for a mode: command, prompt, SQL, email… (`t-rex`), with an extension for pi. The core `plugins/dictation/` builds on. Released from CI (`.github/workflows/t-rex.yml`, tag `t-rex-v<plugins/t-rex/VERSION>`). Its `host` package is `install HOST` for t-rex and rex-dictate. See plugins/t-rex/README.md.
- `plugins/dictation/` - voice dictation with LLM cleanup and modes (`rex-dictate`). Requires the t-rex module (`replace rex-plugins/t-rex => ../t-rex`). Released from CI (`.github/workflows/dictation.yml`, tag `rex-dictate-v<plugins/dictation/VERSION>`, with t-rex; on Linux static, without the microphone). See plugins/dictation/README.md.
- `plugins/doppler/` - rex-doppler: Doppler secrets set in panes from the command palette, values never shown. One Lua file (`doppler.lua`) and a POSIX `install.sh` that installs it here or on another Rex host; no Go. Its install URL is `https://raw.githubusercontent.com/nothumancode/rex-plugins/main/plugins/doppler/install.sh`. See plugins/doppler/README.md and its docs/adr.

`go.work` joins the modules: from the top, `make test`, `make vet-all`, or `go test rex-plugins/...` (`./...` does not work at the top, which is no module). Inside a plugin's folder, `make test` or `go test ./...`. CI, releases and Nix build each module on its own (`GOWORK=off`), so a plugin must build without `go.work`.

`install.sh` installs t-rex and rex-dictate on this machine (`install.sh t-rex` t-rex alone): piped from curl, from their GitHub release; run from a checkout (or with `--from-source`), built from it. Each program also has `install`, `setup` and `uninstall` commands, and `install HOST`/`uninstall HOST` for another Rex host. rex-web installs from its GitHub release (`rex-web install`, `rex-web install HOST`). Only rex-web's releases are marked latest: its install line downloads `releases/latest`, so t-rex and rex-dictate releases use `--latest=false`.

Tests of `install HOST` use a fake rex whose host is this machine (`plugins/*/testdata/fake-rex`): it must keep the host's PATH to system folders, and the tests must set HOME, or they reach the real `~/.local/bin`.

<!-- entire-agent:begin -->
Read .entire/agent-guide.md for this repository's workflow, source inspection, and verification guidance.
@.entire/agent-guide.md
<!-- entire-agent:end -->
