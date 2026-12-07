package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rex-plugins/web/internal/config"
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

func TestInstallSkill(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "skills", "rex-web")
	if got := skillState(dir); got != "missing" {
		t.Fatalf("empty dir: %s, want missing", got)
	}
	// An earlier rex-web wrote only SKILL.md, and a reference since dropped;
	// the user keeps a note of their own beside it.
	os.MkdirAll(filepath.Join(dir, "references"), 0o755)
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(dir, "references", "gone.md"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644)
	if got := skillState(dir); got != "old" {
		t.Fatalf("old install: %s, want old", got)
	}

	if err := installSkill(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"SKILL.md", "references/browsing.md", "references/user-guide.md"} {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || len(b) < 500 {
			t.Errorf("%s: %d bytes, %v", name, len(b), err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "references", "gone.md")); err == nil {
		t.Error("a reference rex-web no longer ships was kept")
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Error("the user's own file was removed")
	}
	if _, err := os.Stat(filepath.Join(dir, "evals")); err == nil {
		t.Error("the skill's tests were installed")
	}
	if got := skillState(dir); got != "current" {
		t.Errorf("after install: %s, want current", got)
	}
	os.Remove(filepath.Join(dir, "references", "browsing.md"))
	if got := skillState(dir); got != "old" {
		t.Errorf("a reference missing: %s, want old", got)
	}
}

// The skill points agents at its reference files by path: each must exist.
func TestSkillReferencesExist(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "skill", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"references/browsing.md", "references/user-guide.md"} {
		if !strings.Contains(string(b), name) {
			t.Errorf("SKILL.md doesn't mention %s", name)
		}
		if _, err := os.Stat(filepath.Join("..", "..", "skill", filepath.FromSlash(name))); err != nil {
			t.Error(err)
		}
	}
}

func TestKBHasMenu(t *testing.T) {
	dir := t.TempDir()
	with, without := filepath.Join(dir, "with"), filepath.Join(dir, "without")
	os.WriteFile(with, []byte("\x7fELF...std::env::var(\"KB_MENU\")..."), 0o755)
	os.WriteFile(without, []byte("\x7fELF...KB_CHROME..."), 0o755)
	if !kbHasMenu(with) || kbHasMenu(without) || kbHasMenu(filepath.Join(dir, "missing")) {
		t.Fatal("kbHasMenu")
	}
}

func TestKBDoctorChecksRexWebsBrowser(t *testing.T) {
	t.Setenv("KB_CHROME", "")
	var cfg config.Config
	cfg.Chrome.Path = "/opt/chromium/chrome"
	if env := kbDoctor("kb", cfg).Env; len(env) == 0 || env[len(env)-1] != "KB_CHROME=/opt/chromium/chrome" {
		t.Errorf("kb doctor's environment ends %q, want KB_CHROME=/opt/chromium/chrome", env)
	}
	t.Setenv("KB_CHROME", "/usr/bin/chromium")
	if env := kbDoctor("kb", cfg).Env; env != nil {
		t.Errorf("KB_CHROME set: kb doctor's environment is %q, want this process's", env)
	}
}
