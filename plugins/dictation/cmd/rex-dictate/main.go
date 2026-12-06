// rex-dictate: voice dictation for Rex. Speak; a transcription model hears
// it; a language model reshapes it for the mode you are in (a shell command,
// an agent prompt, an email, your own voice, or clean text); and the result
// is typed into the Rex pane you were in.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	dictation "rex-plugins/dictation"
	"rex-plugins/dictation/internal/audio"
	"rex-plugins/dictation/internal/hud"
	"rex-plugins/dictation/internal/pipeline"
	"rex-plugins/dictation/internal/session"
	"rex-plugins/t-rex/cli"
	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/rex"
	"rex-plugins/t-rex/target"
)

// version is rex-dictate's version, from plugins/dictation/VERSION.
var version = strings.TrimSpace(dictation.Version)

// build is "release" in the programs the release workflow builds
// (.github/workflows/dictation.yml), and empty in one built from source.
var build string

const usage = `rex-dictate: voice dictation for Rex.

Dictation
  record     Record, transcribe, clean up and type into a Rex pane (the HUD)
  stop       Stop the recording in progress and insert the text
  cancel     Abandon the recording in progress
  status     Show the recording in progress
  retry      Process the last recording again, optionally in another mode
  transcribe Transcribe a WAV file and clean it up, printing the text
  clean      Clean up text as a mode would, printing the result
  history    Show recent dictations

Modes
  modes      List, show, create, edit, delete and reset modes; set the default
  me         Learn your writing style for the "me" mode

Setup
  providers  Choose the model that cleans up text; add providers and save their keys
  install    Copy rex-dictate into ~/.local/bin, then add its Rex actions
             and shortcuts and a config; installs the t-rex beside it too;
             install HOST does all that on another Rex host
  setup      The same for rex-dictate where it is, without copying it
  uninstall  Take out its Rex actions and the program, keeping t-rex, the
             config and the history (uninstall HOST: on another Rex host)
  doctor     Check the microphone, providers, keys and Rex integration
  config     Show where the config is, or create it
  local      Run the local transcription server
  version    Print the version

Run "rex-dictate COMMAND -h" for a command's options.
`

func main() {
	cli.Prog = "rex-dictate"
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
	var code int
	switch cmd {
	case "record":
		code = cmdRecord(args)
	case "stop":
		code = cmdStop(args)
	case "cancel":
		code = cmdCancel(args)
	case "status":
		code = cmdStatus(args)
	case "retry":
		code = cmdRetry(args)
	case "transcribe":
		code = cmdTranscribe(args)
	case "clean":
		code = cmdClean(args)
	case "history":
		code = cmdHistory(args)
	case "modes", "mode":
		code = cli.Modes(args)
	case "me", "style":
		code = cli.Me(args)
	case "providers", "provider", "model":
		code = cli.Providers(args)
	case "install":
		code = cmdInstall(args)
	case "setup":
		code = cmdSetup(args)
	case "uninstall":
		code = cmdUninstall(args)
	case "doctor":
		code = cmdDoctor(args)
	case "config":
		code = cli.Config(args)
	case "local":
		code = cmdLocal(args)
	case "rex-reload":
		code = cli.RexReload(args)
	case "version", "--version", "-v":
		fmt.Println("rex-dictate", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "rex-dictate: unknown command %q\n\n%s", cmd, usage)
		code = 2
	}
	return code
}

// The helpers t-rex and rex-dictate share.
var (
	fail  = cli.Fail
	parse = cli.Parse
	load  = cli.Load
)

// rexFlags adds the flags that say which Rex pane receives the text.
type rexFlags struct{ target, session, server *string }

func addRexFlags(fs *flag.FlagSet) rexFlags {
	return rexFlags{
		target:  fs.String("target", "", "the Rex block that receives the text (default: none, print it)"),
		session: fs.String("session", "", "the Rex session holding the target"),
		server:  fs.String("server", "", "the Rex server holding the session, when it is not this machine's"),
	}
}

func (r rexFlags) client() rex.Client { return rex.Client{Server: *r.server, Session: *r.session} }

func cmdRecord(args []string) int {
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	rf := addRexFlags(fs)
	mode := fs.String("mode", "", "mode to start in: a name, or auto (default: default_mode)")
	simulate := fs.String("simulate", "", "play this WAV file as if it were spoken, instead of the microphone")
	headless := fs.Bool("headless", false, "run without a screen; stop with `rex-dictate stop`")
	noDeliver := fs.Bool("no-deliver", false, "print the result as JSON instead of typing it")
	result := fs.String("result", "", "write the result as JSON to this file (\"auto\": one in the state directory, for `stop --wait`)")
	shortcut := fs.String("shortcut", "", "the dictation shortcut, shown as a hint")
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	cfg, set, err := load()
	if err != nil {
		return fail("%v", err)
	}
	if *mode != "" && *mode != "auto" {
		if _, ok := set.Get(*mode); !ok {
			return fail("no mode named %q", *mode)
		}
	}
	var src audio.Source = audio.NewMic()
	if *simulate != "" {
		src = &audio.File{Path: *simulate}
	}
	if *result == "auto" {
		*result = filepath.Join(config.DictationStateDir(), fmt.Sprintf("result-%d.json", os.Getpid()))
	}
	return hud.Run(hud.Options{
		Cfg: cfg, Modes: set, Rex: rf.client(), Target: *rf.target, Mode: *mode,
		Source: src, Headless: *headless, NoDeliver: *noDeliver, Result: *result, Shortcut: *shortcut,
	})
}

func cmdStop(args []string) int {
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	submit := fs.Bool("submit", false, "press Enter after inserting")
	mode := fs.String("mode", "", "process in this mode instead")
	wait := fs.Bool("wait", false, "wait for the result and print it as JSON")
	timeout := fs.Duration("timeout", 25*time.Second, "how long --wait waits")
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	a, err := session.Stop(*submit, *mode)
	if err != nil {
		return fail("%v", err)
	}
	if a == nil {
		fmt.Println(`{"stopped":false}`)
		return 0
	}
	if !*wait {
		fmt.Printf(`{"stopped":true,"pid":%d}`+"\n", a.PID)
		return 0
	}
	deadline := time.Now().Add(*timeout)
	for time.Now().Before(deadline) {
		if a.Result != "" {
			if data, err := os.ReadFile(a.Result); err == nil {
				_ = os.Remove(a.Result)
				fmt.Println(strings.TrimSpace(string(data)))
				return 0
			}
		}
		if _, ok := session.Current(); !ok && a.Result == "" {
			fmt.Println(`{"stopped":true}`)
			return 0
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fail("timed out waiting for the result")
}

func cmdCancel(args []string) int {
	a, err := session.Cancel()
	if err != nil {
		return fail("%v", err)
	}
	fmt.Printf(`{"cancelled":%v}`+"\n", a != nil)
	return 0
}

func cmdStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "print JSON")
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	a, ok := session.Current()
	if *asJSON {
		out := map[string]any{"active": ok}
		if ok {
			out["recording"] = a
		}
		data, _ := json.Marshal(out)
		fmt.Println(string(data))
		return 0
	}
	if !ok {
		fmt.Println("not recording")
		return 0
	}
	state := "processing"
	if a.Recording {
		state = "listening"
	}
	fmt.Printf("%s for %s, pid %d, mode %s, target %s\n", state, time.Since(a.Started).Round(time.Second), a.PID, a.Mode, a.Target)
	return 0
}

func cmdRetry(args []string) int {
	fs := flag.NewFlagSet("retry", flag.ContinueOnError)
	rf := addRexFlags(fs)
	mode := fs.String("mode", "", "process in this mode (default: default_mode)")
	headless := fs.Bool("headless", false, "run without a screen")
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	wav, err := os.ReadFile(pipeline.LastAudioPath())
	if err != nil {
		return fail("there is no last recording to retry")
	}
	cfg, set, err := load()
	if err != nil {
		return fail("%v", err)
	}
	return hud.Run(hud.Options{
		Cfg: cfg, Modes: set, Rex: rf.client(), Target: *rf.target, Mode: *mode,
		Audio: wav, Headless: *headless, NoDeliver: *rf.target == "" && *headless,
	})
}

func cmdTranscribe(args []string) int {
	fs := flag.NewFlagSet("transcribe", flag.ContinueOnError)
	rf := addRexFlags(fs)
	mode := fs.String("mode", "", "mode to clean up in (default: default_mode)")
	raw := fs.Bool("raw", false, "print the transcript without cleaning it up")
	asJSON := fs.Bool("json", false, "print the whole result as JSON")
	pos, err := parse(fs, args)
	if err != nil || len(pos) != 1 {
		fmt.Fprintln(os.Stderr, "usage: rex-dictate transcribe [--mode M] [--raw] [--json] FILE.wav")
		return 2
	}
	data, err := os.ReadFile(pos[0])
	if err != nil {
		return fail("%v", err)
	}
	samples, err := audio.DecodeWAV(data)
	if err != nil {
		return fail("%s: %v (convert it with: ffmpeg -i IN -ar 16000 -ac 1 OUT.wav)", pos[0], err)
	}
	cfg, set, err := load()
	if err != nil {
		return fail("%v", err)
	}
	wav, secs, err := pipeline.Prepare(samples)
	if err != nil {
		return fail("%v", err)
	}
	ctx := context.Background()
	r := &pipeline.Runner{Cfg: cfg, Modes: set}
	if *rf.target != "" {
		r.Target = target.Capture(ctx, rf.client(), *rf.target, cfg.ContextLines)
	}
	start := time.Now()
	text, err := r.Transcribe(ctx, wav)
	if err != nil {
		return fail("%v", err)
	}
	sttMS := time.Since(start).Milliseconds()
	if *raw {
		fmt.Println(text)
		return 0
	}
	m := resolveMode(cfg, *mode, r.Target, *rf.target != "")
	res, err := r.Finish(ctx, text, m)
	res.Seconds, res.STTMS = secs, sttMS
	if err != nil {
		return fail("%v", err)
	}
	if *asJSON {
		data, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(data))
		return 0
	}
	fmt.Println(res.Text)
	return 0
}

// resolveMode turns "" and "auto" into a real mode name.
func resolveMode(cfg *config.Config, mode string, info target.Info, haveTarget bool) string {
	if mode == "" {
		mode = cfg.DefaultMode
	}
	if mode != "auto" {
		return mode
	}
	if haveTarget {
		m, _ := target.AutoMode(info, cfg.Auto)
		return m
	}
	return cfg.Auto.Fallback
}

func cmdClean(args []string) int {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	rf := addRexFlags(fs)
	mode := fs.String("mode", "", "mode to clean up in (default: default_mode)")
	deliver := fs.Bool("deliver", false, "type the result into --target, pressing Enter if the text asks to")
	asJSON := fs.Bool("json", false, "print the result as JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return 2
	}
	text := strings.Join(pos, " ")
	if text == "" || text == "-" {
		data, err := io.ReadAll(os.Stdin)
		if err != nil {
			return fail("%v", err)
		}
		text = string(data)
	}
	cfg, set, err := load()
	if err != nil {
		return fail("%v", err)
	}
	ctx := context.Background()
	r := &pipeline.Runner{Cfg: cfg, Modes: set}
	if *rf.target != "" {
		r.Target = target.Capture(ctx, rf.client(), *rf.target, cfg.ContextLines)
	}
	res, err := r.Finish(ctx, text, resolveMode(cfg, *mode, r.Target, *rf.target != ""))
	if err == nil && *deliver {
		switch {
		case *rf.target == "":
			err = errors.New("--deliver needs --target")
		case res.Text != "" || res.Submit:
			err = rf.client().Send(ctx, *rf.target, res.Text, res.Submit)
		}
	}
	if *deliver {
		pipeline.Record(res, err)
	}
	if *asJSON {
		out := map[string]any{"ok": err == nil, "result": res}
		if err != nil {
			out["error"] = err.Error()
		}
		data, _ := json.Marshal(out)
		fmt.Println(string(data))
		if err != nil {
			return 1
		}
		return 0
	}
	if err != nil {
		return fail("%v", err)
	}
	if !*deliver {
		fmt.Println(res.Text)
	}
	return 0
}

func cmdHistory(args []string) int {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	n := fs.Int("n", 10, "how many")
	asJSON := fs.Bool("json", false, "print JSON lines")
	if _, err := parse(fs, args); err != nil {
		return 2
	}
	entries, err := pipeline.History(*n)
	if err != nil {
		return fail("%v", err)
	}
	for _, e := range entries {
		if *asJSON {
			data, _ := json.Marshal(e)
			fmt.Println(string(data))
			continue
		}
		status := "ok"
		if e.Error != "" {
			status = "error: " + e.Error
		}
		fmt.Printf("%s  %-8s %.1fs speech, %dms stt, %dms cleanup  %s\n", e.Time.Format("Jan 02 15:04:05"), e.Mode, e.Seconds, e.STTMS, e.CleanupMS, status)
		if e.Raw != "" {
			fmt.Printf("  heard: %s\n", e.Raw)
		}
		if e.Text != "" {
			fmt.Printf("  wrote: %s\n", strings.ReplaceAll(e.Text, "\n", "\n         "))
		}
	}
	if len(entries) == 0 {
		fmt.Println("no dictations yet")
	}
	return 0
}
