package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	dictation "rex-plugins/dictation"
	"rex-plugins/dictation/internal/audio"
	"rex-plugins/dictation/internal/localstt"
	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/host"
	"rex-plugins/t-rex/install"
	"rex-plugins/t-rex/modes"
	"rex-plugins/t-rex/rex"
	"rex-plugins/t-rex/secret"
	"rex-plugins/t-rex/sys"
)

// Keys are the shortcuts the Rex actions bind on this kind of machine. On
// Windows, cmd is the Windows key, and Win+Alt+D is taken by the taskbar.
func keys() (dictate, pick, hint string) {
	if runtime.GOOS == "windows" {
		return "ctrl+alt+d", "ctrl+alt+shift+d", "Ctrl+Alt+D"
	}
	return "alt+cmd+d", "alt+shift+cmd+d", "⌥⌘D"
}

// renderLua fills in the Rex actions for this machine. The binary's path goes
// in a long-bracket string, so a Windows path's backslashes stay as they are.
func renderLua(bin string) string {
	dictate, pick, hint := keys()
	return strings.NewReplacer(
		"{{REX_DICTATE_BIN}}", bin,
		"{{KEY_DICTATE}}", dictate,
		"{{KEY_PICK}}", pick,
		"{{KEY_HINT}}", hint,
	).Replace(dictation.Lua)
}

const installUsage = `usage: rex-dictate install [options] [HOST]

Copies rex-dictate into ~/.local/bin, then adds its Rex actions and
shortcuts and a config, installs the t-rex beside it too, and reloads Rex.
Run it again to update.

With HOST, a Rex host by its label in "rex hosts" or its address, it does
that there instead, through Rex itself (no SSH): it copies rex-dictate and
t-rex for that kind of machine there (this machine's, or the ones from
rex-dictate's release on GitHub), then runs rex-dictate install there. The
host needs neither Go nor access to GitHub. On a Linux host, rex-dictate is
the release's static one, without the microphone: Rex for iOS hears you on
the phone. A Windows host is refused: install there with the Windows
programs.

`

// cmdInstall copies rex-dictate into ~/.local/bin (or --bin-dir) and sets
// it up there, with the t-rex beside it, which it installs too; with a
// host, it does that on the host.
func cmdInstall(args []string) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(fs.Output(), installUsage); fs.PrintDefaults() }
	dir := fs.String("bin-dir", install.BinDir(), "the folder to install rex-dictate and t-rex in (on this machine)")
	printLua := fs.Bool("print-lua", false, "print the Rex actions instead of installing them")
	noReload := fs.Bool("no-reload", false, "do not reload Rex's configuration")
	noTRex := fs.Bool("no-t-rex", false, "do not also install t-rex")
	tf := trexFlags(fs)
	pos, err := parse(fs, args)
	if err != nil {
		return 2
	}
	self, err := install.SelfPath()
	switch {
	case len(pos) > 1:
		fs.Usage()
		return 2
	case len(pos) == 1:
		binDirSet := false
		fs.Visit(func(f *flag.Flag) { binDirSet = binDirSet || f.Name == "bin-dir" })
		if binDirSet || *printLua {
			return fail("--bin-dir and --print-lua are for this machine, not %s", pos[0])
		}
		if err != nil {
			return fail("%v", err)
		}
		pass := []string{"install"}
		if *noReload {
			pass = append(pass, "--no-reload")
		}
		if *noTRex {
			pass = append(pass, "--no-t-rex")
		}
		return installOn(pos[0], self, findTRex(self, *dir), !*noTRex, append(pass, tf()...))
	}
	if *printLua {
		return setup("", "", *printLua, *noReload, *noTRex, nil)
	}
	if err != nil {
		return fail("%v", err)
	}
	bin, err := install.Binary("rex-dictate", *dir, install.Print)
	if err != nil {
		return fail("%v", err)
	}
	return setup(bin, findTRex(self, *dir), *printLua, *noReload, *noTRex, tf())
}

// installOn installs rex-dictate, and t-rex unless withTRex is false, on
// another Rex host. Both come from rex-dictate's release, which has the
// t-rex it was built with, when they don't come from this machine.
func installOn(name, self, trexBin string, withTRex bool, args []string) int {
	tag := "rex-dictate-v" + version
	dev := build != "release"
	programs := []host.Program{{
		Name: "rex-dictate", Local: self, Tag: tag,
		Module: "rex-plugins/dictation", Package: "./cmd/rex-dictate", Dev: dev, Mic: true,
	}}
	if withTRex {
		programs = append(programs, host.Program{
			Name: "t-rex", Local: trexBin, Tag: tag,
			Module: "rex-plugins/t-rex", Package: "./cmd/t-rex", Dev: dev,
		})
	}
	if err := host.Install(name, programs, args, install.Print); err != nil {
		return fail("%v", err)
	}
	fmt.Printf("\nDone. In a session on %s, Rex for iOS has the Dictation actions (Rex for Mac and Windows use their own)\n", name)
	return 0
}

// cmdSetup sets up this rex-dictate where it is, for one put in place some
// other way, such as by Nix, with the t-rex beside it.
func cmdSetup(args []string) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	printLua := fs.Bool("print-lua", false, "print the Rex actions instead of installing them")
	noReload := fs.Bool("no-reload", false, "do not reload Rex's configuration")
	noTRex := fs.Bool("no-t-rex", false, "do not also set up t-rex")
	tf := trexFlags(fs)
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	return setup("", install.Sibling("t-rex"), *printLua, *noReload, *noTRex, tf())
}

// trexFlags are t-rex's install options, which rex-dictate's passes on.
func trexFlags(fs *flag.FlagSet) func() []string {
	noHook := fs.Bool("no-shell-hook", false, "do not add t-rex's shell hook to your shell's rc file")
	noPi := fs.Bool("no-pi", false, "do not install t-rex's pi extension")
	return func() []string {
		var out []string
		if *noHook {
			out = append(out, "--no-shell-hook")
		}
		if *noPi {
			out = append(out, "--no-pi")
		}
		return out
	}
}

// findTRex is the t-rex to install with rex-dictate: one beside it (built
// or downloaded with it), else the one already installed.
func findTRex(self, dir string) string {
	if c := install.Beside(self, "rex-dictate", "t-rex", dir); len(c) > 0 {
		return c[0]
	}
	return ""
}

func setup(bin, trexBin string, printLua, noReload, noTRex bool, trexArgs []string) int {
	if bin == "" {
		var err error
		if bin, err = install.SelfPath(); err != nil {
			return fail("%v", err)
		}
	}
	if printLua {
		fmt.Print(renderLua(bin))
		return 0
	}
	if err := install.Config(install.Print); err != nil {
		return fail("%v", err)
	}
	if err := install.Plugin("rex-dictate", renderLua(bin), install.Print); err != nil {
		return fail("%v", err)
	}
	// Dictation builds on t-rex: its rewriting actions come with it. A t-rex
	// already in the folder is set up where it is, which works for one from
	// before t-rex had `install` too; another is installed into the folder.
	withTRex := false
	if trexBin != "" && !noTRex {
		fmt.Println("\nt-rex")
		args := []string{"install", "--no-reload", "--bin-dir", filepath.Dir(bin)}
		if filepath.Dir(trexBin) == filepath.Dir(bin) {
			args = []string{"setup", "--no-reload"}
		}
		args = append(args, trexArgs...)
		cmd := exec.Command(trexBin, args...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			install.Print("note", "t-rex %s: %v", args[0], err)
		} else {
			withTRex = true
		}
	} else if !noTRex {
		install.Print("note", "no t-rex beside rex-dictate: dictation works without it, but the T-Rex actions that rewrite what you type are missing (install t-rex too)")
	}
	if !noReload {
		if err := install.Reload(); err != nil {
			install.Print("note", "%v", err)
		} else {
			dictate, pick, _ := keys()
			install.Print("ok", "reloaded: %s dictates, %s picks a mode, and every action is in the command palette under Dictation", dictate, pick)
			if withTRex {
				rw := "alt+cmd+r"
				if runtime.GOOS == "windows" {
					rw = "ctrl+alt+r"
				}
				install.Print("ok", "and %s rewrites what you typed, with its actions under T-Rex", rw)
			}
		}
	}
	fmt.Println("\nnext  run `rex-dictate doctor` to check the microphone, keys and providers")
	return 0
}

// cmdUninstall takes out rex-dictate's Rex actions and the program. t-rex,
// the config (shared with t-rex) and the history stay.
func cmdUninstall(args []string) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	noReload := fs.Bool("no-reload", false, "do not reload Rex's configuration")
	keepBin := fs.Bool("keep-program", false, "leave the rex-dictate program in place")
	pos, err := parse(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		return fail("usage: rex-dictate uninstall [--no-reload] [--keep-program] [HOST]")
	}
	if len(pos) == 1 {
		var pass []string
		if *noReload {
			pass = append(pass, "--no-reload")
		}
		if *keepBin {
			pass = append(pass, "--keep-program")
		}
		if err := host.Uninstall(pos[0], "rex-dictate", pass); err != nil {
			return fail("%v", err)
		}
		return 0
	}
	if err := install.RemovePlugin("rex-dictate", install.Print); err != nil {
		return fail("%v", err)
	}
	if !*noReload {
		if err := install.Reload(); err != nil {
			install.Print("note", "%v", err)
		} else {
			install.Print("ok", "reloaded Rex: the Dictation actions and keys are gone")
		}
	}
	install.Print("kept", "config, modes and style: %s (shared with t-rex)", install.HomeRel(config.NewDir()))
	install.Print("kept", "history and the last recording: %s", install.HomeRel(config.DictationStateDir()))
	if t := install.Sibling("t-rex"); t != "" {
		install.Print("kept", "t-rex, %s: `t-rex uninstall` removes it", install.HomeRel(t))
	}
	if !*keepBin {
		if self, err := install.SelfPath(); err == nil {
			install.RemoveBinary(self, install.Print)
		}
	}
	return 0
}

func cmdDoctor(args []string) int {
	problems := 0
	ok := func(f string, a ...any) { install.Print("ok", f, a...) }
	bad := func(f string, a ...any) { problems++; install.Print("FAIL", f, a...) }
	note := func(f string, a ...any) { install.Print("note", f, a...) }

	cfg, err := config.Load()
	if err != nil {
		bad("config: %v", err)
		return 1
	}
	if _, err := os.Stat(cfg.Path); err == nil {
		ok("config: %s", install.HomeRel(cfg.Path))
	} else {
		note("config: built-in defaults (create %s with `rex-dictate config init`)", install.HomeRel(cfg.Path))
	}
	if legacy := config.LegacyDir(); legacy != "" && config.Dir() == legacy {
		note("config: in the old folder; `rex-dictate install` moves it to %s, shared with t-rex", install.HomeRel(config.NewDir()))
	}

	set, err := modes.Load(config.ModesDir())
	if err != nil {
		bad("modes: %v", err)
	}
	if set != nil {
		var names []string
		for _, m := range set.List() {
			names = append(names, m.Name)
		}
		ok("modes: %s (default: %s)", strings.Join(names, ", "), cfg.DefaultMode)
		if cfg.DefaultMode != "auto" {
			if _, found := set.Get(cfg.DefaultMode); !found {
				bad("default_mode %q is not a mode", cfg.DefaultMode)
			}
		}
		for _, r := range cfg.Auto.Rules {
			if _, found := set.Get(r.Mode); !found {
				bad("auto rule for %v names mode %q, which does not exist", r.Match, r.Mode)
			}
		}
	}
	if _, err := os.Stat(config.StylePath()); err == nil {
		ok("style profile for the me mode: %s", install.HomeRel(config.StylePath()))
	} else {
		note("no style profile yet for the me mode: run `rex-dictate me learn FILE…`")
	}

	// The microphone. A server that only people on phones reach needs none:
	// they dictate with their keyboard's microphone.
	names, def, err := audio.Devices()
	switch {
	case err != nil:
		note("microphone: %v", err)
	case len(names) == 0:
		note("microphone: none connected, so recording here won't work; clients without a microphone here (such as Rex for iOS) dictate with their keyboard")
	default:
		ok("microphone: %s (of %d input device(s))", def, len(names))
	}

	// Providers and their keys.
	ctx := context.Background()
	check := func(role, name, model string) {
		p, err := cfg.ProviderFor(name)
		if err != nil {
			bad("%s: %v", role, err)
			return
		}
		if p.Managed {
			if sys.LookPath("uv") == "" {
				bad("%s: local, but uv is not installed (https://docs.astral.sh/uv/getting-started/installation/)", role)
				return
			}
			plan := localstt.Resolve(cfg.Local)
			h, err := localstt.Check(ctx, cfg)
			switch {
			case err != nil:
				ok("%s: local %s with %s (server starts on first use; `rex-dictate local start` loads it now)", role, plan.Model, plan.Backend)
			case h.Error != "":
				bad("%s: local server: %s", role, h.Error)
			case h.Ready:
				ok("%s: local %s, loaded and ready", role, h.Model)
			default:
				ok("%s: local %s, loading", role, h.Model)
			}
			return
		}
		if _, err := secret.Key(ctx, name, p); err != nil {
			bad("%s: %v", role, err)
			return
		}
		ok("%s: %s via %s (%s), key %s", role, model, name, p.BaseURL, secret.Describe(name, p))
	}
	check("transcription", cfg.Transcription.Provider, cfg.Transcription.Model)
	check("cleanup", cfg.LLM.Provider, cfg.LLM.Model)

	// Rex.
	if !rex.Available() {
		bad("rex CLI: not found")
	} else {
		ok("rex CLI: %s", rex.Bin())
	}
	bin, _ := install.SelfPath()
	switch installed, loaded, current := install.Loaded("rex-dictate", bin); {
	case !installed:
		bad("Rex actions: not installed (run `rex-dictate install`)")
	case !loaded:
		bad("Rex actions: %s does not load them (run `rex-dictate install`)", install.HomeRel(install.InitLua()))
	case !current:
		note("Rex actions run a different rex-dictate than this one; run `rex-dictate install` to update them")
	default:
		ok("Rex actions: %s", install.HomeRel(install.LuaPath("rex-dictate")))
	}
	if installed, _, _ := install.Loaded("t-rex", ""); !installed {
		note("t-rex is not set up: it rewrites what you type the way dictation cleans up what you say (`t-rex install`)")
	}
	if problems > 0 {
		fmt.Printf("\n%d problem(s)\n", problems)
		return 1
	}
	return 0
}

const localUsage = `usage: rex-dictate local COMMAND

  start    Start the local server and load the model (downloads it the first time)
  stop     Stop it
  status   Show whether it is running
  log      Print its log
  use      Switch transcription to the local server in config.toml
`

func cmdLocal(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, localUsage)
		return 2
	}
	cfg, err := config.Load()
	if err != nil {
		return fail("%v", err)
	}
	ctx := context.Background()
	switch args[0] {
	case "start":
		plan := localstt.Resolve(cfg.Local)
		fmt.Printf("starting %s with %s (the first start downloads the model)…\n", plan.Model, plan.Backend)
		wait, cancel := context.WithTimeout(ctx, 30*time.Minute)
		defer cancel()
		start := time.Now()
		if err := localstt.WaitReady(wait, cfg); err != nil {
			return fail("%v", err)
		}
		fmt.Printf("ready after %s at %s\n", time.Since(start).Round(100*time.Millisecond), cfg.LocalURL())
	case "stop":
		_ = localstt.Stop()
		fmt.Println("stopped")
	case "status":
		h, err := localstt.Check(ctx, cfg)
		if err != nil {
			fmt.Println("not running")
			return 0
		}
		state := "loading"
		if h.Ready {
			state = "ready"
		}
		if h.Error != "" {
			state = "failed: " + h.Error
		}
		fmt.Printf("%s: %s (%s) at %s\n", state, h.Model, h.Backend, cfg.LocalURL())
	case "log":
		data, err := os.ReadFile(localstt.LogPath())
		if err != nil {
			return fail("no log yet")
		}
		os.Stdout.Write(data)
	case "use":
		if err := setTranscriptionLocal(); err != nil {
			return fail("%v", err)
		}
		fmt.Println("transcription now uses the local server; `rex-dictate local start` loads the model now")
	default:
		fmt.Fprint(os.Stderr, localUsage)
		return 2
	}
	return 0
}

// setTranscriptionLocal points [transcription] at the local provider.
func setTranscriptionLocal() error {
	if _, _, err := config.WriteDefault(); err != nil {
		return err
	}
	data, err := os.ReadFile(config.FilePath())
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	section, header := "", -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			section = t
			if t == "[transcription]" {
				header = i
			}
			continue
		}
		if section == "[transcription]" && strings.HasPrefix(t, "provider") && strings.Contains(t, "=") {
			lines[i] = `provider = "local"`
			return os.WriteFile(config.FilePath(), []byte(strings.Join(lines, "\n")), 0o644)
		}
	}
	if header >= 0 {
		lines = append(lines[:header+1], append([]string{`provider = "local"`}, lines[header+1:]...)...)
	} else {
		lines = append(lines, "", "[transcription]", `provider = "local"`)
	}
	return os.WriteFile(config.FilePath(), []byte(strings.Join(lines, "\n")), 0o644)
}
