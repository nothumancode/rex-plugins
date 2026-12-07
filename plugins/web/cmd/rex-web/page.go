package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"rex-plugins/web/internal/capture"
	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/engine"
	"rex-plugins/web/internal/rex"
	"rex-plugins/web/internal/target"
)

const captureUsage = `rex-web capture: the page in a web view, for an agent to read

usage:
  rex-web capture [-b PANE] [--md | --html | --png] [options]

  --md        (default) Markdown of what the page shows, in reading order:
              headings, lists, tables, links and images with full
              addresses, and form fields with what they hold
  --html      the page as one HTML file, as it is now: the DOM with field
              values and open shadow roots, the page's stylesheets inlined,
              scripts left out (--scripts keeps them)
  --png       a screenshot of what the pane shows (--full: the whole page);
              prints the file's path

options:
  -b PANE           the web view's pane (default: this session's)
  --selector CSS    only one element
  --main            md: only the main content (<main>, <article>)
  --scripts         html: keep the page's scripts
  --full            png: the whole page, not only what is shown
  -o FILE           write to FILE instead of printing (png: instead of a new
                    file in ~/.local/state/rex-web/captures, kept for a day)

rex capture on a web pane shows only kb's address bar: the page is an image.
`

const copyUsage = `rex-web copy: put the page in a web view on the clipboard

usage:
  rex-web copy [-b PANE] [--md | --html | --png] [--client CLIENT]

--md (default) and --html copy text, as rex-web capture prints it, to the
clipboard of the Rex app showing the pane. --png copies a screenshot to this
Mac's clipboard when CLIENT (rex client ls) is the Rex app on this Mac;
otherwise it opens the screenshot on CLIENT's device, to copy from there.

--note says what was done in a few words (Copied as Markdown), as the web
view's ⋮ menu shows it.
`

const tabUsage = `rex-web tab: the browser tabs of a web view (kb's windows)

usage:
  rex-web tab [ls] [--json]   list them; the one shown is marked
  rex-web tab new [TARGET]    open a tab: TARGET as rex-web open takes it, or
                              an empty tab with the address field ready
  rex-web tab close [N]       close the tab shown, or tab N; on the last tab,
                              --quit-last closes the web view, as a browser
                              closes its window
  rex-web tab next | prev     show the next or previous tab
  rex-web tab N               show tab N

  -b PANE    the web view's pane (default: this session's)

In the web view, Ctrl+T opens a tab and Ctrl+W closes one. With several,
kb's bar shows ‹ 2/3 › ✕ (click to switch or close; the first tab has no ✕),
and Ctrl+PageDown and Ctrl+PageUp switch. The command palette has Web: New,
Close, Next and Previous Browser Tab.
`

// findKB returns kb's program and the kb drawing in pane, or, if pane is
// empty or isn't a web view, the session's first web view.
func findKB(pane string) (string, engine.Instance, error) {
	cfg, err := config.Load()
	if err != nil {
		return "", engine.Instance{}, err
	}
	if !rex.Available() {
		return "", engine.Instance{}, errors.New("not in a Rex terminal")
	}
	eng := engine.New(cfg)
	program, err := eng.Find()
	if err != nil {
		return "", engine.Instance{}, err
	}
	panes, windows, err := sessionPanes(pane)
	if err != nil {
		return "", engine.Instance{}, err
	}
	list, _ := eng.List(panes)
	sort.Slice(list, func(i, j int) bool { return engine.Number(list[i].ID) < engine.Number(list[j].ID) })
	for _, inst := range list {
		if inst.Pane == pane {
			return program, inst, nil
		}
	}
	// One in the same Rex tab as the pane asked about, or as this one.
	near := windows[pane]
	if near == "" {
		near = windows[os.Getenv("REX_BLOCK")]
	}
	for _, inst := range list {
		if near != "" && windows[inst.Pane] == near {
			return program, inst, nil
		}
	}
	if len(list) == 0 {
		return "", engine.Instance{}, errors.New("no web view in this session: open one with rex-web URL")
	}
	return program, list[0], nil
}

// kbCtl runs kb ctl on a kb and returns what it printed.
func kbCtl(program string, inst engine.Instance, args ...string) (string, error) {
	cmd := exec.Command(program, append([]string{"ctl", "-i", inst.ID}, args...)...)
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errOut.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.String(), errors.New(strings.TrimPrefix(msg, "kb ctl: "))
	}
	return out.String(), nil
}

type pageFlags struct {
	pane, selector, out, client string
	md, html, png               bool
	main, scripts, full, asJSON bool
	quitLast                    bool
	note                        bool // say what was done in a few words, for kb's bar
}

func parsePageFlags(name string, args []string) (pageFlags, []string, error) {
	var f pageFlags
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&f.pane, "b", "", "")
	fs.StringVar(&f.pane, "pane", "", "")
	fs.StringVar(&f.selector, "selector", "", "")
	fs.StringVar(&f.out, "o", "", "")
	fs.StringVar(&f.out, "out", "", "")
	fs.StringVar(&f.client, "client", "", "")
	fs.BoolVar(&f.md, "md", false, "")
	fs.BoolVar(&f.md, "markdown", false, "")
	fs.BoolVar(&f.html, "html", false, "")
	fs.BoolVar(&f.png, "png", false, "")
	fs.BoolVar(&f.png, "image", false, "")
	fs.BoolVar(&f.main, "main", false, "")
	fs.BoolVar(&f.scripts, "scripts", false, "")
	fs.BoolVar(&f.full, "full", false, "")
	fs.BoolVar(&f.asJSON, "json", false, "")
	fs.BoolVar(&f.quitLast, "quit-last", false, "")
	fs.BoolVar(&f.note, "note", false, "")
	err := fs.Parse(interleave(args))
	return f, fs.Args(), err
}

func (f pageFlags) format() (string, error) {
	n := 0
	format := capture.Markdown
	for _, c := range []struct {
		on   bool
		name string
	}{{f.md, capture.Markdown}, {f.html, capture.HTML}, {f.png, capture.PNG}} {
		if c.on {
			n++
			format = c.name
		}
	}
	if n > 1 {
		return "", errors.New("choose one of --md, --html and --png")
	}
	return format, nil
}

func (f pageFlags) options(format string) capture.Options {
	return capture.Options{Format: format, Selector: f.selector, Main: f.main, Scripts: f.scripts, Full: f.full, Out: f.out}
}

func runCapture(args []string) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		fmt.Print(captureUsage)
		return 0
	}
	f, rest, err := parsePageFlags("capture", args)
	if err != nil || len(rest) > 0 {
		fmt.Fprint(os.Stderr, captureUsage)
		return 2
	}
	format, err := f.format()
	if err != nil {
		return fail("capture: %v", err)
	}
	program, inst, err := findKB(f.pane)
	if err != nil {
		return fail("capture: %v", err)
	}
	if format == capture.PNG {
		path, err := screenshot(program, inst, f.options(format))
		if err != nil {
			return fail("capture: %v", err)
		}
		fmt.Println(path)
		return 0
	}
	script, err := capture.Script(f.options(format))
	if err != nil {
		return fail("capture: %v", err)
	}
	text, err := kbCtl(program, inst, "eval", script)
	if err != nil {
		return fail("capture: %v", err)
	}
	text = strings.TrimSuffix(text, "\n")
	if format == capture.HTML {
		text, _ = capture.InlineLocalCSS(text)
	}
	if f.out != "" {
		if err := os.WriteFile(f.out, []byte(text), 0o644); err != nil {
			return fail("capture: %v", err)
		}
		fmt.Println(f.out)
		return 0
	}
	fmt.Print(text)
	if !strings.HasSuffix(text, "\n") {
		fmt.Println()
	}
	return 0
}

// screenshot saves a PNG of the page and returns its path.
func screenshot(program string, inst engine.Instance, o capture.Options) (string, error) {
	path := o.Out
	if path == "" {
		dir := filepath.Join(config.StateDir(), "captures")
		capture.Prune(dir)
		p, err := capture.PNGPath(dir)
		if err != nil {
			return "", err
		}
		path = p
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	args := []string{"screenshot", "--out", path}
	if o.Full {
		args = append(args, "--full")
	}
	if o.Selector != "" {
		args = append(args, "--selector", o.Selector)
	}
	if _, err := kbCtl(program, inst, args...); err != nil {
		return "", err
	}
	if st, err := os.Stat(path); err != nil || st.Size() == 0 {
		return "", fmt.Errorf("kb wrote no screenshot to %s", path)
	}
	return path, nil
}

func runCopy(args []string) int {
	if len(args) > 0 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		fmt.Print(copyUsage)
		return 0
	}
	f, rest, err := parsePageFlags("copy", args)
	if err != nil || len(rest) > 0 {
		fmt.Fprint(os.Stderr, copyUsage)
		return 2
	}
	format, err := f.format()
	if err != nil {
		return fail("copy: %v", err)
	}
	program, inst, err := findKB(f.pane)
	if err != nil {
		return fail("copy: %v", err)
	}
	if format == capture.HTML {
		// Read here, to inline the stylesheets the page may not read itself,
		// then handed back to the page to copy.
		script, err := capture.Script(f.options(format))
		if err != nil {
			return fail("copy: %v", err)
		}
		text, err := kbCtl(program, inst, "eval", script)
		if err != nil {
			return fail("copy: %v", err)
		}
		text, _ = capture.InlineLocalCSS(strings.TrimSuffix(text, "\n"))
		if err := copyText(program, inst, text); err != nil {
			return fail("copy: %v", err)
		}
		say(f.note, "Copied as HTML",
			"copied the page as HTML (%d characters) to the clipboard of the Rex app showing it", len([]rune(text)))
		return 0
	}
	if format != capture.PNG {
		script, err := capture.CopyScript(f.options(format))
		if err != nil {
			return fail("copy: %v", err)
		}
		n, err := kbCtl(program, inst, "eval", script)
		if err != nil {
			return fail("copy: %v", err)
		}
		what := map[string]string{capture.Markdown: "Markdown", capture.HTML: "HTML"}[format]
		say(f.note, "Copied as "+what,
			"copied the page as %s (%s characters) to the clipboard of the Rex app showing it", what, strings.TrimSpace(n))
		return 0
	}
	o := f.options(format)
	o.Out = ""
	path, err := screenshot(program, inst, o)
	if err != nil {
		return fail("copy: %v", err)
	}
	id, label, here, ok := imageClient(f.client, inst.Pane)
	if here {
		if err := pngToPasteboard(path); err != nil {
			return fail("copy: %v (the screenshot is %s)", err, path)
		}
		say(f.note, "Copied as image", "copied a screenshot of the page to the clipboard")
		return 0
	} else if ok {
		if _, err := rex.Run("open", "--client", id, rex.Path(path)); err != nil {
			return fail("copy: opening the screenshot on %s: %v (it is %s here)", label, err, path)
		}
		say(f.note, "Image opened on "+label,
			"opened the screenshot on %s, to copy from there: the clipboard of another device takes only text from here", label)
		return 0
	}
	if f.note {
		fmt.Fprintln(os.Stderr, "No Rex app shows the page")
		return 1
	}
	return fail("copy: no clipboard for an image here; the screenshot is %s", path)
}

// copyText puts text on the clipboard through kb's copy hook, handing it to
// the page a piece at a time.
func copyText(program string, inst engine.Instance, text string) error {
	const key = "window.__rexWebCopy"
	if _, err := kbCtl(program, inst, "eval", key+" = ''; 0"); err != nil {
		return err
	}
	for _, chunk := range capture.Chunks(text, 96<<10) {
		b, _ := json.Marshal(chunk)
		if _, err := kbCtl(program, inst, "eval", key+" += "+string(b)+"; 0"); err != nil {
			return err
		}
	}
	_, err := kbCtl(program, inst, "eval", "(() => { const t = "+key+"; delete "+key+"; "+
		"if (typeof __kbCopy !== 'function') throw new Error('this kb has no copy hook'); __kbCopy(t); return t.length; })()")
	return err
}

// imageClient picks the Rex app to give a screenshot to: client (by id or
// label) if it is an app still connected, else the one sizing the pane. It
// reports the app's id, its label, and whether it is the app on this Mac.
func imageClient(client, pane string) (id, label string, here bool, ok bool) {
	clients, err := rex.Clients(pane)
	if err != nil {
		return "", client, false, false
	}
	pick := func(match func(id, label string) bool) bool {
		for _, c := range clients {
			if c.Info == nil || c.Info.Kind != "app" || !match(c.ClientID, c.Info.Label) {
				continue
			}
			id, label = c.ClientID, c.Info.Label
			if label == "" {
				label = id
			}
			local := c.Principal.Transport == "unix" || c.Principal.Transport == "pipe"
			here = local && c.Info.Platform == "macos" && runtime.GOOS == "darwin"
			return true
		}
		return false
	}
	if client != "" && pick(func(id, label string) bool {
		return id == client || strings.HasSuffix(id, client) || label == client
	}) {
		return id, label, here, true
	}
	// The palette's action from rex do names a command line client, gone
	// by now; the app showing the pane is meant.
	if size, err := rex.BlockSize(pane); err == nil && size.Owner != "" {
		if pick(func(id, _ string) bool { return id == size.Owner }) {
			return id, label, here, true
		}
	}
	return "", client, false, false
}

// pngToPasteboard puts a PNG on this Mac's clipboard.
func pngToPasteboard(path string) error {
	script := fmt.Sprintf(`set the clipboard to (read (POSIX file %q) as «class PNGf»)`, path)
	out, err := exec.Command("osascript", "-e", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("osascript: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

type tab struct {
	N     int    `json:"n"`
	URL   string `json:"url"`
	Shown bool   `json:"shown"`
}

// tabs lists a kb's windows from kb ctl window ("2. https://… (shown)").
func tabs(program string, inst engine.Instance) ([]tab, error) {
	out, err := kbCtl(program, inst, "window")
	if err != nil {
		return nil, err
	}
	return parseTabs(out), nil
}

func parseTabs(out string) []tab {
	var list []tab
	for _, line := range strings.Split(out, "\n") {
		num, rest, ok := strings.Cut(strings.TrimSpace(line), ". ")
		n, err := strconv.Atoi(num)
		if !ok || err != nil || n <= 0 {
			continue
		}
		rest = strings.TrimSpace(rest)
		shown := strings.HasSuffix(rest, " (shown)")
		list = append(list, tab{N: n, URL: strings.TrimSuffix(rest, " (shown)"), Shown: shown})
	}
	if len(list) == 1 {
		list[0].Shown = true
	}
	return list
}

func shownTab(list []tab) int {
	for _, t := range list {
		if t.Shown {
			return t.N
		}
	}
	return 1
}

func runTab(args []string) int {
	f, rest, err := parsePageFlags("tab", args)
	if err != nil {
		fmt.Fprint(os.Stderr, tabUsage)
		return 2
	}
	sub := "ls"
	if len(rest) > 0 {
		sub, rest = rest[0], rest[1:]
	}
	if sub == "help" || sub == "-h" || sub == "--help" {
		fmt.Print(tabUsage)
		return 0
	}
	program, inst, err := findKB(f.pane)
	if err != nil {
		return fail("tab: %v", err)
	}
	list, err := tabs(program, inst)
	if err != nil {
		return fail("tab: %v", err)
	}
	show := func(n int) int {
		if _, err := kbCtl(program, inst, "window", strconv.Itoa(n)); err != nil {
			return fail("tab: %v", err)
		}
		return 0
	}
	switch sub {
	case "ls", "list":
		if f.asJSON {
			if list == nil {
				list = []tab{}
			}
			return printJSON(list)
		}
		for _, t := range list {
			mark := " "
			if t.Shown {
				mark = "*"
			}
			fmt.Printf("%s %d. %s\n", mark, t.N, t.URL)
		}
		return 0
	case "new", "open":
		if len(rest) == 0 {
			if _, err := kbCtl(program, inst, "eval", `window.open("about:blank", "_blank") ? "opened" : "blocked"`); err != nil {
				return fail("tab: %v", err)
			}
			// kb shows the new window; its address field takes the typing.
			time.Sleep(300 * time.Millisecond)
			_, _ = rex.Run("send-key", "-b", inst.Pane, "ctrl+l")
			return 0
		}
		t, err := target.Resolve(strings.Join(rest, " "), os.Stdin, config.StateDir())
		if err != nil {
			return fail("tab: %v", err)
		}
		cfg, _ := config.Load()
		if err := engine.New(cfg).Open(inst, t.URL, true); err != nil {
			return fail("tab: %v", err)
		}
		return 0
	case "close":
		if len(list) <= 1 {
			if f.quitLast {
				// As a browser closes its window with its last tab.
				_, err := kbCtl(program, inst, "quit")
				return errCode(err)
			}
			return fail("tab: the web view has one tab; to close the web view, close its pane (or rex-web ctl quit)")
		}
		if len(rest) > 0 {
			n, err := strconv.Atoi(rest[0])
			if err != nil || n < 1 || n > len(list) {
				return fail("tab: no tab %s; there are %d", rest[0], len(list))
			}
			if code := show(n); code != 0 {
				return code
			}
		}
		closed := func(wait time.Duration) bool {
			for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
				if now, err := tabs(program, inst); err == nil && len(now) < len(list) {
					return true
				}
			}
			return false
		}
		// The page closes itself: Chrome lets it when a script opened it (a
		// popup, a tab rex-web opened) or it has one page of history. kb
		// then shows the tab before it.
		if _, err := kbCtl(program, inst, "eval", "window.close(), 'asked'"); err == nil && closed(time.Second) {
			return 0
		}
		// Otherwise kb's own key for it (close-window). (Not first: while its
		// address field is edited, kb takes Ctrl+W as delete-a-word.)
		_, _ = rex.Run("send-key", "-b", inst.Pane, "ctrl+w")
		if closed(1500 * time.Millisecond) {
			return 0
		}
		return fail("tab: kb didn't close the tab (is close-window still Ctrl+W in ~/.kittybrowser/keys?)")
	case "next", "prev", "previous":
		if len(list) <= 1 {
			return 0
		}
		cur := shownTab(list)
		next := cur%len(list) + 1
		if sub != "next" {
			next = (cur+len(list)-2)%len(list) + 1
		}
		return show(next)
	default:
		n, err := strconv.Atoi(sub)
		if err != nil {
			fmt.Fprint(os.Stderr, tabUsage)
			return 2
		}
		if n < 1 || n > len(list) {
			return fail("tab: no tab %d; there are %d", n, len(list))
		}
		return show(n)
	}
}

// say prints what was done: in a few words with --note, for the bar of the
// web view whose ⋮ menu ran the command, else in full.
func say(note bool, short, long string, a ...any) {
	if note {
		fmt.Println(short)
		return
	}
	fmt.Printf(long+"\n", a...)
}
