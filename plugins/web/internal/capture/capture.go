// Package capture reads a web view's page for an agent or the clipboard: as
// Markdown (what is rendered, in reading order), as one HTML file (the DOM
// as it is now, with its CSS), or as a PNG.
package capture

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

//go:embed markdown.js
var markdownJS string

//go:embed snapshot.js
var snapshotJS string

// Formats, by the names the command line and the actions use.
const (
	Markdown = "md"
	HTML     = "html"
	PNG      = "png"
)

// Options say what to capture.
type Options struct {
	Format   string // md (default), html or png
	Selector string // one element, by CSS selector
	Main     bool   // md: only the main content (<main>, <article>)
	Scripts  bool   // html: keep the scripts
	Full     bool   // png: the whole page, not only what is shown
	Out      string // png: where to write it
}

// Script is the JavaScript that returns the page as text in format, to run
// in the page (kb ctl eval). Not for PNG.
func Script(o Options) (string, error) {
	var src string
	var opts any
	switch o.Format {
	case "", Markdown:
		src, opts = markdownJS, map[string]any{"selector": o.Selector, "main": o.Main}
	case HTML:
		src, opts = snapshotJS, map[string]any{"selector": o.Selector, "scripts": o.Scripts}
	default:
		return "", fmt.Errorf("no script for format %q", o.Format)
	}
	b, err := json.Marshal(opts)
	if err != nil {
		return "", err
	}
	return strings.Replace(src, "/*OPTIONS*/null", string(b), 1), nil
}

// CopyScript is Script with its result handed to kb's copy hook, which puts
// it on the clipboard of the Rex app showing the pane (OSC 52, written by
// kb between its frames). It returns the number of characters copied.
func CopyScript(o Options) (string, error) {
	s, err := Script(o)
	if err != nil {
		return "", err
	}
	// The script starts with comments, which end at their lines' ends.
	return "(() => { const text =\n" + strings.TrimSpace(s) + ";\n" +
		"if (typeof __kbCopy !== 'function') throw new Error('this kb has no copy hook');\n" +
		"__kbCopy(text); return String(text.length); })()", nil
}

// PNGPath is where a screenshot goes when no path is given: a new file in
// dir named after the time.
func PNGPath(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := "page-" + time.Now().Format("20060102-150405.000") + ".png"
	return filepath.Join(dir, strings.Replace(name, ".", "-", 1)), nil
}

// Prune removes screenshots in dir older than a day, so they don't pile up.
func Prune(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".png") {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

var (
	linkTag  = regexp.MustCompile(`(?i)<link\b[^>]*>`)
	relCSS   = regexp.MustCompile(`(?i)\brel="[^"]*\bstylesheet\b[^"]*"`)
	hrefAt   = regexp.MustCompile(`(?i)\bhref="([^"]*)"`)
	mediaAt  = regexp.MustCompile(`(?i)\bmedia="([^"]*)"`)
	styleEnd = regexp.MustCompile(`(?i)</style`)
)

// InlineLocalCSS puts the stylesheets a snapshot links on this machine
// (file: addresses, which a page may not read itself) into it, and says how
// many it inlined.
func InlineLocalCSS(doc string) (string, int) {
	n := 0
	out := linkTag.ReplaceAllStringFunc(doc, func(tag string) string {
		if !relCSS.MatchString(tag) {
			return tag
		}
		m := hrefAt.FindStringSubmatch(tag)
		if m == nil {
			return tag
		}
		href := html.UnescapeString(m[1])
		u, err := url.Parse(href)
		if err != nil || u.Scheme != "file" {
			return tag
		}
		info, err := os.Stat(u.Path)
		if err != nil || info.IsDir() || info.Size() > 4<<20 {
			return tag
		}
		b, err := os.ReadFile(u.Path)
		if err != nil {
			return tag
		}
		n++
		media := ""
		if mm := mediaAt.FindStringSubmatch(tag); mm != nil {
			media = ` media="` + mm[1] + `"`
		}
		css := styleEnd.ReplaceAllString(string(b), `<\/style`)
		return `<style data-href="` + html.EscapeString(href) + `"` + media + ">\n" + css + "\n</style>"
	})
	if n > 0 {
		out = strings.Replace(out, "-->", fmt.Sprintf("--><!-- rex-web inlined %d stylesheet(s) from this machine. -->", n), 1)
	}
	return out, n
}

// Chunks splits text for passing to the page a piece at a time: a command
// line argument is limited (128 KB each on Linux).
func Chunks(text string, size int) []string {
	var out []string
	for len(text) > size {
		cut := size
		for cut > 0 && !utf8RuneStart(text[cut]) {
			cut--
		}
		out = append(out, text[:cut])
		text = text[cut:]
	}
	return append(out, text)
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }
