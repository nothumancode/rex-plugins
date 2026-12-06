// Package target turns what someone asked to open into a URL.
package target

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// Target is a resolved page.
type Target struct {
	URL string
	// File is the local file the URL shows, when it is one; it is what
	// --watch watches.
	File string
}

// Resolve turns input into a target. Input is a URL, a bare host
// (example.com, localhost:3000), a file or directory on this machine, "-" for
// HTML on stdin, or words to search for. Empty input is an empty target.
func Resolve(input string, stdin io.Reader, stateDir string) (Target, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return Target{}, nil
	}
	if input == "-" {
		return fromStdin(stdin, stateDir)
	}
	if strings.HasPrefix(input, "file://") {
		t := Target{URL: input}
		if u, err := url.Parse(input); err == nil && isFile(filepath.FromSlash(u.Path)) {
			t.File = filepath.FromSlash(u.Path)
		}
		return t, nil
	}
	if t, ok := fromPath(input); ok {
		return t, nil
	}
	return Target{URL: Normalize(input)}, nil
}

// Normalize turns an address into a URL the way a browser's address field
// does: URLs pass through, bare hosts get a scheme (http for localhost and IP
// addresses, https otherwise), and anything else becomes a web search.
func Normalize(input string) string {
	input = strings.TrimSpace(input)
	if i := strings.Index(input, "://"); i > 0 && isScheme(input[:i]) {
		return input
	}
	if scheme, _, ok := strings.Cut(input, ":"); ok {
		switch scheme {
		case "about", "data", "file", "view-source", "chrome", "javascript", "mailto":
			return input
		}
	}
	host := input
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	name := host
	if h, _, err := net.SplitHostPort(host); err == nil {
		name = h
	}
	name = strings.Trim(name, "[]")
	local := name == "localhost" || strings.HasSuffix(name, ".localhost") || net.ParseIP(name) != nil
	if strings.IndexFunc(input, unicode.IsSpace) >= 0 || !(local || strings.Contains(name, ".")) {
		return "https://www.google.com/search?q=" + url.QueryEscape(input)
	}
	if local {
		return "http://" + input
	}
	return "https://" + input
}

func isScheme(s string) bool {
	if s == "" || !(s[0] >= 'a' && s[0] <= 'z' || s[0] >= 'A' && s[0] <= 'Z') {
		return false
	}
	for _, c := range s {
		if !(unicode.IsLetter(c) || unicode.IsDigit(c) || strings.ContainsRune("+-.", c)) {
			return false
		}
	}
	return true
}

func fromPath(input string) (Target, bool) {
	p := input
	if strings.HasPrefix(p, "file://") {
		return Target{}, false
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, rest)
	}
	st, err := os.Stat(p)
	if err != nil {
		return Target{}, false
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return Target{}, false
	}
	if st.IsDir() {
		for _, name := range []string{"index.html", "index.htm"} {
			if f := filepath.Join(abs, name); isFile(f) {
				return Target{URL: FileURL(f), File: f}, true
			}
		}
		return Target{URL: FileURL(abs) + "/"}, true
	}
	return Target{URL: FileURL(abs), File: abs}, true
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// FileURL returns the file:// URL of an absolute path.
func FileURL(abs string) string {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	return u.String()
}

// fromStdin saves HTML read from r as a page of its own, so it can be
// reloaded and its address shared. Pages are kept for a week.
func fromStdin(r io.Reader, stateDir string) (Target, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return Target{}, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return Target{}, fmt.Errorf("no HTML on standard input")
	}
	dir := filepath.Join(stateDir, "pages")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Target{}, err
	}
	prune(dir, 7*24*time.Hour)
	sum := sha256.Sum256(data)
	name := time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(sum[:4]) + ".html"
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return Target{}, err
	}
	return Target{URL: FileURL(p), File: p}, nil
}

func prune(dir string, age time.Duration) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > age {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
