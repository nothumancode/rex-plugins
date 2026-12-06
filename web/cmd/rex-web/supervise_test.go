package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"rex-plugins/web/internal/browser"
	"rex-plugins/web/internal/config"
)

func TestKeepTabs(t *testing.T) {
	list := []tab{
		{1, "https://www.producthunt.com/", false},
		{2, "chrome-extension://aeblfdkhhhdcdjpifhhbdiojplfjncoa/app/app.html#/page/welcome", false},
		{3, "about:blank", false},
		{4, "https://example.com/", true},
	}
	got := keepTabs(list)
	want := &savedTabs{URLs: []string{"https://www.producthunt.com/", "https://example.com/"}, Shown: 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if got := keepTabs([]tab{{1, "about:blank", true}}); len(got.URLs) != 0 {
		t.Fatalf("an empty tab kept: %+v", got)
	}
}

func writeState(t *testing.T, path string, st browser.ViewState) {
	t.Helper()
	b, _ := json.Marshal(st)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWatchScaleWaitsForASteadyChange(t *testing.T) {
	defer func(a, g time.Duration) { rescaleAfter, rescaleGap = a, g }(rescaleAfter, rescaleGap)
	rescaleAfter, rescaleGap = 300*time.Millisecond, 0

	state := filepath.Join(t.TempDir(), "pane.json")
	started := time.Now()
	out := make(chan float64, 1)
	stop := make(chan struct{})
	defer close(stop)

	// A state from before this kb started (its predecessor's) is ignored.
	writeState(t, state, browser.ViewState{Scale: 3, At: started.Add(-time.Second)})
	go watchScale(state, 1, started, out, stop)
	select {
	case s := <-out:
		t.Fatalf("restarted at %v on an old state", s)
	case <-time.After(600 * time.Millisecond):
	}
	// The iPhone takes the pane: once it has kept it, kb starts again at 3.
	writeState(t, state, browser.ViewState{Scale: 3, At: time.Now()})
	select {
	case s := <-out:
		if s != 3 {
			t.Fatalf("scale %v", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no restart for the iPhone")
	}
}

func TestWatchScaleLeavesTheSameScale(t *testing.T) {
	defer func(a, g time.Duration) { rescaleAfter, rescaleGap = a, g }(rescaleAfter, rescaleGap)
	rescaleAfter, rescaleGap = 100*time.Millisecond, 0
	state := filepath.Join(t.TempDir(), "pane.json")
	started := time.Now()
	writeState(t, state, browser.ViewState{Scale: 2.001, At: time.Now()})
	out := make(chan float64, 1)
	stop := make(chan struct{})
	go watchScale(state, 2, started, out, stop)
	select {
	case s := <-out:
		t.Fatalf("restarted at %v for the scale it has", s)
	case <-time.After(500 * time.Millisecond):
	}
	close(stop)
}

func TestOpenReuseAndWhere(t *testing.T) {
	cfg := config.Config{Where: "right", WhereUnset: true, Size: 50}
	o, _, err := parseOpen("open", []string{"--anchor", "block:a", "--reuse", "focused", "--client", "client:x", "--", "example.com"}, cfg)
	if err != nil || o.reuse != reuseFocused || o.client != "client:x" || o.whereGiven || o.where != "right" {
		t.Fatalf("%+v %v", o, err)
	}
	o, _, err = parseOpen("open", []string{"--where", "right", "example.com"}, cfg)
	if err != nil || !o.whereGiven || o.reuse != reuseSession {
		t.Fatalf("%+v %v", o, err)
	}
	if _, _, err := parseOpen("open", []string{"--reuse", "always"}, cfg); err == nil {
		t.Fatal("--reuse always accepted")
	}
}
