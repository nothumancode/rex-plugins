package capture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestScriptsTakeTheirOptions(t *testing.T) {
	for _, o := range []Options{{Format: Markdown, Selector: "#main", Main: true}, {Format: HTML, Scripts: true}} {
		s, err := Script(o)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(s, "/*OPTIONS*/") {
			t.Fatalf("%s: options left out", o.Format)
		}
		if !strings.Contains(s, "const options = {") {
			t.Fatalf("%s: options not in place", o.Format)
		}
	}
	if _, err := Script(Options{Format: PNG}); err == nil {
		t.Fatal("a script for png")
	}
	c, err := CopyScript(Options{Format: Markdown})
	if err != nil || !strings.Contains(c, "__kbCopy(text)") {
		t.Fatalf("copy script: %v", err)
	}
}

func TestInlineLocalCSS(t *testing.T) {
	dir := t.TempDir()
	css := filepath.Join(dir, "a b.css")
	if err := os.WriteFile(css, []byte("p { color: red } /* </style> */"), 0o600); err != nil {
		t.Fatal(err)
	}
	href := "file://" + strings.ReplaceAll(css, " ", "%20")
	doc := "<!DOCTYPE html>\n<!-- note -->\n<html><head>" +
		`<link rel="stylesheet" href="` + href + `" media="screen">` +
		`<link rel="stylesheet" href="https://example.com/x.css">` +
		`<link rel="icon" href="` + href + `">` +
		`<link rel="stylesheet" href="file:///nowhere/missing.css">` +
		"</head></html>"
	out, n := InlineLocalCSS(doc)
	if n != 1 {
		t.Fatalf("inlined %d, want 1:\n%s", n, out)
	}
	for _, want := range []string{`media="screen">`, "p { color: red }", `<\/style>`, `href="https://example.com/x.css"`, `rel="icon"`, "missing.css", "rex-web inlined 1 stylesheet"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Count(out, "</style>") != 1 {
		t.Errorf("the stylesheet's own </style> must not end the element:\n%s", out)
	}
}

func TestChunksKeepCharactersWhole(t *testing.T) {
	text := strings.Repeat("aé€😀", 1000)
	chunks := Chunks(text, 97)
	if strings.Join(chunks, "") != text {
		t.Fatal("chunks don't add up")
	}
	for _, c := range chunks {
		if !utf8.ValidString(c) || len(c) > 97 {
			t.Fatalf("bad chunk %q", c)
		}
	}
	if got := Chunks("", 10); len(got) != 1 || got[0] != "" {
		t.Fatalf("empty: %q", got)
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	old, fresh, other := filepath.Join(dir, "old.png"), filepath.Join(dir, "new.png"), filepath.Join(dir, "keep.txt")
	for _, p := range []string{old, fresh, other} {
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-25 * time.Hour)
	_ = os.Chtimes(old, past, past)
	_ = os.Chtimes(other, past, past)
	Prune(dir)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("old screenshot kept")
	}
	for _, p := range []string{fresh, other} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s removed", p)
		}
	}
}
