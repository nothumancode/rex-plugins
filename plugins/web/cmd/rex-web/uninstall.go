package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	web "rex-plugins/web"
	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/engine"
	"rex-plugins/web/internal/rex"
)

const uninstallUsage = `usage: rex-web uninstall [--all] [--dry-run]

Removes what rex-web put on this machine: the Rex actions (and their copy in
the Windows app's configuration, from WSL), the agent skill, the BROWSER lines
"setup --browser" added to ~/.zshrc and ~/.bashrc, the kb rex-web install
built (and its source and build files in ~/.cache/rex-web), and rex-web
itself. It keeps rex-web's settings and state (extensions, saved
pages, the copy of init.lua setup made) unless --all is given, and never
touches kb installed another way or kb's profiles, which hold your sign-ins.

  --all       also remove ~/.config/rex-web and ~/.local/state/rex-web
  --dry-run   say what would be removed, and remove nothing
`

func runUninstall(args []string) int {
	all, dry := false, false
	for _, a := range args {
		switch a {
		case "--all":
			all = true
		case "--dry-run", "-n":
			dry = true
		case "-h", "--help", "help":
			fmt.Print(uninstallUsage)
			return 0
		default:
			fmt.Fprint(os.Stderr, uninstallUsage)
			return 2
		}
	}
	cfg, _ := config.Load()
	if views, _ := engine.New(cfg).List(nil); len(views) > 0 && !dry {
		return fail("%d web view(s) are open, and their panes run rex-web: close them first (kb list shows them all)", len(views))
	}
	u := &uninstaller{dry: dry}
	verb := "removed"
	if dry {
		verb = "would remove"
	}
	u.verb = verb

	// The Rex actions.
	u.unblock(initLua(), includeBegin, includeEnd)
	u.remove(luaPath())
	if isWSL() {
		if dir, err := windowsRexDir(); err == nil {
			u.unblock(filepath.Join(dir, "init.lua"), includeBegin, includeEnd)
			u.remove(filepath.Join(dir, "rex-web.lua"))
		}
	}
	// The agent skill, wherever setup may have put it.
	home, _ := os.UserHomeDir()
	for _, dir := range []string{filepath.Join(home, ".claude", "skills", "rex-web"), filepath.Join(home, ".codex", "skills", "rex-web")} {
		u.removeSkill(dir)
	}
	// $BROWSER.
	for _, rc := range []string{".zshrc", ".bashrc"} {
		u.unblock(filepath.Join(home, rc), rcBegin, rcEnd)
	}
	self := selfPath()
	link := filepath.Join(filepath.Dir(self), "rex-web-browser")
	if fi, err := os.Lstat(link); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		u.remove(link)
	}
	// The kb rex-web install built, its source and build files, and rex-web.
	u.removeAll(config.DataDir())
	u.removeAll(config.CacheDir())
	if filepath.Base(self) == "rex-web" && !fromNix(self) {
		u.remove(self)
	}
	if all {
		u.removeAll(config.Dir())
		u.removeAll(config.StateDir())
	}

	if u.changedLua && !dry {
		if rex.Available() {
			if _, err := rex.Run("config", "reload"); err == nil {
				fmt.Println("ok    reloaded Rex's configuration: the Web actions are gone")
			} else {
				fmt.Println("note  run `rex config reload` to drop the Web actions from Rex now")
			}
		} else {
			fmt.Println("note  run `rex config reload` to drop the Web actions from Rex now")
		}
	}
	if u.n == 0 {
		fmt.Println("ok    nothing of rex-web's is installed here")
	}

	// What stays, and how to remove it.
	fmt.Println()
	if !all {
		for _, d := range []struct{ dir, what string }{
			{config.Dir(), "settings"},
			{config.StateDir(), "extensions, saved pages, the copy of init.lua"},
		} {
			if exists(d.dir) {
				fmt.Printf("kept  %s (%s): delete it to remove it too (uninstall --all would have)\n", d.dir, d.what)
			}
		}
	}
	if fromNix(self) {
		fmt.Printf("kept  %s (rex-web from Nix, with its kb): remove it the way it was installed, such as nix profile remove rex-web\n", self)
	}
	if kb := engine.LookPath("kb"); kb != "" {
		how := "delete it to remove it"
		if strings.HasPrefix(kb, "/opt/homebrew/") || strings.HasPrefix(kb, "/usr/local/") {
			how = "brew uninstall kittybrowser removes it"
		}
		fmt.Printf("kept  %s (kb, which other programs may use): %s\n", kb, how)
	}
	if kbHome := filepath.Join(home, ".kittybrowser"); exists(kbHome) {
		fmt.Printf("kept  %s (kb's history and browser profiles, with your sign-ins): delete it to remove them\n", kbHome)
	}
	if u.failed {
		return 1
	}
	return 0
}

type uninstaller struct {
	dry, failed, changedLua bool
	n                       int
	verb                    string
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func (u *uninstaller) report(path string, err error) {
	if err != nil {
		u.failed = true
		fmt.Printf("note  %s: %v\n", path, err)
		return
	}
	u.n++
	fmt.Printf("ok    %s %s\n", u.verb, path)
}

func (u *uninstaller) remove(path string) {
	if !exists(path) {
		return
	}
	if strings.HasSuffix(path, ".lua") {
		u.changedLua = true
	}
	if u.dry {
		u.report(path, nil)
		return
	}
	u.report(path, os.Remove(path))
}

func (u *uninstaller) removeAll(dir string) {
	if !exists(dir) {
		return
	}
	if u.dry {
		u.report(dir, nil)
		return
	}
	u.report(dir, os.RemoveAll(dir))
}

// unblock removes the lines rex-web added to a file, between begin and end.
func (u *uninstaller) unblock(path, begin, end string) {
	old, err := os.ReadFile(path)
	if err != nil {
		return
	}
	text, found := cutBlock(string(old), begin, end)
	if !found {
		return
	}
	if strings.HasSuffix(path, ".lua") {
		u.changedLua = true
	}
	what := "rex-web's lines from " + path
	if u.dry {
		u.report(what, nil)
		return
	}
	// A file generated by Home Manager and the like is a read-only link into
	// /nix/store: its source must be changed instead.
	if real, _ := filepath.EvalSymlinks(path); strings.HasPrefix(real, "/nix/store/") {
		u.report(what, errors.New("it is generated (it links into /nix/store): remove the lines between the rex-web markers from its source"))
		return
	}
	u.report(what, writeFile(path, text, 0o644))
}

// cutBlock removes the lines from begin to end, and the blank line rex-web
// put before them.
func cutBlock(text, begin, end string) (string, bool) {
	i := strings.Index(text, begin)
	if i < 0 {
		return text, false
	}
	j := strings.Index(text[i:], end)
	if j < 0 {
		return text, false
	}
	j += i + len(end)
	if j < len(text) && text[j] == '\n' {
		j++
	}
	head := text[:i]
	if strings.HasSuffix(head, "\n\n") || head == "\n" {
		head = head[:len(head)-1]
	}
	return head + text[j:], true
}

// removeSkill removes the skill's files from dir, then dir if nothing else
// is in it.
func (u *uninstaller) removeSkill(dir string) {
	if !exists(filepath.Join(dir, "SKILL.md")) {
		return
	}
	var files []string
	_ = fs.WalkDir(web.Skill, web.SkillDir, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(web.SkillDir, filepath.FromSlash(name))
		files = append(files, filepath.Join(dir, rel))
		return nil
	})
	if u.dry {
		u.report(dir, nil)
		return
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			u.report(f, err)
			return
		}
	}
	_ = os.Remove(filepath.Join(dir, "references"))
	if err := os.Remove(dir); err != nil {
		u.n++
		fmt.Printf("ok    %s the skill's files from %s (it holds other files, which stay)\n", u.verb, dir)
		return
	}
	u.report(dir, nil)
}
