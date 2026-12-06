package install

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// BinDir is where `install` puts the programs: ~/.local/bin, on every
// system.
func BinDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "bin")
}

// Exe is name as a program file on this system: name.exe on Windows.
func Exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// Binary puts the running program into dir as name, unless it already runs
// from there, and returns its path there. A program already in place is
// replaced by renaming the new one over it, never by writing into it, so a
// copy that is running carries on, and macOS doesn't stop the new one for a
// signature that no longer matches its file.
func Binary(name, dir string, log Log) (string, error) {
	self, err := SelfPath()
	if err != nil {
		return "", err
	}
	return copyProgram(self, name, dir, log)
}

func copyProgram(self, name, dir string, log Log) (string, error) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	dst := filepath.Join(dir, Exe(name))
	if same(self, dst) {
		log("ok", "program: %s", HomeRel(dst))
		return dst, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	_ = os.Remove(dst + ".old") // left by an update or uninstall on Windows
	tmp, err := os.CreateTemp(dir, "."+name+".new-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	src, err := os.Open(self)
	if err != nil {
		tmp.Close()
		return "", err
	}
	_, err = io.Copy(tmp, src)
	src.Close()
	if err == nil {
		err = tmp.Chmod(0o755)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("copying %s to %s: %w", self, HomeRel(dir), err)
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		// Windows can't replace a program that is running, but can
		// rename it out of the way.
		if runtime.GOOS != "windows" {
			return "", err
		}
		old := dst + ".old"
		_ = os.Remove(old)
		if os.Rename(dst, old) != nil {
			return "", fmt.Errorf("%s is in use: close what runs it and install again", HomeRel(dst))
		}
		if err := os.Rename(tmp.Name(), dst); err != nil {
			return "", err
		}
	}
	log("ok", "program: %s", HomeRel(dst))
	if !OnPath(dir) {
		log("note", "%s is not on your PATH: the Rex actions don't need it, but to run `%s` in a terminal, add it", HomeRel(dir), name)
	}
	return dst, nil
}

// RemoveBinary deletes the program at path, if it is there.
func RemoveBinary(path string, log Log) {
	err := os.Remove(path)
	switch {
	case err == nil:
		log("ok", "removed %s", HomeRel(path))
	case errors.Is(err, os.ErrNotExist):
	case runtime.GOOS == "windows":
		// A running program can't be deleted on Windows, but can be
		// renamed; install removes the leftover next time.
		if os.Rename(path, path+".old") == nil {
			log("ok", "removed %s (%s.old goes once nothing runs it)", HomeRel(path), filepath.Base(path))
		} else {
			log("note", "could not remove %s: %v", HomeRel(path), err)
		}
	default:
		log("note", "could not remove %s: %v (remove it the way you installed it)", HomeRel(path), err)
	}
}

// OnPath reports whether dir is one of PATH's folders.
func OnPath(dir string) bool {
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if d != "" && same(d, dir) {
			return true
		}
	}
	return false
}

func same(a, b string) bool {
	if a == b {
		return true
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

// Beside lists where another program of this set might be, best first:
// beside the running program, under its own name or with the same suffix
// as this one's (t-rex-linux-amd64 beside rex-dictate-linux-amd64, as
// `make dist` names them), then in dir.
func Beside(self, selfName, name, dir string) []string {
	var out []string
	add := func(p string) {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			for _, q := range out {
				if same(p, q) {
					return
				}
			}
			out = append(out, p)
		}
	}
	here := filepath.Dir(self)
	add(filepath.Join(here, Exe(name)))
	base := strings.TrimSuffix(filepath.Base(self), ".exe")
	if suffix, ok := strings.CutPrefix(base, selfName); ok && suffix != "" {
		add(filepath.Join(here, Exe(name+suffix)))
	}
	add(filepath.Join(dir, Exe(name)))
	return out
}
