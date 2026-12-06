package target

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"https://example.com/a?b#c": "https://example.com/a?b#c",
		"example.com":               "https://example.com",
		"docs.rs/serde":             "https://docs.rs/serde",
		"localhost:3000":            "http://localhost:3000",
		"localhost:3000/x":          "http://localhost:3000/x",
		"127.0.0.1:8080/api":        "http://127.0.0.1:8080/api",
		"app.localhost":             "http://app.localhost",
		"[::1]:8000":                "http://[::1]:8000",
		"about:blank":               "about:blank",
		"data:text/html,<b>x</b>":   "data:text/html,<b>x</b>",
		"view-source:https://a.b":   "view-source:https://a.b",
		"rust traits":               "https://www.google.com/search?q=rust+traits",
		"kittens":                   "https://www.google.com/search?q=kittens",
		"what is 1+1?":              "https://www.google.com/search?q=what+is+1%2B1%3F",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveFilesAndDirectories(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "my report.html")
	if err := os.WriteFile(page, []byte("<h1>hi</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Resolve(page, nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.File != page || !strings.HasPrefix(got.URL, "file://") || !strings.Contains(got.URL, "my%20report.html") {
		t.Errorf("file: got %+v", got)
	}

	// A file:// URL keeps its file, so the pane it is handed to can watch it.
	again, _ := Resolve(got.URL, nil, dir)
	if again.File != page {
		t.Errorf("file URL lost its path: %+v", again)
	}

	site := filepath.Join(dir, "site")
	os.MkdirAll(site, 0o755)
	os.WriteFile(filepath.Join(site, "index.html"), []byte("x"), 0o644)
	got, _ = Resolve(site, nil, dir)
	if got.File != filepath.Join(site, "index.html") {
		t.Errorf("directory with index.html: got %+v", got)
	}
	empty := filepath.Join(dir, "empty")
	os.MkdirAll(empty, 0o755)
	got, _ = Resolve(empty, nil, dir)
	if got.File != "" || !strings.HasSuffix(got.URL, "/empty/") {
		t.Errorf("directory listing: got %+v", got)
	}

	// A name that is not a file is an address.
	got, _ = Resolve("no-such-file.example", nil, dir)
	if got.URL != "https://no-such-file.example" {
		t.Errorf("address: got %+v", got)
	}
}

func TestResolveStdin(t *testing.T) {
	dir := t.TempDir()
	got, err := Resolve("-", strings.NewReader("<p>from an agent</p>"), dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(got.File)
	if err != nil || string(b) != "<p>from an agent</p>" {
		t.Fatalf("stdin page: %+v %q %v", got, b, err)
	}
	if st, _ := os.Stat(got.File); st.Mode().Perm() != 0o600 {
		t.Errorf("stdin page is readable by others: %v", st.Mode())
	}
	if _, err := Resolve("-", strings.NewReader("  \n"), dir); err == nil {
		t.Error("empty stdin should fail")
	}
}
