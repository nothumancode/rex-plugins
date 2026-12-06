# t-rex

Rewrite what you just typed, in place. Type a request, notes or a rough
prompt in a Rex pane, press <kbd>⌥⌘R</kbd>, and a language model rewrites it
for where you are; once you approve the result, it replaces your text.

| Mode | What you get |
| --- | --- |
| `generic` | Your text, cleaned up: spelling, grammar, punctuation, nothing else changed |
| `command` | A shell command for this pane's shell and operating system ("list the five biggest files here") |
| `prompt` | A clear, structured prompt for an agent such as Claude Code or Codex |
| `email` | A ready-to-send email with a subject line |
| `me` | Text written the way you write, from a style profile learned from your writing |
| `sql` | A query for the database shell you are in (psql, sqlite3, mysql, duckdb…), in its dialect; read-only unless you ask otherwise |

The default is `auto`: an agent gets `prompt`, a database shell gets `sql`, a
shell gets `command`, anything else `generic`. <kbd>⌥⇧⌘R</kbd> picks a mode
instead, and every mode has its own action to bind to a key.

The modes, providers, keys and vocabulary are shared with
[rex-dictate](../dictation/README.md), which uses t-rex to clean up what you
say the way t-rex rewrites what you type.

## How it finds your text

t-rex works in any program, as well as each program allows:

| The pane runs | t-rex reads | Notes |
| --- | --- | --- |
| zsh, bash or fish with the t-rex hook | the line you are editing, from the shell itself | All of it, even with the cursor in the middle, several lines included. Set up by `t-rex install`. |
| [pi](#in-pi) with the t-rex extension | pi's editor, from pi itself | The same: all of it, wherever the cursor is. Set up by `t-rex install`. |
| Claude Code, Codex | their input box, off the screen | Put the cursor at the end of your text. Several lines and blank lines are fine, and so is a box that scrolled: t-rex scrolls it to read the rest and puts the cursor back. A pasted block that shows as `[Pasted text #1]` can't be read: rewrite before pasting. |
| A shell without the hook, psql, sqlite3, mysql, python, node, ssh… | the line, by moving the cursor to its start and back | Programs listed in `[capture] line_editors`. |
| Anything else | from a mark to the cursor | The first press marks where your text starts; type, then press again. **Forget the Mark** drops a mark. |

The replacement is typed back the same way: the hook sets the shell's line;
elsewhere t-rex deletes your text with backspaces and pastes the result. In
Claude Code, which folds a pasted block into `[Pasted text #1]`, it pastes
one line at a time with <kbd>⇧⏎</kbd> between them, so the result stays
readable and editable. A program that has not turned on bracketed paste
would run each line of a paste, so there the result is put on one line (and
the model is told so): nothing is run before you press Enter.

**Undo Last Rewrite** puts your text back, as long as the cursor is
still just after the result.

## Install

On a Mac or a Linux machine, in a terminal (no Go needed):

```sh
curl -fsSL https://raw.githubusercontent.com/nothumancode/rex-plugins/main/install.sh | sh -s -- t-rex
t-rex doctor
```

Without `-s -- t-rex` it installs rex-dictate too. `install.sh` downloads
t-rex for this kind of machine from t-rex's newest release on GitHub,
checks it against the release's `SHA256SUMS` and runs `t-rex install`. Run
it again to update.

Then, for each other Rex host you use, from this machine:

```sh
t-rex install nixos-rex      # another Rex host, by its label in `rex hosts`
```

That copies t-rex for that kind of machine there (this one's, or the
release's), through Rex itself, so it needs no SSH, and the host needs
neither Go nor access to GitHub. Then it runs `t-rex install` there.
`t-rex uninstall nixos-rex` takes it out again. A Windows host is refused:
install there with the Windows program, as below.

From a copy of this repository, `./install.sh t-rex` builds t-rex from that
copy instead (`--from-source` does that piped from `curl` too, from a clone
in `~/.local/share/rex-plugins`). That needs [Go](https://go.dev/dl/) 1.27
or later, and uses mise's or Nix's when Go is missing; t-rex needs no C
compiler.

`t-rex install` works the same for a t-rex you built or downloaded yourself,
such as `./t-rex-linux-amd64 install` from the release or `make dist`. It
does six things,
keeping a copy of every file it changes in the state directory:

1. copies t-rex to `~/.local/bin` (`--bin-dir` for another folder);
2. writes `t-rex.lua` beside Rex's `init.lua` and loads it from there;
3. creates the config file (moving rex-dictate's older `~/.config/rex-dictate`
   over the first time);
4. adds one line to your shell's rc file (`~/.zshrc`, `~/.bashrc` or fish's
   `config.fish`) that loads the hook, if the binary is still there
   (`--no-shell-hook` skips it; `t-rex hook install` adds it later);
5. if pi is installed, writes the t-rex extension to
   `~/.pi/agent/extensions/t-rex.ts` (`--no-pi` skips it); pi sessions
   started afterwards, or after `/reload`, have it;
6. reloads Rex.

`t-rex setup` does the same for a t-rex put in place some other way, such as
by Nix, without copying it.

`t-rex uninstall` takes it all out again: the Rex actions and the lines in
`init.lua`, the shell hook line, the pi extension and the program. It keeps
the config, the history and any key saved in the keychain, and says where
they are.

| | macOS and Linux | Windows |
| --- | --- | --- |
| Config, modes, style (shared with rex-dictate) | `~/.config/t-rex/` | `%AppData%\t-rex\` |
| History, waiting rewrites, marks, the hook's files | `~/.local/state/t-rex/` | `%LocalAppData%\t-rex\` |

Install t-rex on every machine whose panes you rewrite in. Rex for Mac and
Windows run the actions on your computer, which reaches panes on other
servers through Rex; Rex for iOS runs them on the session's server. The shell
hook is read on the machine running t-rex, so in a session on another server
t-rex reads the line off the screen instead.

t-rex's [releases](https://github.com/nothumancode/rex-plugins/releases)
(tagged `t-rex-v<VERSION>`) have it for macOS, Linux and Windows, amd64 and
arm64, built by `.github/workflows/t-rex.yml`. On Windows, which has no `sh`
for `install.sh`, download `t-rex-windows-amd64.exe` (or `-arm64.exe`) and
run `.\t-rex-windows-amd64.exe install`. `make dist`, here or at the top of
the repository, builds the same files into `dist/`.

To release: set `VERSION`, then push the tag `t-rex-v<VERSION>`. The
workflow tests, builds, installs from the files it built with real Rex
servers, and publishes the release, not marked latest: the repository's
latest release stays rex-web's, which its install line downloads.

**Rex servers older than API revision 35** have no way to type keys into a
pane, which every way but the hook needs. There t-rex works only in shells
with the hook, and says so elsewhere; update Rex on that server for the rest.

## Use

| Do this | To |
| --- | --- |
| <kbd>⌥⌘R</kbd> (<kbd>Ctrl+Alt+R</kbd> on Windows), or **Rewrite What I Typed** | Rewrite the text before the cursor in the default mode |
| <kbd>⌥⇧⌘R</kbd> (<kbd>Ctrl+Alt+Shift+R</kbd>), or **Rewrite As…** | Choose the mode first |
| **Rewrite as SQL** (one action per mode) | Rewrite in that mode; bind one with `rex.bind("f6", "t_rex_as_sql")` in `init.lua` |
| **Write in the Palette…** | Type, or dictate with the keyboard's microphone, and insert it rewritten |
| **Undo Last Rewrite** | Put your text back |
| **Model and Providers…** | Choose the model and provider; add providers, change their base URL, save or remove their keys (see [Models and keys](#models-and-keys)) |

While the model works, a bar across the top of the window says **T-Rex
rewriting as …** with a spinner; it goes when the result is ready.

The result opens in a floating pane, with your text above it, whole: a
long one scrolls (<kbd>↑</kbd> <kbd>↓</kbd>, <kbd>PgUp</kbd> <kbd>PgDn</kbd>,
<kbd>Space</kbd>, the wheel), and the pane says which lines are in sight.
Everything in it can be clicked or tapped:

| Key | Does |
| --- | --- |
| <kbd>⏎</kbd> | Replace your text |
| <kbd>e</kbd> | Edit the result in `$EDITOR`, then come back to replace it |
| <kbd>⇥</kbd> / <kbd>⇧⇥</kbd>, <kbd>1</kbd>–<kbd>9</kbd> | Rewrite in another mode |
| <kbd>c</kbd> | Copy the result (to the clipboard of the device you are on) |
| <kbd>Esc</kbd>, <kbd>q</kbd> | Keep your text |

To replace at once, without the preview, set `preview = false` in the config,
or `preview: false` in a mode's front matter for just that mode.

In a session on another server, where a floating pane can't run t-rex, the
result shows in the command palette instead, a row for every few lines.

### In pi

In a Rex pane running pi, <kbd>⌥⌘R</kbd> works as it does in a shell: the
extension hands t-rex pi's editor, all of it, and takes the result back.
`auto` makes it a prompt.

The extension also gives pi keys of its own, which work in any terminal,
in pi on another server too (with t-rex installed there):

| Key in pi | Does |
| --- | --- |
| <kbd>Ctrl+Alt+R</kbd> | Rewrite the editor in t-rex's default mode; a spinner shows above the editor while the model works, then the result shows in place of the editor, and pi asks before replacing your text |
| <kbd>Ctrl+Alt+Shift+R</kbd> | Choose the mode first; it also offers **Undo the last rewrite** while the result is still in the editor |

The result is shown whole; when it is taller than the terminal it scrolls
with <kbd>↑</kbd> <kbd>↓</kbd>, and <kbd>Space</kbd> and <kbd>b</kbd> page
(pi keeps <kbd>PgUp</kbd> and <kbd>PgDn</kbd> for its own transcript). Under
it are **Replace**, **Edit, then replace**, **Another mode…** and **Keep
mine**: <kbd>←</kbd> <kbd>→</kbd> choose, <kbd>⏎</kbd> confirms, <kbd>Esc</kbd>
keeps your text, and <kbd>r</kbd>, <kbd>e</kbd>, <kbd>m</kbd> are shortcuts.
Installing again replaces the extension, so keep changes of your
own in another file beside it.

### On iPhone and iPad

Rex for iOS has no ⌥⌘R, so run **Rewrite What I Typed** (or a
**Rewrite as …** action) from the command palette, or put it on the key bar.
**Write in the Palette…** skips typing in the pane: a text field
opens, you speak with the keyboard's microphone (or type), and the rewrite is
inserted. That turns the iPhone's dictation, rough as it is, into a clean
command or prompt.

## Modes

**Manage Modes…** creates, edits, renames, hides and resets modes; the
modes are rex-dictate's too. A mode is a Markdown file in the config
directory's `modes` folder; see the
[rex-dictate README](../dictation/README.md#modes) for its format. Modes
written for typing and for speech alike work in both, as the model is told
which it is getting.

```sh
t-rex modes                        # list
t-rex modes default sql            # t-rex's default (rewrite_mode); auto chooses per pane
t-rex modes new jira --describe "a Jira ticket: title, context, acceptance criteria"
```

## Settings

The config file holds only what you change; `t-rex config defaults` prints
every setting with what it does. The ones for t-rex:

```toml
rewrite_mode = "auto"   # t-rex's default mode; rex-dictate's is default_mode
preview = true          # show the result before replacing your text
vocabulary = ["Tomas", "Rex", "Claude Code"]   # spellings for names and terms
context_lines = 40      # screen lines a mode with `context: screen` sees

[capture]
line_editors = ["zsh", "bash", "psql", "sqlite3", "…"]  # read by moving the cursor
mark_minutes = 10       # how long a mark waits for the second press

[llm]
provider = "openai"     # or openrouter, vercel, or your own
model = "gpt-6.2-sol"
reasoning_effort = "low"

[[auto.rules]]           # which mode auto picks, by the pane's program
match = ["psql", "sqlite3"]
mode = "sql"
```

Rules you write replace the built-in list, which `t-rex config defaults`
shows: copy it and change what you need.

`rewrite_mode` is apart from rex-dictate's `default_mode` because what you
say and what you type at a prompt often want different modes: dictating
emails while a shell line still becomes a command.

## Models and keys

**Model and Providers…** in the command palette (under T-Rex) shows the
model that rewrites, its provider and reasoning effort, and every provider
with its base URL and where its key comes from. Choose a row to change it:

| Row | Does |
| --- | --- |
| **Model: …** | Type another model name, as the provider names it |
| **Reasoning effort: …** | none, minimal, low, medium, high, or the default |
| A provider | **Rewrite with** it (and choose the model), **Save an API key…** or **Replace the saved key…**, **Remove the saved key**, **Change the base URL…**, **Test it**, and **Remove this provider** (or reset a built-in one you changed) |
| **Add a provider…** | A name and the base URL of any OpenAI-compatible API, then its key |
| **Test the model** | Send the model a one-word request, to check the key and model name |

A key you save is typed in a small floating pane that doesn't show it, and
kept in the macOS Keychain (Linux: the desktop keyring through
`secret-tool`; otherwise a file only you can read, in the state directory),
under the service `t-rex`. It never goes in the config file or on a
command line. A saved key is used before `api_key_env` and `api_key_cmd`
(fnox), and removing it leaves those as they were. In a session on another
server, the key is typed in the palette, where it shows as you type.

The same from a terminal:

```sh
t-rex providers                          # the model, the providers and their keys
t-rex providers use openrouter openai/gpt-6.2-sol
t-rex providers effort minimal
t-rex providers add groq https://api.groq.com/openai/v1
t-rex providers key groq                 # asks for the key without showing it
t-rex providers test
t-rex providers forget groq              # the saved key; rm removes the provider
```

Changes go into the config file, in the place its comments document, and
a change that would leave the file unreadable is not made.

## Privacy

Your text goes to the model provider, with a short description of the pane
(program, working directory, title, operating system) and, for modes with
`context: screen`, its last `context_lines` lines of screen; `context_lines =
0` sends none. Rewrites are logged in the state directory's `history.jsonl`;
a waiting rewrite and the last one (for undo) are kept there until replaced.

## Troubleshooting

`t-rex doctor` checks the config, the key, the Rex actions, the shell hook
and the pi extension.

- **"put the cursor at the end of your text first"**: in Claude Code and
  Codex, t-rex reads the box off the screen, from the prompt to the cursor.
- **Nothing happens on ⌥⌘R**: `rex keymap | grep t_rex`, and `t-rex install`
  again.
- **It rewrote the wrong text**, in a program t-rex doesn't know: use the
  mark (the first press in such a program marks; check that its name isn't
  in `line_editors`).
- **"this Rex server is too old"**: see Install.
- **"the t-rex hook did not answer"**: the shell or pi is busy running
  something; try again at its prompt.
- **No t-rex keys in pi**: start pi again or run `/reload`, and check that
  `t-rex doctor` lists the pi extension.
- **"could not put the cursor back at the end of your text"** in Claude
  Code: reading a box that scrolled moves the cursor up and back; if the box
  changed meanwhile, put the cursor at the end and try again.
- **The model or key is wrong**: **Model and Providers…**, then **Test the
  model**, says what the provider answered.

## Commands

```
rewrite     Take the text before the cursor, rewrite it, and replace it or wait for approval
preview     Show the waiting rewrite in this terminal, to approve or change
apply       Replace your text with the waiting rewrite (--stdin: with other text)
again       Rewrite the waiting text in another mode
cancel      Drop the waiting rewrite and any mark
undo        Put back what the last rewrite replaced
text        Rewrite text from the command line or stdin (--deliver pastes it into --block; --app names the program it is for)
history     Show recent rewrites
modes       List, show, create, edit, delete, reset, rename modes; set the default
me          Learn your writing style for the me mode
providers   Choose the model and provider; add providers, save or remove their keys, test
install     Copy t-rex into ~/.local/bin and add its Rex actions and shortcuts, the shell hook, the pi extension and a config
setup       The same for t-rex where it is, without copying it
uninstall   Take all that out again, keeping the config, history and saved keys
hook        Print the shell hook (zsh, bash, fish), or `hook install` it
doctor      Check the config, keys and Rex integration
config      Show where the config is, or create it (path, dir, init, show, defaults)
```

`rewrite`, `apply`, `again`, `cancel` and `undo` take `--block` (and
`--session`, `--server`) to say which pane; the Rex actions pass them.
`t-rex text "list the go files" --mode command` tries a mode without Rex.

## Layout

t-rex is the core that rex-dictate (`../dictation`) builds on. It is its own
Go module, `rex-plugins/t-rex`, which rex-dictate's requires: keep what it
uses outside `internal/`. `make test`, `make vet-all` here.

```
cmd/t-rex/   the CLI
rewrite/     a rewrite from start to end: find, transform, wait, replace, undo
capture/     finding your text in a pane (hook, line, box, mark) and replacing it
pane/        reading the screen and the cursor, typing keys and pastes
preview/     the floating pane for long results
transform/   the model call: rules for typed and spoken text, a mode's instructions
target/      what a pane runs, and auto mode
modes/       built-in and user modes      builtin/  the built-in modes
llm/         OpenAI-compatible chat       secret/   API keys: the keychain, fnox and others
config/      settings, shared with rex-dictate; edits that keep the file's comments
cli/         commands shared with rex-dictate (modes, me, config, providers)
install/     install, setup, uninstall: the program, Rex actions, shell hook, pi extension, config migration
author/      the style profile and model-written modes
shell/       the shell hooks             lua/       the Rex actions
pi/          the pi extension: the hook in pi's editor, and pi's own keys
rex/ proc/ sys/ clipboard/   Rex's API, processes, the system, the clipboard
defaults.toml  every setting, documented   starter.toml  the config install writes
```
