package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFindChromeBringsChromium(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("FindChrome looks in /Applications first")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("KB_CHROME", "")
	nix0, fetched0 := NixChromium, Fetched
	t.Cleanup(func() { NixChromium, Fetched = nix0, fetched0 })
	exe := func(p string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	NixChromium, Fetched = "", filepath.Join(dir, "rex-web", "chromium", "bin", "chromium")
	if p, err := FindChrome(); err == nil {
		t.Fatalf("FindChrome = %q, want none: Fetched isn't there yet", p)
	}
	exe(Fetched)
	if p, _ := FindChrome(); p != Fetched {
		t.Errorf("FindChrome = %q, want the Chromium rex-web install got (%s)", p, Fetched)
	}
	NixChromium = exe(filepath.Join(dir, "nix", "store", "x-chromium", "bin", "chromium"))
	if p, _ := FindChrome(); p != NixChromium {
		t.Errorf("FindChrome = %q, want the Nix-built rex-web's own (%s)", p, NixChromium)
	}
	onPath := exe(filepath.Join(dir, "chromium"))
	if p, _ := FindChrome(); p != onPath {
		t.Errorf("FindChrome = %q, want the browser on PATH first (%s)", p, onPath)
	}
}
