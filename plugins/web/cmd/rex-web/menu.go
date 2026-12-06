package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rex-plugins/web/internal/browser"
)

// rex-web's items in kb's ⋮ menu. kb reads them from the file KB_MENU names,
// each time the menu opens (a kb without that feature ignores it): a JSON
// array of {"label", "keys", "run"}, with "-" between groups. Each item runs
// rex-web on the pane, as the palette's Web: entries do, with --note so that
// kb's bar can say in a few words what was done.

type menuItem struct {
	Label string   `json:"label"`
	Keys  string   `json:"keys,omitempty"`
	Run   []string `json:"run"`
}

// menuFile is where a pane's items are kept, beside its view's files.
func menuFile(stateFile string) string {
	return strings.TrimSuffix(stateFile, ".json") + ".menu.json"
}

// menuItems are the items for the web view in pane, run by the rex-web at
// self. st is its view now: nil without rex-web's relay, which alone can
// switch it.
func menuItems(self, pane string, st *browser.ViewState) []any {
	run := func(args ...string) []string {
		return append(append([]string{self}, args...), "-b", pane, "--note")
	}
	items := []any{
		// Rex passes Ctrl+T to rex-web's binding (rex-web.lua), not to kb.
		menuItem{Label: "New tab", Keys: "Ctrl+T", Run: run("tab", "new")},
		"-",
		menuItem{Label: "Copy page as Markdown", Run: run("copy", "--md")},
		menuItem{Label: "Copy page as HTML", Run: run("copy", "--html")},
		menuItem{Label: "Copy page as image", Run: run("copy", "--png")},
	}
	if st == nil {
		return items
	}
	items = append(items, "-")
	if st.Mobile {
		items = append(items, menuItem{Label: "Desktop view", Run: run("mode", browser.ViewDesktop)})
	} else {
		items = append(items, menuItem{Label: "Mobile view", Run: run("mode", browser.ViewMobile)})
	}
	if st.Mode != browser.ViewAuto {
		items = append(items, menuItem{Label: "Automatic view", Run: run("mode", browser.ViewAuto)})
	}
	return items
}

// keepMenu writes the pane's menu to path, and again whenever its view
// changes (the relay's state, stateFile), until stop is closed; then it
// removes the file and closes done.
func keepMenu(path, stateFile, self, pane string, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	defer os.Remove(path)
	last := ""
	write := func() {
		var st *browser.ViewState
		if s, err := readViewState(stateFile); err == nil {
			st = &s
		}
		b, err := json.Marshal(menuItems(self, pane, st))
		if err != nil || string(b) == last {
			return
		}
		if writeAtomic(path, b) == nil {
			last = string(b)
		}
	}
	write()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			write()
		}
	}
}

func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
