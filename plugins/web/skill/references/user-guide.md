# The web view: what to tell the user

Answer from this file when the user asks how to use the browser in Rex, or
what it can do. Keep answers short: the steps for the device they're on
(the Mac, Windows or an iPhone), the key or the tap, and offer to do it for
them when you can. Many things here you can do yourself with `rex-web`.

- [What it is](#what-it-is)
- [Opening a page](#opening-a-page)
- [Keys in the page](#keys-in-the-page)
- [Browser tabs](#browser-tabs)
- [The ⋮ menu](#the--menu)
- [Copying a page](#copying-a-page)
- [Mobile and desktop views](#mobile-and-desktop-views)
- [Sign-ins](#sign-ins)
- [Password managers and other extensions](#password-managers-and-other-extensions)
- [Working with an agent](#working-with-an-agent)
- [Several devices](#several-devices)
- [Settings](#settings)
- [What it doesn't do](#what-it-doesnt-do)
- [Installing, updating, removing](#installing-updating-removing)
- [When something is wrong](#when-something-is-wrong)

## What it is

The web view is a real browser, Chrome, in a Rex pane. It runs on the
machine the Rex session runs on, so that machine's `localhost` and files
open in it, and the user sees and uses it from any Rex app: Mac, Windows or
iPhone. Its tab in Rex shows a compass, Rex's browser icon. Pages work as
in Chrome: sign-ins, popups, web apps.

## Opening a page

| | Mac | Windows | iPhone, iPad |
| --- | --- | --- | --- |
| Open a page | **Shift+Cmd+O**, type an address or words to search | **Ctrl+Shift+O** | Command palette: **Web: Open…** |
| From the palette | **Web: Open…**, **Web: Open in New Pane…**, **in New Tab…** (a Rex tab), **in Floating Pane…** | same | same |
| Go back to it | **Web: Go to Web View** | same | same |

- **Web: Open…** opens the page as a new browser tab when the user is in a
  web view, and otherwise in a new pane beside the one they're in (below it
  on an iPhone, where side by side would halve the screen).
- In a shell: `rex-web example.com`, `rex-web report.html`,
  `rex-web localhost:3000`, `rex-web rust lifetimes` (a search),
  `cat page.html | rex-web -`.
- In the page, **Ctrl+L** edits the address. It completes from pages
  visited before; nothing typed is sent to a suggestion service.
- A local HTML file reloads by itself whenever it is saved.

## Keys in the page

Keys go to the page, except these:

| Key | Does |
| --- | --- |
| Ctrl+L | Edit the address |
| Ctrl+R | Reload |
| Alt+← / Alt+→, or Ctrl+[ / Ctrl+] | Back / forward (the mouse's side buttons too) |
| Ctrl+F, then Ctrl+G / Ctrl+Shift+G | Find on the page; next / previous match |
| Ctrl+= / Ctrl+− / Ctrl+0 | Zoom in / out / reset |
| Ctrl+T | New browser tab |
| Ctrl+W | Close the browser tab shown (on the last, it asks before quitting) |
| Ctrl+PageDown / Ctrl+PageUp | Next / previous browser tab |
| Alt+F | The ⋮ menu |
| Ctrl+Shift+C | Inspect: hover to highlight elements, click one for its details |
| Ctrl+C | Copy what is selected in the page |
| Ctrl+/ | All the keys |
| Ctrl+Q | Quit: the pane closes; sign-ins stay |

**On the Mac, use Ctrl, not Cmd**, for these: Cmd+F, Cmd+G, Cmd+R, Cmd+T and
Cmd+W belong to Rex (Cmd+T and Cmd+W open and close Rex tabs). Ctrl+Tab
switches Rex tabs, not browser tabs. Paste, clicking, scrolling and typing
work as in any browser. Keys can be changed in `~/.kittybrowser/keys` on
the session's machine (`kb keys` explains).

## Browser tabs

The web view has its own tabs, inside its pane. **Ctrl+T** opens one with
its address field ready; **Ctrl+W** closes the one shown. With more than
one, the bar shows **‹ 2/3 › ✕**: click to switch or close. The palette's
**Web: New Browser Tab**, **Close Browser Tab**, **Next** and **Previous
Browser Tab** work from any pane of the session. A popup a page opens (a
sign-in window, say) shows as a tab too and closes itself when done.

## The ⋮ menu

**Alt+F**, or click or tap **⋮** at the right of the web view's bar. Made
for the phone, where keys are awkward. At the top:

- **New tab**
- **Copy page as Markdown**, **as HTML**, **as image**
- **Mobile view** or **Desktop view** (and **Automatic view** once one is
  chosen)

Then the browser's own: **Find in page**, **Zoom**, **Select element**,
**View source**, **Network performance**, **ASCII mode**, **Keyboard
shortcuts**, **Quit browser**. In a short pane the menu scrolls (▲ ▼).

## Copying a page

From the ⋮ menu or the palette (**Web: Copy Page as Markdown**, **as
HTML**, **as Image**):

- **Markdown**: the page's text, headings, links, lists and tables, and
  what its form fields hold. Good for pasting into notes or a chat with an
  agent.
- **HTML**: the page as it is now, with its styles, as one file.
- **Image**: a screenshot. On the Mac running the session it goes on the
  clipboard; on any other device rex-web opens the screenshot there, to
  copy or share.

The bar says what was copied ("Copied as Markdown"). Text reaches the Mac
app's clipboard; the Windows and iPhone apps should take it too (not yet
tried).

## Mobile and desktop views

**Automatic** (the default): pages come as a phone gets them while an
iPhone sizes the pane, and as a computer gets them otherwise. Rex doesn't
tell an iPhone from an iPad, so a pane at least 700 CSS pixels on its
shorter side counts as an iPad's and gets desktop pages, as Safari gives
iPads.

To choose: ⋮ → **Mobile view** or **Desktop view**, or the palette's
**Web: Mobile or Desktop View…**; **Automatic view** goes back. Choosing
reloads the tabs. In a shell: `rex-web mode mobile|desktop|auto`, and
`rex-web mode` says which is in force and why.

## Sign-ins

Sign in once on a machine and the user stays signed in: after closing the
pane, quitting and restarting, and in every web view open at the same time.
Sign-ins are per machine: the Mac's web views and a Linux server's web
views are signed in separately. They're kept apart from the user's own
Chrome.

## Password managers and other extensions

```sh
rex-web ext add 1password       # or bitwarden, an extension id, or a Chrome Web Store address
```

The next web view opens 1Password's welcome page as a second tab, in front:
**Continue**, **Sign in**, then the QR code for the 1Password app on the
phone, or email, password and Secret Key. Then it fills sign-in fields as
in Chrome (not yet tried with a real account). The web view has no toolbar,
so `rex-web ext open 1password` opens its popup page; `rex-web ext ls`
lists extensions, `rex-web ext update` updates them, `rex-web ext rm NAME`
removes one. A second web view open at the same time keeps its own
extension data: sign in to 1Password there once too. You can run `ext add`
for the user; signing in to the password manager is theirs to do.

## Working with an agent

- Agents show their reports, plans and mockups as tabs in the web view; a
  file reloads as the agent edits it.
- An agent browses in a web view of its own, beside its pane, so it
  doesn't take over the user's page. The user can watch it work, and use it.
- While an agent drives a page, its address bar turns orange.
- To show an agent something on a page, tell it "this button" and click it
  when it asks: it gets exactly that element.
- An agent signs in to nothing itself: when a page needs a sign-in, it
  asks the user to sign in in its web view.
- **Copy page as Markdown** is a quick way to hand a page to an agent.

## Several devices

The page is drawn on the session's machine, so every Rex app shows the same
browser, with the same tabs and sign-ins. When the user moves from the Mac
to the iPhone, the web view starts again at the phone's screen scale and
reopens its tabs where they were, after a few seconds; text typed into a
page and not sent may be lost.

## Settings

`~/.config/rex-web/config.json` on the session's machine:

| Setting | Does |
| --- | --- |
| `"where": "right"` | Where a new pane goes: `right`, `left`, `below`, `above`, `tab` or `float` (unset: right, below on an iPhone) |
| `"size": 50` | Percent of the space a new pane takes |
| `"view": "auto"` | `auto`, `mobile` or `desktop` (see Mobile and desktop views) |
| `"icon": "browser"` | The icon on its Rex tab: a program Rex has an icon for, or `none` |
| `"scale": {"clients": {"studio": 1}, "platforms": {"windows": 1.5}}` | A fixed pixel scale for a device or platform, instead of following it |
| `"kb": {"args": ["--devtools"]}` | Turn on Chrome DevTools (F12): see below |

The README beside rex-web's source lists the rest.

## What it doesn't do

- **DevTools** are off: turning them on (above) lets any program on that
  machine reach the browser, so it stays off unless wanted. ⋮ → **Select
  element**, **View source** and **Network performance** cover the usual
  looks.
- **Bookmarks**: none. History is kept only to complete addresses.
- **Downloads** go to `~/Downloads` on the session's machine, not to the
  device the user is holding.
- **Bot checks**: some sites stop a browser like this one with a CAPTCHA or
  "Just a moment…".
- **Windows**: web views run in WSL, never on Windows itself: in sessions of a
  Rex server in WSL, or from a WSL shell in a Windows session (run `rex-web`
  there; the palette's Web actions don't reach those yet). WSL needs its own
  Chrome or Chromium (on NixOS, `rex-web install` gets Chromium through Nix).
  The iPhone and Windows apps only show them.
- **Cmd keys** on the Mac go to Rex (see Keys).

## Installing, updating, removing

Pages are drawn on the machine that runs the session, so rex-web goes on
each machine that runs Rex sessions; the Mac, Windows and iPhone apps that
only show them need nothing.

- The first time, one line downloads rex-web for the machine from its
  GitHub release and runs `rex-web install`; nothing needs Go or Rust:
  `d=$(mktemp -d) && curl -fLo "$d/rex-web"
  https://github.com/nothumancode/rex-plugins/releases/latest/download/rex-web-$(uname -s)-$(uname -m)
  && chmod +x "$d/rex-web" && "$d/rex-web" install; rm -rf "$d"` (one line).
- `rex-web install` installs it on this machine again; `rex-web install
  HOST` on another Rex host, by its label in `rex hosts` (through Rex, no
  SSH; the host needs nothing). With Nix: `nix profile install
  github:nothumancode/rex-plugins`, then `rex-web install`. `rex-web
  install --help` and the README, `plugins/web/README.md`, have the details.
- **Update:** the first-time line again, then `rex-web install HOST` for
  each other host; reopen web views.
- **Remove:** `rex-web uninstall` (`--dry-run` first shows what it removes;
  `--all` also removes settings and extensions). Sign-ins stay in
  `~/.kittybrowser` until the user deletes it.

These change the user's machines: run them only when the user asks.

## When something is wrong

- `rex-web doctor` on the session's machine says what is missing (kb,
  Chrome, graphics) and how to fix it; `rex-web install` installs or
  updates rex-web and kb.
- A web view that looks wrong after an update: close its pane and open the
  page again.
- The full manual is rex-web's README.
