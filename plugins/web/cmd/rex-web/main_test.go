package main

import (
	"reflect"
	"runtime"
	"strings"
	"testing"

	"rex-plugins/web/internal/config"
)

func TestInterleave(t *testing.T) {
	got := interleave([]string{"page.html", "--focus", "--where", "tab", "--size=40"})
	want := []string{"--focus", "--where", "tab", "--size=40", "page.html"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// "-" is stdin, not a flag; after "--" everything is a target.
	got = interleave([]string{"-", "--json", "--", "--not-a-flag"})
	want = []string{"--json", "-", "--not-a-flag"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestParseOpen(t *testing.T) {
	cfg := config.Config{Where: "right", Size: 50}
	o, rest, err := parseOpen("open", []string{"rust", "traits", "--new", "--where", "below"}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !o.newPane || o.where != "below" || o.size != 50 || o.focus {
		t.Errorf("options %+v", o)
	}
	if !reflect.DeepEqual(rest, []string{"rust", "traits"}) {
		t.Errorf("rest %v", rest)
	}
	if _, _, err := parseOpen("open", []string{"--where", "sideways", "x"}, cfg); err == nil {
		t.Error("a bad --where should fail")
	}
	// --engine kb, which scripts passed when there was a choice, still parses;
	// another browser is refused.
	if _, _, err := parseOpen("open", []string{"--engine", "kb", "x"}, cfg); err != nil {
		t.Errorf("--engine kb: %v", err)
	}
	if _, _, err := parseOpen("open", []string{"--engine", "ladybird", "x"}, cfg); err == nil {
		t.Error("--engine ladybird should fail")
	}
}

func TestSameURL(t *testing.T) {
	if !sameURL("file:///a/b.html#top", "file:///a/b.html") || sameURL("file:///a/b.html", "file:///a/c.html") {
		t.Error("sameURL")
	}
}

func TestRoute(t *testing.T) {
	cases := []struct {
		argv0 string
		args  []string
		cmd   string
		rest  []string
	}{
		{"/x/rex-web", []string{"example.com"}, "open", []string{"example.com"}},
		{"/x/rex-web", []string{"view", "--", "u"}, "view", []string{"--", "u"}},
		{"/x/rex-web-browser", []string{"https://a.b"}, "browser", []string{"https://a.b"}},
		// A pane started through the link runs the subcommand, not the
		// browser handler: otherwise each pane would open more panes.
		{"/x/rex-web-browser", []string{"view", "--engine", "kb", "--", "https://a.b"}, "view", []string{"--engine", "kb", "--", "https://a.b"}},
		{"/x/rex-web-browser", []string{"watch", "--pane", "p", "f"}, "watch", []string{"--pane", "p", "f"}},
	}
	for _, c := range cases {
		cmd, rest := route(c.argv0, c.args)
		if cmd != c.cmd || !reflect.DeepEqual(rest, c.rest) {
			t.Errorf("route(%q, %v) = %q %v, want %q %v", c.argv0, c.args, cmd, rest, c.cmd, c.rest)
		}
	}
}

func TestPaneBrowserError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("KB_CHROME", "")
	var none config.Config
	if err := paneBrowserError(false, none); err != nil {
		t.Errorf("not a Rex for Windows pane: %v, want nil (the pane runs with the server's PATH)", err)
	}
	set := none
	set.Chrome.Path = "/opt/chromium/chrome"
	if err := paneBrowserError(true, set); err != nil {
		t.Errorf("browser set in config: %v, want nil", err)
	}
	t.Setenv("KB_CHROME", "/opt/chromium/chrome")
	if err := paneBrowserError(true, none); err != nil {
		t.Errorf("KB_CHROME set: %v, want nil", err)
	}
	t.Setenv("KB_CHROME", "")
	if runtime.GOOS == "darwin" {
		t.Skip("FindChrome also looks in /Applications")
	}
	err := paneBrowserError(true, none)
	if err == nil || !strings.Contains(err.Error(), "no Chrome") {
		t.Errorf("no browser: %v, want FindChrome's error", err)
	}
}
