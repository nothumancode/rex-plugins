// Package web holds the files rex-web installs: the Rex actions and the
// agent skill.
package web

import _ "embed"

// Lua is the Rex configuration that adds the Web actions and key.
//
//go:embed lua/rex-web.lua
var Lua string

// Skill is the agent skill that teaches coding agents to show pages in Rex.
//
//go:embed skill/SKILL.md
var Skill string
