# kb (KittyBrowser)

A browser for terminals with the Kitty graphics protocol: headless Chrome,
driven over the DevTools protocol, with its frames sent to the terminal and
input passed back. MIT licensed, Rust; v0.3.0 is the version used here. rex-web's default
engine.

## What rex-web relies on

- `kb [--name NAME] [--scale N] [--dark|--light] [URL]` runs it in the
  terminal. Default scale is 2 on macOS and 1 elsewhere; rex-web always
  passes its own.
- `kb list` prints one line per running kb, tab-separated: number, URL, the
  pane (`block:…` under Rex, from `REX_BLOCK`; `-` when headless), and the id
  (`N-xxxx`, or the name). rex-web keeps only kbs in panes of the session.
- `kb ctl -i ID COMMAND` drives a running kb: status (`url:`, `title:`,
  `loading:` lines), open, reload, back, forward, window, eval, text, check,
  screenshot, click, console, network, pick and many more (`kb ctl --help`).
  `open` waits for the load. While commands arrive, the address field is
  orange for 10 seconds.
- New windows: `kb ctl eval 'window.open("about:blank","_blank")'` opens one,
  and the next `kb ctl open` loads into the window shown. ‹ › in the bar and
  Ctrl+Tab switch windows; `kb ctl window` lists them.
- Profiles: the first unnamed kb on a machine gets
  `~/.kittybrowser/profile`; later ones get fresh `profile-N` (Chrome
  locks a profile). `--name NAME` keeps `~/.kittybrowser/profiles/NAME`,
  and a second kb with the same name is refused.
- It needs Chrome, Chromium, Edge or Brave; `kb doctor` checks the browser
  and, run in a pane, the terminal's graphics.
- `KB_CHROME` names the browser kb runs; kb only checks the file exists, and
  reads the brand it reports to sites from the file's name ("edge", "brave",
  "chromium", else Google Chrome). It passes `--headless=new
  --remote-debugging-pipe --user-data-dir=PROFILE --force-device-scale-factor=S`
  and `--disable-extensions` unless `KB_EXTENSIONS` is set, and talks
  DevTools on descriptors 3 (to Chrome) and 4 (from it), NUL-ended JSON, ids
  counting from 1. On quit it sends `Browser.close`, waits 2 s, then kills.
  rex-web sets `KB_CHROME` to its relay (`internal/browser`).
- In Rex it sends only the parts of the page that changed, and moves
  scrolled content rather than resending it.
- Cmd+F, Cmd+G and Cmd+R are Rex's own keys; kb's Ctrl versions work.
- Address input that isn't a URL becomes a Google search.

## Sign-ins and extensions (Chrome 158)

Measured on the Mac with a test site (cookies of every kind, localStorage,
IndexedDB):

- Quitting kb keeps everything. Closing its pane, or a hangup, within about
  30 s of a sign-in lost cookies (session, persistent, HttpOnly) and
  localStorage; IndexedDB survived. Chrome writes them every 30 s, and the
  hangup killed it, as kb ran it in the pane's terminal session.
- A Chrome in a session of its own exits cleanly 0.15 s after the end of its
  DevTools pipe closes, keeping everything: the relay's fix.
- `Extensions.loadUnpacked` over the pipe works without
  `--enable-unsafe-extension-debugging` (needed before Chrome 149). The
  extension is forgotten when Chrome exits and installed anew at the next
  load (`onInstalled` reason "install"), but its `chrome.storage` survives.
  Content scripts run. 1Password opens its welcome page 0.4 to 2.1 s after
  a load, and under kb opened it again 4.4 s after the first was closed;
  once the page had stayed open a while, later loads opened none. A page an
  extension opens (chrome.tabs.create) is a new target with no `openerId`
  that starts at the extension's address; a `window.open` window has the
  opener's id and starts at "" then about:blank.
- DevTools-assigned ids must fit in 32 bits: a call with id 2^40 got no
  answer. The relay numbers its calls from 2,000,000,000.

From Chromium's source (not run here): `--load-extension` is ignored by
Google Chrome since 137 (Chromium and Chrome for Testing still take it); the
Web Store installs through a prompt with no headless way to accept it;
SIGHUP and SIGINT make Chrome exit gracefully, waiting for the cookie
flush, while SIGTERM exits without waiting for it.

## Installing

- macOS: `brew install graiz/tap/kittybrowser`.
- Linux (glibc): the release tarball
  `kb-x86_64-unknown-linux-gnu.tar.gz` (or `aarch64`) with its `.sha256`.
- NixOS, musl: the gnu binary can't start ("Could not start dynamically
  linked executable"). Build a static one from source:
  `cargo zigbuild --release --locked --target x86_64-unknown-linux-musl`
  (`rustup target add` the target first; cargo-zigbuild 0.23.4 with zig).
  rex-web's release workflow does this, with rex-web's patch applied
  (`rex-web build-kb`), and `rex-web install` downloads it; the Nix flake
  builds it too.
- No Windows build; under Windows, use WSL.

## Sources

- graiz/KittyBrowser - https://github.com/graiz/KittyBrowser (tag v0.3.0 is
  commit 7c68d695ed57308c29190c6218ed390422e4f515)
- Chrome extensions without the Web Store UI:
  https://developer.chrome.com/docs/extensions/how-to/test/end-to-end-testing;
  `--load-extension` removed from Google Chrome:
  https://groups.google.com/a/chromium.org/g/chromium-extensions/c/1-g8EFx2BBY;
  `Extensions.loadUnpacked` without flags from 149:
  https://github.com/chromium/chromium/commit/0333892185
- Chrome's exit on signals: `chrome/browser/chrome_browser_main_posix.cc`;
  cookie writes every 30 s: `net/extras/sqlite/sqlite_persistent_cookie_store.cc`
