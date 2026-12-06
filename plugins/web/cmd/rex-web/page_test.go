package main

import (
	"reflect"
	"testing"
)

func TestParseTabs(t *testing.T) {
	// As kb ctl window prints them, with its hint at the end.
	out := "1. file:///tmp/a.html\n2. https://example.com/ (shown)\nkb ctl window N shows window N\n"
	got := parseTabs(out)
	want := []tab{{1, "file:///tmp/a.html", false}, {2, "https://example.com/", true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	if n := shownTab(got); n != 2 {
		t.Fatalf("shown %d", n)
	}
	// One window: kb marks none, and it is the one shown.
	if got := parseTabs("1. about:blank\n"); len(got) != 1 || !got[0].Shown {
		t.Fatalf("one tab: %+v", got)
	}
	if got := parseTabs(""); len(got) != 0 {
		t.Fatalf("no tabs: %+v", got)
	}
}

func TestPageFlagsFormat(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
		err  bool
	}{
		{nil, "md", false},
		{[]string{"--html"}, "html", false},
		{[]string{"--png", "-b", "block:x"}, "png", false},
		{[]string{"--image"}, "png", false},
		{[]string{"--md", "--png"}, "", true},
	} {
		f, _, err := parsePageFlags("capture", c.args)
		if err != nil {
			t.Fatal(err)
		}
		got, err := f.format()
		if (err != nil) != c.err || got != c.want {
			t.Errorf("%v: %q, %v; want %q", c.args, got, err, c.want)
		}
	}
}

func TestPageFlagsTakeValuesAnywhere(t *testing.T) {
	// As the palette's actions pass them, after the subcommand.
	f, rest, err := parsePageFlags("tab", []string{"prev", "-b", "block:x", "--client", "client:y"})
	if err != nil || f.pane != "block:x" || f.client != "client:y" || !reflect.DeepEqual(rest, []string{"prev"}) {
		t.Fatalf("%+v %v %v", f, rest, err)
	}
	f, rest, err = parsePageFlags("capture", []string{"--selector", "#main", "-o", "out.md", "--html"})
	if err != nil || f.selector != "#main" || f.out != "out.md" || !f.html || len(rest) != 0 {
		t.Fatalf("%+v %v %v", f, rest, err)
	}
}
