// t-rex: rewrite the text you just typed in a Rex pane, in place. A request
// becomes a shell command, notes become an email, rambling becomes a clear
// prompt for an agent, plain words become SQL. Press the key, check the
// result, and it replaces what you wrote.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/term"
	trex "rex-plugins/t-rex"
	"rex-plugins/t-rex/capture"
	"rex-plugins/t-rex/cli"
	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/host"
	"rex-plugins/t-rex/install"
	"rex-plugins/t-rex/preview"
	"rex-plugins/t-rex/rewrite"
	"rex-plugins/t-rex/rex"
	"rex-plugins/t-rex/secret"
	"rex-plugins/t-rex/target"
	"rex-plugins/t-rex/transform"
)

// version is t-rex's version, from plugins/t-rex/VERSION.
var version = strings.TrimSpace(trex.Version)

// build is "release" in the programs the release workflow builds
// (.github/workflows/t-rex.yml), and empty in one built from source.
var build string

const usage = `t-rex: rewrite what you just typed in a Rex pane.

Rewriting
  rewrite    Take the text before the cursor, rewrite it, and replace it (or
             wait for approval, which preview, apply and again act on)
  preview    Show the waiting rewrite in this terminal, to approve or change
  apply      Replace your text with the waiting rewrite
  again      Rewrite the waiting text in another mode
  cancel     Drop the waiting rewrite and any mark
  undo       Put back what the last rewrite replaced
  text       Rewrite text given on the command line or stdin, and print it
             (--deliver pastes it into a pane)
  history    Show recent rewrites

Modes
  modes      List, show, create, edit, delete and reset modes; set the default
  providers  Choose the model and provider; add providers and save their keys
  me         Learn your writing style for the "me" mode

Setup
  install    Copy t-rex into ~/.local/bin, then add its Rex actions and
             shortcuts, the shell hook, the pi extension and a config;
             install HOST does all that on another Rex host
  setup      The same for t-rex where it is, without copying it
  uninstall  Take all that out again, keeping the config and history
             (uninstall HOST: on another Rex host)
  hook       Print the shell hook for zsh, bash or fish
  doctor     Check the config, keys and Rex integration
  config     Show where the config is, or create it
  version    Print the version

Run "t-rex COMMAND -h" for a command's options.
`

func main() {
	cli.Prog = "t-rex"
	cli.DefaultKey = config.RewriteKey
	// --pause first waits for Return after the command, so a pane that runs
	// it stays open to be read, with no shell needed to wait.
	pause := len(os.Args) > 1 && os.Args[1] == "--pause"
	if pause {
		os.Args = append(os.Args[:1], os.Args[2:]...)
	}
	code := run()
	if pause {
		fmt.Print("\n\x1b[2mPress Return to close\x1b[0m")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	os.Exit(code)
}

func run() int {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		return 2
	}
	cmd, args := os.Args[1], os.Args[2:]
	switch cmd {
	case "rewrite":
		return cmdRewrite(args)
	case "preview":
		return cmdPreview(args)
	case "apply":
		return cmdApply(args)
	case "again":
		return cmdAgain(args)
	case "cancel":
		return cmdCancel(args)
	case "undo":
		return cmdUndo(args)
	case "text":
		return cmdText(args)
	case "notice":
		return cmdNotice(args)
	case "history":
		return cmdHistory(args)
	case "modes", "mode":
		return cli.Modes(args)
	case "providers", "provider", "model":
		return cli.Providers(args)
	case "me", "style":
		return cli.Me(args)
	case "install":
		return cmdInstall(args)
	case "setup":
		return cmdSetup(args)
	case "uninstall":
		return cmdUninstall(args)
	case "hook":
		return cmdHook(args)
	case "doctor":
		return cmdDoctor(args)
	case "config":
		return cli.Config(args)
	case "rex-reload":
		return cli.RexReload(args)
	case "version", "--version", "-v":
		fmt.Println("t-rex", version)
		return 0
	case "help", "-h", "--help":
		fmt.Print(usage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "t-rex: unknown command %q\n\n%s", cmd, usage)
	return 2
}

// paneFlags say which Rex pane to work in.
type paneFlags struct{ block, session, server *string }

func addPaneFlags(fs *flag.FlagSet) paneFlags {
	return paneFlags{
		block:   fs.String("block", "", "the Rex block (pane) holding the text"),
		session: fs.String("session", "", "the Rex session holding the block"),
		server:  fs.String("server", "", "the Rex server holding the session, when it is not this machine's"),
	}
}

func (p paneFlags) client() rex.Client { return rex.Client{Server: *p.server, Session: *p.session} }

// reply prints v as JSON, or an {"ok":false} with the error.
func reply(asJSON bool, v any, err error) int {
	if asJSON {
		if err != nil {
			v = map[string]any{"ok": false, "error": err.Error()}
		}
		data, _ := json.Marshal(v)
		fmt.Println(string(data))
		if err != nil {
			return 1
		}
		return 0
	}
	if err != nil {
		return cli.Fail("%v", err)
	}
	return 0
}

func cmdRewrite(args []string) int {
	fs := flag.NewFlagSet("rewrite", flag.ContinueOnError)
	pf := addPaneFlags(fs)
	mode := fs.String("mode", "", "the mode to rewrite in (default: rewrite_mode, usually auto)")
	how := fs.String("how", "", "force how the text is found: hook, line, box or mark")
	apply := fs.Bool("apply", false, "replace the text at once, without waiting for approval")
	asJSON := fs.Bool("json", false, "print the outcome as JSON")
	if _, err := cli.Parse(fs, args); err != nil {
		return 2
	}
	cfg, set, err := cli.Load()
	if err != nil {
		return reply(*asJSON, nil, err)
	}
	out, err := rewrite.Run(context.Background(), rewrite.Request{
		Cfg: cfg, Modes: set, Rex: pf.client(), Block: *pf.block,
		Mode: *mode, How: capture.Kind(*how), Apply: *apply,
	})
	if !*asJSON && err == nil {
		switch {
		case out.Marked:
			fmt.Println("marked where your text starts: type it, then run rewrite again")
		case out.Applied:
			fmt.Println(out.Result)
		default:
			fmt.Printf("%s (waiting: t-rex apply --block %s)\n", out.Result, *pf.block)
		}
		return 0
	}
	return reply(*asJSON, out, err)
}

func cmdPreview(args []string) int {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	pf := addPaneFlags(fs)
	editFirst := fs.Bool("edit-first", false, "open the result in the editor first")
	if _, err := cli.Parse(fs, args); err != nil {
		return 2
	}
	cfg, set, err := cli.Load()
	if err != nil {
		return cli.Fail("%v", err)
	}
	o := preview.Options{Cfg: cfg, Modes: set, Rex: pf.client(), Block: *pf.block, EditFirst: *editFirst}
	if runtime.GOOS != "windows" {
		o.Restart = func() error {
			self, err := os.Executable()
			if err != nil {
				return err
			}
			argv := []string{self, "preview", "--edit-first", "--block", *pf.block, "--session", *pf.session}
			if *pf.server != "" {
				argv = append(argv, "--server", *pf.server)
			}
			return syscall.Exec(self, argv, os.Environ())
		}
	}
	code := preview.Run(o)
	if code == 130 {
		return 0
	}
	return code
}

func cmdApply(args []string) int {
	fs := flag.NewFlagSet("apply", flag.ContinueOnError)
	pf := addPaneFlags(fs)
	stdin := fs.Bool("stdin", false, "replace with the text on stdin instead of the waiting result")
	asJSON := fs.Bool("json", false, "print {\"ok\":true} or the error as JSON")
	if _, err := cli.Parse(fs, args); err != nil {
		return 2
	}
	var text *string
	if *stdin {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return reply(*asJSON, nil, err)
		}
		s := string(data)
		text = &s
	}
	err := rewrite.Apply(context.Background(), pf.client(), *pf.block, text)
	return reply(*asJSON, map[string]any{"ok": true}, err)
}

func cmdAgain(args []string) int {
	fs := flag.NewFlagSet("again", flag.ContinueOnError)
	pf := addPaneFlags(fs)
	mode := fs.String("mode", "", "the mode to rewrite in")
	asJSON := fs.Bool("json", false, "print the outcome as JSON")
	if _, err := cli.Parse(fs, args); err != nil {
		return 2
	}
	cfg, set, err := cli.Load()
	if err != nil {
		return reply(*asJSON, nil, err)
	}
	out, err := rewrite.Again(context.Background(), cfg, set, pf.client(), *pf.block, *mode)
	if !*asJSON && err == nil {
		fmt.Println(out.Result)
		return 0
	}
	return reply(*asJSON, out, err)
}

func cmdCancel(args []string) int {
	fs := flag.NewFlagSet("cancel", flag.ContinueOnError)
	pf := addPaneFlags(fs)
	_ = fs.Bool("json", false, "print {\"ok\":true}")
	if _, err := cli.Parse(fs, args); err != nil {
		return 2
	}
	rewrite.Cancel(*pf.block)
	fmt.Println(`{"ok":true}`)
	return 0
}

func cmdUndo(args []string) int {
	fs := flag.NewFlagSet("undo", flag.ContinueOnError)
	pf := addPaneFlags(fs)
	asJSON := fs.Bool("json", false, "print {\"ok\":true} or the error as JSON")
	if _, err := cli.Parse(fs, args); err != nil {
		return 2
	}
	err := rewrite.Undo(context.Background(), pf.client(), *pf.block)
	return reply(*asJSON, map[string]any{"ok": true}, err)
}

// cmdText rewrites text that comes from elsewhere: the command line, stdin,
// or the palette, where Rex for iOS lets you dictate with the keyboard.
func cmdText(args []string) int {
	fs := flag.NewFlagSet("text", flag.ContinueOnError)
	pf := addPaneFlags(fs)
	mode := fs.String("mode", "", "the mode to rewrite in (default: rewrite_mode)")
	deliver := fs.Bool("deliver", false, "paste the result into --block")
	app := fs.String("app", "", "the program the text is for, such as pi, for auto mode and the model")
	asJSON := fs.Bool("json", false, "print the outcome as JSON")
	pos, err := cli.Parse(fs, args)
	if err != nil {
		return 2
	}
	text := strings.Join(pos, " ")
	if text == "" || text == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return reply(*asJSON, nil, err)
		}
		text = string(data)
	}
	cfg, set, err := cli.Load()
	if err != nil {
		return reply(*asJSON, nil, err)
	}
	ctx := context.Background()
	var info target.Info
	if *pf.block != "" {
		info = target.Capture(ctx, pf.client(), *pf.block, cfg.ContextLines)
	}
	if *app != "" {
		info.Apps = append(info.Apps, *app)
	}
	name := rewrite.Resolve(cfg, *mode, info)
	m, ok := set.Get(name)
	if !ok {
		return reply(*asJSON, nil, fmt.Errorf("no mode named %q", name))
	}
	result, err := transform.Run(ctx, cfg, m, info, strings.TrimSpace(text), transform.Typed)
	if err == nil && *deliver {
		if *pf.block == "" {
			err = errors.New("--deliver needs --block")
		} else {
			err = pf.client().Send(ctx, *pf.block, result, false)
		}
	}
	out := rewrite.Outcome{
		OK: err == nil, Original: text, Result: result, Mode: name, Title: m.Title,
		Preview: rewrite.WantsPreview(cfg, m), Applied: *deliver && err == nil,
	}
	if !*asJSON && err == nil {
		if !*deliver {
			fmt.Println(result)
		}
		return 0
	}
	return reply(*asJSON, out, err)
}

func cmdHistory(args []string) int {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	n := fs.Int("n", 10, "how many")
	if _, err := cli.Parse(fs, args); err != nil {
		return 2
	}
	data, err := os.ReadFile(rewrite.HistoryPath())
	if errors.Is(err, os.ErrNotExist) {
		fmt.Println("no rewrites yet")
		return 0
	}
	if err != nil {
		return cli.Fail("%v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) > *n {
		lines = lines[len(lines)-*n:]
	}
	for _, l := range lines {
		var e struct {
			Time     time.Time `json:"time"`
			Mode     string    `json:"mode"`
			How      string    `json:"how"`
			Original string    `json:"original"`
			Result   string    `json:"result"`
			Applied  bool      `json:"applied"`
			Error    string    `json:"error"`
		}
		if json.Unmarshal([]byte(l), &e) != nil {
			continue
		}
		status := "replaced"
		if e.Error != "" {
			status = "error: " + e.Error
		}
		fmt.Printf("%s  %-8s %-5s %s\n", e.Time.Format("Jan 02 15:04:05"), e.Mode, e.How, status)
		fmt.Printf("  yours:   %s\n", strings.ReplaceAll(e.Original, "\n", "\n           "))
		if e.Result != "" {
			fmt.Printf("  becomes: %s\n", strings.ReplaceAll(e.Result, "\n", "\n           "))
		}
	}
	return 0
}

// cmdNotice shows a line in a small pane that doesn't take the keyboard:
// for a few seconds, or with a spinner while a file exists.
func cmdNotice(args []string) int {
	fs := flag.NewFlagSet("notice", flag.ContinueOnError)
	seconds := fs.Float64("seconds", 2, "how long to show it")
	while := fs.String("while", "", "show a spinner until this file is gone")
	pos, err := cli.Parse(fs, args)
	if err != nil {
		return 2
	}
	text := strings.Join(pos, " ")
	// A bar filled with colour, the text in its middle row. The screen is
	// cleared first: on macOS the pane starts with login's "Last login".
	fmt.Print("\x1b[?25l")
	defer fmt.Print("\x1b[0m\x1b[?25h")
	draw := func(lead string) {
		w, h, err := term.GetSize(int(os.Stdout.Fd()))
		if err != nil || w < 10 {
			w, h = 60, 1
		}
		h = max(1, h)
		line := " " + lead + "T-Rex  " + text + " "
		if n := utf8.RuneCountInString(line); n < w {
			pad := (w - n) / 2
			line = strings.Repeat(" ", pad) + line + strings.Repeat(" ", w-n-pad)
		} else {
			line = string([]rune(line)[:w])
		}
		blank := strings.Repeat(" ", w)
		var b strings.Builder
		b.WriteString("\x1b[H\x1b[46;30;1m")
		for row := 0; row < h; row++ {
			if row > 0 {
				b.WriteString("\r\n")
			}
			if row == (h-1)/2 {
				b.WriteString(line)
			} else {
				b.WriteString(blank)
			}
		}
		fmt.Print(b.String())
	}
	fmt.Print("\x1b[2J")
	if *while == "" {
		draw("")
		time.Sleep(time.Duration(*seconds * float64(time.Second)))
		return 0
	}
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	deadline := time.Now().Add(2 * time.Minute)
	for i := 0; time.Now().Before(deadline); i++ {
		if _, err := os.Stat(*while); err != nil {
			return 0
		}
		draw(frames[i%len(frames)] + " ")
		time.Sleep(80 * time.Millisecond)
	}
	return 0
}

func cmdHook(args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "usage: t-rex hook zsh|bash|fish     print the hook\n       t-rex hook install [SHELL]   load it from the shell's rc file\n")
		return 2
	}
	if args[0] == "install" {
		bin, err := install.SelfPath()
		if err != nil {
			return cli.Fail("%v", err)
		}
		shell := install.LoginShell()
		if len(args) > 1 {
			shell = args[1]
		}
		if err := install.ShellHook(shell, bin, install.Print); err != nil {
			return cli.Fail("%v", err)
		}
		return 0
	}
	data, err := fs.ReadFile(trex.Shell, "shell/t-rex."+args[0])
	if err != nil {
		return cli.Fail("no hook for %q: zsh, bash or fish", args[0])
	}
	os.Stdout.Write(data)
	return 0
}

// keys are the shortcuts the Rex actions bind on this kind of machine: R
// for rewrite (Rex's own ⌥⌘T reveals the toolbar). On Windows, cmd is the
// Windows key, so Ctrl+Alt stands in for ⌥⌘.
func keys() (rewriteKey, pickKey, hint string) {
	if runtime.GOOS == "windows" {
		return "ctrl+alt+r", "ctrl+alt+shift+r", "Ctrl+Alt+R"
	}
	return "alt+cmd+r", "alt+shift+cmd+r", "⌥⌘R"
}

func renderLua(bin string) string {
	rw, pick, hint := keys()
	return strings.NewReplacer(
		"{{T_REX_BIN}}", bin,
		"{{KEY_REWRITE}}", rw,
		"{{KEY_PICK}}", pick,
		"{{KEY_HINT}}", hint,
	).Replace(trex.Lua)
}

// setupFlags are the options install and setup share.
type setupFlags struct {
	printLua, noReload, noHook, noPi *bool
}

func addSetupFlags(fs *flag.FlagSet) setupFlags {
	return setupFlags{
		printLua: fs.Bool("print-lua", false, "print the Rex actions instead of installing them"),
		noReload: fs.Bool("no-reload", false, "do not reload Rex's configuration"),
		noHook:   fs.Bool("no-shell-hook", false, "do not add the shell hook to your shell's rc file"),
		noPi:     fs.Bool("no-pi", false, "do not install the pi extension"),
	}
}

// args are the flags given, to pass on to an install on another host.
func (f setupFlags) args() []string {
	var out []string
	for _, a := range []struct {
		set  bool
		name string
	}{{*f.noReload, "--no-reload"}, {*f.noHook, "--no-shell-hook"}, {*f.noPi, "--no-pi"}} {
		if a.set {
			out = append(out, a.name)
		}
	}
	return out
}

const installUsage = `usage: t-rex install [options] [HOST]

Copies t-rex into ~/.local/bin, then adds its Rex actions and shortcuts, the
shell hook, the pi extension and a config, and reloads Rex. Run it again to
update.

With HOST, a Rex host by its label in "rex hosts" or its address, it does
that there instead, through Rex itself (no SSH): it copies t-rex for that
kind of machine there (this one, or one from t-rex's release on GitHub),
then runs t-rex install there. The host needs neither Go nor access to
GitHub. A Windows host is refused: install there with the Windows program.

`

// cmdInstall copies t-rex into ~/.local/bin (or --bin-dir), then sets it
// up there; with a host, it does that on the host.
func cmdInstall(args []string) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(fs.Output(), installUsage); fs.PrintDefaults() }
	dir := fs.String("bin-dir", install.BinDir(), "the folder to install t-rex in (on this machine)")
	f := addSetupFlags(fs)
	pos, err := cli.Parse(fs, args)
	if err != nil {
		return 2
	}
	switch {
	case len(pos) > 1:
		fs.Usage()
		return 2
	case len(pos) == 1:
		if isSet(fs, "bin-dir") || *f.printLua {
			return cli.Fail("--bin-dir and --print-lua are for this machine, not %s", pos[0])
		}
		return installOn(pos[0], f)
	}
	if *f.printLua {
		return setup("", f)
	}
	bin, err := install.Binary("t-rex", *dir, install.Print)
	if err != nil {
		return cli.Fail("%v", err)
	}
	return setup(bin, f)
}

// installOn installs t-rex on another Rex host.
func installOn(name string, f setupFlags) int {
	self, err := install.SelfPath()
	if err != nil {
		return cli.Fail("%v", err)
	}
	args := append([]string{"install"}, f.args()...)
	p := host.Program{
		Name: "t-rex", Local: self, Tag: "t-rex-v" + version,
		Module: "rex-plugins/t-rex", Package: "./cmd/t-rex", Dev: build != "release",
	}
	if err := host.Install(name, []host.Program{p}, args, install.Print); err != nil {
		return cli.Fail("%v", err)
	}
	fmt.Printf("\nDone. In a session on %s, t-rex's keys and the T-Rex actions work (Rex for iOS uses the host's; Rex for Mac and Windows their own)\n", name)
	return 0
}

// isSet reports whether the flag name was given.
func isSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// cmdSetup sets up this t-rex where it is, for one put in place some other
// way, such as by Nix.
func cmdSetup(args []string) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	f := addSetupFlags(fs)
	if _, err := cli.Parse(fs, args); err != nil {
		return 2
	}
	return setup("", f)
}

func setup(bin string, f setupFlags) int {
	if bin == "" {
		var err error
		if bin, err = install.SelfPath(); err != nil {
			return cli.Fail("%v", err)
		}
	}
	if *f.printLua {
		fmt.Print(renderLua(bin))
		return 0
	}
	if err := install.Config(install.Print); err != nil {
		return cli.Fail("%v", err)
	}
	if err := install.Plugin("t-rex", renderLua(bin), install.Print); err != nil {
		return cli.Fail("%v", err)
	}
	if !*f.noHook {
		shell := install.LoginShell()
		if shell == "" {
			install.Print("note", "could not tell which shell you use ($SHELL is not set): `t-rex hook install zsh` (or bash, or fish) adds the hook")
		} else if _, _, err := install.ShellRC(shell, bin); err == nil {
			if err := install.ShellHook(shell, bin, install.Print); err != nil {
				install.Print("note", "shell hook: %v", err)
			}
		} else {
			install.Print("note", "no t-rex hook for your shell (%s): t-rex reads its line from the screen instead", shell)
		}
	}
	if !*f.noPi && install.HasPi() {
		if err := install.Pi(trex.Pi, bin, install.Print); err != nil {
			install.Print("note", "pi extension: %v", err)
		}
	}
	// Without a reload, another install (rex-dictate's) runs this one and
	// finishes the job.
	if *f.noReload {
		return 0
	}
	if err := install.Reload(); err != nil {
		install.Print("note", "%v", err)
	} else {
		rw, pick, _ := keys()
		install.Print("ok", "reloaded: %s rewrites what you typed, %s picks a mode, and every action is in the command palette under T-Rex", rw, pick)
	}
	fmt.Println("\nnext  run `t-rex doctor` to check the keys and providers")
	return 0
}

// cmdUninstall takes out what install put in: the Rex actions, the shell
// hook, the pi extension and the program. The config, history and saved
// keys stay.
func cmdUninstall(args []string) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	noReload := fs.Bool("no-reload", false, "do not reload Rex's configuration")
	keepBin := fs.Bool("keep-program", false, "leave the t-rex program in place")
	pos, err := cli.Parse(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		return cli.Fail("usage: t-rex uninstall [--no-reload] [--keep-program] [HOST]")
	}
	if len(pos) == 1 {
		var pass []string
		if *noReload {
			pass = append(pass, "--no-reload")
		}
		if *keepBin {
			pass = append(pass, "--keep-program")
		}
		if err := host.Uninstall(pos[0], "t-rex", pass); err != nil {
			return cli.Fail("%v", err)
		}
		return 0
	}
	if err := install.RemovePlugin("t-rex", install.Print); err != nil {
		return cli.Fail("%v", err)
	}
	if err := install.RemoveShellHooks(install.Print); err != nil {
		install.Print("note", "shell hook: %v", err)
	}
	if err := install.RemovePi(install.Print); err != nil {
		install.Print("note", "pi extension: %v", err)
	}
	if !*noReload {
		if err := install.Reload(); err != nil {
			install.Print("note", "%v", err)
		} else {
			install.Print("ok", "reloaded Rex: the T-Rex actions and keys are gone")
		}
	}
	keptFiles()
	if !*keepBin {
		if self, err := install.SelfPath(); err == nil {
			install.RemoveBinary(self, install.Print)
		}
	}
	return 0
}

// keptFiles says what uninstall leaves, and how to remove it.
func keptFiles() {
	install.Print("kept", "config, modes and style: %s (rex-dictate shares it)", install.HomeRel(config.NewDir()))
	install.Print("kept", "history: %s", install.HomeRel(config.StateDir()))
	cfg, err := config.Load()
	if err != nil {
		return
	}
	var saved []string
	for name := range cfg.Providers {
		if _, ok := secret.Saved(name); ok {
			saved = append(saved, name)
		}
	}
	sort.Strings(saved)
	for _, name := range saved {
		install.Print("kept", "the %s key, saved in %s: `%s` removes it", name, secret.Where(), secret.ForgetCommand(name))
	}
}

func cmdDoctor(args []string) int {
	problems := 0
	ok := func(f string, a ...any) { install.Print("ok", f, a...) }
	bad := func(f string, a ...any) { problems++; install.Print("FAIL", f, a...) }
	note := func(f string, a ...any) { install.Print("note", f, a...) }

	cfg, set, err := cli.Load()
	if err != nil {
		bad("config: %v", err)
		return 1
	}
	if _, err := os.Stat(cfg.Path); err == nil {
		ok("config: %s", install.HomeRel(cfg.Path))
	} else {
		note("config: built-in defaults (create %s with `t-rex config init`)", install.HomeRel(cfg.Path))
	}
	if legacy := config.LegacyDir(); legacy != "" && config.Dir() == legacy {
		note("config: still in rex-dictate's old folder; `t-rex install` moves it to %s", install.HomeRel(config.NewDir()))
	}
	var names []string
	for _, m := range set.List() {
		names = append(names, m.Name)
	}
	ok("modes: %s (default: %s)", strings.Join(names, ", "), cfg.DefaultFor(config.RewriteKey))
	if d := cfg.RewriteMode; d != "auto" {
		if _, found := set.Get(d); !found {
			bad("rewrite_mode %q is not a mode", d)
		}
	}
	for _, r := range cfg.Auto.Rules {
		if _, found := set.Get(r.Mode); !found {
			bad("auto rule for %v names mode %q, which does not exist", r.Match, r.Mode)
		}
	}
	ctx := context.Background()
	if p, err := cfg.ProviderFor(cfg.LLM.Provider); err != nil {
		bad("model: %v", err)
	} else if _, err := secret.Key(ctx, cfg.LLM.Provider, p); err != nil {
		bad("model: %v", err)
	} else {
		ok("model: %s via %s (%s), key %s", cfg.LLM.Model, cfg.LLM.Provider, p.BaseURL, secret.Describe(cfg.LLM.Provider, p))
	}
	if !rex.Available() {
		bad("rex CLI: not found")
	} else {
		ok("rex CLI: %s", rex.Bin())
	}
	bin, _ := install.SelfPath()
	switch installed, loaded, current := install.Loaded("t-rex", bin); {
	case !installed:
		bad("Rex actions: not installed (run `t-rex install`)")
	case !loaded:
		bad("Rex actions: %s does not load them (run `t-rex install`)", install.HomeRel(install.InitLua()))
	case !current:
		note("Rex actions run a different t-rex than this one; run `t-rex install` to update them")
	default:
		ok("Rex actions: %s", install.HomeRel(install.LuaPath("t-rex")))
	}
	shell := install.LoginShell()
	if _, _, err := install.ShellRC(shell, ""); err == nil {
		if install.HasShellHook(shell) {
			ok("shell hook: loaded by %s's rc file (new shells have it)", shell)
		} else {
			note("shell hook: not loaded by %s; t-rex reads the line from the screen instead (`t-rex hook install` adds it)", shell)
		}
	}
	if install.HasPi() {
		switch installed, current := install.PiLoaded(bin); {
		case !installed:
			note("pi extension: not installed; in pi, t-rex uses the mark (`t-rex install` installs it)")
		case !current:
			note("pi extension runs a different t-rex than this one; run `t-rex install` to update it")
		default:
			ok("pi extension: %s (pi panes started since have it)", install.HomeRel(install.PiExtension()))
		}
	}
	if problems > 0 {
		fmt.Printf("\n%d problem(s)\n", problems)
		return 1
	}
	return 0
}
