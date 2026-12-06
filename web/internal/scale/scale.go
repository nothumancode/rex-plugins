// Package scale works out how many device pixels a CSS pixel should take in
// a pane, since a terminal reports pixel sizes but not the screen's density.
package scale

import (
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/rex"
)

// Viewer is what is known about who looks at a pane.
type Viewer struct {
	Label      string // the client's label, such as "studio"
	Platform   string // macos, ios, windows, linux
	Local      bool   // the client runs on this machine
	CellHeight int    // pixels
}

// Find describes the client that sizes the pane. It waits up to wait for a
// new pane to be laid out and claimed by a client.
func Find(block string, wait time.Duration) Viewer {
	var v Viewer
	deadline := time.Now().Add(wait)
	var size rex.Size
	for {
		s, err := rex.BlockSize(block)
		if err == nil {
			size = s
			if s.Owner != "" && s.CellHeight > 0 {
				break
			}
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	v.CellHeight = size.CellHeight
	if size.Owner == "" {
		return v
	}
	clients, err := rex.Clients(block)
	if err != nil {
		return v
	}
	for _, c := range clients {
		if c.ClientID != size.Owner {
			continue
		}
		if c.Info != nil {
			v.Label, v.Platform = c.Info.Label, c.Info.Platform
		}
		v.Local = c.Principal.Transport == "unix" || c.Principal.Transport == "pipe"
	}
	return v
}

// Choose picks the scale for a viewer: the configuration first (by label,
// then platform, then its default), then what the viewer's screen is known to
// be, then a guess from the cell height.
func Choose(cfg config.Scale, v Viewer) (float64, string) {
	if s, ok := cfg.Clients[v.Label]; ok && s > 0 {
		return s, fmt.Sprintf("configured for client %q", v.Label)
	}
	if s, ok := cfg.Platforms[v.Platform]; ok && s > 0 {
		return s, fmt.Sprintf("configured for %s clients", v.Platform)
	}
	if cfg.Default > 0 {
		return cfg.Default, "configured default"
	}
	if v.Platform == "macos" && v.Local && runtime.GOOS == "darwin" {
		if s, err := macBackingScale(); err == nil {
			return s, "this Mac's screen"
		}
	}
	if v.Platform == "ios" {
		// iPhones are 3x and iPads 2x, and Rex doesn't say which it is. A
		// terminal line is 16 to 22 points: 48 pixels or more at 3x, under
		// that at 2x.
		if v.CellHeight >= 48 {
			return 3, fmt.Sprintf("cells %dpx high: an iPhone's 3x screen", v.CellHeight)
		}
		if v.CellHeight > 0 {
			return 2, fmt.Sprintf("cells %dpx high: an iPad's 2x screen", v.CellHeight)
		}
		return 3, "an iPhone's 3x screen (cells not known)"
	}
	// Cells of a common 11-15pt font are 14 to 24 pixels high on a 1x screen
	// and twice that on a 2x one.
	if v.CellHeight >= 32 {
		return 2, fmt.Sprintf("cells %dpx high suggest a 2x screen", v.CellHeight)
	}
	if v.CellHeight > 0 {
		return 1, fmt.Sprintf("cells %dpx high suggest a 1x screen", v.CellHeight)
	}
	return 1, "nothing known about the screen"
}

var macScale struct {
	sync.Mutex
	value float64
	at    time.Time
}

// macBackingScale asks AppKit for the main screen's backing scale factor,
// at most once a minute.
func macBackingScale() (float64, error) {
	macScale.Lock()
	defer macScale.Unlock()
	if macScale.value > 0 && time.Since(macScale.at) < time.Minute {
		return macScale.value, nil
	}
	s, err := askMacBackingScale()
	if err == nil {
		macScale.value, macScale.at = s, time.Now()
	}
	return s, err
}

func askMacBackingScale() (float64, error) {
	out, err := exec.Command("osascript", "-l", "JavaScript", "-e",
		`ObjC.import("AppKit"); $.NSScreen.mainScreen.backingScaleFactor`).Output()
	if err != nil {
		return 0, err
	}
	s, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || s <= 0 {
		return 0, fmt.Errorf("unexpected backing scale %q", out)
	}
	return s, nil
}
