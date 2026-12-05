# Ladybird

Independent browser engine (C++, no Chromium or WebKit code). Since
2026-11-09 it has a terminal mode, `ladybird --headless=terminal URL`, that
draws pages into a terminal with the Kitty graphics protocol, takes the mouse
(SGR pixel reporting, mode 1016) and the Kitty keyboard protocol, and works in
Rex. rex-web supports it as an engine (`--engine ladybird`).

## Terminal mode, as used by rex-web

- `--headless=terminal` draws into the terminal; a status line at the bottom
  shows the title and URL as `Title — URL` and the keys (Ctrl+L url,
  Ctrl+R reload).
- `--device-pixel-ratio N` sets the scale (rex-web passes its chosen scale).
- It takes commands as APC sequences written to its terminal input:
  `ESC _ ladybird;COMMAND;ARG ESC \`, where COMMAND is `open` (ARG a URL),
  `back`, `forward`, `reload`, `quit` or `frames`. rex-web writes them with
  `rex block call -b PANE write`.
- There is no query interface: rex-web reads the current URL from the status
  line with `rex capture`.
- Builds before 2026-11-09 lack the mode; `ladybird --help` mentions
  `terminal` when it has it. Ladybird has no numbered releases: builds are
  per commit (the Mac here uses a mise `http` install of one).

## Sign-ins, passwords and extensions

From Ladybird's source and issue tracker, December 2026 (not run here):

- It keeps cookies, localStorage and more in `Ladybird.db` (SQLite) in its
  profile (`~/.local/share/Ladybird/Profiles/default` on Linux,
  `~/Library/Application Support/Ladybird/Profiles/default` on macOS;
  `--profile`, `--profile-path`, `--temporary-profile`), in terminal mode too.
  It writes cookies every 30 s and on exit, session cookies included, and
  terminal mode exits cleanly on SIGHUP and SIGTERM, so closing a pane should
  keep sign-ins.
- No extensions (WebExtensions tracking issue #16223 is open) and no password
  manager or autofill (#15541). rex-web's cookie sharing and extensions are
  kb's only.

## Why it isn't rex-web's default

It needs no Chrome, but the engine is still in development: many sites don't
work or look wrong yet, and in terminal mode there is no way for an agent to
read or drive a page beyond navigating it.
kb (headless Chrome) is the default; see [kittybrowser.md](kittybrowser.md).

## Sources

- LadybirdBrowser/ladybird - https://github.com/ladybirdbrowser/ladybird
- Extensions: https://github.com/LadybirdBrowser/ladybird/issues/16223;
  password manager: https://github.com/LadybirdBrowser/ladybird/issues/15541
- Storage: `Libraries/LibWebView/CookieJar.cpp`, `Profile.cpp`,
  `TerminalWebView.cpp` in the repository
- https://ladybird.org
