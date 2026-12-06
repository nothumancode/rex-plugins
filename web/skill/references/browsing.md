# Browsing with rex-web: the details

Read the part your task needs. Every command takes `-b "$P"`, the pane of
your own web view (SKILL.md, Browse yourself); it is left out below.

- [Looking things up](#looking-things-up)
- [Reading a page](#reading-a-page)
- [Forms and web apps](#forms-and-web-apps)
- [Sign-in walls](#sign-in-walls)
- [Popups, windows, tabs and frames](#popups-windows-tabs-and-frames)
- [Testing a page you built](#testing-a-page-you-built)
- [When the user means "this"](#when-the-user-means-this)
- [Screenshots](#screenshots)
- [Downloads and uploads](#downloads-and-uploads)
- [Errors and what to do](#errors-and-what-to-do)

## Looking things up

```sh
rex-web open --json --new 'https://html.duckduckgo.com/html/?q=sqlite+fts5+bm25'
rex-web ctl links --match sqlite.org      # results, with their real addresses
rex-web ctl click @2
rex-web ctl outline                       # the page's headings: decide what to read
rex-web ctl text --section 'Ranking'      # one section, by its heading; scrolls to it
rex-web ctl find 'bm25'                   # where it appears, under which heading
rex-web ctl tables; rex-web ctl tables 2  # list tables; print one, tab-separated
```

- Search with DuckDuckGo's HTML page, as above. Google and others often
  answer a browser driven like this one with a bot check. Search once, then
  read the results: many searches in a row bring a check on.
- Read with text, not screenshots: `outline`, then `text --section` or
  `find`, is far cheaper than the whole page.
- When you cite a page, leave it showing the passage (`find` and
  `text --section` scroll to it) and tell the user it's open beside you.
- A page that only needs reading, with no JavaScript or sign-in, is cheaper
  through a fetch tool if you have one. Use the browser when a page needs
  JavaScript, the user's sign-in or clicks, or when the user should see it.
- Console errors on other people's sites are theirs, not yours to fix.

## Reading a page

| You want | Run |
| --- | --- |
| The whole page, with links and fields | `rex-web capture` |
| Its main content only | `rex-web capture --main`, or `ctl text` |
| One part | `rex-web capture --selector CSS`, `ctl text CSS` |
| Its structure first | `ctl outline` (title and headings) |
| One section | `ctl text --section 'Heading words'` |
| Where something is said | `ctl find TEXT` (first 10; `--limit N`) |
| What you can click | `ctl links [--match TEXT]`, then `ctl click @N` |
| A table | `ctl tables`, `ctl tables N` |
| Images | `ctl images` (alt, size, caption, source) |
| The markup, classes, attributes | `ctl html CSS`, `rex-web capture --html -o FILE` |
| How it looks | `rex-web capture --png` (see Screenshots) |

`links` numbers last until the next `links`, and stop working (rather than
pointing elsewhere) if the page is replaced.

## Forms and web apps

1. **Read the form.** `rex-web capture --selector form` (or the whole page)
   lists each field with its label and what it holds:
   `[text field "Name": ""]`, `[choice "Country": "France" of …]`,
   `[ ] I agree`, `(•) Card`, `[button: Continue]`.
2. **Fill it in.** `ctl type SEL TEXT --clear` for text, `ctl select SEL
   OPTION` (value or label) for a list, `ctl click SEL` for a checkbox or
   radio button, `ctl upload SEL FILE` for a file. Selectors: `text=Label`,
   `#id`, `[name=email]`, or `:focus` after clicking into a field.
3. **Check before it counts.** If submitting sends anything as the user (a
   message, an order, a booking, a change to their account), read the form
   back with `capture`, tell the user what you're about to send, and wait
   for their yes. A search or a filter needs no asking.
4. **Submit.** Click the form's button. `click` answers once the page has
   settled: errors, dialogs, a download, a new address.
5. **Check what happened.** `capture --main`, or `ctl find 'Thank you'`.
   Web apps fill the page in after the click: `ctl wait SEL`, or
   `ctl wait body --text 'Saved'`, before reading.

`type` and `click` fail when the field is off screen or covered (by a
cookie banner, say), as a person couldn't reach it either: deal with what
covers it (`ctl box SEL` says what does), then try again. Dialogs (alert,
confirm, prompt) your command sets off are accepted at once; run
`ctl dialog dismiss` first if you'd rather they weren't, and `ctl dialog ask`
to hand them back to the user.

## Sign-in walls

When a page wants a sign-in:

1. Tell the user: "Please sign in to example.com in the web view beside me,
   and tell me when you're done." Don't type their details, and don't look
   for them in files or the environment.
2. Wait for their word, or wait on the page for something only a signed-in
   page has: `ctl wait 'text=Sign out' --timeout 300`.
3. Carry on. The sign-in lasts on this machine, in every web view, later
   too: next time you won't need to ask.

A sign-in with Google, Apple or a company's SSO opens a second window over
the page; the user signs in there and it closes itself. A password manager
in the browser (`rex-web ext ls` lists them) fills fields for the user, not
for you.

## Popups, windows, tabs and frames

- A window the page opens (a popup, a link to a new tab) is shown in its
  place, and your commands act on it. `click` says when one opens or
  closes; `ctl window` lists them, `ctl window N` shows another, and
  `ctl back` on a popup's first page closes it.
- `rex-web tab new URL` opens a tab of your own beside the page; commands
  act on the tab shown (`rex-web tab N` to switch). One tab per view is
  usually simpler: `ctl open URL`.
- Frames: `iframe#pay >>> #card` reaches into a frame from the same site.
  One from another site can't be reached: open its address instead.
- Shadow DOM: CSS selectors reach inside; `host >>> inner` to be exact.

## Testing a page you built

```sh
rex-web open --json --new report.html      # or the dev server's address
rex-web ctl check                          # fails on console errors, failed requests, an error page
rex-web ctl console --errors               # each error with its file and line
rex-web ctl network --failed
rex-web capture --png                      # then look at the image
rex-web ctl screenshot --selector '.chart' --out /tmp/chart.png
rex-web ctl box '.sidebar'                 # where it is, whether it shows, what covers it
rex-web ctl style '.title' font-size --why # computed CSS, and the rule that set it
rex-web ctl listeners 'button.save'        # why a click does nothing
```

- A local file reloads by itself when you save it or the files beside it:
  check again after each change, without reopening.
- Phone layout: `rex-web mode mobile` (what a phone gets: user agent,
  viewport, touch) or `ctl viewport 390` (only the width); put it back with
  `rex-web mode auto` or `ctl viewport reset`.
- Dark mode: `ctl scheme dark`, then `ctl scheme auto`.
- Loading states: `ctl throttle slow` (or `offline`), then `ctl throttle off`.
- A first visit: `ctl clear-storage`, then `ctl reload`. It signs the
  browser out of that site for good: only on your own pages.
- To show the user the result, open it in their web view (`rex-web open
  --json report.html`, without `--new`).

## When the user means "this"

When the user points at something on the page in words ("this button",
"the second card", "that gap"), ask them to click it in the web view, then
run:

```sh
rex-web ctl pick     # waits up to a minute; fails if they press Esc
```

The answer has a `selector` line ready for `click`, `text`, `box` and
`style`, with the element's size, styles and text. `ctl screenshot
--selector SEL` shows you what they picked. The page gets no click.

## Screenshots

- `rex-web capture --png` is what the pane shows; `--full` the whole page.
  It prints a path: read the image.
- `ctl screenshot --selector SEL` takes one element, which is smaller and
  clearer. One image pixel is one CSS pixel; `--size small` halves it;
  `--full` pages stop at 8000 pixels tall.
- Take one when looks matter (layout, a chart, colours, "is it broken?"),
  not after every step.

## Downloads and uploads

- A download goes where Chrome puts it on the machine the session runs on,
  usually `~/Downloads` there: not to the user's phone or laptop. `click`
  and `ctl status` say where it was saved and how far it has come.
- `ctl upload SEL FILE…` sends files from this machine to the page. Send
  only files meant for that site. kb refuses files that look like keys or
  sign-ins (`~/.ssh`, `.env`, private keys, cookies); only the user can send
  those, by choosing them in the page.

## Errors and what to do

| You see | It means | Do |
| --- | --- | --- |
| `not in a Rex terminal` | `REX_BLOCK` isn't set | You're outside Rex: no web view here |
| `no web view in this session` | None is open | `rex-web open --json --new URL` |
| `PANE isn't a web view` | Your web view was closed | `rex-web ls`; open a new one if the task needs it |
| `kb … is not installed` | kb is missing on this machine | `rex-web doctor`, then `rex-web install` |
| A command waits, then the page is `responding: no` | A script on the page is stuck | `ctl reload` |
| `click` fails: covered, off screen | A banner or dialog is over it | `ctl box SEL` says what covers it: close that first |
| The page reloaded and what you typed is gone | The user moved to another device, or the view changed | Re-read with `capture`, then go on |
| "Just a moment", a CAPTCHA | A bot check | Say so; try another source |
| `status` shows `chrome-extension://…` (1Password's welcome) | A new web view opened an extension's page in front of yours | `rex-web tab 1` shows your page; leave the other for the user |
| A command waits on a dialog | A dialog the user set off waits for them | `ctl status` names it: ask the user, or `ctl dialog dismiss` |
