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
- In Rex it sends only the parts of the page that changed, and moves
  scrolled content rather than resending it.
- Cmd+F, Cmd+G and Cmd+R are Rex's own keys; kb's Ctrl versions work.
- Address input that isn't a URL becomes a Google search.

## Installing

- macOS: `brew install graiz/tap/kittybrowser`.
- Linux (glibc): the release tarball
  `kb-x86_64-unknown-linux-gnu.tar.gz` (or `aarch64`) with its `.sha256`.
- NixOS, musl: the gnu binary can't start ("Could not start dynamically
  linked executable"). Build a static one from source:
  `cargo zigbuild --release --locked --target x86_64-unknown-linux-musl`
  (`rustup target add` the target first; cargo-zigbuild 0.23.4 with zig).
  `web/scripts/install-host.sh` does this.
- No Windows build; under Windows, use WSL.

## Sources

- graiz/KittyBrowser - https://github.com/graiz/KittyBrowser (tag v0.3.0 is
  commit 7c68d695ed57308c29190c6218ed390422e4f515)
