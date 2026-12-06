package install

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rex-plugins/t-rex/config"
)

// backup keeps a copy of a file before uninstall changes it, as setup does.
func backup(path string, data []byte, tag string, log Log) error {
	dst := filepath.Join(config.StateDir(), filepath.Base(path)+".before-"+tag+"-"+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		return err
	}
	log("ok", "saved a copy of %s as %s", HomeRel(path), HomeRel(dst))
	return nil
}

// RemovePlugin takes out the lines Plugin added to init.lua, keeping a copy
// of init.lua first, and deletes name.lua.
func RemovePlugin(name string, log Log) error {
	init := InitLua()
	old, err := os.ReadFile(init)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if text, found := WithoutPlugin(string(old), name); found {
		if err := backup(init, old, "uninstall-"+name, log); err != nil {
			return err
		}
		if err := os.WriteFile(init, []byte(text), 0o644); err != nil {
			return err
		}
		log("ok", "%s no longer loads %s.lua", HomeRel(init), name)
	}
	path := LuaPath(name)
	if err := os.Remove(path); err == nil {
		log("ok", "removed the Rex actions, %s", HomeRel(path))
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// WithoutPlugin is init.lua's text without the block that loads name.lua,
// and the blank line Plugin put before it.
func WithoutPlugin(text, name string) (string, bool) {
	_, end := markers(name)
	lines := strings.Split(text, "\n")
	from, to := -1, -1
	for i, l := range lines {
		if from < 0 && hasBlock(strings.TrimSpace(l), name) {
			from = i
		} else if from >= 0 && strings.TrimSpace(l) == end {
			to = i
			break
		}
	}
	if from < 0 || to < 0 {
		return text, false
	}
	if from > 0 && strings.TrimSpace(lines[from-1]) == "" {
		from--
	}
	lines = append(lines[:from], lines[to+1:]...)
	out := strings.Join(lines, "\n")
	if strings.TrimSpace(out) == "" {
		return "", true
	}
	return strings.TrimRight(out, "\n") + "\n", true
}

// RemoveShellHooks takes the line that loads the t-rex hook out of every
// shell's rc file that has it, keeping a copy of each first.
func RemoveShellHooks(log Log) error {
	for _, shell := range Shells {
		rc, _, _ := ShellRC(shell, "")
		old, err := os.ReadFile(rc)
		if err != nil || !bytes.Contains(old, []byte(hookTag)) {
			continue
		}
		if target, err := filepath.EvalSymlinks(rc); err == nil && strings.HasPrefix(target, "/nix/store/") {
			log("note", "%s is managed by Nix: take the t-rex hook line out of its source", HomeRel(rc))
			continue
		}
		var keep []string
		for _, l := range strings.Split(string(old), "\n") {
			if !strings.Contains(l, hookTag) {
				keep = append(keep, l)
			}
		}
		if err := backup(rc, old, "uninstall-t-rex", log); err != nil {
			return err
		}
		text := strings.TrimRight(strings.Join(keep, "\n"), "\n")
		if text != "" {
			text += "\n"
		}
		if err := os.WriteFile(rc, []byte(text), 0o644); err != nil {
			log("note", "%s can't be changed: take out the line that ends with %q", HomeRel(rc), hookTag)
			continue
		}
		log("ok", "%s no longer loads the t-rex shell hook", HomeRel(rc))
	}
	return nil
}

// RemovePi deletes the pi extension, if it is t-rex's.
func RemovePi(log Log) error {
	path := PiExtension()
	data, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(data, []byte(piTag)) {
		return nil
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	log("ok", "removed the pi extension, %s (pi drops it at its next start, or /reload)", HomeRel(path))
	return nil
}
