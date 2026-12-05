package engine

import (
	"reflect"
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
	lb := &Ladybird{}
	got = lb.ViewArgv("/bin/ladybird", "https://a.b", 1)
	want = []string{"/bin/ladybird", "--headless=terminal", "--device-pixel-ratio", "1", "https://a.b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ladybird argv %v, want %v", got, want)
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
