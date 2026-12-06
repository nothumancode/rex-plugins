package release

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPlatform(t *testing.T) {
	for _, c := range []struct{ s, m, want string }{
		{"Darwin", "arm64", "Darwin-arm64"},
		{"Darwin", "x86_64", "Darwin-x86_64"},
		{"Linux", "x86_64", "Linux-x86_64"},
		{"Linux", "aarch64", "Linux-aarch64"},
		{"Linux", "arm64", "Linux-aarch64"},
		{"Linux", "armv7l", ""},
		{"FreeBSD", "amd64", ""},
	} {
		got, ok := Platform(c.s, c.m)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("Platform(%s, %s) = %q, %v; want %q", c.s, c.m, got, ok, c.want)
		}
	}
	for _, c := range []struct{ os, arch, want string }{
		{"darwin", "arm64", "Darwin-arm64"},
		{"linux", "amd64", "Linux-x86_64"},
		{"linux", "arm64", "Linux-aarch64"},
		{"windows", "amd64", ""},
	} {
		if got, _ := GoPlatform(c.os, c.arch); got != c.want {
			t.Errorf("GoPlatform(%s, %s) = %q; want %q", c.os, c.arch, got, c.want)
		}
	}
}

func sum(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// server serves the release rex-web-v1.0.0 with files, and SHA256SUMS
// listing sums (by default, the files' own).
func server(t *testing.T, files map[string]string, sums map[string]string) (*int32, func()) {
	var hits int32
	list := ""
	for name, body := range files {
		s := sum(body)
		if v, ok := sums[name]; ok {
			s = v
		}
		list += s + "  " + name + "\n"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "rex-web/") {
			http.Error(w, "no agent", 400)
			return
		}
		name, ok := strings.CutPrefix(r.URL.Path, "/rex-web-v1.0.0/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		if name == "SHA256SUMS" {
			w.Write([]byte(list))
			return
		}
		body, ok := files[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(&hits, 1)
		w.Write([]byte(body))
	}))
	t.Setenv("REX_WEB_RELEASES", srv.URL)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	return &hits, srv.Close
}

func TestFetch(t *testing.T) {
	hits, done := server(t, map[string]string{"kb-Linux-x86_64": "ELF kb", "kb.stamp": "3e850d440df7 ab6cefb5d0056af8\n"}, nil)
	defer done()
	r, err := Open("1.0.0", "rex-web/1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !r.Has("kb-Linux-x86_64") || r.Has("kb-Darwin-arm64") {
		t.Error("Has is wrong")
	}
	p, err := r.Fetch("kb-Linux-x86_64")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "ELF kb" {
		t.Errorf("fetched %q", b)
	}
	if st, _ := os.Stat(p); st.Mode()&0o111 == 0 {
		t.Error("not executable")
	}
	// The second time it comes from the cache.
	if _, err := r.Fetch("kb-Linux-x86_64"); err != nil || *hits != 1 {
		t.Errorf("second fetch: %v, %d downloads", err, *hits)
	}
	if s, err := r.Text("kb.stamp"); err != nil || s != "3e850d440df7 ab6cefb5d0056af8" {
		t.Errorf("Text = %q, %v", s, err)
	}
	if _, err := r.Fetch("kb-Darwin-arm64"); !errors.Is(err, ErrNotReleased) {
		t.Errorf("missing file: %v", err)
	}
}

func TestFetchChecksum(t *testing.T) {
	_, done := server(t, map[string]string{"rex-web-Linux-x86_64": "tampered"}, map[string]string{"rex-web-Linux-x86_64": sum("original")})
	defer done()
	r, err := Open("1.0.0", "rex-web/1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Fetch("rex-web-Linux-x86_64"); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Errorf("tampered file: %v", err)
	}
	if entries, _ := os.ReadDir(r.dir); len(entries) != 1 { // SHA256SUMS only
		t.Errorf("left behind: %v", entries)
	}
}

func TestNotReleased(t *testing.T) {
	_, done := server(t, map[string]string{"x": "y"}, nil)
	defer done()
	if _, err := Open("9.9.9", "rex-web/9.9.9"); !errors.Is(err, ErrNotReleased) {
		t.Errorf("Open(9.9.9) = %v", err)
	}
}

func TestOffline(t *testing.T) {
	_, done := server(t, map[string]string{"kb-Linux-x86_64": "ELF kb"}, nil)
	r, err := Open("1.0.0", "rex-web/1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Fetch("kb-Linux-x86_64"); err != nil {
		t.Fatal(err)
	}
	done()
	// The server is gone: what was downloaded before still serves.
	r, err = Open("1.0.0", "rex-web/1.0.0")
	if err != nil {
		t.Fatalf("offline Open: %v", err)
	}
	if _, err := r.Fetch("kb-Linux-x86_64"); err != nil {
		t.Errorf("offline Fetch: %v", err)
	}
}
