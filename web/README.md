# rex-web

Web pages in Rex panes. A real browser (Chrome, through
[kb](https://github.com/graiz/KittyBrowser)) draws the page into the pane with
the Kitty graphics protocol, and you click, scroll, type, sign in, use popups
and devtools as in a desktop browser. Coding agents use it to show you the
HTML they write, and to read and drive what's on the page.

```sh
rex-web example.com                 # a page beside this pane
rex-web report.html                 # a file: it reloads as the file changes
rex-web localhost:5173              # your dev server
cat summary.html | rex-web -        # HTML from a program
rex-web rust lifetimes              # a search
```

In the Rex app: **Shift+Cmd+O** (Ctrl+Shift+O on Windows) asks for an address
and opens it; the command palette has **Web: Open…**, **in New Pane…**, **in
New Tab…**, **in Floating Pane…** and **Go to Web View**.

## Install

Pages are drawn on the machine that runs the session, beside its files and
`localhost`. So install rex-web on each machine that runs your Rex sessions
(your Mac, Linux servers, WSL on your PC). The machines you only look from
need nothing: Rex for Mac, Windows and iOS show what the session's machine
draws.

**This Mac** (needs Go and Homebrew):

```sh
web/scripts/install-host.sh          # builds rex-web, installs kb, sets up Rex and the agent skill
```

**Another Rex host**, from this Mac, by its label in `rex hosts` (a Linux
server, a WSL host, another Mac). It goes through Rex itself, no SSH:

```sh
web/scripts/install-host.sh nixos-rex
```

It copies rex-web there and installs kb: with Homebrew on a Mac, otherwise
kb's release binary, checked against its SHA-256. Where that binary can't run
(NixOS, Alpine), it builds a static kb here from KittyBrowser v0.3.0's source,
which needs Rust and either cargo-zigbuild with zig, or mise. Then it runs
`rex-web setup` there.

Each host needs Chrome or Chromium (or Edge, Brave); `rex-web doctor` says what
is missing and how to get it.

**Windows.** Run your sessions in WSL, and install as for a Linux host (the WSL
host's label). `rex-web setup` in WSL also puts the actions into the Windows
app's own configuration (`%AppData%\rex`), since the Windows app runs actions
from there; restart the app afterwards. kb doesn't run on Windows itself, so
sessions on the Windows server can't show pages.

**iPhone and iPad** need nothing: they show pages from any host, and run the
actions from the host's configuration.

`rex-web setup` (run by the installer) does three things, and running it again
is safe:

- writes the actions to `rex-web.lua` beside Rex's `init.lua`, and adds a
  marked block to `init.lua` that loads it (a copy of `init.lua` as it was goes
  to `~/.local/state/rex-web/`), then runs `rex config check` and `reload`;
- installs the agent skill in `~/.claude/skills/rex-web` (and
  `~/.codex/skills/rex-web` when Codex is there);
- with `--browser`, makes `rex-web-browser` your `$BROWSER` in Rex terminals,
  so `gh browse`, `npm`'s login, Jupyter, OAuth prompts and the like open in a
  Rex pane.

## Use

| | |
| --- | --- |
| `rex-web [open] TARGET` | Show TARGET beside this pane |
| `--where right\|left\|below\|above\|tab\|float\|here` | Where a new pane goes; `here` runs the browser in this terminal |
| `--size N` | Percent of the space (default 50) |
| `--focus` | Move the keyboard to the page (by default it stays where you are; the actions do focus it) |
| `--new` | A new pane, even if the session has a web view |
| `--replace` | Replace the page shown, instead of opening a window beside it |
| `--engine kb\|ladybird` | The browser (default kb) |
| `--no-watch` | Don't reload a local page when its files change |
| `--json` | Print `{"engine","id","pane","url","reused"}` |
| `rex-web ls` | The session's web views |
| `rex-web ctl COMMAND…` | Drive the session's web view (`kb ctl`, with its `-i` chosen for you) |
| `rex-web ext [ls\|add\|update\|rm\|open]` | Browser extensions, such as 1Password (below) |
| `rex-web doctor` | Check this machine and terminal |

TARGET is a URL, an address (`example.com`, `localhost:3000`, `192.168.1.10:8080`),
a file or directory, `-` for HTML on standard input, or words to search for.

**One web view per session.** When the session already shows one, a new page
opens as a new window in it, like a new tab: your sign-ins and earlier pages
stay, and ‹ › in its address bar or Ctrl+Tab switch between them. `--new`
makes another pane, with a profile of its own that shares your sign-ins
(below).

**Local pages reload by themselves.** For an HTML file, rex-web watches the
file and the files beside it (two levels down, skipping `node_modules`,
`target` and hidden directories) and reloads the page after a save, while the
page is shown.

In the page, keys go to the page except kb's own: Ctrl+L (address), Ctrl+R
(reload), Ctrl+F (find), Ctrl+=/−/0 (zoom), Ctrl+Tab (next window), Ctrl+W
(close window), Ctrl+Q (quit), Ctrl+/ (all keys). Cmd+F, Cmd+G and Cmd+R are
Rex's, so use the Ctrl ones. The mouse's back and forward buttons work.

### Sign-ins and extensions

**Sign-ins last.** Sign in once on a host and you stay signed in: after
closing the pane, quitting, restarting, and in every web view open at the
same time.

1. Sign in to a site in a web view, then close its pane at once.
2. `rex-web example.com/account` later, or in another session at the same
   time: you are still signed in.

Sharing covers cookies, where nearly all sites keep a sign-in. A site that
keeps it in the page's own storage (localStorage, IndexedDB) stays signed in
in the profile you signed in from, which is the one most web views use.

**Password managers and other extensions** (kb only):

```
$ rex-web ext add 1password
fetching 1password from the Chrome Web Store...
added 1Password – Password Manager 8.12.48.25 (aeblfdkhhhdcdjpifhhbdiojplfjncoa)
```

The next web view opens 1Password's welcome page beside your page: Continue,
Sign in, and the page offers a QR code for the 1Password app on your phone,
or your email, password and Secret Key. Signed in, 1Password should fill
login fields as in a desktop browser (not yet tried: it needs an account). `rex-web ext open 1password` opens its
toolbar page, which kb has no button for; `--setup` opens the welcome page
again. Add any extension by name (`1password`, `bitwarden`), id or Chrome Web
Store address, or a folder holding an unpacked one; `rex-web ext update`
fetches newer versions, `rex-web ext rm NAME` removes one.

An extension keeps its data in the web view's profile: a second web view open
at the same time runs on another profile, and you sign in to 1Password there
once too. Ladybird has no extensions.

### For agents

The skill tells agents to use `rex-web open --json` for pages they make, to
leave your focus alone, and to edit files in place rather than reopen them.
They read and drive the page with `rex-web ctl status`, `text`, `check`,
`screenshot`, `click`, `eval`, `console`, `network` and the rest of `kb ctl`.
While an agent drives it, the address bar turns orange. `rex-web ctl pick`
lets you click an element to tell the agent which one you mean.

## Settings

`~/.config/rex-web/config.json`, every key optional:

```json
{
  "engine": "kb",
  "where": "right",
  "size": 50,
  "reuse": true,
  "scale": { "clients": { "studio": 1 }, "platforms": { "windows": 1.5 }, "default": 0 },
  "kb": { "path": "", "args": ["--dark"] },
  "ladybird": { "path": "", "args": [] },
  "chrome": { "path": "", "relay": true, "share_cookies": true }
}
```

`chrome.path` is the browser kb runs (default: the one kb picks: Chrome,
Chromium, Edge, Brave). `relay: false` lets kb run it directly, as before
rex-web: closing a pane then loses sign-ins made in its last 30 seconds, and
nothing is shared or loaded. `share_cookies: false` keeps each profile's
cookies to itself.

`REX_WEB_ENGINE` and `REX_WEB_SCALE` override `engine` and the scale.

**Scale** is how many screen pixels a CSS pixel takes, so text is sharp. rex-web
picks it for the device that sets the pane's size: a setting for that Rex
client's label or platform; then, for this Mac, its screen's; 2 for iPhone and
iPad; otherwise 2 when the terminal's cells are 32 pixels or taller, else 1.
The page keeps its scale until reopened, so a page opened from the Mac and
then viewed from the phone looks softer there.

## How it works, and why

**Engine: kb.** Of the browsers that draw into a terminal, kb (headless Chrome
over the DevTools protocol) is the one complete enough to replace a desktop
browser: it is Chrome, so sites work as they do on the desktop, with
sign-ins, popups, downloads, devtools, find, zoom and dark mode. It sends only the parts of the page that
changed, and moves scrolled content instead of resending it, which matters
when the pane is watched from a phone. Its `kb ctl` gives agents a reliable,
scriptable view of the page. **Ladybird**'s terminal mode (`--engine
ladybird`) works in Rex too and needs no Chrome, but many sites don't work in
Ladybird yet; rex-web supports it for opening, navigating and reloading, and
uses it where it is configured as the engine. Browsers that draw with text
characters (Browsh, Carbonyl) or show text only (w3m, lynx) were rejected:
pages agents make, with charts and layout, need real pixels.

**Where it runs.** Rex keeps graphics in the session's terminal on the host,
and every client draws them, so one implementation serves Mac, Windows, Linux
and iOS. The Rex apps run a key's or palette entry's action on the client's
own machine (Mac and Windows) or the session's host (iOS). The action
therefore starts `rex-web open` in an invisible terminal on the session's host
(`rex.session.new_block` with a command and no placement), which opens or
reuses the pane and exits. If rex-web is missing there, a small pane says so.

**Profiles.** kb keeps cookies and sign-ins in `~/.kittybrowser/profile` on
each host, separate from your everyday Chrome. Chrome lets one process use a
profile at a time, so the first kb on a host gets it and later ones get
`profile-2`, `profile-3`. `"kb": {"args": ["--name", "work"]}` gives the web
view its own lasting profile, `~/.kittybrowser/profiles/work`, which shares
nothing; kb refuses a second kb with the same name, so `--new` panes need the
default.

**Why sign-ins were lost, and the relay.** Chrome writes cookies and
localStorage to disk every 30 seconds. Closing a pane hangs up its terminal,
and the hangup reached Chrome too, which kb had started in the pane's
terminal session: Chrome died with up to 30 seconds of sign-ins unwritten.
rex-web now points kb's `KB_CHROME` at itself (a link named
`rex-web-chrome`, `-chromium`, `-edge` or `-brave`, so kb still names the
browser right). Started that way, rex-web moves to a session of its own,
starts the real browser and passes kb's DevTools pipe through. When kb ends,
however it ends, rex-web closes the pipe, and Chrome takes that as the sign
to exit cleanly, writing everything.

**Sharing sign-ins.** Each relay listens on a socket in
`~/.local/state/rex-web/chrome`. While other web views run, it asks its
Chrome for its cookies every two seconds (`Storage.getCookies`) and sends what
changed, new, changed and removed, to the others, which set the same
(`Storage.setCookies`). A Chrome starting while others run first takes their
cookies; one starting alone takes those of the profile used last, by opening
it for a moment. Starting only adds and updates cookies, never removes, so a
profile's own sign-ins are never lost to another's. A shared profile (one
Chrome, many views) was rejected: Chrome's pixel scale is fixed for the
whole browser when it starts, and the Mac (1x) and the iPhone (2x) need
different ones.

**Extensions.** The Chrome Web Store installs through a prompt in Chrome's
window, which headless Chrome hasn't got, and Google Chrome ignores
`--load-extension`. rex-web fetches the extension from the store's update
service, checks the developer's signature against the extension's id,
unpacks it into `~/.local/state/rex-web/extensions` with its key (so it keeps
its id, which its services expect), and the relay loads it with DevTools'
`Extensions.loadUnpacked` before kb's first page. Chrome forgets an extension
loaded that way when it exits, so it is loaded at every start, and Chrome
treats each as a new install; the extension's data stays in the profile. An
extension that opens a page when installed opens it every start: rex-web
leaves it the first time in a profile and closes it before kb shows it after
that.

## Status

| Where the session runs → seen from | |
| --- | --- |
| Mac → Rex for Mac | Tested: the actions run by the app (as a key or the palette runs them), all placements, reuse, live reload, stdin, both engines, mouse, keyboard and paste in pages. The key itself and the address prompt weren't pressed by hand |
| Linux server (NixOS, an older Rex build) → Rex CLI | Tested: install, open, reuse, live reload, stdin, the actions, the static kb |
| Linux / WSL → Rex for Windows | Expected to work; not tested (no Windows machine at hand), including the copy of the actions into `%AppData%\rex` |
| any host → Rex for iOS | Expected to show pages, as graphics are drawn by every client; touch input in pages not tested on a device |
| Sign-ins (Mac with Chrome 158, NixOS with Chromium 158) | Tested with a test site setting every kind of state: all of it survives closing the pane at once, a hangup and quitting; cookies reach a second web view within 2 s, a sign-out too; a view started later, or alone after another, starts signed in |
| Extensions (same) | Tested: 1Password 8.12 fetched, verified and loaded; its welcome, setup and sign-in pages work (signing in needs your account and wasn't done); a test extension's content script runs, added to a running view without a restart. Linux: 6 of 7 runs passed; the one that failed ended kb within 2 s, left no message and didn't happen again |

Known limits: the scale is chosen when a page opens; a kb started outside a
Rex pane isn't reused (nor relayed: run it with `KB_CHROME` unset and it
works as before); a page shown in a reused view is watched by a small
`rex-web watch` process, which ends with the web view or after a day; a
sign-out in one profile while another isn't open doesn't reach it (most sites
end the session on their server, which makes the old cookie useless).

## Remove

Delete the lines between `-- rex-web: begin` and `-- rex-web: end` in Rex's
`init.lua`, then `rex-web.lua` beside it, `~/.claude/skills/rex-web`,
`~/.codex/skills/rex-web`, `~/.local/bin/rex-web`, and `~/.config/rex-web` and
`~/.local/state/rex-web` (extensions included). kb: `brew uninstall
kittybrowser` or delete `~/.local/bin/kb`, and `~/.kittybrowser` for its
history and profiles.

## Layout

```
cmd/rex-web/      the command: open, view, ls, ctl, browser, ext, watch, doctor, setup, install
internal/browser  the relay kb runs as its browser: clean exits, shared cookies, extensions
internal/rex      runs the rex CLI (sessions, panes, layers, input)
internal/engine   kb and Ladybird: argv, finding views, open/reload
internal/target   what TARGET means: URL, address, file, stdin, search
internal/scale    which device the pane is for, and its pixel scale
internal/watch    reload-on-save
lua/rex-web.lua   the Rex actions and key (embedded; installed by setup)
skill/SKILL.md    the agent skill (embedded; installed by setup)
scripts/install-host.sh
```

`go test ./...` runs the tests.
