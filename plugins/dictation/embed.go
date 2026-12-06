// Package dictation holds the files rex-dictate ships inside its binary.
package dictation

import (
	_ "embed"

	"rex-plugins/t-rex/config"
)

// Defaults are rex-dictate's own settings, laid over t-rex's defaults in
// the config file the two share. They double as their documentation.
//
//go:embed defaults.toml
var Defaults string

// Version is rex-dictate's version, released as rex-dictate-v<Version>.
//
//go:embed VERSION
var Version string

// Lua is the Rex plugin that `rex-dictate install` installs beside init.lua.
//
//go:embed lua/rex-dictate.lua
var Lua string

// LocalServer is the local transcription server run by `uv run`.
//
//go:embed local/server.py
var LocalServer string

// Lay rex-dictate's defaults over t-rex's for every program that imports
// this package.
func init() { config.AddDefaults(Defaults) }
