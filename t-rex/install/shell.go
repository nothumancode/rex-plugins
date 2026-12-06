package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"rex-plugins/t-rex/config"
)

const hookTag = "# t-rex: hands t-rex the line you are editing"

// Shells are the shells t-rex has a hook for.
var Shells = []string{"zsh", "bash", "fish"}

// ShellRC is the file a shell reads when it starts, and the line in it that
// loads the hook.
func ShellRC(shell, bin string) (rc, line string, err error) {
	home, _ := os.UserHomeDir()
	switch shell {
	case "zsh":
		dir := os.Getenv("ZDOTDIR")
		if dir == "" {
			dir = home
		}
		return filepath.Join(dir, ".zshrc"), fmt.Sprintf(`[[ -x %q ]] && eval "$(%q hook zsh)"  %s`, bin, bin, hookTag), nil
	case "bash":
		return filepath.Join(home, ".bashrc"), fmt.Sprintf(`[ -x %q ] && eval "$(%q hook bash)"  %s`, bin, bin, hookTag), nil
	case "fish":
		cfg := os.Getenv("XDG_CONFIG_HOME")
		if cfg == "" {
			cfg = filepath.Join(home, ".config")
		}
		return filepath.Join(cfg, "fish", "config.fish"), fmt.Sprintf(`test -x %q; and %q hook fish | source  %s`, bin, bin, hookTag), nil
	}
	return "", "", fmt.Errorf("t-rex has no hook for %s (only %s)", shell, strings.Join(Shells, ", "))
}

// LoginShell is the user's shell: $SHELL, or where that isn't set (a
// container, a service) the one /etc/passwd gives. "" when neither says.
func LoginShell() string {
	s := os.Getenv("SHELL")
	if s == "" {
		s = passwdShell()
	}
	if s == "" {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(s), ".exe")
}

func passwdShell() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	data, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return ""
	}
	uid := strconv.Itoa(os.Getuid())
	for _, l := range strings.Split(string(data), "\n") {
		if f := strings.Split(l, ":"); len(f) >= 7 && f[2] == uid {
			return f[6]
		}
	}
	return ""
}

// HasShellHook reports whether the shell's rc file loads the hook.
func HasShellHook(shell string) bool {
	rc, _, err := ShellRC(shell, "")
	if err != nil {
		return false
	}
	data, _ := os.ReadFile(rc)
	return strings.Contains(string(data), hookTag)
}

// ShellHook adds the line that loads the hook to the shell's rc file, or
// updates it, keeping a copy of the file first. A file it can't change,
// such as one Nix or Home Manager manages, gets a note to add it by hand.
func ShellHook(shell, bin string, log Log) error {
	rc, line, err := ShellRC(shell, bin)
	if err != nil {
		return err
	}
	if target, err := filepath.EvalSymlinks(rc); err == nil && strings.HasPrefix(target, "/nix/store/") {
		log("note", "%s is managed by Nix: add this line to its source to load the t-rex hook:\n      %s", HomeRel(rc), line)
		return nil
	}
	old, err := os.ReadFile(rc)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines := strings.Split(string(old), "\n")
	found := false
	for i, l := range lines {
		if strings.Contains(l, hookTag) {
			if l == line {
				log("ok", "%s already loads the t-rex shell hook", HomeRel(rc))
				return nil
			}
			lines[i], found = line, true
		}
	}
	text := strings.Join(lines, "\n")
	if !found {
		text = strings.TrimRight(string(old), "\n")
		if text != "" {
			text += "\n\n"
		}
		text += line + "\n"
	}
	if len(old) > 0 {
		backup := filepath.Join(config.StateDir(), filepath.Base(rc)+".before-t-rex-"+time.Now().Format("20060102-150405"))
		if err := os.MkdirAll(filepath.Dir(backup), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(backup, old, 0o600); err != nil {
			return err
		}
		log("ok", "saved a copy of %s as %s", HomeRel(rc), HomeRel(backup))
	}
	if err := os.MkdirAll(filepath.Dir(rc), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(rc, []byte(text), 0o644); err != nil {
		if errors.Is(err, os.ErrPermission) {
			log("note", "%s can't be changed: add this line to load the t-rex hook:\n      %s", HomeRel(rc), line)
			return nil
		}
		return err
	}
	log("ok", "%s loads the t-rex shell hook (new %s windows have it)", HomeRel(rc), shell)
	return nil
}
