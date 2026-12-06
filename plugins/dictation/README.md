# rex-dictate

Voice dictation for Rex. Press a key, speak, press it again: what you said is
transcribed, reshaped by a language model for the mode you are in, and typed
into the Rex pane you were in. It works from Rex for Mac, Windows and iOS,
with sessions on macOS, Linux and Windows servers.

| Mode | What you get |
| --- | --- |
| `generic` | Clean transcription: your words, without fillers, with punctuation and fixed mishearings |
| `command` | A shell command for the target terminal and its operating system ("list the go files sorted by size") |
| `prompt` | A clear, structured prompt for an AI agent such as Claude Code or Codex |
| `email` | A ready-to-send email with a subject line |
| `me` | Text written the way you write, from a style profile learned from your own writing, adapted to where it is going |
| `sql` | A query for the database shell in the pane (psql, sqlite3, mysql…), in its dialect |

The default mode is `auto`: a pane running an agent (Claude Code, Codex,
opencode…) gets `prompt`, a database shell gets `sql`, an idle shell gets
`command`, anything else gets `generic`. You can add your own modes.

rex-dictate builds on [t-rex](../t-rex/README.md), which rewrites text you
*type* the same way: press <kbd>⌥⌘R</kbd> after typing a rough request and
it becomes a command, a prompt or a query in place. The two share their
modes, providers, keys and vocabulary, and `./install.sh` installs both.

## Where it listens

Rex runs these actions on different machines depending on the app, so how
rex-dictate hears you depends on where you are:

| You use | Your session is on | How it works |
| --- | --- | --- |
| Rex for Mac or Windows | the same computer | A floating pane records from this computer's microphone |
| Rex for Mac or Windows | another server | The recorder runs on your computer; the command palette asks when to stop; the text is sent to the pane on the server |
| Rex for iOS | any server | The palette asks for the text, and the keyboard's microphone fills it in; the server cleans it up for the mode and types it into the pane |

So install rex-dictate on each computer you use Rex for Mac or Windows on,
and on each server you reach from Rex for iOS.

## Install

On a Mac or a Linux machine, in a terminal (no Go or C compiler needed):

```sh
curl -fsSL https://raw.githubusercontent.com/nothumancode/rex-plugins/main/install.sh | sh
rex-dictate doctor
```

`install.sh` downloads rex-dictate and t-rex for this kind of machine from
rex-dictate's newest release on GitHub, checks them against the release's
`SHA256SUMS` and runs `rex-dictate install`, which installs both. Run it
again to update.

Then, for each server you reach from Rex for iOS, from this machine:

```sh
rex-dictate install nixos-rex      # another Rex host, by its label in `rex hosts`
```

That copies rex-dictate and t-rex for that kind of machine there (this
machine's, or the release's), through Rex itself, so it needs no SSH, and
the host needs neither Go nor access to GitHub. Then it runs
`rex-dictate install` there. `rex-dictate uninstall nixos-rex` takes
rex-dictate out again. A Windows host is refused: install there with the
Windows programs, as below.

On Linux, the released rex-dictate is static, so it runs on any Linux,
NixOS and Alpine included, and has no microphone support. A Linux machine
doesn't need it: to Rex it is a server, and Rex for Mac and Windows record
on your computer, Rex for iOS on the phone (see [Where it
listens](#where-it-listens)).

From a copy of this repository, `./install.sh` builds both from that copy
instead (`--from-source` does that piped from `curl` too, from a clone in
`~/.local/share/rex-plugins`). That needs [Go](https://go.dev/dl/) 1.27 or
later, and uses mise's or Nix's when Go is missing. The microphone code
needs a C compiler too: Xcode's command line tools on a Mac, gcc on Linux.
Without one, rex-dictate is built without recording.

`rex-dictate install` copies rex-dictate to `~/.local/bin` (`--bin-dir` for
another folder), writes `rex-dictate.lua` beside Rex's `init.lua` and loads
it from there, creates a config file, installs the t-rex beside it (built or
downloaded with it, or already in `~/.local/bin`; `--no-t-rex` skips that),
then reloads Rex. A copy of every file it changes is kept in the state
directory. `rex-dictate setup` does the same for a rex-dictate put in place
some other way, such as by Nix, without copying it.

`rex-dictate uninstall` takes out its Rex actions, the lines in `init.lua`
and the program. t-rex stays (`t-rex uninstall` removes it), and so do the
config and the history.

| | macOS and Linux | Windows |
| --- | --- | --- |
| Rex's config | `~/.config/rex/init.lua` | `%AppData%\rex\init.lua` |
| Config, modes, style (shared with t-rex) | `~/.config/t-rex/` | `%AppData%\t-rex\` |
| History, last recording, logs | `~/.local/state/rex-dictate/` | `%LocalAppData%\rex-dictate\` |

The config used to live in `~/.config/rex-dictate/`. Until install runs,
rex-dictate still reads it there; install copies it to the shared folder,
moving `vocabulary` from `[transcription]` to the top of the file, where
t-rex reads it too.

On a Mac, the first recording asks for microphone access for Rex. Allow it,
or turn it on in System Settings > Privacy & Security > Microphone. On
Windows, "Let desktop apps access your microphone" must be on in Settings >
Privacy & security > Microphone.

rex-dictate's [releases](https://github.com/nothumancode/rex-plugins/releases)
(tagged `rex-dictate-v<VERSION>`) have rex-dictate for macOS and Windows
with the microphone, and for Linux without it, amd64 and arm64, with the
t-rex for every system that it installs beside it; `.github/workflows/dictation.yml`
builds them. On Windows, which has no `sh` for `install.sh`, download
`rex-dictate-windows-amd64.exe` and `t-rex-windows-amd64.exe` (or the
`-arm64.exe` ones) into one folder and run
`.\rex-dictate-windows-amd64.exe install`, which installs both.

To build the same files: `make dist` (here, or at the top of the
repository) puts the Linux and Windows ones in `dist/`, using zig as the C
compiler for Windows (`make dist ZIG=/path/to/zig`), and `make dist-darwin`,
on a Mac, the macOS ones.

To release: set `VERSION`, then push the tag `rex-dictate-v<VERSION>`. The
workflow tests, builds, installs from the files it built with real Rex
servers, and publishes the release, not marked latest: the repository's
latest release stays rex-web's, which its install line downloads.

## Use

Every action is in the command palette under **Dictation**.

| Do this | To |
| --- | --- |
| <kbd>⌥⌘D</kbd> (<kbd>Ctrl+Alt+D</kbd> on Windows), or **Dictate, or Stop and Insert** in the palette | Start listening; again to insert |
| <kbd>⌥⇧⌘D</kbd> (<kbd>Ctrl+Alt+Shift+D</kbd>), or **Dictate As…** | Start in a mode, or switch the running dictation to a mode and insert |
| **Dictate as Email** (one action per mode) | Start in that mode; bind one with `rex.bind("f6", "dictate_as_email")` |
| **Clean Up Text from the Keyboard…** | Speak with the system's dictation (or type), and get it cleaned up for the mode |
| **Redo Last Recording As…** | Run the last recording again in another mode |

While it listens, a small floating pane shows a level meter, where the text
will go, and the modes. Everything in it is clickable:

| Key | Does |
| --- | --- |
| <kbd>⏎</kbd>, <kbd>Space</kbd>, or the dictation key | Stop and insert |
| <kbd>s</kbd> | Stop, insert and press Enter |
| <kbd>⇥</kbd> / <kbd>⇧⇥</kbd>, <kbd>1</kbd>–<kbd>9</kbd> | Change mode |
| <kbd>Esc</kbd> | Cancel |

You can also steer it by voice, so the keyboard is only needed to start:

- Start with **"<mode> mode"**: *"email mode, tell Sam the demo moved to
  Thursday"*, *"switch to command mode, show disk usage"*.
- End with **"send it"** (or "submit", "run it", "press enter") to press
  Enter after inserting. Saying only "send it" presses Enter.
- Correct yourself as you would to a person: *"at three, no, at four"*.

Text is pasted, not typed: several lines arrive as one paste, and a command
lands at the prompt for you to check, unless you said "send it". A program
that has not turned on bracketed paste (sqlite3, for one) would run each line
of a paste, so there the text goes in on one line. If
something fails, the pane offers Retry (in any mode), Insert transcript and
Copy; Copy reaches the clipboard of the device you are using, even when
rex-dictate runs on a server. The last recording is kept, so a redo needs no
new speech.

### On iPhone and iPad

Run **Dictate, or Stop and Insert** (or a **Dictate as …** action) from
the command palette. A text field opens: tap the microphone on the
keyboard, speak, and confirm. The spoken "<mode> mode" and "send it" work here too. The
transcription is Apple's, done on the phone; the cleanup, and the choice of
mode from what the pane runs, happen on the server as usual.

## Modes

**Manage Modes…** (under Dictation) creates, edits, renames, hides, resets and sets
the default. The modes are t-rex's too; the default is not: rex-dictate's is
`default_mode`, t-rex's `rewrite_mode`, as speech and typing often want
different ones. To create one, give it a name and say what it should do ("turn my
rambling into a casual Slack message, bullets for several items"); a model
writes the instructions, which you can edit. From the shell:

```sh
rex-dictate modes                               # list
rex-dictate modes new slack --describe "casual Slack message, no greeting"
rex-dictate modes edit prompt                   # opens $EDITOR; built-ins are copied first
rex-dictate modes default auto                  # dictation's default (default_mode); or any mode name
rex-dictate modes rm email                      # built-ins are hidden; `modes reset email` restores
```

A mode is a Markdown file in the `modes` folder of the config directory:

```markdown
---
title: Slack
description: Turn speech into a short, casual Slack message
icon: star          # a Rex palette icon
order: 50           # position in lists
context: none       # screen: let the model see the target pane's screen
submit: false       # press Enter after inserting
raw: false          # skip the model; insert the transcript as heard
model: gpt-5.4-mini # use another cleanup model for this mode
---
Rewrite the dictation as a concise, casual Slack message.

- No greeting or sign-off.
- Bullet points only for several distinct items.
```

A file with a built-in's name replaces it. `{{style}}` in the instructions is
replaced by your style profile.

### The `me` mode

Give it samples of your writing (emails, messages, documents, prompts; text,
Markdown or `.eml`). A model studies them and writes a style profile,
`style/me.md` in the config directory, which the `me` mode follows. It also
looks at where the text is going (an agent, a shell, an editor) and uses the
register the profile describes for that kind of writing.

```sh
rex-dictate me learn ~/Documents/sent-mail ~/notes/*.md   # add samples and relearn
rex-dictate me show                                        # read the profile
rex-dictate me edit                                        # adjust it by hand
```

Or **Learn My Writing Style…** in the palette. Samples accumulate
in `style/samples/`; `me forget` deletes them and the profile.

## Models and providers

| | Default | Why |
| --- | --- | --- |
| Transcription | `gpt-transcribe` | OpenAI's newest file transcription model. It takes context: it is told what is being dictated, and gets your `vocabulary`, the mode names and the submit phrases as keyword hints. |
| Cleanup | `gpt-6.2-sol`, `reasoning_effort = "low"` | Its lowest effort; it refuses "none". About 1.2 to 2 seconds per dictation. |
| Style profile, new modes | `gpt-6.2-sol`, `"medium"` | |

For faster cleanup, at some cost in judgement, use `gpt-5.4-mini` with
`reasoning_effort = "none"` (about 0.6 seconds). A model that refuses the
configured effort gets the lowest one it names, or none.

`gpt-live-transcribe` streams over a WebSocket and has no file endpoint, so
rex-dictate doesn't use it. Older models still work: `gpt-4o-mini-transcribe`
and `whisper-1` get the vocabulary as a glossary prompt instead.

Transcription and cleanup each use a provider from the config. Every
provider is an OpenAI-compatible API with a base URL and a key.

| Provider | Transcription model | Cleanup model |
| --- | --- | --- |
| `openai` (default) | `gpt-transcribe` | `gpt-6.2-sol` |
| `openrouter` | `openai/gpt-transcribe` | `openai/gpt-6.2-sol`, or any |
| `vercel` (AI Gateway) | `openai/gpt-transcribe` | `openai/gpt-6.2-sol`, or any |
| `local` | a model on this machine | — |

The config file holds only what you change; everything else follows the
defaults, which `rex-dictate config defaults` prints with an explanation of
each setting:

```toml
vocabulary = ["Tomas", "Rex", "Claude Code"]   # spellings, for t-rex too

[transcription]
provider = "local"            # or openai, openrouter, vercel
language = "en, pt"           # the languages you speak; empty detects them

[llm]
provider = "openrouter"
model = "openai/gpt-6.2-sol"

[providers.mine]              # any other OpenAI-compatible API
base_url = "https://api.example.com/v1"
api_key_env = "MINE_API_KEY"
```

**Model and Providers…** (under T-Rex in the command palette) and
`rex-dictate providers` change the cleanup model and provider, add
providers, and save or remove their keys; see
[t-rex's Models and keys](../t-rex/README.md#models-and-keys).

A key comes from `api_key`, else a key saved there (in the system keychain),
else the `api_key_env` variable, else the output of `api_key_cmd` (by
default `fnox get <NAME>`), which runs in the config directory so a
`fnox.toml` there is found. Rex starts the recorder outside
your shell, so a key only exported in your shell is not enough on its own.
On a machine without fnox, point `api_key_cmd` at whatever holds the key:

```toml
[providers.openai]
api_key_cmd = ["doppler", "secrets", "get", "OPENAI_API_KEY", "--plain", "--project", "default", "--config", "dev"]
```

Keys are looked up while you speak, so they add no delay.

Vercel AI Gateway serves transcription on its own endpoint rather than
`/audio/transcriptions`; `stt_api = "vercel"` (already set for `vercel`)
handles that.

### Local transcription

```sh
rex-dictate local use      # point [transcription] at the local server
rex-dictate local start    # download and load the model now (else on first use)
```

The local server is a small Python program run with
[uv](https://docs.astral.sh/uv/). It starts on first use, keeps the model in
memory, and exits after `idle_minutes`. How it runs the model depends on the
machine:

| Machine | Parakeet (default: `parakeet-tdt-0.6b-v3`) | Whisper (`whisper-large-v3-turbo`) |
| --- | --- | --- |
| Apple silicon | [parakeet-mlx](https://github.com/senstella/parakeet-mlx): 15 s of speech in about 0.1 s on an M3 Ultra | [mlx-whisper](https://github.com/ml-explore/mlx-examples/tree/main/whisper) |
| Linux, Windows, Intel Macs | [onnx-asr](https://github.com/istupakov/onnx-asr) on ONNX Runtime, CPU: 15 s in about 0.4 s on an M3 Ultra's CPU | [faster-whisper](https://github.com/SYSTRAN/faster-whisper), on CUDA when there is a GPU |

Parakeet knows 25 European languages; Whisper knows 99 and honours
`vocabulary`. Set `[local] backend` to choose (`mlx`, `onnx`,
`faster-whisper`), and `model` to a full repository name to use another
build. To use another OpenAI-compatible server instead, such as whisper.cpp's
`whisper-server`, set `managed = false` and its `base_url` under
`[providers.local]`.

## Privacy

The recording goes to the transcription provider (nowhere, with `local`),
with a one-line description of the target pane. The transcript goes to the
cleanup provider, with a short description of the target pane (program,
working directory, title, operating system) and, for modes with
`context: screen`, its last `context_lines` lines of screen, which helps it
spell names and commands. Set `context_lines = 0` to send no screen text.
History is kept in the state directory's `history.jsonl`, and the last
recording in `last.wav` there.

## Troubleshooting

`rex-dictate doctor` checks the microphone, the keys, the providers and the
Rex actions. Also:

- **No speech heard**: the microphone is muted or the wrong input is
  selected in the system's sound settings.
- **Nothing happens on the dictation key**: run `rex keymap | grep dictate`,
  and `./install.sh` again.
- **"No backend" for the microphone on Linux**: rex-dictate loads
  PipeWire/PulseAudio or ALSA at run time. On NixOS, those libraries are
  not on the default search path; a server reached from Rex for iOS needs no
  microphone.
- **rex-dictate stops starting on NixOS** after a system upgrade and a
  garbage collection: it was built against the C library that collection
  removed. Run `./install.sh` again. (When `install.sh` builds with Nix's
  gcc, it keeps that library from collection itself.)
- **Slow first local dictation**: the model is downloading; see
  `rex-dictate local log`.
- **Logs**: `rex-dictate history` shows each dictation's transcript, result,
  timings and error.

## Commands

```
record      Record, transcribe, clean up and type into a Rex pane (the floating pane)
stop        Stop the recording in progress and insert (--submit, --mode, --wait)
cancel      Abandon the recording in progress
status      Show the recording in progress
retry       Process the last recording again (--mode)
transcribe  Transcribe a WAV file and clean it up (--mode, --raw, --json)
clean       Clean up text as a mode would; --deliver types it into --target
history     Show recent dictations
modes       List, show, create, edit, delete, reset, rename modes; set the default
me          Learn your writing style for the me mode
providers   Choose the model and provider; add providers, save or remove their keys, test
install     Copy rex-dictate into ~/.local/bin, add its Rex actions and shortcuts and a config, and install t-rex beside it
setup       The same for rex-dictate where it is, without copying it
uninstall   Take out its Rex actions and the program, keeping t-rex, the config and the history
doctor      Check the microphone, providers, keys and Rex integration
config      Show where the config is, or create it (path, init, show, defaults)
local       Run the local transcription server (start, stop, status, log, use)
```

`rex-dictate record --simulate speech.wav` plays a file as if it were spoken,
to try everything without a microphone (`say -o s.aiff "hello"` and
`ffmpeg -i s.aiff -ar 16000 -ac 1 s.wav` make one on a Mac).

## Layout

rex-dictate is the speech half; the rest (modes, the model call, providers
and keys, the config, the Rex API) is t-rex's, in `../t-rex`. Each is its own
Go module: `rex-plugins/dictation` requires `rex-plugins/t-rex`, through a
`replace` to `../t-rex` in `go.mod` (and the repository's `go.work`).
`make test`, `make vet-all` here.

```
cmd/rex-dictate/   CLI
internal/audio     microphone capture (miniaudio via malgo), WAV, silence trimming
internal/hud       the floating-pane recorder and its controls
internal/pipeline  transcription, spoken commands, cleanup (through t-rex's transform), history
internal/stt       OpenAI-compatible and Vercel AI Gateway transcription
internal/session   the recording in progress, and stop requests to it
internal/localstt  the local server's lifecycle and backend choice
local/server.py    the local transcription server
lua/               the Rex actions
defaults.toml      dictation's settings, documented; t-rex's defaults.toml has the rest
```
