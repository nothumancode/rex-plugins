package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCutBlock(t *testing.T) {
	block := includeBlock()
	for _, before := range []string{"", "rex.a = 1\n", "rex.a = 1", "rex.a = 1\n\n\n"} {
		// As addInclude writes it.
		text := before
		if text != "" {
			if text[len(text)-1] != '\n' {
				text += "\n"
			}
			text += "\n"
		}
		got, ok := cutBlock(text+block, includeBegin, includeEnd)
		want := before
		if want != "" && want[len(want)-1] != '\n' {
			want += "\n"
		}
		if !ok || got != want {
			t.Errorf("after %q: got %q, %v; want %q", before, got, ok, want)
		}
	}
	if _, ok := cutBlock("rex.a = 1\n", includeBegin, includeEnd); ok {
		t.Error("found a block in a file without one")
	}
	// Lines the user added after the block stay.
	got, _ := cutBlock("a\n\n"+block+"b\n", includeBegin, includeEnd)
	if got != "a\nb\n" {
		t.Errorf("lines after: got %q", got)
	}
}

// TestUninstallUndoesSetup: setup, then uninstall, leaves the user's files
// as they were and theirs alone.
func TestUninstallUndoesSetup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, v := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "REX_CONFIG", "REX_BLOCK"} {
		t.Setenv(v, "")
	}
	initPath := filepath.Join(home, ".config", "rex", "init.lua")
	userLua := "rex.keymap = 'mine'\n"
	if err := writeFile(initPath, userLua, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(home, ".claude", "skills", "rex-web", "notes.md")
	if code := runSetup(nil); code != 0 {
		t.Fatalf("setup: %d", code)
	}
	if err := writeFile(mine, "mine", 0o644); err != nil {
		t.Fatal(err)
	}
	built := filepath.Join(home, ".local", "share", "rex-web", "kb", "kb")
	if err := writeFile(built, "#!/bin/sh\n", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(home, ".cache", "rex-web", "KittyBrowser-patched", "Cargo.toml"), "", 0o644); err != nil {
		t.Fatal(err)
	}
	if code := runUninstall([]string{"--dry-run"}); code != 0 {
		t.Fatalf("dry run: %d", code)
	}
	if _, err := os.Stat(built); err != nil {
		t.Fatal("the dry run removed something")
	}
	if code := runUninstall(nil); code != 0 {
		t.Fatalf("uninstall: %d", code)
	}
	if b, _ := os.ReadFile(initPath); string(b) != userLua {
		t.Errorf("init.lua: %q", b)
	}
	for _, gone := range []string{
		filepath.Join(home, ".config", "rex", "rex-web.lua"),
		filepath.Join(home, ".claude", "skills", "rex-web", "SKILL.md"),
		filepath.Join(home, ".codex", "skills", "rex-web"),
		filepath.Join(home, ".local", "share", "rex-web"),
		filepath.Join(home, ".cache", "rex-web"),
	} {
		if _, err := os.Lstat(gone); err == nil {
			t.Errorf("%s is still there", gone)
		}
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("removed the user's file from the skill directory")
	}
	// The state (init.lua's copy) stays without --all, and goes with it.
	state := filepath.Join(home, ".local", "state", "rex-web")
	if _, err := os.Stat(state); err != nil {
		t.Error("removed the state without --all")
	}
	if code := runUninstall([]string{"--all"}); code != 0 {
		t.Fatalf("uninstall --all: %d", code)
	}
	if _, err := os.Stat(state); err == nil {
		t.Error("--all kept the state")
	}
}
