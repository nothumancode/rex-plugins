package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rex-plugins/web/internal/browser"
)

// labels lists what the menu says, "-" for a rule.
func labels(items []any) []string {
	var out []string
	for _, item := range items {
		switch it := item.(type) {
		case string:
			out = append(out, it)
		case menuItem:
			out = append(out, it.Label)
		}
	}
	return out
}

func TestMenuItems(t *testing.T) {
	base := "New tab,-,Copy page as Markdown,Copy page as HTML,Copy page as image"
	for _, c := range []struct {
		st   *browser.ViewState
		want string
	}{
		{nil, base},
		{&browser.ViewState{Mode: browser.ViewAuto}, base + ",-,Mobile view"},
		{&browser.ViewState{Mode: browser.ViewAuto, Mobile: true}, base + ",-,Desktop view"},
		{&browser.ViewState{Mode: browser.ViewMobile, Mobile: true}, base + ",-,Desktop view,Automatic view"},
		{&browser.ViewState{Mode: browser.ViewDesktop}, base + ",-,Mobile view,Automatic view"},
	} {
		if got := strings.Join(labels(menuItems("/bin/rex-web", "block:x", c.st)), ","); got != c.want {
			t.Errorf("%+v:\n got %s\nwant %s", c.st, got, c.want)
		}
	}
	// Each runs rex-web on the pane, saying what it did in a few words.
	items := menuItems("/bin/rex-web", "block:x", &browser.ViewState{Mode: browser.ViewAuto})
	want := map[string]string{
		"New tab":               "/bin/rex-web tab new -b block:x --note",
		"Copy page as Markdown": "/bin/rex-web copy --md -b block:x --note",
		"Copy page as image":    "/bin/rex-web copy --png -b block:x --note",
		"Mobile view":           "/bin/rex-web mode mobile -b block:x --note",
	}
	for _, item := range items {
		if it, ok := item.(menuItem); ok && want[it.Label] != "" {
			if got := strings.Join(it.Run, " "); got != want[it.Label] {
				t.Errorf("%s runs %q, want %q", it.Label, got, want[it.Label])
			}
		}
	}
	// Every command parses as its subcommand takes it.
	for _, item := range items {
		if it, ok := item.(menuItem); ok {
			if _, _, err := parsePageFlags(it.Run[1], it.Run[2:]); err != nil {
				t.Errorf("%s: %v", it.Label, err)
			}
		}
	}
}

func TestKeepMenuFollowsTheView(t *testing.T) {
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "views", "block-x.json")
	path := menuFile(stateFile)
	if path != filepath.Join(dir, "views", "block-x.menu.json") {
		t.Fatalf("menu file %s", path)
	}
	stop, done := make(chan struct{}), make(chan struct{})
	go keepMenu(path, stateFile, "/bin/rex-web", "block:x", stop, done)
	read := func(want string) {
		t.Helper()
		var got string
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			b, _ := os.ReadFile(path)
			if strings.Contains(string(b), want) {
				return
			}
			got = string(b)
		}
		t.Fatalf("menu never said %q: %s", want, got)
	}
	read("Copy page as image")
	b, _ := json.Marshal(browser.ViewState{Mode: browser.ViewMobile, Mobile: true})
	if err := os.WriteFile(stateFile, b, 0o600); err != nil {
		t.Fatal(err)
	}
	read("Automatic view")
	close(stop)
	<-done
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the menu outlived the pane")
	}
}
