// Package sys holds small helpers about the process environment.
package sys

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Env returns the environment with a PATH that also reaches the places
// tools are usually installed, since Rex may start rex-dictate with a short
// PATH.
func Env() []string {
	env := os.Environ()
	path := Path()
	for i, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "PATH") {
			env[i] = k + "=" + path
			return env
		}
	}
	return append(env, "PATH="+path)
}

// extraDirs are where tools are usually installed on this kind of machine.
func extraDirs() []string {
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		local := os.Getenv("LOCALAPPDATA")
		return []string{
			filepath.Join(home, ".local", "bin"), // uv and the tools it installs
			filepath.Join(local, "mise", "shims"),
			filepath.Join(home, "scoop", "shims"),
			filepath.Join(local, "Microsoft", "WinGet", "Links"),
			filepath.Join(home, ".cargo", "bin"),
		}
	}
	dirs := []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".local", "share", "mise", "shims"),
		filepath.Join(home, ".nix-profile", "bin"),
		filepath.Join(home, ".cargo", "bin"),
	}
	if u := os.Getenv("USER"); u != "" {
		dirs = append(dirs, "/etc/profiles/per-user/"+u+"/bin")
	}
	return append(dirs,
		"/run/current-system/sw/bin",
		"/nix/var/nix/profiles/default/bin",
		"/opt/homebrew/bin",
		"/home/linuxbrew/.linuxbrew/bin",
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
		"/usr/sbin",
		"/sbin",
	)
}

// Path is $PATH followed by the usual tool directories it lacks.
func Path() string {
	parts := filepath.SplitList(os.Getenv("PATH"))
	seen := map[string]bool{}
	for _, p := range parts {
		seen[p] = true
	}
	for _, p := range extraDirs() {
		if !seen[p] {
			parts = append(parts, p)
			seen[p] = true
		}
	}
	return strings.Join(parts, string(os.PathListSeparator))
}

// exts are the suffixes a command may have: on Windows, those in PATHEXT.
func exts() []string {
	if runtime.GOOS != "windows" {
		return []string{""}
	}
	list := os.Getenv("PATHEXT")
	if list == "" {
		list = ".COM;.EXE;.BAT;.CMD"
	}
	out := []string{""}
	for _, e := range strings.Split(strings.ToLower(list), ";") {
		if e != "" {
			out = append(out, e)
		}
	}
	return out
}

// Executable reports whether path is a program this machine can run.
func Executable(path string) bool {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		ext := strings.ToLower(filepath.Ext(path))
		for _, e := range exts()[1:] {
			if ext == e {
				return true
			}
		}
		return false
	}
	return st.Mode()&0o111 != 0
}

// LookPath finds a program on Path(), or returns "".
func LookPath(name string) string {
	if strings.ContainsAny(name, `/\`) {
		for _, e := range exts() {
			if Executable(name + e) {
				return name + e
			}
		}
		return ""
	}
	for _, dir := range filepath.SplitList(Path()) {
		if dir == "" {
			continue
		}
		for _, e := range exts() {
			if p := filepath.Join(dir, name+e); Executable(p) {
				return p
			}
		}
	}
	return ""
}
