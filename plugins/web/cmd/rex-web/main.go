// rex-web opens web pages and HTML inside Rex panes, drawn by a browser that
// renders into the terminal with the Kitty graphics protocol.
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
	"regexp"
	"sort"
	"strings"
	"time"

	web "rex-plugins/web"
	"rex-plugins/web/internal/browser"
	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/engine"
	"rex-plugins/web/internal/rex"
	"rex-plugins/web/internal/scale"
	"rex-plugins/web/internal/target"
)

// version is rex-web's version, from plugins/web/VERSION.
var version = strings.TrimSpace(web.Version)

// build says how this rex-web was built: "release" by the release workflow,
// "nix" by the Nix flake (both with -X main.build=...), "" from source. A
// build from source may differ from the release of its version.
var build string

// versionLine is what rex-web version prints.
func versionLine() string {
	switch build {
	case "release":
		return "rex-web " + version
	case "nix":
		return "rex-web " + version + " (Nix)"
	}
	return "rex-web " + version + " (built from source)"
}

const usage = `rex-web: open web pages and HTML inside Rex panes

usage:
  rex-web [open] [options] [TARGET]   show TARGET in a web pane beside this one
  rex-web view [options] [TARGET]     run the browser in this terminal (what web panes run)
  rex-web ls [--json]                 the web views in this Rex session
  rex-web ctl [-b PANE] COMMAND...    drive the session's web view (kb ctl)
  rex-web capture [--md|--html|--png] the page for an agent: Markdown (default), one HTML
                                      file with its CSS, or a screenshot (rex-web capture help)
  rex-web copy [--md|--html|--png]    put the page on the clipboard
  rex-web tab [ls|new|close|next|prev|N]  the web view's browser tabs
  rex-web mode [auto|mobile|desktop]  show pages as a phone or a computer gets them
  rex-web browser URL...              open URLs from other programs ($BROWSER=rex-web-browser)
  rex-web ext [ls|add|update|rm|open] browser extensions, such as 1password (rex-web ext help)
  rex-web doctor                      check this machine and terminal, and say what to fix
  rex-web setup [--browser]           add the Rex actions and keys, and the agent skill
  rex-web install [HOST]              install or update rex-web, kb, the Rex actions and the
                                      agent skill, here or on a Rex host (rex-web install --help)
  rex-web uninstall [--all]           remove what rex-web installed (rex-web uninstall --help)
  rex-web version

TARGET is a URL, an address such as example.com or localhost:3000, a file or
directory on this machine, "-" for HTML on standard input, or words to search
for. Without TARGET the browser starts with its address field.

open options:
  --where right|left|below|above|tab|float|here   where a new pane goes (default right)
  --size N          percent of the space a new pane takes (default 50)
  --focus           move the focus to the page (default: leave it where it is)
  --new             open a new pane even if the session has a web view
  --reuse focused   show TARGET in a web view only if --anchor is one; else
                    open a new pane (as Web: Open does). Default: session,
                    the session's web view wherever it is
  --client ID       the Rex client asking: on a phone a new pane goes below
  --replace         show TARGET in the web view's current window instead of a new one
  --no-watch        don't reload a local page when its files change
  --anchor BLOCK    the pane to open beside (default: this one)
  --json            print the pane and kb's id as JSON

Settings: ~/.config/rex-web/config.json (see README). REX_WEB_SCALE overrides
the scale.
`

// route picks the command for a command line. Run as rex-web-browser (the
// $BROWSER link), its arguments are URLs, unless the first is a subcommand:
// rex-web starts its own subcommands by its path, which may be that link.
func route(argv0 string, args []string) (string, []string) {
	if len(args) > 0 {
		switch args[0] {
		case "open", "view", "ls", "list", "ctl", "capture", "copy", "tab", "mode", "browser", "ext", "doctor", "setup", "install", "uninstall", "build-kb", "watch", "version", "help", "-h", "--help":
			return args[0], args[1:]
		}
	}
	if strings.HasPrefix(filepath.Base(argv0), "rex-web-browser") {
		return "browser", args
	}
	if browser.IsLink(filepath.Base(argv0)) {
		return "chrome", args // kb starting its browser
	}
	return "open", args
}

// selfPath is this program's real path, for running its subcommands: never
// the rex-web-browser link it may have been started by.
func selfPath() string {
	self, err := os.Executable()
	if err != nil {
		return "rex-web"
	}
	if real, err := filepath.EvalSymlinks(self); err == nil {
		return real
	}
	return self
}

func main() {
	browser.Fetched = config.FetchedChromium()
	cmd, args := route(os.Args[0], os.Args[1:])
	var code int
	switch cmd {
	case "open":
		code = runOpen(args)
	case "view":
		code = runView(args)
	case "ls", "list":
		code = runList(args)
	case "ctl":
		code = runCtl(args)
	case "capture":
		code = runCapture(args)
	case "copy":
		code = runCopy(args)
	case "tab":
		code = runTab(args)
	case "mode":
		code = runMode(args)
	case "browser":
		code = runBrowser(args)
	case "ext":
		code = runExt(args)
	case "doctor":
		code = runDoctor(args)
	case "setup":
		code = runSetup(args)
	case "install":
		code = runInstall(args)
	case "uninstall":
		code = runUninstall(args)
	case "build-kb":
		code = runBuildKB(args)
	case "watch":
		code = runWatch(args)
	case "chrome":
		code = runChrome(args)
	case "version":
		fmt.Println(versionLine())
	default:
		fmt.Print(usage)
	}
	os.Exit(code)
}

func printJSON(v any) int {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fail("%v", err)
	}
	fmt.Println(string(b))
	return 0
}

func fail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "rex-web: "+format+"\n", a...)
	return 1
}

// openOptions are the flags of open and browser.
type openOptions struct {
	where, anchor, reuse string
	client               string
	size                 int
	focus, newPane       bool
	replace, noWatch     bool
	json                 bool
	whereGiven           bool
}

func parseOpen(name string, args []string, cfg config.Config) (openOptions, []string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var o openOptions
	fs.StringVar(&o.where, "where", cfg.Where, "")
	fs.IntVar(&o.size, "size", cfg.Size, "")
	fs.BoolVar(&o.focus, "focus", false, "")
	fs.BoolVar(&o.newPane, "new", false, "")
	fs.BoolVar(&o.replace, "replace", false, "")
	fs.Func("engine", "", engine.CheckName) // from when there was a choice
	fs.BoolVar(&o.noWatch, "no-watch", false, "")
	fs.StringVar(&o.anchor, "anchor", "", "")
	fs.StringVar(&o.reuse, "reuse", reuseSession, "")
	fs.StringVar(&o.client, "client", "", "")
	fs.BoolVar(&o.json, "json", false, "")
	if err := fs.Parse(interleave(args)); err != nil {
		return o, nil, err
	}
	fs.Visit(func(f *flag.Flag) { o.whereGiven = o.whereGiven || f.Name == "where" })
	if o.reuse != reuseSession && o.reuse != reuseFocused {
		return o, nil, fmt.Errorf("--reuse %q: use session or focused", o.reuse)
	}
	switch o.where {
	case "right", "left", "below", "above", "tab", "float", "here":
	default:
		return o, nil, fmt.Errorf("--where %q: use right, left, below, above, tab, float or here", o.where)
	}
	return o, fs.Args(), nil
}

// interleave moves flags before the positional arguments, so that
// `rex-web open page.html --focus` works as well as the other order.
func interleave(args []string) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") {
				switch name {
				case "where", "size", "engine", "anchor", "scale", "pane", "url", "b",
					"client", "selector", "o", "out", "reuse":
					if i+1 < len(args) {
						flags = append(flags, args[i+1])
						i++
					}
				}
			}
			continue
		}
		rest = append(rest, a)
	}
	return append(flags, rest...)
}

type openResult struct {
	Engine string `json:"engine"`
	ID     string `json:"id,omitempty"`
	Pane   string `json:"pane"`
	URL    string `json:"url,omitempty"`
	File   string `json:"file,omitempty"`
	Reused bool   `json:"reused"`
}

func runOpen(args []string) int {
	cfg, err := config.Load()
	if err != nil {
		return fail("%v", err)
	}
	o, rest, err := parseOpen("open", args, cfg)
	if err != nil {
		return fail("%v\n\n%s", err, usage)
	}
	return open(cfg, o, strings.Join(rest, " "))
}

func open(cfg config.Config, o openOptions, input string) int {
	t, err := target.Resolve(input, os.Stdin, config.StateDir())
	if err != nil {
		return fail("%v", err)
	}
	inRex := o.anchor != "" || rex.Available()
	if o.where == "here" || !inRex {
		if !inRex && o.where != "here" {
			fmt.Fprintln(os.Stderr, "rex-web: not in a Rex terminal, so showing the page here")
		}
		var viewArgs []string
		if o.noWatch {
			viewArgs = append(viewArgs, "--no-watch")
		}
		return view(cfg, viewArgs, t)
	}
	eng := engine.New(cfg)

	if cfg.ReuseEnabled() && !o.newPane {
		find := findInstance
		if o.reuse == reuseFocused {
			find = instanceIn
		}
		if inst, ok := find(eng, o.anchor); ok {
			if err := eng.Open(inst, t.URL, !o.replace); err != nil {
				return fail("showing %s in the web view in %s: %v", t.URL, inst.Pane, err)
			}
			if o.focus {
				_ = rex.Focus(inst.Pane)
			}
			if t.File != "" && !o.noWatch {
				startWatcher(inst.Pane, t)
			}
			return report(o, openResult{Engine: eng.Name(), ID: inst.ID, Pane: inst.Pane, URL: t.URL, File: t.File, Reused: true})
		}
	}

	if _, err := eng.Find(); err != nil {
		return fail("%v", err)
	}
	if err := paneBrowserError(rex.Windows(), cfg); err != nil {
		return fail("%v", err)
	}
	if o.anchor == "" && insideWebPane() {
		// Web panes run only the browser, so this is rex-web's own pane
		// program calling back: opening another pane would never end.
		return fail("not opening a web pane from inside one (%s)", os.Getenv("REX_BLOCK"))
	}
	if !o.whereGiven && cfg.WhereUnset && o.client != "" && clientPlatform(o.client, o.anchor) == "ios" {
		// Side by side halves a phone held upright; one above the other
		// leaves both panes its width.
		o.where = "below"
	}
	argv := []string{selfPath(), "view"}
	if o.noWatch {
		argv = append(argv, "--no-watch")
	}
	if t.URL != "" {
		argv = append(argv, "--", t.URL)
	}
	cwd, _ := os.Getwd()
	created, err := rex.Open(rex.Placement{Where: o.where, Size: o.size, Focus: o.focus, Anchor: o.anchor, Label: "web", Cwd: cwd}, argv)
	if err != nil {
		return fail("%v", err)
	}
	res := openResult{Engine: eng.Name(), Pane: created.BlockID, URL: t.URL, File: t.File}
	if inst, ok := eng.WaitForPane(created.BlockID, 60, func() { time.Sleep(200 * time.Millisecond) }); ok {
		res.ID = inst.ID
	}
	return report(o, res)
}

// paneBrowserError says that kb will find no browser in the pane about to
// open, when that is known here: in a pane of Rex for Windows (windows), the
// new pane runs on this machine with this process's PATH, so a browser missing
// here is missing there, and the pane would close as soon as it opened.
// Elsewhere the pane runs with the Rex server's environment, which may differ.
func paneBrowserError(windows bool, cfg config.Config) error {
	if !windows || cfg.Chrome.Path != "" {
		return nil
	}
	if _, err := browser.FindChrome(); err != nil {
		return fmt.Errorf("%v%s", err, chromeHint("browser:"))
	}
	return nil
}

func report(o openOptions, r openResult) int {
	if o.json {
		b, _ := json.Marshal(r)
		fmt.Println(string(b))
		return 0
	}
	how := "opened"
	if r.Reused {
		how = "shown in the open web view"
	}
	id := r.ID
	if id == "" {
		id = "(starting)"
	}
	fmt.Printf("%s %s: pane %s, %s %s\n", how, firstNonEmpty(r.URL, "the start page"), r.Pane, r.Engine, id)
	return 0
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// insideWebPane reports whether this process runs in a pane rex-web made.
func insideWebPane() bool {
	me := os.Getenv("REX_BLOCK")
	blocks, err := rex.SessionBlocks("")
	if err != nil {
		return false
	}
	for _, b := range blocks {
		if b.BlockID == me {
			return b.Label == "web"
		}
	}
	return false
}

// sessionPanes returns the placed panes of the session that holds anchor,
// and the window of anchor.
func sessionPanes(anchor string) (map[string]bool, map[string]string, error) {
	blocks, err := rex.SessionBlocks(anchor)
	if err != nil {
		return nil, nil, err
	}
	panes := map[string]bool{}
	windows := map[string]string{}
	for _, b := range blocks {
		if b.Placement != "" && b.Placement != "placed" {
			continue
		}
		panes[b.BlockID] = true
		windows[b.BlockID] = b.WindowID
	}
	return panes, windows, nil
}

// What --reuse takes: a page opens in the session's web view (what agents
// want, so their pages gather in one pane), or only in the one you are in
// (what Web: Open does: elsewhere it opens a pane beside you).
const (
	reuseSession = "session"
	reuseFocused = "focused"
)

// instanceIn returns the web view of eng drawn in anchor, if it is one.
func instanceIn(eng *engine.KB, anchor string) (engine.Instance, bool) {
	if anchor == "" {
		anchor = os.Getenv("REX_BLOCK")
	}
	if anchor == "" {
		return engine.Instance{}, false
	}
	list, _ := eng.List(map[string]bool{anchor: true})
	for _, inst := range list {
		if inst.Pane == anchor {
			return inst, true
		}
	}
	return engine.Instance{}, false
}

// clientPlatform is the platform of a Rex client, by id (or its end) or
// label, or "".
func clientPlatform(client, anchor string) string {
	clients, err := rex.Clients(anchor)
	if err != nil {
		return ""
	}
	for _, c := range clients {
		if c.Info == nil {
			continue
		}
		if c.ClientID == client || strings.HasSuffix(c.ClientID, client) || c.Info.Label == client {
			return c.Info.Platform
		}
	}
	return ""
}

// findInstance returns the web view of eng in anchor's session, preferring
// one in anchor's window.
func findInstance(eng *engine.KB, anchor string) (engine.Instance, bool) {
	if anchor == "" {
		anchor = os.Getenv("REX_BLOCK")
	}
	panes, windows, err := sessionPanes(anchor)
	if err != nil {
		return engine.Instance{}, false
	}
	list, _ := eng.List(panes)
	if len(list) == 0 {
		return engine.Instance{}, false
	}
	sort.Slice(list, func(i, j int) bool { return engine.Number(list[i].ID) < engine.Number(list[j].ID) })
	myWindow := windows[anchor]
	if myWindow == "" {
		if w, err := rex.GetWhoami(); err == nil {
			myWindow = w.WindowID
		}
	}
	for _, inst := range list {
		if windows[inst.Pane] == myWindow {
			return inst, true
		}
	}
	return list[0], true
}

func runView(args []string) int {
	cfg, err := config.Load()
	if err != nil {
		return fail("%v", err)
	}
	fs := flag.NewFlagSet("view", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Func("engine", "", engine.CheckName) // panes opened when there was a choice pass it
	fs.Float64("scale", 0, "")
	fs.Bool("no-watch", false, "")
	if err := fs.Parse(interleave(args)); err != nil {
		return fail("%v", err)
	}
	t, err := target.Resolve(strings.Join(fs.Args(), " "), os.Stdin, config.StateDir())
	if err != nil {
		return fail("%v", err)
	}
	return view(cfg, args, t)
}

// view runs kb in this terminal. In a Rex pane it stays as kb's parent, to
// start it again for another device or reload a local page; otherwise it
// becomes kb.
func view(cfg config.Config, args []string, t target.Target) int {
	fs := flag.NewFlagSet("view", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Func("engine", "", engine.CheckName)
	scaleFlag := fs.Float64("scale", 0, "")
	noWatch := fs.Bool("no-watch", false, "")
	_ = fs.Parse(interleave(args))

	eng := engine.New(cfg)
	program, err := eng.Find()
	if err != nil {
		return fail("%v", err)
	}
	s := *scaleFlag
	if s <= 0 {
		block := os.Getenv("REX_BLOCK")
		if block != "" && rex.Available() {
			s, _ = scale.Choose(cfg.Scale, scale.Find(block, 1500*time.Millisecond))
		} else {
			s, _ = scale.Choose(cfg.Scale, scale.Viewer{})
		}
	}
	argv := eng.ViewArgv(program, t.URL, s)
	if cfg.Chrome.RelayEnabled() {
		useRelay(cfg)
		// The relay says which scale the device sizing the pane needs, so
		// kb can follow the pane from the Mac to the iPhone.
		if os.Getenv("REX_BLOCK") != "" && rex.Available() {
			return superviseKB(eng, program, cfg, t, s, *scaleFlag > 0, !*noWatch)
		}
	}
	showIcon(cfg.IconName())
	if t.File == "" || *noWatch || os.Getenv("REX_BLOCK") == "" {
		return execProgram(argv)
	}
	return runAndWatch(eng, argv, t)
}

// iconName is what Rex accepts as a program's name (OSC 7501's app).
var iconName = regexp.MustCompile(`^[A-Za-z0-9_.+-]{1,32}$`)

// showIcon tells Rex, before the browser starts drawing, which program this
// pane runs, so its tab shows that program's icon: "browser" is Rex's
// browser icon, a compass. It is a status report (OSC 7501) of "idle",
// which Rex keeps while the pane's program runs.
func showIcon(name string) {
	if name == "" || !iconName.MatchString(name) {
		return
	}
	if st, err := os.Stdout.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return
	}
	fmt.Printf("\x1b]7501;state=idle:app=%s\x1b\\", name)
}

func runList(args []string) int {
	asJSON := len(args) > 0 && args[0] == "--json"
	cfg, err := config.Load()
	if err != nil {
		return fail("%v", err)
	}
	if !rex.Available() {
		return fail("not in a Rex terminal")
	}
	panes, _, err := sessionPanes("")
	if err != nil {
		return fail("%v", err)
	}
	all, _ := engine.New(cfg).List(panes)
	if asJSON {
		if all == nil {
			all = []engine.Instance{}
		}
		b, _ := json.MarshalIndent(all, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	if len(all) == 0 {
		fmt.Println("no web views in this session; rex-web URL opens one")
		return 0
	}
	for _, i := range all {
		fmt.Printf("%s\t%s\t%s\t%s\n", i.Engine, i.ID, i.Pane, i.URL)
	}
	return 0
}

func runCtl(args []string) int {
	cfg, err := config.Load()
	if err != nil {
		return fail("%v", err)
	}
	pane := ""
	if len(args) >= 2 && (args[0] == "-b" || args[0] == "--pane") {
		pane, args = args[1], args[2:]
	}
	if len(args) == 0 {
		return fail("usage: rex-web ctl [-b PANE] COMMAND...; for kb, see kb ctl --help")
	}
	if !rex.Available() {
		return fail("not in a Rex terminal")
	}
	if pane == "" {
		// The web view capture, tab and mode would choose: the one in this
		// Rex tab, else the session's first. An agent that clicks then reads
		// must get the same page both times.
		program, inst, err := findKB("")
		if err != nil {
			return fail("%v", err)
		}
		return execProgram(append([]string{program, "ctl", "-i", inst.ID}, args...))
	}
	// A pane named outright must be a web view: no other is used in its
	// place, so an agent never drives a page it didn't mean to.
	panes := map[string]bool{pane: true}
	kb := engine.New(cfg)
	list, _ := kb.List(panes)
	if len(list) == 0 {
		return fail("%s isn't a web view: rex-web ls lists them", pane)
	}
	program, err := kb.Find()
	if err != nil {
		return fail("%v", err)
	}
	return execProgram(append([]string{program, "ctl", "-i", list[0].ID}, args...))
}

func errCode(err error) int {
	if err != nil {
		return fail("%v", err)
	}
	return 0
}

// runBrowser opens URLs for programs that start a browser through $BROWSER
// or rex-web-browser. Outside Rex it hands them to Rex's own opener, which
// shows them on the person's device, or the system's.
func runBrowser(args []string) int {
	var urls []string
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			urls = append(urls, a)
		}
	}
	if len(urls) == 0 {
		return fail("usage: rex-web browser URL...")
	}
	if !rex.Available() {
		for _, u := range urls {
			if err := systemOpen(u); err != nil {
				return fail("%v", err)
			}
		}
		return 0
	}
	cfg, err := config.Load()
	if err != nil {
		return fail("%v", err)
	}
	code := 0
	for _, u := range urls {
		o := openOptions{where: cfg.Where, size: cfg.Size, focus: true}
		if c := open(cfg, o, u); c != 0 {
			code = c
		}
	}
	return code
}

func systemOpen(u string) error {
	for _, c := range [][]string{{"rex", "open", u}, {"open", u}, {"xdg-open", u}, {"wslview", u}} {
		if p, err := exec.LookPath(c[0]); err == nil {
			cmd := exec.Command(p, c[1:]...)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if cmd.Run() == nil {
				return nil
			}
		}
	}
	return errors.New("no way to open " + u + " on this machine")
}

// useRelay makes kb run its browser through rex-web (see internal/browser),
// by pointing KB_CHROME at a link to rex-web. Without a browser to run,
// kb is left to say so itself.
func useRelay(cfg config.Config) {
	real := cfg.Chrome.Path
	if real == "" {
		var err error
		if real, err = browser.FindChrome(); err != nil {
			return
		}
	}
	link, err := browser.Prepare(selfPath(), real, filepath.Join(config.StateDir(), "bin"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "rex-web: %v; kb runs its browser itself\n", err)
		return
	}
	os.Setenv("KB_CHROME", link)
	os.Setenv("REX_WEB_CHROME", real)
}

// runChrome is rex-web started by kb as its browser.
func runChrome(args []string) int {
	cfg, _ := config.Load()
	real := os.Getenv("REX_WEB_CHROME")
	if real == "" {
		var err error
		if real, err = browser.FindChrome(); err != nil {
			return fail("%v", err)
		}
	}
	pane := os.Getenv("REX_BLOCK") // kb's pane, whose environment kb passes on
	var viewer browser.Viewer
	if pane != "" && rex.Available() {
		viewer = func() (browser.Who, bool) {
			v := scale.Find(pane, 0)
			if v.Platform == "" {
				return browser.Who{}, false
			}
			now := cfg
			if c, err := config.Load(); err == nil {
				now = c // a scale set since kb started applies
			}
			s, _ := scale.Choose(now.Scale, v)
			return browser.Who{Platform: v.Platform, Label: v.Label, Scale: s}, true
		}
	}
	return browser.Run(browser.Options{Real: real, StateDir: config.StateDir(), Share: cfg.Chrome.ShareEnabled(),
		Extensions: extDir(), Pane: pane, View: cfg.ViewMode(), Viewer: viewer}, args)
}
