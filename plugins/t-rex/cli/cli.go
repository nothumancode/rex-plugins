// Package cli holds the commands t-rex and rex-dictate share: modes, me,
// config, and the helpers their commands use.
package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/modes"
	"rex-plugins/t-rex/rex"
)

// Prog is the running program's name, for messages.
var Prog = "t-rex"

func usage(text string) string { return strings.ReplaceAll(text, "PROG", Prog) }

// Fail prints an error and returns the exit code for it.
func Fail(format string, a ...any) int {
	fmt.Fprintf(os.Stderr, Prog+": "+format+"\n", a...)
	return 1
}

// Parse parses flags that may come before, between or after positional
// arguments, and returns the positional ones.
func Parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		if args[0] == "--" {
			return append(pos, args[1:]...), nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

// Load reads the config and the modes. A mode file that doesn't parse is
// reported and skipped.
func Load() (*config.Config, *modes.Set, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	set, err := modes.Load(config.ModesDir())
	if err != nil && set == nil {
		return nil, nil, err
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, Prog+": warning:", err)
	}
	return cfg, set, nil
}

// HomeRel writes a path under the home folder as ~/….
func HomeRel(p string) string {
	home, _ := os.UserHomeDir()
	if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + rel
	}
	return p
}

// Config runs the config command. defaults is every default in effect, as
// documentation.
func Config(args []string) int {
	sub := "path"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "path":
		fmt.Println(config.FilePath())
	case "dir":
		fmt.Println(config.Dir())
	case "init":
		path, created, err := config.WriteDefault()
		if err != nil {
			return Fail("%v", err)
		}
		if created {
			fmt.Println("created", path)
		} else {
			fmt.Println("exists ", path)
		}
	case "show":
		cfg, err := config.Load()
		if err != nil {
			return Fail("%v", err)
		}
		data, _ := json.MarshalIndent(cfg, "", "  ")
		fmt.Println(string(data))
	case "defaults":
		fmt.Print(strings.Join(config.Defaults(), "\n"))
	default:
		fmt.Fprintf(os.Stderr, "usage: %s config [path|dir|init|show|defaults]\n", Prog)
		return 2
	}
	return 0
}

// RexReload reloads Rex's configuration, after a delay so the action that
// asked for it has finished.
func RexReload(args []string) int {
	fs := flag.NewFlagSet("rex-reload", flag.ContinueOnError)
	delay := fs.Duration("delay", 0, "wait this long first")
	if _, err := Parse(fs, args); err != nil {
		return 2
	}
	time.Sleep(*delay)
	if _, err := (rex.Client{}).Run(context.Background(), "", "config", "reload"); err != nil {
		return Fail("%v", err)
	}
	return 0
}

// DefaultKey names the setting holding this program's default mode.
var DefaultKey = config.DictateKey

// ResolveMode turns "" and "auto" into a real mode name.
func ResolveMode(cfg *config.Config, mode string, signals func() (string, bool)) string {
	if mode == "" {
		mode = cfg.DefaultFor(DefaultKey)
	}
	if mode != "auto" {
		return mode
	}
	if m, ok := signals(); ok {
		return m
	}
	return cfg.Auto.Fallback
}
