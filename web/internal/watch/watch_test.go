package watch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReloadsOnceForABurstOfWrites(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "index.html")
	os.WriteFile(page, []byte("v1"), 0o644)
	os.MkdirAll(filepath.Join(dir, "css"), 0o755)
	os.MkdirAll(filepath.Join(dir, "node_modules", "x"), 0o755)

	w := ForPage(page)
	w.Interval, w.Settle = 20*time.Millisecond, 60*time.Millisecond
	changes := make(chan struct{}, 10)
	stop := make(chan struct{})
	go w.Run(stop, func() bool { changes <- struct{}{}; return true })
	time.Sleep(50 * time.Millisecond)

	// A page and its stylesheet written together cause one reload.
	os.WriteFile(page, []byte("v2 longer"), 0o644)
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(filepath.Join(dir, "css", "site.css"), []byte("body{}"), 0o644)
	select {
	case <-changes:
	case <-time.After(2 * time.Second):
		t.Fatal("no change reported")
	}
	select {
	case <-changes:
		t.Fatal("a burst of writes was reported twice")
	case <-time.After(200 * time.Millisecond):
	}

	// Dependency folders and hidden files are ignored.
	os.WriteFile(filepath.Join(dir, "node_modules", "x", "a.js"), []byte("1"), 0o644)
	os.WriteFile(filepath.Join(dir, ".swap"), []byte("1"), 0o644)
	select {
	case <-changes:
		t.Fatal("an ignored file caused a reload")
	case <-time.After(200 * time.Millisecond):
	}
	close(stop)
}
