package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddIncludeKeepsConfigAndRunsOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	dir := filepath.Join(home, "dotfiles", "rex")
	os.MkdirAll(dir, 0o755)
	mine := "rex.bind(\"cmd+k\", \"clear\") -- mine, no newline"
	init := filepath.Join(dir, "init.lua")
	os.WriteFile(init, []byte(mine), 0o644)
	// init.lua reached through a link, as dotfile managers do.
	link := filepath.Join(home, "rex")
	os.Symlink(dir, link)

	for i := 0; i < 2; i++ {
		if err := addInclude(filepath.Join(link, "init.lua"), ""); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(init)
	text := string(b)
	if !strings.HasPrefix(text, mine+"\n\n") || strings.Count(text, includeBegin) != 1 || !strings.HasSuffix(text, includeEnd+"\n") {
		t.Errorf("init.lua:\n%s", text)
	}
	if st, err := os.Lstat(filepath.Join(link, "init.lua")); err != nil || st.Mode()&os.ModeSymlink != 0 {
		t.Errorf("init.lua should still be the file in the linked directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "rex-web.lua")); err != nil {
		t.Error("rex-web.lua wasn't written beside init.lua")
	}
	backups, _ := filepath.Glob(filepath.Join(home, "state", "rex-web", "init.lua.before-rex-web-*"))
	if len(backups) != 1 {
		t.Fatalf("want one backup, got %v", backups)
	}
	if b, _ := os.ReadFile(backups[0]); string(b) != mine {
		t.Errorf("backup %q", b)
	}
	// Nothing was left beside init.lua, which may be in a repository.
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("files beside init.lua: %v", entries)
	}
}
