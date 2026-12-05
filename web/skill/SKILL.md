---
name: rex-web
description: "Show web pages and HTML you make to the user inside Rex, in a real browser pane beside yours, and drive it. Use it when you are running in a Rex terminal (REX_BLOCK is set) and the user should see a page: an HTML report, plan, chart or mockup you wrote, a local dev server, documentation, or any URL. Prefer it to telling the user to open a file or link: the page appears next to the conversation, on every device they use Rex from, and reloads by itself as you edit the file."
---
<!-- Installed by "rex-web setup". Running it again replaces this file. -->

# rex-web

`rex-web` opens a page in a Rex pane, drawn by a real browser (headless Chrome
through kb, KittyBrowser) with the Kitty graphics protocol. The user can
click, scroll and type in it; you can read and drive it. It draws on the
machine you run on, so `localhost` and local files work, and the user sees it
from their Mac, PC or phone alike.

Check you are in Rex first: `[ -n "$REX_BLOCK" ]`. Outside Rex, don't use it.

## Show a page

```sh
rex-web open --json report.html            # a file you wrote
rex-web open --json http://localhost:5173  # a dev server
rex-web open --json docs.rs/serde          # any address or URL
cat summary.html | rex-web open --json -   # HTML from standard input
```

It prints `{"engine":"kb","id":"1-f9dc","pane":"block:…","reused":false,…}`.
Keep `id` and `pane` for later commands.

- **It reuses the session's web view.** If one is open, the page appears as a
  new window in it (the user's sign-ins and earlier pages stay; Ctrl+Tab
  switches windows) instead of another pane. Pass `--new` only when the user
  wants a separate pane. `--replace` shows it in the current window instead.
- **Your focus stays put.** The pane opens beside yours without taking the
  keyboard, so the user can keep typing to you. Add `--focus` only when they
  asked to use the page now.
- **Files reload by themselves.** For a local HTML file, the page reloads
  whenever the file or files beside it (CSS, JS, images) change. Edit and
  save; don't reopen. `--no-watch` turns it off.
- Place it with `--where right|below|tab|float` and `--size 40` (percent).
- Write HTML pages to a file in the project, or a temporary directory, not
  only to stdin, when you will revise them: a file reloads in place.

For a self-contained report, inline the CSS and use system fonts; pages from
stdin are saved under `~/.local/state/rex-web/pages` and kept for a week.

## Read and drive the page

`rex-web ctl` drives the web view in your session (kb's `kb ctl`, with the
right `-i` chosen for you; `-b PANE` picks another pane):

```sh
rex-web ctl status                 # url, title, loading, errors
rex-web ctl check                  # fails if console errors or failed requests
rex-web ctl text                   # the page's main text
rex-web ctl screenshot --out /tmp/page.png   # then look at the image
rex-web ctl click 'text=Sign in'   # CSS, text=…, or @N from `links`
rex-web ctl eval 'document.title'
rex-web ctl viewport 1280          # desktop layout in a narrow pane
```

`kb ctl --help` lists every command (console, network, find, links, style,
box, scroll, hover, dialog, throttle, pick, …). While you send commands, the
address bar turns orange, so the user sees you at work. Act at a person's
pace, and never on a page that isn't yours to use.

When the user says "this button" or "that box", run `rex-web ctl pick`: they
click the element in the pane and you get its selector.

## Sign-ins and password managers

The user's sign-ins last on each host: across closed panes, restarts and web
views open at once. When a page needs a sign-in, ask the user to sign in in
the pane; never type their credentials or read them from anywhere. If they
want a password manager, `rex-web ext add 1password` (or `bitwarden`, an
extension id or Chrome Web Store address) adds it to the host's web views;
the next web view shows its sign-in page, and `rex-web ext open 1password`
opens its toolbar page. The user signs in to it, not you.

## Leaving it

Leave the pane open when you're done: the user may want to keep looking.
If the user closed it (`rex-web ls` no longer lists it), don't reopen it
unasked. To close it yourself when asked: `rex block close PANE`.

## When it fails

`rex-web doctor` says what is missing on this machine (the kb engine, Chrome,
graphics support) and how to fix it. If kb isn't installed, `rex-web
install` installs it. `rex-web open --engine ladybird …` uses Ladybird
instead, where its terminal mode is installed.
