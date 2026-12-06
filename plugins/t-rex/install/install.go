// Package install puts t-rex and rex-dictate into place: their Rex actions
// beside init.lua, the shell hook, and the config folder.
package install

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/rex"
)

// Log reports one step: ok, note or FAIL.
type Log func(kind, format string, a ...any)

// Print is a Log for the terminal.
func Print(kind, format string, a ...any) {
	fmt.Printf("%-5s "+format+"\n", append([]any{kind}, a...)...)
}

// RexConfigDir is where Rex reads init.lua: %AppData%\rex on Windows, and
// $XDG_CONFIG_HOME/rex or ~/.config/rex elsewhere.
func RexConfigDir() string {
	if runtime.GOOS == "windows" {
		if d, err := os.UserConfigDir(); err == nil {
			return filepath.Join(d, "rex")
		}
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "rex")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "rex")
}

// InitLua is Rex's configuration file.
func InitLua() string {
	if p := os.Getenv("REX_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(RexConfigDir(), "init.lua")
}

// LuaPath is where a plugin's Lua file goes, beside init.lua.
func LuaPath(name string) string { return filepath.Join(filepath.Dir(InitLua()), name+".lua") }

func markers(name string) (begin, end string) {
	return "-- " + name + ": begin (added by `" + name + " install`)", "-- " + name + ": end"
}

// hasBlock reports whether init.lua's text loads the plugin, from a block
// that install, or setup before it, added.
func hasBlock(text, name string) bool {
	return strings.Contains(text, "-- "+name+": begin (added by `")
}

func includeBlock(name string) string {
	begin, end := markers(name)
	return begin + `
do
  local dir = debug.getinfo(1, "S").source:gsub("^@", ""):match("^(.*)[/\\]") or "."
  local path = dir .. "/` + name + `.lua"
  local file = io.open(path, "r")
  if file ~= nil then file:close(); dofile(path) end
end
` + end + "\n"
}

// Plugin writes name.lua beside init.lua and makes init.lua load it,
// keeping a copy of init.lua the first time it changes it.
func Plugin(name, lua string, log Log) error {
	path := LuaPath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(lua), 0o644); err != nil {
		return err
	}
	log("ok", "Rex actions: %s", HomeRel(path))
	init := InitLua()
	old, err := os.ReadFile(init)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := string(old)
	if hasBlock(text, name) {
		log("ok", "%s already loads it", HomeRel(init))
		return nil
	}
	if len(old) > 0 {
		backup := filepath.Join(config.StateDir(), "init.lua.before-"+name+"-"+time.Now().Format("20060102-150405"))
		if err := os.MkdirAll(filepath.Dir(backup), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(backup, old, 0o600); err != nil {
			return err
		}
		log("ok", "saved a copy of init.lua as %s", HomeRel(backup))
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if text != "" {
		text += "\n"
	}
	text += includeBlock(name)
	if err := os.WriteFile(init, []byte(text), 0o644); err != nil {
		return err
	}
	log("ok", "%s loads it", HomeRel(init))
	return nil
}

// Loaded reports whether the plugin's Lua file is there and init.lua loads
// it, and whether it runs bin.
func Loaded(name, bin string) (installed, loaded, current bool) {
	data, err := os.ReadFile(LuaPath(name))
	if err != nil {
		return false, false, false
	}
	init, _ := os.ReadFile(InitLua())
	return true, hasBlock(string(init), name), bin == "" || strings.Contains(string(data), bin)
}

// Reload checks Rex's configuration and reloads it.
func Reload() error {
	if !rex.Available() {
		return errors.New("the rex CLI was not found: run `rex config reload` to load the actions")
	}
	c := rex.Client{}
	ctx := context.Background()
	if out, err := c.Run(ctx, "", "config", "check"); err != nil {
		return fmt.Errorf("rex config check found a problem:\n%s%v", out, err)
	}
	if _, err := c.Run(ctx, "", "config", "reload"); err != nil {
		return fmt.Errorf("rex config reload: %v", err)
	}
	return nil
}

// SelfPath is this binary's absolute path, which the Lua actions run.
func SelfPath() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	if strings.Contains(filepath.ToSlash(p), "/go-build") {
		return "", errors.New("install from a built program (./install.sh builds one), not with `go run`")
	}
	return p, nil
}

// Sibling is the path of another program installed beside this one, or ""
// if it is not there.
func Sibling(name string) string {
	self, err := SelfPath()
	if err != nil {
		return ""
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(filepath.Dir(self), name)
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// HomeRel writes a path under the home folder as ~/….
func HomeRel(p string) string {
	home, _ := os.UserHomeDir()
	if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
		return "~/" + rel
	}
	return p
}

// Config creates the config folder and file. Settings from rex-dictate's
// older folder are copied over the first time, with the vocabulary moved
// to where t-rex reads it.
func Config(log Log) error {
	newDir, legacy := config.NewDir(), config.LegacyDir()
	if _, err := os.Stat(newDir); errors.Is(err, os.ErrNotExist) && legacy != "" {
		if _, err := os.Stat(legacy); err == nil {
			if err := copyDir(legacy, newDir); err != nil {
				return fmt.Errorf("copying %s: %w", HomeRel(legacy), err)
			}
			if moved, err := liftVocabulary(filepath.Join(newDir, "config.toml")); err != nil {
				return err
			} else if moved {
				log("ok", "moved your vocabulary from [transcription] to the top of config.toml, where t-rex reads it too")
			}
			log("ok", "copied your settings, modes and style from %s to %s (the old folder is no longer read)", HomeRel(legacy), HomeRel(newDir))
		}
	}
	path, created, err := config.WriteDefault()
	if err != nil {
		return err
	}
	if created {
		log("ok", "config: %s", HomeRel(path))
	} else {
		log("ok", "config: %s (kept)", HomeRel(path))
	}
	return os.MkdirAll(config.ModesDir(), 0o755)
}

func copyDir(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		dst := filepath.Join(to, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, info.Mode().Perm())
	})
}

var sectionLine = regexp.MustCompile(`^\s*\[`)

// liftVocabulary moves a one-line `vocabulary = [...]` out of [transcription]
// to the top level.
func liftVocabulary(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	lines := strings.Split(string(data), "\n")
	section, firstSection, at := "", -1, -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if sectionLine.MatchString(l) {
			section = t
			if firstSection < 0 {
				firstSection = i
			}
			continue
		}
		if section == "[transcription]" && strings.HasPrefix(t, "vocabulary") && strings.Contains(t, "=") && strings.HasSuffix(t, "]") {
			at = i
			break
		}
	}
	if at < 0 || firstSection < 0 {
		return false, nil
	}
	line := strings.TrimSpace(lines[at])
	lines = append(lines[:at], lines[at+1:]...)
	head := append([]string{}, lines[:firstSection]...)
	head = append(head, line, "")
	lines = append(head, lines[firstSection:]...)
	return true, os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
}
