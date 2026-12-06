# Rex Plugins

This is a repository for `Rex` plugins.

## Knowledge Sources

- Superlogical Rex (official docs - Agent Ready) - https://www.superlogical.com/rex/docs.md
- Ghostty (potentially relevant as libghostty powers Rex VT) - https://github.com/ghostty-org/ghostty

Consult (and keep updated) './references/' for other sources of information that are not directly related to Rex but hold relevance for the plugins built.

## Plugins

A monorepo: each plugin is a folder in `plugins/` with its own Go module, `Makefile` and `README.md`. See README.md, Layout and Develop.

- `plugins/web/` - rex-web: web pages and agent-made HTML in Rex panes (kb: headless Chrome). Released from CI (`.github/workflows/rex-web.yml`, tag `rex-web-v<plugins/web/VERSION>`) and in `flake.nix`. See plugins/web/README.md.
- `plugins/t-rex/` - rewrites the text you just typed in a pane, in place, for a mode: command, prompt, SQL, email… (`t-rex`), with an extension for pi. The core `plugins/dictation/` builds on. See plugins/t-rex/README.md.
- `plugins/dictation/` - voice dictation with LLM cleanup and modes (`rex-dictate`). Requires the t-rex module (`replace rex-plugins/t-rex => ../t-rex`). See plugins/dictation/README.md.

`go.work` joins the modules: from the top, `make test`, `make vet-all`, or `go test rex-plugins/...` (`./...` does not work at the top, which is no module). Inside a plugin's folder, `make test` or `go test ./...`. CI, releases and Nix build each module on its own (`GOWORK=off`), so a plugin must build without `go.work`.

`./install.sh` installs t-rex and rex-dictate on this machine (`./install.sh t-rex` t-rex alone); each program also has `install`, `setup` and `uninstall` commands. rex-web installs from its GitHub release (`rex-web install`).

<!-- entire-agent:begin -->
Read .entire/agent-guide.md for this repository's workflow, source inspection, and verification guidance.
@.entire/agent-guide.md
<!-- entire-agent:end -->
