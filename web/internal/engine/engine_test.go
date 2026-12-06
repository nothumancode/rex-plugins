package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rex-plugins/web/internal/config"
)

func TestParseList(t *testing.T) {
	out := "1\thttps://news.ycombinator.com/\tblock:aaa\t1-f9dc\n" +
		"2\thttps://example.com/\t-\t2-0b1c\n" + // headless
		"3\tfile:///tmp/x.html\tblock:bbb\t3-77aa\n" +
		"garbage line\n"
	all := parseList(out, nil)
	if len(all) != 2 || all[0].ID != "1-f9dc" || all[1].Pane != "block:bbb" {
		t.Fatalf("all: %+v", all)
	}
	some := parseList(out, map[string]bool{"block:bbb": true})
	if len(some) != 1 || some[0].ID != "3-77aa" || some[0].URL != "file:///tmp/x.html" {
		t.Fatalf("filtered: %+v", some)
	}
}

func TestViewArgv(t *testing.T) {
	kb := &KB{cfg: config.EngineConfig{Args: []string{"--dark"}}}
	got := kb.ViewArgv("/bin/kb", "https://a.b", 1.5)
	want := []string{"/bin/kb", "--scale", "1.5", "--dark", "https://a.b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("kb argv %v, want %v", got, want)
	}
	if got := kb.ViewArgv("/bin/kb", "", 2); !reflect.DeepEqual(got, []string{"/bin/kb", "--scale", "2", "--dark"}) {
		t.Errorf("kb argv without url: %v", got)
	}
}

func TestCheckName(t *testing.T) {
	for _, name := range []string{"kb", "kittybrowser", "chrome", ""} {
		if CheckName(name) != nil {
			t.Errorf("%q refused", name)
		}
	}
	if err := CheckName("ladybird"); err == nil || !strings.Contains(err.Error(), "kb only") {
		t.Errorf("ladybird: %v", err)
	}
}

func TestNumber(t *testing.T) {
	if Number("12-ab") != 12 || Number("work") != 0 {
		t.Error("Number")
	}
}

func TestWindowWith(t *testing.T) {
	list := "1. https://example.com/\n" +
		"2. file:///tmp/my%20report.html (shown)\n" +
		"kb ctl window N shows one; back on a popup's first page closes it\n"
	cases := map[string]int{
		"https://example.com":            1,
		"https://EXAMPLE.com/#top":       1,
		"file:///tmp/my%20report.html":   2,
		"https://example.com/other":      0,
		"file:///tmp/my%20report.html?x": 0,
	}
	for url, want := range cases {
		if got := windowWith(list, url); got != want {
			t.Errorf("windowWith(%q) = %d, want %d", url, got, want)
		}
	}
}

// TestFindOrder: a kb named in the settings, then the one rex-web install built,
// then one on PATH.
func TestFindOrder(t *testing.T) {
	data, bin := t.TempDir(), t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir()) // no ~/.local/bin kb
	write := func(p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	find := func(cfg config.EngineConfig) string {
		p, err := (&KB{cfg: cfg}).Find()
		if err != nil {
			return ""
		}
		return p
	}
	if p := find(config.EngineConfig{}); p != "" && !strings.HasPrefix(p, "/opt/") && !strings.HasPrefix(p, "/usr/") && !strings.HasPrefix(p, "/run/") && !strings.HasPrefix(p, "/etc/") {
		t.Fatalf("found %s with nothing installed", p)
	}
	onPath := filepath.Join(bin, "kb")
	write(onPath)
	if p := find(config.EngineConfig{}); p != onPath {
		t.Fatalf("PATH: got %s", p)
	}
	built := filepath.Join(data, "rex-web", "kb", "kb")
	write(built)
	if p := find(config.EngineConfig{}); p != built {
		t.Fatalf("built kb: got %s, want %s", p, built)
	}
	if p := find(config.EngineConfig{Path: "/x/kb"}); p != "/x/kb" {
		t.Fatalf("settings: got %s", p)
	}
	// The kb built with rex-web (Nix) comes before the one installed.
	bundled := filepath.Join(t.TempDir(), "bin", "kb")
	write(bundled)
	BundledKB = bundled
	p := find(config.EngineConfig{})
	BundledKB = ""
	if p != bundled {
		t.Fatalf("bundled kb: got %s, want %s", p, bundled)
	}
	// Not executable: skipped.
	if err := os.Chmod(built, 0o644); err != nil {
		t.Fatal(err)
	}
	if p := find(config.EngineConfig{}); p != onPath {
		t.Fatalf("non-executable built kb: got %s", p)
	}
	// Settings naming the built kb, which is gone: the one on PATH.
	if err := os.Remove(built); err != nil {
		t.Fatal(err)
	}
	if p := find(config.EngineConfig{Path: built}); p != onPath {
		t.Fatalf("settings naming a removed built kb: got %s", p)
	}
}
