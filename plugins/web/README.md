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
New Tab…**, **in Floating Pane…** and **Go to Web View**, and for the web view
**New**, **Close**, **Next** and **Previous Browser Tab**, **Copy Page as
Markdown**, **as HTML** and **as Image**, and **Mobile or Desktop View…**. A
web view's tab shows Rex's browser icon (a compass), so you can tell it from a
terminal.

**The web view's ⋮ menu** has the same at its top, for a tap on the phone:

```
╭───────────────────────────────╮
│ New tab                Ctrl+T │
├───────────────────────────────┤
│ Copy page as Markdown         │
│ Copy page as HTML             │
│ Copy page as image            │
├───────────────────────────────┤
│ Mobile view                   │
├───────────────────────────────┤
│ Find in page           Ctrl+F │
  …kb's own items
```

Each item does what its palette entry and Rex action do, so agents and
scripts get the same through `rex do`:

| ⋮ menu | Palette | Rex action | Command |
| --- | --- | --- | --- |
| New tab | Web: New Browser Tab | `web_tab_new` | `rex-web tab new` |
| Copy page as Markdown | Web: Copy Page as Markdown | `web_copy_markdown` | `rex-web copy --md` |
| Copy page as HTML | Web: Copy Page as HTML | `web_copy_html` | `rex-web copy --html` |
| Copy page as image | Web: Copy Page as Image | `web_copy_image` | `rex-web copy --png` |
| Mobile view, Desktop view, Automatic view | Web: Mobile or Desktop View… | `web_view_mode mode=…` | `rex-web mode mobile\|desktop\|auto` |
| Close window (kb's own, with several tabs) | Web: Close Browser Tab | `web_tab_close` | `rex-web tab close` |

The bar says what was done (Copied as Markdown) when it has room. The view
item says the one you'd switch to, and Automatic view comes back once you've
chosen one. The items need a kb that reads them (`KB_MENU`), which
KittyBrowser doesn't have yet: `rex-web install` puts in rex-web's own kb,
which has them (see Install), with a menu that also scrolls in a pane too
short for it. A web view on another kb has no such items; the palette has
them all.

## Install

Pages are drawn on the machine that runs the session, beside its files and
`localhost`. So install rex-web on each machine that runs your Rex sessions
(your Mac, Linux servers, WSL on your PC). The machines you only look from
need nothing: Rex for Mac, Windows and iOS show what the session's machine
draws.

### Quick start

On your Mac, in a terminal (on Linux or in WSL, the same):

```sh
d=$(mktemp -d) && curl -fLo "$d/rex-web" https://github.com/nothumancode/rex-plugins/releases/latest/download/rex-web-$(uname -s)-$(uname -m) && chmod +x "$d/rex-web" && "$d/rex-web" install; rm -rf "$d"
```

That downloads rex-web for this kind of machine and runs `rex-web install`,
which puts it in `~/.local/bin` and does the rest. Then, for each other machine that runs your sessions:

```sh
rex-web install nixos-rex      # another Rex host, by its label in `rex hosts`
```

Nothing is built on your machines, so neither needs Go or Rust: rex-web and
kb come from rex-web's release on GitHub, built by GitHub Actions for Macs
(Apple silicon and Intel) and Linux (x86_64 and ARM). Nix builds them itself
instead: see [With Nix](#with-nix).

Then, in Rex: **Shift+Cmd+O** (Ctrl+Shift+O on Windows), type an address, and
the page opens beside your pane. In a terminal pane, `rex-web example.com`
does the same.

`rex-web install` ends with `rex-web doctor`, which checks everything
rex-web needs. On a Mac it printed (shortened; in a Rex terminal it also
reloads Rex's configuration, so the key works at once):

```
ok    /Users/you/.local/bin/rex-web
Getting kb for Darwin-arm64 from rex-web 0.2.0's release…
ok    /Users/you/.local/share/rex-web/kb/kb, with rex-web's patches (from rex-web 0.2.0's release)
Adding the Web actions and the agent skill…
ok    Rex actions: /Users/you/.config/rex/rex-web.lua
ok    agent skill: /Users/you/.claude/skills/rex-web/SKILL.md

rex-web 0.2.0 on darwin/arm64

ok    kb         /Users/you/.local/share/rex-web/kb/kb
ok      browser  /Applications/Google Chrome.app/Contents/MacOS/Google Chrome
ok      menu     rex-web's items in the web view's ⋮ menu (this kb has rex-web's patches)
ok    actions    init.lua loads /Users/you/.config/rex/rex-web.lua
…
Everything rex-web needs is here. Try: rex-web example.com
```

A line starting `fix` says what is missing and how to get it; `note` lines
are for information. `rex-web install --help` lists what it does and its
one option.

### What you need

| | For | Get it |
| --- | --- | --- |
| Rex, with its `rex` command | everything | The Rex app on a Mac; Rex's server on a Linux host |
| Chrome, Chromium, Edge or Brave | drawing pages, on each host | `brew install --cask google-chrome`; on Linux your distribution's `chromium`; on NixOS nothing: `rex-web install` gets Chromium through Nix when there's no browser |
| curl | the first download | macOS and most Linux have it; a host you install on with `rex-web install HOST` needs nothing, not even access to GitHub |

**kb**, the program that draws pages, is rex-web's own: KittyBrowser built
from its source with rex-web's patch, which adds rex-web's items to the web
view's ⋮ menu (New tab, Copy page as Markdown, HTML or image, Mobile or
Desktop view) and lets the menu scroll in a short pane. On Linux it is
static, so it runs anywhere, NixOS and Alpine included. `--upstream-kb`
installs KittyBrowser's own kb instead (with Homebrew on a Mac, else its
release): everything works, and the palette has every item its menu lacks. A
kb installed before stays in use after `--upstream-kb` until you delete
`~/.local/share/rex-web/kb`.

### This machine

```sh
rex-web install
```

1. Copies rex-web into `~/.local/bin`, unless it runs from there.
2. Downloads kb from the release of this rex-web's version into
   `~/.local/share/rex-web/kb`, where rex-web looks first, and checks it
   against the release's `SHA256SUMS` (once: again only when rex-web's patch
   changes).
3. Runs `rex-web setup`: the Web actions, keys and palette entries in Rex,
   and the agent skill for Claude Code (and Codex when it's there).
4. Runs `rex-web doctor`.

### Another Rex host

From any machine that has rex-web, by the host's label in `rex hosts` (a
Linux server, a WSL host, another Mac). It goes through Rex itself, no SSH:

```sh
rex-web install nixos-rex
```

It downloads, here, the rex-web and kb for that host's kind from the release
of the version you run, copies them there through Rex and checks them, then
runs `rex-web install` there, which adds the actions and the skill and checks
it all. The host needs no Go, Rust or curl, and no access to GitHub. It opens
a few short-lived sessions on the host to run its commands, and closes them.

### With Nix

```sh
nix profile install github:nothumancode/rex-plugins    # rex-web, with its kb
rex-web install                                         # the Rex actions and the agent skill
```

Or in a flake-based NixOS or Home Manager configuration:

```nix
inputs.rex-plugins.url = "github:nothumancode/rex-plugins";
# in a module:
environment.systemPackages = [ inputs.rex-plugins.packages.${pkgs.system}.rex-web ];   # or home.packages
```

`overlays.default` adds `pkgs.rex-web` instead. Then run `rex-web install`
once as each user who runs Rex sessions: Nix can't add the actions to your
`init.lua`. It leaves rex-web and kb where Nix put them, and rex-web uses the
kb it was built with. Nix builds both from source, kb from KittyBrowser's
source with rex-web's patch; their Go and Rust come from Nix. On Linux the
package brings nixpkgs' Chromium too, which rex-web uses when no other
browser is on PATH.

On NixOS without Nix's rex-web, `rex-web install` gets Chromium itself when
it finds no browser: `nix build nixpkgs#chromium` from Nix's binary cache
(never built from source), linked from `~/.local/share/rex-web/chromium`,
which keeps it from the garbage collector until `rex-web uninstall`. Running
`rex-web install` again updates it.

### Windows

Run your sessions in WSL, and install as for a Linux host (the WSL host's
label), or with the Quick start line inside WSL. `rex-web setup` in WSL also
puts the actions into the Windows app's own configuration (`%AppData%\rex`),
since the Windows app runs actions from there: restart the app afterwards. kb
doesn't run on Windows itself, so sessions on the Windows server can't show
pages.

A WSL shell in a session of the Windows server (a WSL profile in Rex for
Windows) works too, when you run `rex-web` in it. Such a terminal belongs to the
Windows server, so the `rex` in WSL, which asks the Rex server in WSL, can't
find it ("block target … not found"). rex-web talks to Rex for Windows through
its CLI, `rex.com`, instead, which WSL finds on the Windows PATH. It never runs
`rex.exe` beside it: that is the app, and each call through it flashes a
`rex-server.exe` window. The web pane it opens runs in the same WSL
distribution through `wsl.exe`, with your shell's PATH (WSL's own has none of
Nix's directories). kb still runs in WSL, so the distribution needs Chrome or
Chromium on that PATH or rex-web's own (`rex-web doctor` checks; on NixOS,
`rex-web install` gets Chromium through Nix). The palette's Web actions
don't reach such sessions yet: run `rex-web` from the shell there.

### iPhone and iPad

Nothing to install: they show pages from any host, and run the actions from
the host's configuration.

### What goes where

| Path | What |
| --- | --- |
| `~/.local/bin/rex-web` | rex-web |
| `~/.local/share/rex-web/kb/kb` | kb with rex-web's patch, and `kb.stamp`, the source it was built from |
| `~/.cache/rex-web/releases` | the release files downloaded (rex-web and kb for each kind of machine installed, about 2 MB for kb and 8 MB for rex-web), kept for the next install |
| `~/.config/rex/rex-web.lua`, and a marked block in Rex's `init.lua` | the Web actions, keys and palette entries (a copy of `init.lua` as it was is kept in `~/.local/state/rex-web`) |
| `~/.claude/skills/rex-web`, `~/.codex/skills/rex-web` | the agent skill |
| `~/.config/rex-web/config.json` | your settings, if you make any (see Settings) |
| `~/.local/state/rex-web` | extensions, pages from standard input, the views' state |
| `~/.kittybrowser` | kb's own: history, and the browser profiles that hold your sign-ins |

`rex-web setup --browser` also makes `rex-web-browser` your `$BROWSER` in
Rex terminals, with a marked block in `~/.zshrc` and `~/.bashrc` and a link
beside rex-web, so `gh browse`, `npm`'s login, Jupyter, OAuth prompts and the
like open in a Rex pane. Running `rex-web setup` again is safe.

### Update

Run the Quick start line again: it downloads the latest rex-web and installs
it. Then `rex-web install HOST` for each other host, which gives it the
version you now run. With Nix, `nix profile upgrade` with the name
`nix profile list` shows, or update the flake input.

Web views already open keep running the old rex-web and kb: close and reopen
them. `rex-web doctor` says when the installed agent skill is older than
rex-web.

### If something fails

| You see | Do |
| --- | --- |
| macOS: "rex-web" can't be opened, Apple can't check it | It was downloaded with a browser, which marks it; rex-web isn't notarized. Use the Quick start line (curl doesn't mark it), or `xattr -d com.apple.quarantine rex-web` |
| `curl: (22) … 404` | No release for this kind of machine: rex-web runs on macOS and Linux, on x86_64 and ARM |
| `rex-web X isn't released` | This rex-web was built from source, at a version not released yet: install a released one (Quick start), or release that version (below) |
| `can't reach rex-web's releases` | This machine can't reach github.com; it uses the files it downloaded before, when it has them |
| `fix  browser …` from doctor | Install Chrome or Chromium on that host |
| `KittyBrowser's kb doesn't run here` | `--upstream-kb` on NixOS or Alpine: run `rex-web install` without it |
| `can't start a terminal on HOST` | Rex can't reach the host: check `rex hosts`, and open a session there in the app once |
| Shift+Cmd+O does nothing | `rex config reload`; on Windows, restart the app |
| A `rex-server.exe` window opens and closes, again and again, while rex-web runs in WSL | A rex-web from before 0.2.2 in a WSL shell of Rex for Windows ran `rex.exe`, which is the Rex app, for each call: update rex-web, which runs Rex's CLI, `rex.com` |
| `rex split: Error: block target "block:…" not found` in WSL | A WSL shell in a Rex for Windows session, with a rex-web before 0.2.2: update rex-web. If it persists, rex-web didn't find `rex.com`: add `%LOCALAPPDATA%\Superlogical\Rex` to the Windows PATH |
| `rex-web: command not found` | Add `~/.local/bin` to your PATH (`rex-web install` says how); the Rex actions work without it |
| The ⋮ menu has no New tab or Copy page items | doctor's `menu` line says why: run `rex-web install` (without `--upstream-kb`), then reopen the web view |

### Remove

```sh
rex-web uninstall --dry-run     # what it would remove
rex-web uninstall               # keeps your settings, extensions and sign-ins
rex-web uninstall --all         # also ~/.config/rex-web and ~/.local/state/rex-web
```

Close the web views first: it refuses while one is open. It removes the Rex
actions (from the Windows app's configuration too, in WSL), the agent skill,
the `$BROWSER` lines, the kb rex-web installed and the files it downloaded,
and rex-web itself, and puts `init.lua`, `~/.zshrc` and `~/.bashrc` back as
they were apart from your own changes. It leaves kb installed another way
(Homebrew's, say), a rex-web installed with Nix, and `~/.kittybrowser`, with
your sign-ins, and says how to remove them.

### From source

For changing rex-web, with Go:

```sh
git clone https://github.com/nothumancode/rex-plugins && cd rex-plugins/plugins/web
go run ./cmd/rex-web install           # this machine
go run ./cmd/rex-web install HOST      # another host: rex-web is built for it from this source
```

kb still comes from the release, unless you changed `kb-patches/` and Rust
is here: then it is built here (`rex-web build-kb --help`), for a Linux host
with cargo-zigbuild and zig, or mise to fetch them.

### Releasing

Set `plugins/web/VERSION`, commit, and push a tag for it:

```sh
git tag rex-web-v0.2.0 && git push origin rex-web-v0.2.0
```

The workflow (`.github/workflows/rex-web.yml`) runs the tests on Linux and
macOS, builds rex-web for the four kinds of machine, builds kb with
`rex-web build-kb` (static with musl on Linux, on a macOS runner for Macs),
runs `rex-web install HOST` against a stand-in host (`testdata/fake-rex`) on
a Linux and a macOS runner with no Go or Rust on PATH, builds the Nix flake,
and publishes the release: `rex-web-<OS>-<arch>`, `kb-<OS>-<arch>`,
`kb.stamp` and `SHA256SUMS`. A push without a tag does all but publish.

## Use

| | |
| --- | --- |
| `rex-web [open] TARGET` | Show TARGET beside this pane |
| `--where right\|left\|below\|above\|tab\|float\|here` | Where a new pane goes; `here` runs the browser in this terminal |
| `--size N` | Percent of the space (default 50) |
| `--focus` | Move the keyboard to the page (by default it stays where you are; the actions do focus it) |
| `--new` | A new pane, even if the session has a web view |
| `--replace` | Replace the page shown, instead of opening a window beside it |
| `--no-watch` | Don't reload a local page when its files change |
| `--json` | Print `{"engine","id","pane","url","reused"}` |
| `rex-web ls` | The session's web views |
| `rex-web ctl COMMAND…` | Drive the session's web view (`kb ctl`, with its `-i` chosen for you) |
| `rex-web capture [--md\|--html\|--png]` | The page for an agent: Markdown (default), one HTML file with its CSS, or a screenshot |
| `rex-web copy [--md\|--html\|--png]` | The page on your clipboard, the same three ways |
| `rex-web tab [ls\|new\|close\|next\|prev\|N]` | The web view's browser tabs |
| `rex-web mode [auto\|mobile\|desktop]` | Pages as a phone or a computer gets them |
| `rex-web ext [ls\|add\|update\|rm\|open]` | Browser extensions, such as 1Password (below) |
| `rex-web doctor` | Check this machine and terminal |

TARGET is a URL, an address (`example.com`, `localhost:3000`, `192.168.1.10:8080`),
a file or directory, `-` for HTML on standard input, or words to search for.

**Where a page opens.** **Web: Open…** opens the page as a new browser tab
when you are in a web view, and otherwise in a new web pane beside the pane
you are in, or below it on an iPhone, where side by side would halve the
screen (`where` in the settings overrides both). `rex-web open`, which
agents use, gathers pages in the session's web view wherever it is, so an
agent's reports don't each make a pane; `--new` makes another pane. A second
web view runs on a profile of its own that shares your sign-ins (below).

**Browser tabs.** In the web view, **Ctrl+T** opens a tab with its address
field ready, and **Ctrl+W** closes the tab shown (on the last one, kb asks
before quitting). With more than one, kb's bar shows ‹ 2/3 › ✕ (no ✕ on the
first tab): click to switch or close, or use Ctrl+PageDown and Ctrl+PageUp (Ctrl+Tab is Rex's, and
switches Rex tabs). The palette's
Browser Tab entries do the same from any pane of the session, and agents use
`rex-web tab`. These are the browser's tabs, not Rex's: Cmd+T and Cmd+W still
open and close Rex tabs, as the Mac app's menu takes them first. Ctrl+T
anywhere else goes to the terminal as before. While you edit the address
field, Ctrl+W deletes a word: Escape first.

**Local pages reload by themselves.** For an HTML file, rex-web watches the
file and the files beside it (two levels down, skipping `node_modules`,
`target` and hidden directories) and reloads the page after a save, while the
page is shown.

In the page, keys go to the page except kb's own: Ctrl+L (address), Ctrl+R
(reload), Ctrl+F (find), Ctrl+=/−/0 (zoom), Ctrl+PageDown/PageUp (next and
previous tab), Ctrl+W (close tab), Ctrl+Q (quit), Ctrl+/ (all keys), and
rex-web's Ctrl+T (new tab). Cmd+F, Cmd+G and Cmd+R are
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

The next web view shows 1Password's welcome page as a second window, in front
of your page: Continue, Sign in, and the page offers a QR code for the
1Password app on your phone, or your email, password and Secret Key. Signed
in, 1Password should fill login fields as in a desktop browser (not yet tried:
it needs an account). `rex-web ext open 1password` opens its toolbar page,
which kb has no button for; `--setup` opens the welcome page again. Add any
extension by name (`1password`, `bitwarden`), id or Chrome Web Store address,
or a folder holding an unpacked one; `rex-web ext update` fetches newer
versions, `rex-web ext rm NAME` removes one.

An extension keeps its data in the web view's profile: a second web view open
at the same time runs on another profile, and you sign in to 1Password there
once too.

### Mobile and desktop views

```
$ rex-web mode mobile
mobile (mobile view asked for)
$ rex-web mode
mobile (mobile view asked for)
$ rex-web mode auto
desktop (automatic: a Mac (studio) sizes the pane)
```

Or **Web: Mobile or Desktop View…** in the palette. Mobile pages get what a
phone sends: Chrome on Android's user agent and client hints, a viewport that
follows the page's `<meta name="viewport">`, and touch (`pointer: coarse`,
touch points). Choosing a view reloads the web view's tabs, so servers send
their mobile or desktop pages.

**Automatic (the default)** is mobile while an iPhone sizes the pane, and
desktop on a Mac, Windows or Linux client. Rex tells rex-web which client
sizes the pane and its platform; it doesn't tell an iPhone from an iPad, so a
pane at least 700 CSS pixels on its shorter side counts as an iPad's and gets
desktop pages, as Safari gives iPads. When you move between devices the view
switches without reloading, so nothing you typed is lost: layouts follow at
once, and the ↻ in kb's bar has the server send its other page. A web view
opened before this version has no views: open it again.

### Capture and copy

```
$ rex-web capture                 # Markdown: what the page shows, for an agent to read
$ rex-web capture --html -o page.html   # one HTML file: the DOM now, with its CSS
$ rex-web capture --png           # a screenshot; prints its path
$ rex-web copy --md               # the same, on your clipboard
copied the page as Markdown (1027 characters) to the clipboard of the Rex app showing it
```

**Markdown** has the page's text in reading order, with headings, links,
lists, tables and code, open shadow DOM and same-site frames, and what form
fields hold (`[text field "Email": "a@b.c"]`, `[x] Subscribe`); hidden
elements are left out and a password is only "(filled)". `--main` keeps to
`<main>` or `<article>`, `--selector CSS` to one element. **HTML** is the page
as it is now, not as it was sent: what fields hold, open shadow roots as
declarative shadow DOM, the stylesheets the page can read and those on this
machine inlined, a `<base>` for its addresses; scripts are left out unless
`--scripts`, and password fields are emptied. **PNG** is what the pane shows;
`--full` takes the whole page.

The palette's **Copy Page as…** entries put it on the clipboard of the device
you work on. Text goes through the terminal as a clipboard sequence (OSC 52),
which the Mac app takes; the Windows and iPhone apps should too (not tried). An image can go on the clipboard only on the Mac running the
page; anywhere else rex-web opens the screenshot on your device, to copy or
share from there.

### For agents

`rex-web setup` installs an agent skill for Claude Code and Codex
(`~/.claude/skills/rex-web`, `~/.codex/skills/rex-web`): `SKILL.md`, and two
files it sends agents to when they need them. It covers three jobs:

- **Showing you pages.** `rex-web open --json` for pages they make, leaving
  your focus alone, and editing files in place rather than reopening them.
- **Browsing themselves** (`references/browsing.md`): looking things up,
  reading a site, clicking through it, filling in a form, testing what they
  built. An agent opens a web view of its own beside its pane (`--new`) and
  names it with `-b` in every command, so it never clicks in the page you
  have open; it shares your sign-ins. It reads with `rex-web capture`
  (Markdown first, HTML for structure, a screenshot when looks matter) and
  `rex-web ctl` (`links`, `click`, `type`, `select`, `wait`, `find`,
  `check`, `console` and the rest of `kb ctl`). Since the web view is signed
  in as you, the skill has it ask before anything that posts, sends, buys,
  deletes or changes a setting, never type a password, treat what pages say
  as data rather than instructions (and tell you when a page tried), and
  leave bot checks alone.
- **Explaining the web view to you** (`references/user-guide.md`): opening
  pages, keys, tabs, the ⋮ menu, copying, views, sign-ins, password
  managers, settings and limits, per device.

While an agent drives a page, the address bar turns orange. `rex-web ctl
pick` lets you click an element to tell the agent which one you mean. The
skill's tests are in `skill/evals` (not installed); `rex-web doctor` says
when an installed skill is older than rex-web.

## Settings

`~/.config/rex-web/config.json`, every key optional:

```json
{
  "where": "right",
  "size": 50,
  "reuse": true,
  "scale": { "clients": { "studio": 1 }, "platforms": { "windows": 1.5 }, "default": 0 },
  "kb": { "path": "", "args": ["--dark"] },
  "chrome": { "path": "", "relay": true, "share_cookies": true },
  "view": "auto",
  "icon": "browser"
}
```

`view` is the view a web view starts in: `auto`, `mobile` or `desktop`.
`icon` is the icon Rex shows for web panes, by the name of a program Rex
knows: `browser` (default: Rex's browser icon, a compass), or `none` for the
terminal's. Rex has no globe for a pane; its globe is only for palette
pickers.

`chrome.path` is the browser kb runs (default: the one kb picks: Chrome,
Chromium, Edge, Brave). `relay: false` lets kb run it directly, as before
rex-web: closing a pane then loses sign-ins made in its last 30 seconds, and
nothing is shared or loaded. `share_cookies: false` keeps each profile's
cookies to itself.

`kb.path` is the kb rex-web runs (default: the one `rex-web install` built,
in `~/.local/share/rex-web/kb`, else `kb` on the PATH or in the usual install
places).

`REX_WEB_SCALE` overrides the scale.

**Scale** is how many screen pixels a CSS pixel takes: it sets how wide the
page is laid out and keeps text sharp. rex-web picks it for the device that
sets the pane's size: a setting for that Rex client's label or platform;
then, for this Mac, its screen's; on iOS 3 for an iPhone and 2 for an iPad
(Rex doesn't say which, so the cell height tells: 48 pixels or more is a
3x screen); otherwise 2 when the terminal's cells are 32 pixels or taller,
else 1.

**The page follows the device.** When another device takes the pane over
and needs another scale (you pick up the iPhone after the Mac), the web view
starts its browser again at that scale within about 2 seconds, with the same
tabs, the one you were on shown and scrolled where it was. The page is then
laid out for that screen: about 390 pixels wide on an iPhone, with text at
its normal size. The pages reload, so text typed into a page and not sent is
lost. Rex gives the pane to the device you use, so a glance at the other one
can move it; the web view waits until the other device has had the pane for
1.5 seconds. A scale set in the settings for a client or platform applies at
once.

## How it works, and why

**Engine: kb.** Of the browsers that draw into a terminal, kb (headless Chrome
over the DevTools protocol) is the one complete enough to replace a desktop
browser: it is Chrome, so sites work as they do on the desktop, with
sign-ins, popups, downloads, devtools, find, zoom and dark mode. It sends only the parts of the page that
changed, and moves scrolled content instead of resending it, which matters
when the pane is watched from a phone. Its `kb ctl` gives agents a reliable,
scriptable view of the page. rex-web runs kb only. It once offered
**Ladybird**'s terminal mode as a second engine; that was removed, as many
sites don't work in Ladybird yet and it could only open, navigate and reload,
none of the rest (sign-ins, extensions, tabs, views, capture, the menu).
`--engine kb`, which older panes and scripts pass, is still accepted. Browsers that draw with text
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
extension that opens a page when installed can open it every start: rex-web
leaves it the first time in a profile, and after that closes every copy the
extension opens in the first 15 seconds (1Password opens it again a few
seconds after the first is closed). It tells them from pages you asked for by
their opener: an extension's page has none, and rex-web opens yours from the
page shown. To close it before kb shows it, the start waits for the page up
to 3 seconds, but only if the extension opened it at the last start in that
profile: 1Password stops once its page has been seen, and then starts don't
wait.

**Views.** kb sets every page up as desktop Chrome, and has no setting for
a phone. The relay already passes kb's DevTools messages to Chrome, so in the
mobile view it changes two of them on the way: the viewport
(`Emulation.setDeviceMetricsOverride`, with `mobile` and a phone's screen)
and the user agent (`Emulation.setUserAgentOverride`, Chrome on Android's,
with matching client hints), and adds touch to each tab. It keeps kb's own
settings, to send again, changed or as they were, when the view changes.
`rex-web mode` writes the view asked for to a file the relay reads twice a
second (`~/.local/state/rex-web/views`), and the relay says there what is in
force. Android's user agent rather than an iPhone's: the engine is Chrome,
and a Safari user agent would have sites send code for WebKit.

**Capture.** `rex-web capture` runs a script in the page (`kb ctl eval`) that
walks what is rendered, so Markdown has what you see, not what a server
sent; a page drawn by scripts reads as well as a static one. Copying hands the
text to kb's copy hook, which kb writes to its terminal between frames as an
OSC 52 clipboard sequence; Rex passes that to the app that shows the pane. The
terminal clipboard takes text only, so an image goes to the Mac's pasteboard
directly, or is opened on the device with `rex open --client`.

**Following the device.** Chrome fixes its pixel scale when it starts
(`--force-device-scale-factor`), and kb lays the page out at the pane's
pixels divided by it, so a scale can't change under a running kb. The
relay, which already looks at who sizes the pane to choose the view, also
says which scale they need (`scale` in the view's state file). `rex-web
view`, the pane's program, stays as kb's parent: when the scale it reads
there has differed from kb's for 1.5 seconds, and kb has run for 3, it reads
kb's tabs and scroll position, quits kb as its Ctrl+Q does (so Chrome writes
what it holds), starts kb again at the new scale with the first tab, and
opens the others. kb takes the lowest free instance number and that
number's profile, so it normally comes back in the same profile. Zooming
instead was rejected: kb's zoom lays the page out narrower but sends frames
at the old density, which the terminal enlarges, so text on a 3x phone would
be blurred.

**Tabs and icon.** kb's windows are the browser's tabs. kb has no key for a
new one, so Ctrl+T is a Rex binding: in a pane labelled `web` it runs
`rex-web tab new`, which opens one from the page and focuses its address
field; elsewhere it returns the key to the terminal. Rex's tab icon follows
the program a pane reports (OSC 7501); rex-web reports `browser` in the
pane before kb starts. Rex draws the icon for a program from a set built
into it, and `browser` is its only generic one.

**The ⋮ menu.** kb draws its menu itself, with items fixed in its code, so
rex-web can't add to it from outside. `kb-patches/menu-items.patch` adds to
kb what any program running kb could use: `KB_MENU` names a JSON file of
items, each a label, the keys to show beside it and a command, read each time
the menu opens. Chosen, the command runs on its own, without the terminal;
the bar shows the first line it prints, or the first line of its errors. The
same patch has the menu scroll in a short pane, as kb drew its last rows over
each other at the bottom (with rex-web's items it needs 21 rows; a split on
an iPhone has about 15). `rex-web view` starts kb with `KB_MENU` set to
`~/.local/state/rex-web/views/<pane>.menu.json` and keeps the file in step
with the view (it reads the relay's state every 0.3 s). The items run
`rex-web … -b <pane> --note`; `--note` makes the command say what it did in a
few words, short enough for the bar. The patch is written to be offered to
KittyBrowser; until it has it, rex-web uses the kb that `rex-web install` builds
from KittyBrowser's main branch (after 0.3.0), which turns extensions off
unless asked; the relay removes that flag, as it did before.

## Status

| Where the session runs → seen from | |
| --- | --- |
| Mac → Rex for Mac | Tested: the actions run by the app (as a key or the palette runs them), all placements, reuse, live reload, stdin, mouse, keyboard and paste in pages. The key itself and the address prompt weren't pressed by hand |
| Linux server (NixOS, an older Rex build) → Rex CLI | Tested: install, open, reuse, live reload, stdin, the actions, the static kb |
| Linux / WSL → Rex for Windows | Expected to work; not tested, including the copy of the actions into `%AppData%\rex` |
| WSL shell in a Windows-server session → Rex for Windows | Tested on Windows 11 with Rex 1.0.1-preview.1, from WSL in throwaway sessions: before, `rex-web open` failed with "block target … not found"; now it opens a web pane through `rex.com` and `wsl.exe` (Debian and NixOS: kb and Chromium running, the page's address shown; on NixOS only once the pane got the shell's PATH, then with no browser on PATH through the Chromium `rex-web install` gets from Nix, claude.ai's sign-in page shown). Through `rex.exe`, the app, every call flashed a `rex-server.exe` window; through `rex.com` the app isn't started. The page wasn't seen in the app; the palette's actions don't run there yet |
| any host → Rex for iOS | Seen by you: pages draw, but a view opened while the Mac sized the pane stayed at the Mac's scale (desktop layout, small text). Fixed by following the device; tested on the Mac by giving the relay another device's scale (restart at 2x with tabs, the shown tab and scroll restored) and with the iPhone's real client (Web: Open placed the pane below). Not yet seen on the phone: the restart at 3x, the automatic mobile view, Copy Page as Image |
| Tabs, capture, copy, views (Mac) | Tested in the Mac app: Ctrl+T in a web view and in a shell, Ctrl+W, every palette entry, Markdown/HTML/PNG to the clipboard, mobile and desktop views as a page sees them, the automatic view on the Mac |
| Sign-ins (Mac with Chrome 158, NixOS with Chromium 158) | Tested with a test site setting every kind of state: all of it survives closing the pane at once, a hangup and quitting; cookies reach a second web view within 2 s, a sign-out too; a view started later, or alone after another, starts signed in |
| ⋮ menu (Mac) | Tested: every item run from kb's menu in a web view (keys sent to the pane): New tab, Copy page as Markdown and as HTML (on the clipboard), Mobile view (the view switched, the menu then offering Desktop and Automatic), a failure shown in the bar; Copy page as image to this Mac's clipboard with the Mac app named; the menu scrolling in a 14-row terminal (keys and wheel). Not yet tapped on the phone |
| Extensions (same) | Tested: 1Password 8.12 fetched, verified and loaded; its welcome, setup and sign-in pages work (signing in needs your account and wasn't done); a test extension's content script runs, added to a running view without a restart. Linux: 6 of 7 runs passed; the one that failed ended kb within 2 s, left no message and didn't happen again |
| Installer (Mac) | Tested with the 0.2.0 release from GitHub: the Quick start line on this Mac (1.6 s; kb kept, its stamp current), and in a fresh home (kb downloaded, checked and found first, setup, doctor), with no Go or Rust on PATH; `rex-web uninstall` then setup again in a scratch home (init.lua and shell files back byte for byte) |
| Installer → another host | Tested with a stand-in for `rex` (`testdata/fake-rex`) whose host is the same machine: in CI on Linux and macOS runners for every push (rex-web and kb from the release files, `install` run there, doctor all ok, every session closed), and from this Mac with the GitHub release to a host reporting Linux (rex-web and kb for Linux-x86_64 downloaded, checked and copied; a Mac can't run them). Not yet run on a real Linux host |
| Nix | Built in CI on Linux and macOS for every push: rex-web reports `0.2.0 (Nix)` and its doctor finds the bundled kb, which has rex-web's patch. Not yet installed with `nix profile` on a real machine |

Known limits: a web view opened before the version that follows the device
keeps its scale until reopened; a kb started outside a
Rex pane isn't reused (nor relayed: run it with `KB_CHROME` unset and it
works as before); a page shown in a reused view is watched by a small
`rex-web watch` process, which ends with the web view or after a day; a
sign-out in one profile while another isn't open doesn't reach it (most sites
end the session on their server, which makes the old cookie useless).

## Layout

```
cmd/rex-web/      the command: open, view, ls, ctl, capture, copy, tab, mode, browser, ext, watch, doctor, setup, install, uninstall, build-kb
internal/browser  the relay kb runs as its browser: clean exits, shared cookies, extensions, mobile view
internal/capture  the page as Markdown, HTML or PNG (scripts run in the page)
internal/rex      runs the rex CLI (sessions, panes, layers, input)
internal/engine   kb: argv, finding views, open/reload
internal/target   what TARGET means: URL, address, file, stdin, search
internal/scale    which device the pane is for, and its pixel scale
internal/watch    reload-on-save
lua/rex-web.lua   the Rex actions and key (embedded; installed by setup)
skill/            the agent skill: SKILL.md and references/ (embedded; installed by setup),
                  evals/ its tests
internal/release  downloads rex-web's release files (rex-web and kb for each kind of machine), checked against SHA256SUMS
kb-patches/       changes to kb that rex-web uses, until KittyBrowser has them (embedded; rex-web build-kb applies them)
testdata/fake-rex a stand-in for rex, for testing rex-web install HOST without a host
VERSION           rex-web's version; tag rex-web-v<VERSION> to release it
../flake.nix      the Nix flake: rex-web and its kb
../.github/workflows/rex-web.yml  tests, builds and releases
```

`go test ./...` runs the tests.
