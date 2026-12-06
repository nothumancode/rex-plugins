package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKBPatchesEmbedded(t *testing.T) {
	names, data := kbPatches()
	if len(names) == 0 || names[0] != "kb-patches/menu-items.patch" {
		t.Fatalf("patches: %v", names)
	}
	if !strings.Contains(string(data[0]), "KB_MENU") {
		t.Error("menu-items.patch doesn't mention KB_MENU")
	}
	if s := kbStamp(); !strings.HasPrefix(s, kbCommit[:12]+" ") || s != kbStamp() {
		t.Errorf("stamp %q", s)
	}
}

func TestKBCurrent(t *testing.T) {
	dir := t.TempDir()
	kb := filepath.Join(dir, "kb")
	if kbCurrent(kb) {
		t.Fatal("current with no kb")
	}
	os.WriteFile(kb, []byte("#!/bin/sh\n"), 0o755)
	if kbCurrent(kb) {
		t.Fatal("current with no stamp")
	}
	os.WriteFile(kb+".stamp", []byte("0123456789ab deadbeef\n"), 0o644)
	if kbCurrent(kb) {
		t.Fatal("current with another stamp")
	}
	os.WriteFile(kb+".stamp", []byte(kbStamp()+"\n"), 0o644)
	if !kbCurrent(kb) {
		t.Fatal("not current with its stamp")
	}
}

func TestParseFacts(t *testing.T) {
	f := parseFacts("Last login: Sat\nos=Linux\narch=x86_64\nnixos=1\nstamp=3e850d440df7 0011\nnot a fact\na b=c\n")
	if f["os"] != "Linux" || f["arch"] != "x86_64" || f["nixos"] != "1" || f["stamp"] != "3e850d440df7 0011" || len(f) != 4 {
		t.Fatalf("%v", f)
	}
}

func TestExitLine(t *testing.T) {
	screen := "building…\nREX-WEB-EXIT-0 in the middle\nok\nREX-WEB-EXIT-3\n"
	m := exitLine.FindAllStringSubmatch(screen, -1)
	if len(m) != 1 || m[0][1] != "3" {
		t.Fatalf("%v", m)
	}
}

func TestSourceDir(t *testing.T) {
	wd, _ := os.Getwd() // plugins/web/cmd/rex-web
	want, _ := filepath.Abs(filepath.Join(wd, "..", ".."))
	if got := sourceDir(); got != want {
		t.Fatalf("from %s: %s, want %s", wd, got, want)
	}
	t.Chdir(filepath.Dir(want)) // plugins/: web/ below it
	if got := sourceDir(); got != want {
		t.Fatalf("from plugins/: %s", got)
	}
	t.Chdir(filepath.Dir(filepath.Dir(want))) // the repository's root: plugins/web/ below it
	if got := sourceDir(); got != want {
		t.Fatalf("from the root: %s", got)
	}
	t.Chdir(t.TempDir())
	if got := sourceDir(); got != "" {
		t.Fatalf("elsewhere: %s", got)
	}
}

func TestInstallArgs(t *testing.T) {
	if code := runInstall([]string{"--help"}); code != 0 {
		t.Errorf("--help: %d", code)
	}
	if code := runInstall([]string{"--bogus"}); code != 2 {
		t.Errorf("--bogus: %d", code)
	}
	if code := runInstall([]string{"a", "b"}); code != 2 {
		t.Errorf("two hosts: %d", code)
	}
}
