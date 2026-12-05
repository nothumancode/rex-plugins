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
	// Engine draws the pages: "kb" (KittyBrowser, headless Chrome) or
	// "ladybird" (Ladybird's --headless=terminal mode).
	Engine string `json:"engine,omitempty"`
	// Where a new pane opens: right, left, below, above, tab or float.
	Where string `json:"where,omitempty"`
	// Size of a new pane, in percent of the space it splits.
	Size int `json:"size,omitempty"`
	// Reuse sends pages to the web view already open in the session, as a new
	// window of it, rather than opening another pane. Default true.
	Reuse *bool `json:"reuse,omitempty"`
	// Scale is device pixels per CSS pixel.
	Scale Scale `json:"scale,omitempty"`

	KB       EngineConfig `json:"kb,omitempty"`
	Ladybird EngineConfig `json:"ladybird,omitempty"`
	// Chrome is the browser kb runs, which rex-web starts for it.
	Chrome ChromeConfig `json:"chrome,omitempty"`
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

// EngineConfig names an engine's program and extra arguments.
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

// Load reads the configuration, applying environment overrides:
// REX_WEB_ENGINE and REX_WEB_SCALE.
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
	if v := os.Getenv("REX_WEB_ENGINE"); v != "" {
		c.Engine = v
	}
	if v := os.Getenv("REX_WEB_SCALE"); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
			c.Scale = Scale{Default: f}
		}
	}
	if c.Engine == "" {
		c.Engine = "kb"
	}
	if c.Where == "" {
		c.Where = "right"
	}
	if c.Size == 0 {
		c.Size = 50
	}
	return c, nil
}

// ReuseEnabled reports the Reuse setting.
func (c Config) ReuseEnabled() bool { return c.Reuse == nil || *c.Reuse }
