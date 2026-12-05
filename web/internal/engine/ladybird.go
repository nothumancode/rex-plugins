package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/rex"
)

// Ladybird is the Ladybird browser's --headless=terminal mode (since
// 2026-11-09): Kitty graphics frames, pixel mouse and Kitty keyboard input,
// and a status line. It has one window, and takes commands typed into its
// terminal as ESC _ ladybird;NAME;ARGUMENT ESC \.
type Ladybird struct {
	cfg     config.EngineConfig
	program string
}

func (l *Ladybird) Name() string { return "ladybird" }

func (l *Ladybird) Find() (string, error) {
	if l.program != "" {
		return l.program, nil
	}
	var candidates []string
	if l.cfg.Path != "" {
		candidates = append(candidates, l.cfg.Path)
	}
	if p := lookPath("ladybird", "Ladybird"); p != "" {
		candidates = append(candidates, p)
	}
	if mac := "/Applications/Ladybird.app/Contents/MacOS/Ladybird"; fileExists(mac) {
		candidates = append(candidates, mac)
	}
	home, _ := os.UserHomeDir()
	if matches, _ := filepath.Glob(filepath.Join(home, ".local/share/mise/installs/*ladybird*/*/bin/ladybird")); len(matches) > 0 {
		candidates = append(candidates, matches...)
	}
	for _, c := range candidates {
		if hasTerminalMode(c) {
			l.program = c
			return c, nil
		}
	}
	if len(candidates) > 0 {
		return "", errors.New("the Ladybird found (" + candidates[0] + ") predates --headless=terminal (added 2026-11-09): install a build from that date or later")
	}
	return "", errors.New("Ladybird is not installed on this machine: builds from 2026-11-09 on have --headless=terminal (https://ladybird.org)")
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func hasTerminalMode(program string) bool {
	out, _ := output(program, "--help")
	return strings.Contains(out, "'terminal'")
}

func (l *Ladybird) ViewArgv(program, url string, scale float64) []string {
	argv := []string{program, "--headless=terminal"}
	if scale > 0 {
		argv = append(argv, "--device-pixel-ratio", formatScale(scale))
	}
	argv = append(argv, l.cfg.Args...)
	if url != "" {
		argv = append(argv, url)
	}
	return argv
}

// List finds Ladybird views among the given panes by the program in them.
func (l *Ladybird) List(panes map[string]bool) ([]Instance, error) {
	var list []Instance
	for pane := range panes {
		p, err := rex.BlockProcess(pane)
		if err != nil || p.Foreground == nil {
			continue
		}
		if !strings.Contains(p.Foreground.Path, "Ladybird") && !strings.EqualFold(p.Foreground.Name, "ladybird") {
			continue
		}
		list = append(list, Instance{Engine: "ladybird", ID: pane, Pane: pane, URL: l.statusURL(pane)})
	}
	return list, nil
}

func (l *Ladybird) command(inst Instance, name, arg string) error {
	return rex.Write(inst.Pane, "\x1b_ladybird;"+name+";"+arg+"\x1b\\")
}

func (l *Ladybird) Open(inst Instance, url string, _ bool) error {
	if url == "" {
		return nil
	}
	return l.command(inst, "open", url)
}

func (l *Ladybird) Reload(inst Instance) error { return l.command(inst, "reload", "") }

func (l *Ladybird) CurrentURL(inst Instance) (string, error) {
	if u := l.statusURL(inst.Pane); u != "" {
		return u, nil
	}
	return "", errors.New("no address in Ladybird's status line")
}

// statusURL reads the address from the status line: "● Title — URL   keys".
func (l *Ladybird) statusURL(pane string) string {
	out, err := rex.Run("capture", "-b", pane, "--trim")
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	last := lines[len(lines)-1]
	_, after, ok := strings.Cut(last, " — ")
	if !ok {
		return ""
	}
	f := strings.Fields(after)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}
