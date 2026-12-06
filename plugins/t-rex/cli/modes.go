package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"rex-plugins/t-rex/author"
	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/modes"
	"rex-plugins/t-rex/sys"
	"rex-plugins/t-rex/transform"
)

const modesUsageText = `usage: PROG modes COMMAND

  list [--json]                     List modes (the default)
  show NAME                         Print a mode's file
  new NAME [--describe TEXT]        Create a mode. With --describe, a model writes
          [--from MODE] [--edit]    its instructions; with --from, copy a mode
  edit NAME                         Open a mode in $EDITOR (copies a built-in first)
  path NAME                         Print the file to edit for a mode
  rm NAME                           Delete a mode (built-ins are hidden)
  reset NAME                        Restore a built-in mode
  rename OLD NEW                    Rename one of your modes
  default [NAME]                    Show or set the default mode (a name or auto)
`

// Modes runs the modes command.
func Modes(args []string) (code int) {
	sub := "list"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	// --json makes the commands that change modes print {"ok":true} instead
	// of prose, for the Rex actions.
	jsonOut := false
	if sub != "list" && sub != "ls" {
		var rest []string
		for _, a := range args {
			if a == "--json" {
				jsonOut = true
			} else {
				rest = append(rest, a)
			}
		}
		args = rest
	}
	say := func(format string, a ...any) {
		if !jsonOut {
			fmt.Printf(format+"\n", a...)
		}
	}
	defer func() {
		if jsonOut && code == 0 {
			fmt.Println(`{"ok":true}`)
		}
	}()
	cfg, set, err := Load()
	if err != nil {
		return Fail("%v", err)
	}
	def := cfg.DefaultFor(DefaultKey)
	switch sub {
	case "list", "ls":
		fs := flag.NewFlagSet("modes list", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "print JSON")
		if _, err := Parse(fs, args); err != nil {
			return 2
		}
		list := set.List()
		if *asJSON {
			out := map[string]any{"default": def, "modes": list}
			data, _ := json.Marshal(out)
			fmt.Println(string(data))
			return 0
		}
		for i, m := range list {
			mark := " "
			if m.Name == def {
				mark = "*"
			}
			kind := "built-in"
			if m.Custom && m.Builtin {
				kind = "built-in, edited"
			} else if m.Custom {
				kind = "yours"
			}
			fmt.Printf("%s %d %-10s %-40s (%s)\n", mark, i+1, m.Name, m.Description, kind)
		}
		if def == "auto" {
			fmt.Println("default: auto (chosen from what the target pane runs)")
		}
	case "show", "cat":
		if len(args) != 1 {
			fmt.Fprint(os.Stderr, usage(modesUsageText))
			return 2
		}
		m, ok := set.Get(args[0])
		if !ok {
			return Fail("no mode named %q", args[0])
		}
		os.Stdout.Write(m.Render())
	case "new", "add", "create":
		fs := flag.NewFlagSet("modes new", flag.ContinueOnError)
		describe := fs.String("describe", "", "what the mode should do; a model writes the instructions")
		from := fs.String("from", "", "start from a copy of this mode")
		title := fs.String("title", "", "the mode's title")
		edit := fs.Bool("edit", false, "open the new mode in $EDITOR")
		pos, err := Parse(fs, args)
		if err != nil || len(pos) != 1 {
			fmt.Fprint(os.Stderr, usage(modesUsageText))
			return 2
		}
		name := pos[0]
		if err := modes.ValidName(name); err != nil {
			return Fail("%v", err)
		}
		if _, exists := set.Get(name); exists {
			return Fail("a mode named %q already exists; use `modes edit %s`", name, name)
		}
		var m modes.Mode
		switch {
		case *describe != "":
			fmt.Fprintln(os.Stderr, "writing the mode's instructions…")
			m, err = author.NewMode(context.Background(), cfg, name, *describe)
			if err != nil {
				return Fail("%v", err)
			}
		case *from != "":
			src, ok := set.Get(*from)
			if !ok {
				return Fail("no mode named %q", *from)
			}
			m = src
			m.Name, m.Order, m.Hidden = name, 50, false
		default:
			m = modes.Mode{Name: name, Context: "screen", Order: 50, Icon: "star",
				Description: "Describe what this mode does",
				Prompt:      "Rewrite the text as …\n\n- …\n- …"}
			*edit = true
		}
		if *title != "" {
			m.Title = *title
		}
		if m.Title == "" {
			m.Title = strings.ToUpper(name[:1]) + strings.ReplaceAll(name[1:], "_", " ")
		}
		path, err := set.Save(m)
		if err != nil {
			return Fail("%v", err)
		}
		fmt.Println("created", path)
		if *edit {
			return EditFile(path)
		}
		os.Stdout.Write(m.Render())
	case "edit":
		if len(args) != 1 {
			fmt.Fprint(os.Stderr, usage(modesUsageText))
			return 2
		}
		path, err := set.Materialize(args[0])
		if err != nil {
			return Fail("%v", err)
		}
		return EditFile(path)
	case "path":
		if len(args) != 1 {
			fmt.Fprint(os.Stderr, usage(modesUsageText))
			return 2
		}
		path, err := set.Materialize(args[0])
		if err != nil {
			return Fail("%v", err)
		}
		fmt.Println(path)
	case "rm", "delete", "remove":
		if len(args) != 1 {
			fmt.Fprint(os.Stderr, usage(modesUsageText))
			return 2
		}
		if err := set.Delete(args[0]); err != nil {
			return Fail("%v", err)
		}
		if _, builtin := modes.Builtin(args[0]); builtin {
			say("hid built-in mode %s (bring it back with `%s modes reset %s`)", args[0], Prog, args[0])
		} else {
			say("deleted %s", args[0])
		}
		for _, key := range []string{config.DictateKey, config.RewriteKey} {
			if cfg.DefaultFor(key) == args[0] {
				_ = config.SetDefault(key, "auto")
				say("%s is now auto", key)
			}
		}
	case "reset":
		if len(args) != 1 {
			fmt.Fprint(os.Stderr, usage(modesUsageText))
			return 2
		}
		if err := set.Reset(args[0]); err != nil {
			return Fail("%v", err)
		}
		say("restored built-in mode %s", args[0])
	case "rename", "mv":
		if len(args) != 2 {
			fmt.Fprint(os.Stderr, usage(modesUsageText))
			return 2
		}
		if err := set.Rename(args[0], args[1]); err != nil {
			return Fail("%v", err)
		}
		for _, key := range []string{config.DictateKey, config.RewriteKey} {
			if cfg.DefaultFor(key) == args[0] {
				_ = config.SetDefault(key, args[1])
			}
		}
		say("renamed %s to %s", args[0], args[1])
	case "default":
		if len(args) == 0 {
			fmt.Println(def)
			return 0
		}
		if args[0] != "auto" {
			if _, ok := set.Get(args[0]); !ok {
				return Fail("no mode named %q", args[0])
			}
		}
		if err := config.SetDefault(DefaultKey, args[0]); err != nil {
			return Fail("%v", err)
		}
		say("default mode (%s): %s", DefaultKey, args[0])
	default:
		fmt.Fprint(os.Stderr, usage(modesUsageText))
		return 2
	}
	return 0
}

// EditFile opens path in the user's editor, and checks a mode file after.
func EditFile(path string) int {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		for _, e := range []string{"nvim", "vim", "nano", "vi", "edit", "notepad"} {
			if sys.LookPath(e) != "" {
				editor = e
				break
			}
		}
	}
	fields := strings.Fields(editor)
	if len(fields) == 0 {
		return Fail("set $EDITOR to edit %s", path)
	}
	bin := sys.LookPath(fields[0])
	if bin == "" {
		bin = fields[0]
	}
	cmd := exec.Command(bin, append(fields[1:], path)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = sys.Env()
	if err := cmd.Run(); err != nil {
		return Fail("%s: %v", editor, err)
	}
	// Tell the user now, rather than at their next dictation, if the file
	// no longer parses.
	data, err := os.ReadFile(path)
	if err == nil {
		name := strings.TrimSuffix(filepath.Base(path), ".md")
		if _, err := modes.Parse(name, data); err != nil {
			return Fail("%v", err)
		}
	}
	return 0
}

const meUsageText = `usage: PROG me COMMAND

  learn PATH…   Add writing samples (files, folders or globs of text, Markdown
                or email) and rebuild your style profile from all of them
  relearn       Rebuild the profile from the samples already added
  show          Print the style profile
  edit          Open the style profile in $EDITOR
  samples       List the stored samples
  forget        Delete the profile and every sample
`

// Me runs the me command, which learns the user's writing style.
func Me(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage(meUsageText))
		return 2
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "learn", "add":
		if len(args) == 0 {
			fmt.Fprint(os.Stderr, usage(meUsageText))
			return 2
		}
		added, err := author.AddSamples(args, func(s string) { fmt.Println(s) })
		if err != nil {
			return Fail("%v", err)
		}
		fmt.Printf("%d new sample(s)\n", added)
		return relearn()
	case "relearn":
		return relearn()
	case "show":
		fmt.Println(transform.Style())
	case "edit":
		if _, err := os.Stat(config.StylePath()); err != nil {
			return Fail("no style profile yet: run `%s me learn FILE…` first", Prog)
		}
		return EditFile(config.StylePath())
	case "samples":
		entries, err := os.ReadDir(author.SamplesDir())
		if err != nil {
			fmt.Println("no samples yet")
			return 0
		}
		for _, e := range entries {
			info, _ := e.Info()
			fmt.Printf("%8d  %s\n", info.Size(), e.Name())
		}
		fmt.Println(HomeRel(author.SamplesDir()))
	case "forget":
		_ = os.RemoveAll(author.SamplesDir())
		_ = os.Remove(config.StylePath())
		fmt.Println("forgot the style profile and its samples")
	default:
		fmt.Fprint(os.Stderr, usage(meUsageText))
		return 2
	}
	return 0
}

func relearn() int {
	cfg, err := config.Load()
	if err != nil {
		return Fail("%v", err)
	}
	fmt.Printf("studying your writing with %s… (this can take a minute)\n", cfg.LLM.StyleModel)
	path, n, err := author.Learn(context.Background(), cfg)
	if err != nil {
		return Fail("%v", err)
	}
	fmt.Printf("learned your style from %d sample(s): %s\n\n", n, HomeRel(path))
	fmt.Println(transform.Style())
	return 0
}
