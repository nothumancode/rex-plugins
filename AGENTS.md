# Rex Plugins

This is a repository for `Rex` plugins.

## Knowledge Sources

- Superlogical Rex (official docs - Agent Ready) - https://www.superlogical.com/rex/docs.md
- Ghostty (potentially relevant as libghostty powers Rex VT) - https://github.com/ghostty-org/ghostty

Consult (and keep updated) './references/' for other sources of information that are not directly related to Rex but hold relevance for the plugins built.

## Plugins

- `web/` - rex-web: web pages and agent-made HTML in Rex panes (kb: headless Chrome). See web/README.md.
- `t-rex/` - rewrites the text you just typed in a pane, in place, for a mode: command, prompt, SQL, email… (`t-rex`), with an extension for pi. The core `dictation/` builds on. See `t-rex/README.md`.
- `dictation/` - voice dictation with LLM cleanup and modes (`rex-dictate`). See `dictation/README.md`.

Both are in one Go module at the top (`go.mod`, `Makefile`): `make test`, `make vet-all`. `./install.sh` installs both on this machine (`./install.sh t-rex` t-rex alone); each program also has `install`, `setup` and `uninstall` commands.

<!-- entire-agent:begin -->
Read .entire/agent-guide.md for this repository's workflow, source inspection, and verification guidance.
@.entire/agent-guide.md
<!-- entire-agent:end -->
