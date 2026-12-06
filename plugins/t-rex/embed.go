// Package trex holds the files t-rex ships inside its binary.
package trex

import "embed"

// Defaults is the default configuration, which doubles as its documentation.
//
//go:embed defaults.toml
var Defaults string

// Starter is the config.toml that setup writes: every setting commented out,
// so the defaults keep applying until one is changed.
//
//go:embed starter.toml
var Starter string

// Version is t-rex's version, released as t-rex-v<Version>.
//
//go:embed VERSION
var Version string

// Lua is the Rex plugin that `t-rex install` installs beside init.lua.
//
//go:embed lua/t-rex.lua
var Lua string

// Pi is the pi extension that `t-rex install` installs: t-rex's hook in pi's
// editor, and its own rewrite keys there.
//
//go:embed pi/t-rex.ts
var Pi string

// Modes holds the built-in modes, one Markdown file each.
//
//go:embed builtin/*.md
var Modes embed.FS

// Shell holds the shell hooks, which hand t-rex the exact line you are
// editing: t-rex.zsh, t-rex.bash and t-rex.fish.
//
//go:embed shell/*
var Shell embed.FS
