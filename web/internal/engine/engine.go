// Package engine runs and drives the browsers that draw pages in a pane.
package engine

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"rex-plugins/web/internal/config"
)

// Instance is one web view running in a pane.
type Instance struct {
	Engine string `json:"engine"`
	ID     string `json:"id"`   // kb's id (1-f9dc); the pane for Ladybird
	Pane   string `json:"pane"` // the Rex block it is drawn in
	URL    string `json:"url"`
}

// Engine is a browser that can draw in a terminal pane.
type Engine interface {
	Name() string
	// Find returns the program, or an error saying how to install it.
	Find() (string, error)
	// ViewArgv is the command that shows url (which may be empty) in the
	// current terminal at the given scale.
	ViewArgv(program, url string, scale float64) []string
	// List returns the running instances on this machine that are drawn in
	// panes, given the panes of interest (nil for all known).
	List(panes map[string]bool) ([]Instance, error)
	// Open shows url in inst, in a new window of it when the engine has
	// windows and newWindow is set.
	Open(inst Instance, url string, newWindow bool) error
	// Reload reloads inst's page.
	Reload(inst Instance) error
	// CurrentURL returns the address inst shows.
	CurrentURL(inst Instance) (string, error)
}

// New returns the engine with the given name.
func New(name string, cfg config.Config) (Engine, error) {
	switch name {
	case "kb", "kittybrowser", "chrome", "":
		return &KB{cfg: cfg.KB}, nil
	case "ladybird":
		return &Ladybird{cfg: cfg.Ladybird}, nil
	}
	return nil, fmt.Errorf("unknown engine %q: use kb or ladybird", name)
}

// All returns every engine.
func All(cfg config.Config) []Engine {
	return []Engine{&KB{cfg: cfg.KB}, &Ladybird{cfg: cfg.Ladybird}}
}

// lookPath finds a program on PATH or in the usual install directories,
// which a non-login shell's PATH may lack.
func lookPath(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	home, _ := os.UserHomeDir()
	dirs := []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".cargo", "bin"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
		filepath.Join(home, ".nix-profile", "bin"),
		"/etc/profiles/per-user/" + os.Getenv("USER") + "/bin",
		"/run/current-system/sw/bin",
	}
	for _, d := range dirs {
		for _, n := range names {
			p := filepath.Join(d, n)
			if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
				return p
			}
		}
	}
	return ""
}

func output(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil {
		if s == "" {
			s = err.Error()
		}
		return s, fmt.Errorf("%s %s: %s", filepath.Base(name), strings.Join(args, " "), s)
	}
	return s, nil
}

func formatScale(s float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", s), "0"), ".")
}
