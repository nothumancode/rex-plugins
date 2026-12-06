// Package watch notices when a page's files change, by polling: it needs no
// platform file-event API, works on network and WSL file systems, and costs
// little for the few hundred files a page has.
package watch

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Files watches a page and the files beside it: the page's directory and
// its subdirectories, two levels down, skipping hidden ones and dependency
// folders, up to a few thousand files.
type Files struct {
	Root     string
	Page     string
	Interval time.Duration
	// Settle is how long the files must stay unchanged before a change is
	// reported, so an editor or agent writing several files causes one reload.
	Settle time.Duration
	last   map[string]stamp
}

type stamp struct {
	mod  time.Time
	size int64
}

const maxFiles = 4000

// ForPage returns a watcher for the page at path.
func ForPage(path string) *Files {
	return &Files{Root: filepath.Dir(path), Page: path, Interval: 300 * time.Millisecond, Settle: 150 * time.Millisecond}
}

func (w *Files) scan() map[string]stamp {
	out := map[string]stamp{}
	if st, err := os.Stat(w.Page); err == nil {
		out[w.Page] = stamp{st.ModTime(), st.Size()}
	}
	rootDepth := strings.Count(filepath.Clean(w.Root), string(os.PathSeparator))
	_ = filepath.WalkDir(w.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= maxFiles {
			return filepath.SkipDir
		}
		name := d.Name()
		if d.IsDir() {
			if p != w.Root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "target" || name == "__pycache__") {
				return filepath.SkipDir
			}
			if strings.Count(filepath.Clean(p), string(os.PathSeparator))-rootDepth > 2 {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, "~") || strings.HasSuffix(name, ".swp") {
			return nil
		}
		if info, err := d.Info(); err == nil {
			out[p] = stamp{info.ModTime(), info.Size()}
		}
		return nil
	})
	return out
}

func changed(a, b map[string]stamp) bool {
	if len(a) != len(b) {
		return true
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return true
		}
	}
	return false
}

// Run calls onChange after each settled change until stop is closed or
// onChange returns false.
func (w *Files) Run(stop <-chan struct{}, onChange func() bool) {
	w.last = w.scan()
	t := time.NewTicker(w.Interval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		cur := w.scan()
		if !changed(cur, w.last) {
			continue
		}
		// Wait for the writing to stop.
		for {
			time.Sleep(w.Settle)
			next := w.scan()
			if !changed(next, cur) {
				break
			}
			cur = next
		}
		w.last = cur
		if !onChange() {
			return
		}
	}
}
