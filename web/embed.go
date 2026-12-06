// Package web holds the files rex-web installs: the Rex actions, the agent
// skill, and its patches to kb.
package web

import "embed"

// Lua is the Rex configuration that adds the Web actions and key.
//
//go:embed lua/rex-web.lua
var Lua string

// Skill is the agent skill: how coding agents show pages in Rex, browse
// with the web view themselves, and explain it to the user. Its files are
// under "skill/": SKILL.md and references/*.md. The skill's tests
// (skill/evals) stay out.
//
//go:embed skill/SKILL.md skill/references/*.md
var Skill embed.FS

// KBPatches are rex-web's changes to kb (KittyBrowser), which rex-web install
// applies when it builds kb, until KittyBrowser has them.
//
//go:embed kb-patches/*.patch
var KBPatches embed.FS

// Version is rex-web's version. A release is tagged rex-web-v<Version>, and
// rex-web install takes kb, and rex-web for other kinds of machines, from it.
//
//go:embed VERSION
var Version string

// SkillDir is Skill's top directory.
const SkillDir = "skill"
