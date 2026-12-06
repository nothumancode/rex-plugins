// Package engine runs and drives kb (KittyBrowser), the browser that draws
// pages in a pane: headless Chrome, shown with the kitty graphics protocol.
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
	ID     string `json:"id"`   // kb's id (1-f9dc)
	Pane   string `json:"pane"` // the Rex block it is drawn in
	URL    string `json:"url"`
}

// New returns kb, as the settings have it.
func New(cfg config.Config) *KB {
	return &KB{cfg: cfg.KB}
}

// CheckName accepts what --engine took when rex-web had a choice of browsers,
// for panes and scripts that still pass it: kb, by any of its names.
func CheckName(name string) error {
	switch name {
	case "kb", "kittybrowser", "chrome", "":
		return nil
	}
	return fmt.Errorf("rex-web runs kb only: %q isn't available (Ladybird was removed)", name)
}

// LookPath finds a program on PATH or in the usual install directories.
func LookPath(names ...string) string { return lookPath(names...) }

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
			if p := filepath.Join(d, n); isProgram(p) {
				return p
			}
		}
	}
	return ""
}

// isProgram reports whether p is an executable file.
func isProgram(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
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
