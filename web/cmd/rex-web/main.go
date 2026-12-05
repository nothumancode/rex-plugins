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
	"sort"
	"strings"
	"time"

	"rex-plugins/web/internal/browser"
	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/engine"
	"rex-plugins/web/internal/rex"
	"rex-plugins/web/internal/scale"
	"rex-plugins/web/internal/target"
)

const version = "0.1.0"

const usage = `rex-web: open web pages and HTML inside Rex panes

usage:
  rex-web [open] [options] [TARGET]   show TARGET in a web pane beside this one
  rex-web view [options] [TARGET]     run the browser in this terminal (what web panes run)
  rex-web ls [--json]                 the web views in this Rex session
  rex-web ctl [-b PANE] COMMAND...    drive the session's web view (kb ctl for kb; open,
                                      back, forward, reload or quit for Ladybird)
  rex-web browser URL...              open URLs from other programs ($BROWSER=rex-web-browser)
  rex-web ext [ls|add|update|rm|open] browser extensions, such as 1password (rex-web ext help)
  rex-web doctor                      check this machine and terminal, and say what to fix
  rex-web setup [--browser]           add the Rex actions and keys, and the agent skill
  rex-web install                     install the kb engine on this machine
  rex-web version

TARGET is a URL, an address such as example.com or localhost:3000, a file or
directory on this machine, "-" for HTML on standard input, or words to search
for. Without TARGET the browser starts with its address field.

open options:
  --where right|left|below|above|tab|float|here   where a new pane goes (default right)
  --size N          percent of the space a new pane takes (default 50)
  --focus           move the focus to the page (default: leave it where it is)
  --new             open a new pane even if the session has a web view
  --replace         show TARGET in the web view's current window instead of a new one
  --engine kb|ladybird
  --no-watch        don't reload a local page when its files change
  --anchor BLOCK    the pane to open beside (default: this one)
  --json            print the pane and engine id as JSON

Settings: ~/.config/rex-web/config.json (see README). REX_WEB_ENGINE and
REX_WEB_SCALE override the engine and scale.
`

// route picks the command for a command line. Run as rex-web-browser (the
// $BROWSER link), its arguments are URLs, unless the first is a subcommand:
// rex-web starts its own subcommands by its path, which may be that link.
func route(argv0 string, args []string) (string, []string) {
	if len(args) > 0 {
		switch args[0] {
		case "open", "view", "ls", "list", "ctl", "browser", "ext", "doctor", "setup", "install", "watch", "version", "help", "-h", "--help":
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
	case "watch":
		code = runWatch(args)
	case "chrome":
		code = runChrome(args)
	case "version":
		fmt.Println("rex-web " + version)
	default:
		fmt.Print(usage)
	}
	os.Exit(code)
}

func fail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, "rex-web: "+format+"\n", a...)
	return 1
}

// openOptions are the flags of open and browser.
type openOptions struct {
	where, anchor, engine string
	size                  int
	focus, newPane        bool
	replace, noWatch      bool
	json                  bool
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
	fs.StringVar(&o.engine, "engine", cfg.Engine, "")
	fs.BoolVar(&o.noWatch, "no-watch", false, "")
	fs.StringVar(&o.anchor, "anchor", "", "")
	fs.BoolVar(&o.json, "json", false, "")
	if err := fs.Parse(interleave(args)); err != nil {
		return o, nil, err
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
				case "where", "size", "engine", "anchor", "scale", "pane", "url", "b":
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
		viewArgs := []string{"--engine", o.engine}
		if o.noWatch {
			viewArgs = append(viewArgs, "--no-watch")
		}
		return view(cfg, viewArgs, t)
	}
	eng, err := engine.New(o.engine, cfg)
	if err != nil {
		return fail("%v", err)
	}

	if cfg.ReuseEnabled() && !o.newPane {
		if inst, ok := findInstance(eng, o.anchor); ok {
			if err := eng.Open(inst, t.URL, !o.replace); err != nil {
				return fail("showing %s in the web view in %s: %v", t.URL, inst.Pane, err)
			}
			if o.focus {
				_ = rex.Focus(inst.Pane)
			}
			if t.File != "" && !o.noWatch {
				startWatcher(eng.Name(), inst.Pane, t)
			}
			return report(o, openResult{Engine: eng.Name(), ID: inst.ID, Pane: inst.Pane, URL: t.URL, File: t.File, Reused: true})
		}
	}

	if _, err := eng.Find(); err != nil {
		return fail("%v", err)
	}
	if o.anchor == "" && insideWebPane() {
		// Web panes run only the browser, so this is rex-web's own pane
		// program calling back: opening another pane would never end.
		return fail("not opening a web pane from inside one (%s)", os.Getenv("REX_BLOCK"))
	}
	argv := []string{selfPath(), "view", "--engine", eng.Name()}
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
	if kb, ok := eng.(*engine.KB); ok {
		if inst, ok := kb.WaitForPane(created.BlockID, 60, func() { time.Sleep(200 * time.Millisecond) }); ok {
			res.ID = inst.ID
		}
	} else {
		res.ID = created.BlockID
	}
	return report(o, res)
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

// findInstance returns the web view of eng in anchor's session, preferring
// one in anchor's window.
func findInstance(eng engine.Engine, anchor string) (engine.Instance, bool) {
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
	fs.String("engine", cfg.Engine, "")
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

// view runs the engine in this terminal. With a local page to watch it stays
// as the engine's parent to reload the page; otherwise it becomes the engine.
func view(cfg config.Config, args []string, t target.Target) int {
	fs := flag.NewFlagSet("view", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	engineName := fs.String("engine", cfg.Engine, "")
	scaleFlag := fs.Float64("scale", 0, "")
	noWatch := fs.Bool("no-watch", false, "")
	_ = fs.Parse(interleave(args))

	eng, err := engine.New(*engineName, cfg)
	if err != nil {
		return fail("%v", err)
	}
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
	if eng.Name() == "kb" && cfg.Chrome.RelayEnabled() {
		useRelay(cfg)
	}
	if t.File == "" || *noWatch || os.Getenv("REX_BLOCK") == "" {
		return execProgram(argv)
	}
	return runAndWatch(eng, argv, t)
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
	var all []engine.Instance
	for _, e := range engine.All(cfg) {
		list, _ := e.List(panes)
		all = append(all, list...)
	}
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
	panes, _, err := sessionPanes("")
	if err != nil {
		return fail("%v", err)
	}
	if pane != "" {
		panes = map[string]bool{pane: true}
	}
	for _, e := range engine.All(cfg) {
		list, _ := e.List(panes)
		if len(list) == 0 {
			continue
		}
		inst := list[0]
		if len(list) > 1 {
			sort.Slice(list, func(i, j int) bool { return engine.Number(list[i].ID) < engine.Number(list[j].ID) })
			inst = list[0]
		}
		switch e.Name() {
		case "kb":
			program, _ := e.Find()
			return execProgram(append([]string{program, "ctl", "-i", inst.ID}, args...))
		case "ladybird":
			return ladybirdCtl(e, inst, args)
		}
	}
	return fail("no web view in this session: open one with rex-web URL")
}

func ladybirdCtl(e engine.Engine, inst engine.Instance, args []string) int {
	switch args[0] {
	case "open":
		if len(args) < 2 {
			return fail("usage: rex-web ctl open URL")
		}
		t, err := target.Resolve(strings.Join(args[1:], " "), os.Stdin, config.StateDir())
		if err != nil {
			return fail("%v", err)
		}
		err = e.Open(inst, t.URL, false)
		return errCode(err)
	case "reload":
		return errCode(e.Reload(inst))
	case "back", "forward", "quit":
		return errCode(rex.Write(inst.Pane, "\x1b_ladybird;"+args[0]+";\x1b\\"))
	case "status":
		u, err := e.CurrentURL(inst)
		if err != nil {
			return fail("%v", err)
		}
		fmt.Printf("url: %s\npane: %s\nengine: ladybird\n", u, inst.Pane)
		return 0
	}
	return fail("Ladybird takes open, back, forward, reload, quit and status; kb (the default engine) has many more")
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
		o := openOptions{where: cfg.Where, size: cfg.Size, focus: true, engine: cfg.Engine}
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
	return browser.Run(browser.Options{Real: real, StateDir: config.StateDir(), Share: cfg.Chrome.ShareEnabled(),
		Extensions: extDir()}, args)
}
