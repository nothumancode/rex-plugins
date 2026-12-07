// Package config reads rex-web's settings from
// $XDG_CONFIG_HOME/rex-web/config.json (~/.config/rex-web/config.json).
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
)

// Config holds every setting; the zero value of a field means its default.
type Config struct {
	// Where a new pane opens: right, left, below, above, tab or float.
	Where string `json:"where,omitempty"`
	// WhereUnset is set when the file doesn't say where: rex-web then
	// opens panes below on a phone.
	WhereUnset bool `json:"-"`
	// Size of a new pane, in percent of the space it splits.
	Size int `json:"size,omitempty"`
	// Reuse sends pages to the web view already open in the session, as a new
	// window of it, rather than opening another pane. Default true.
	Reuse *bool `json:"reuse,omitempty"`
	// Scale is device pixels per CSS pixel.
	Scale Scale `json:"scale,omitempty"`

	// KB is kb (KittyBrowser), which draws the pages.
	KB EngineConfig `json:"kb,omitempty"`
	// Chrome is the browser kb runs, which rex-web starts for it.
	Chrome ChromeConfig `json:"chrome,omitempty"`
	// Icon is the icon Rex shows for web panes, by the name a program
	// reports to it: "browser" (default: Rex's browser icon, a compass),
	// another program Rex has an icon for, or "none" (Rex's own choice, a
	// shell's).
	Icon string `json:"icon,omitempty"`
	// View is how kb's pages present themselves: "auto" (default: mobile
	// while an iPhone sizes the pane, desktop otherwise), "desktop" or
	// "mobile".
	View string `json:"view,omitempty"`
}

// IconName is the icon web panes report, or "" for none.
func (c Config) IconName() string {
	switch c.Icon {
	case "":
		return "browser"
	case "none":
		return ""
	}
	return c.Icon
}

// ViewMode is "auto", "desktop" or "mobile".
func (c Config) ViewMode() string {
	switch c.View {
	case "desktop", "mobile":
		return c.View
	}
	return "auto"
}

// ChromeConfig says how kb's browser is run.
type ChromeConfig struct {
	// Path is the browser; by default, the one kb would pick.
	Path string `json:"path,omitempty"`
	// Relay runs the browser through rex-web, so that closing a web pane
	// closes it cleanly, keeping recent sign-ins. Default true.
	Relay *bool `json:"relay,omitempty"`
	// ShareCookies shares cookies between the web views of this machine,
	// so a sign-in in one holds in the others. Default true.
	ShareCookies *bool `json:"share_cookies,omitempty"`
}

// RelayEnabled reports whether kb's browser runs through rex-web.
func (c ChromeConfig) RelayEnabled() bool { return c.Relay == nil || *c.Relay }

// ShareEnabled reports whether web views share cookies.
func (c ChromeConfig) ShareEnabled() bool { return c.ShareCookies == nil || *c.ShareCookies }

// Scale settings, most specific first: by client label (as rex client ls
// names it, such as "studio"), by client platform (macos, ios, windows,
// linux), then a default. Zero means work it out.
type Scale struct {
	Clients   map[string]float64 `json:"clients,omitempty"`
	Platforms map[string]float64 `json:"platforms,omitempty"`
	Default   float64            `json:"default,omitempty"`
}

// EngineConfig names kb's program and extra arguments.
type EngineConfig struct {
	Path string   `json:"path,omitempty"`
	Args []string `json:"args,omitempty"`
}

// Dir is rex-web's configuration directory.
func Dir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "rex-web")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "rex-web")
}

// Path is the configuration file.
func Path() string { return filepath.Join(Dir(), "config.json") }

// StateDir holds pages written from standard input and other state.
func StateDir() string {
	if x := os.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "rex-web")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "rex-web")
}

// DataDir holds what rex-web installs for itself, such as the kb that
// rex-web install builds.
func DataDir() string {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "rex-web")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "rex-web")
}

// CacheDir holds what rex-web install downloads and builds: KittyBrowser's
// source and its build files.
func CacheDir() string {
	if x := os.Getenv("XDG_CACHE_HOME"); x != "" {
		return filepath.Join(x, "rex-web")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "rex-web")
}

// BuiltKB is where rex-web install puts the kb it builds with rex-web's
// patches. rex-web prefers it to a kb on PATH.
func BuiltKB() string { return filepath.Join(DataDir(), "kb", "kb") }

// ChromiumLink is the link to the Chromium rex-web install gets through Nix
// on NixOS: a Nix store path, which the link keeps from Nix's garbage
// collector.
func ChromiumLink() string { return filepath.Join(DataDir(), "chromium") }

// FetchedChromium is that Chromium's program.
func FetchedChromium() string { return filepath.Join(ChromiumLink(), "bin", "chromium") }

// Load reads the configuration, applying the environment's override:
// REX_WEB_SCALE.
func Load() (Config, error) {
	var c Config
	b, err := os.ReadFile(Path())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	if err == nil {
		if err := json.Unmarshal(b, &c); err != nil {
			return c, errors.New(Path() + ": " + err.Error())
		}
	}
	if v := os.Getenv("REX_WEB_SCALE"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			c.Scale = Scale{Default: f}
		}
	}
	if c.Where == "" {
		c.Where, c.WhereUnset = "right", true
	}
	if c.Size == 0 {
		c.Size = 50
	}
	return c, nil
}

// ReuseEnabled reports the Reuse setting.
func (c Config) ReuseEnabled() bool { return c.Reuse == nil || *c.Reuse }
