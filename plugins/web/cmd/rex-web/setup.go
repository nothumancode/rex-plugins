package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	web "rex-plugins/web"
	"rex-plugins/web/internal/browser"
	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/engine"
	"rex-plugins/web/internal/release"
	"rex-plugins/web/internal/rex"
	"rex-plugins/web/internal/scale"
)

const (
	includeBegin = "-- rex-web: begin (added by `rex-web setup`)"
	includeEnd   = "-- rex-web: end"
	rcBegin      = "# rex-web: begin (added by `rex-web setup --browser`)"
	rcEnd        = "# rex-web: end"
)

func rexConfigDir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "rex")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "rex")
}

func initLua() string {
	if p := os.Getenv("REX_CONFIG"); p != "" {
		return p
	}
	return filepath.Join(rexConfigDir(), "init.lua")
}

func luaPath() string { return filepath.Join(filepath.Dir(initLua()), "rex-web.lua") }

// includeBlock loads rex-web.lua from beside init.lua, and does nothing once
// it has been removed.
func includeBlock() string {
	return includeBegin + `
do
  local dir = debug.getinfo(1, "S").source:gsub("^@", ""):match("^(.*)[/\\]") or "."
  local path = dir .. "/rex-web.lua"
  local file = io.open(path, "r")
  if file ~= nil then file:close(); dofile(path) end
end
` + includeEnd + "\n"
}

func skillDirs() []string {
	home, _ := os.UserHomeDir()
	dirs := []string{filepath.Join(home, ".claude", "skills", "rex-web")}
	if st, err := os.Stat(filepath.Join(home, ".codex")); err == nil && st.IsDir() {
		dirs = append(dirs, filepath.Join(home, ".codex", "skills", "rex-web"))
	}
	return dirs
}

func runSetup(args []string) int {
	browser, printLua, noSkill, noLua := false, false, false, false
	for _, a := range args {
		switch a {
		case "--browser":
			browser = true
		case "--print-lua":
			printLua = true
		case "--no-skill":
			noSkill = true
		case "--no-lua":
			noLua = true
		case "-h", "--help", "help":
			fmt.Println("usage: rex-web setup [--browser] [--no-skill] [--no-lua] [--print-lua]")
			return 0
		default:
			return fail("usage: rex-web setup [--browser] [--no-skill] [--no-lua] [--print-lua]")
		}
	}
	if printLua {
		fmt.Print(web.Lua)
		return 0
	}
	if !noLua {
		if err := installLua(); err != nil {
			return fail("%v", err)
		}
	}
	if !noSkill {
		for _, dir := range skillDirs() {
			if err := installSkill(dir); err != nil {
				return fail("%v", err)
			}
			fmt.Printf("ok    agent skill: %s\n", filepath.Join(dir, "SKILL.md"))
		}
	}
	if browser {
		if err := installBrowser(); err != nil {
			return fail("%v", err)
		}
	}
	return 0
}

func installLua() error {
	if err := addInclude(initLua(), ""); err != nil {
		return err
	}
	// The Windows app runs actions from its own configuration, so a Rex
	// in WSL needs them there too for the key and the palette to have them.
	if isWSL() {
		if dir, err := windowsRexDir(); err != nil {
			fmt.Printf("note  couldn't find the Windows Rex configuration (%v); copy the actions with rex-web setup --print-lua\n", err)
		} else if err := addInclude(filepath.Join(dir, "init.lua"), "windows-"); err != nil {
			fmt.Printf("note  Windows Rex configuration: %v\n", err)
		} else {
			fmt.Println("note  the Windows Rex app loads them when it next reads its configuration: restart it")
		}
	}
	if !rex.Available() {
		fmt.Println("note  run `rex config reload` on this machine to load the actions")
		return nil
	}
	if out, err := rex.Run("config", "check"); err != nil {
		return fmt.Errorf("rex config check reports a problem; to undo rex-web's part, delete %s and the lines between the rex-web markers in %s:\n%s%v", luaPath(), initLua(), out, err)
	}
	if _, err := rex.Run("config", "reload"); err != nil {
		fmt.Printf("note  rex config reload: %v (run it on this machine)\n", err)
		return nil
	}
	fmt.Println("ok    reloaded: Web: Open… is in the command palette, on Shift+Cmd+O (Ctrl+Shift+O on Windows)")
	return nil
}

// addInclude writes rex-web.lua beside init and makes init load it, keeping
// a copy of init as it was.
func addInclude(init, tag string) error {
	lua := filepath.Join(filepath.Dir(init), "rex-web.lua")
	if err := writeFile(lua, web.Lua, 0o644); err != nil {
		return err
	}
	fmt.Printf("ok    Rex actions: %s\n", lua)
	old, err := os.ReadFile(init)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text := string(old)
	if strings.Contains(text, includeBegin) {
		fmt.Printf("ok    %s already loads it\n", init)
		return nil
	}
	if len(old) > 0 {
		// The backup goes in rex-web's state, not beside init.lua, which
		// may be in a dotfiles repository.
		backup := filepath.Join(config.StateDir(), tag+"init.lua.before-rex-web-"+time.Now().Format("20060102-150405"))
		if err := writeFile(backup, text, 0o600); err != nil {
			return err
		}
		fmt.Printf("ok    saved a copy of init.lua as %s\n", backup)
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		text += "\n"
	}
	if err := writeFile(init, text+includeBlock(), 0o644); err != nil {
		return err
	}
	fmt.Printf("ok    %s loads it\n", init)
	return nil
}

// windowsRexDir finds the Windows Rex app's configuration directory,
// %AppData%\rex, from WSL.
func windowsRexDir() (string, error) {
	cmd := exec.Command("cmd.exe", "/c", "echo %APPDATA%")
	if st, err := os.Stat("/mnt/c"); err == nil && st.IsDir() {
		cmd.Dir = "/mnt/c" // cmd.exe can't start in a WSL directory
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("cmd.exe: %v", err)
	}
	win := strings.TrimSpace(string(out))
	if win == "" || strings.Contains(win, "%") {
		return "", errors.New("APPDATA isn't set")
	}
	out, err = exec.Command("wslpath", "-u", win).Output()
	if err != nil {
		return "", fmt.Errorf("wslpath: %v", err)
	}
	return filepath.Join(strings.TrimSpace(string(out)), "rex"), nil
}

func installBrowser() error {
	self := selfPath()
	link := filepath.Join(filepath.Dir(self), "rex-web-browser")
	_ = os.Remove(link)
	if err := os.Symlink(self, link); err != nil {
		return err
	}
	fmt.Printf("ok    %s\n", link)
	home, _ := os.UserHomeDir()
	block := rcBegin + `
# In Rex terminals, programs that open a browser open the page in a Rex pane.
if [ -n "$REX_BLOCK" ] && command -v rex-web-browser >/dev/null 2>&1; then
  export BROWSER=rex-web-browser
fi
` + rcEnd + "\n"
	manual := false
	for _, rc := range []string{".zshrc", ".bashrc"} {
		p := filepath.Join(home, rc)
		old, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if strings.Contains(string(old), rcBegin) {
			fmt.Printf("ok    ~/%s already sets BROWSER\n", rc)
			continue
		}
		text := string(old)
		if !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		// Files generated by Home Manager and the like are read-only links
		// into /nix/store; their source must be changed instead.
		real, _ := filepath.EvalSymlinks(p)
		if strings.HasPrefix(real, "/nix/store/") {
			fmt.Printf("note  ~/%s is generated (it links into /nix/store); add the lines below to its source\n", rc)
			manual = true
			continue
		}
		if err := writeFile(p, text+"\n"+block, 0o644); err != nil {
			fmt.Printf("note  ~/%s: %v; add the lines below to it yourself\n", rc, err)
			manual = true
			continue
		}
		fmt.Printf("ok    ~/%s sets BROWSER=rex-web-browser in Rex terminals (new shells)\n", rc)
	}
	if manual {
		fmt.Print("\n" + block)
	}
	return nil
}

// writeFile replaces a file's content atomically. A symlink is followed, so
// a configuration file kept in a dotfiles repository stays linked.
// installSkill writes the agent skill's files into dir, and removes
// reference files an earlier rex-web wrote there that this one doesn't have.
// Other files in dir are left alone.
func installSkill(dir string) error {
	shipped := map[string]bool{}
	err := fs.WalkDir(web.Skill, web.SkillDir, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := web.Skill.ReadFile(name)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(web.SkillDir, filepath.FromSlash(name))
		shipped[rel] = true
		return writeFile(filepath.Join(dir, rel), string(b), 0o644)
	})
	if err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "references", "*.md"))
	for _, path := range old {
		if rel, _ := filepath.Rel(dir, path); !shipped[rel] {
			_ = os.Remove(path)
		}
	}
	return nil
}

// skillState says whether dir holds this rex-web's skill: "current", "old"
// (another version, or files missing) or "missing".
func skillState(dir string) string {
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		return "missing"
	}
	state := "current"
	_ = fs.WalkDir(web.Skill, web.SkillDir, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		want, _ := web.Skill.ReadFile(name)
		rel, _ := filepath.Rel(web.SkillDir, filepath.FromSlash(name))
		if have, err := os.ReadFile(filepath.Join(dir, rel)); err != nil || string(have) != string(want) {
			state = "old"
			return fs.SkipAll
		}
		return nil
	})
	return state
}

func writeFile(path, content string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func runDoctor(args []string) int {
	cfg, err := config.Load()
	if err != nil {
		return fail("%v", err)
	}
	problems := 0
	ok := func(what, detail string) { fmt.Printf("ok    %-10s %s\n", what, detail) }
	bad := func(what, detail string) { problems++; fmt.Printf("fix   %-10s %s\n", what, detail) }
	note := func(what, detail string) { fmt.Printf("note  %-10s %s\n", what, detail) }

	fmt.Printf("%s on %s/%s\n\n", versionLine(), runtime.GOOS, runtime.GOARCH)
	if rex.Available() {
		var who struct {
			RexVersion  string `json:"rex_version"`
			APIRevision int    `json:"api_revision"`
		}
		if err := rex.JSON(&who, "whoami", "--json"); err != nil {
			bad("rex", err.Error())
		} else {
			ok("rex", fmt.Sprintf("server %s (API %d), pane %s", who.RexVersion, who.APIRevision, os.Getenv("REX_BLOCK")))
			if rex.Windows() {
				ok("  windows", "this pane is Rex for Windows' (WSL in it), reached through "+rex.Bin()+"; panes open here through wsl.exe")
			}
		}
	} else if !rex.Found() {
		bad("rex", "the rex command isn't on PATH")
	} else {
		note("rex", "not in a Rex terminal: rex-web shows pages in the terminal it runs in")
	}

	if p, err := engine.New(cfg).Find(); err != nil {
		bad("kb", err.Error())
	} else {
		ok("kb", p)
		out, _ := kbDoctor(p, cfg).CombinedOutput()
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			for _, key := range []string{"graphics:", "browser:"} {
				if i := strings.Index(line, key); i >= 0 {
					detail := strings.TrimSpace(line[i+len(key):])
					if strings.HasPrefix(line, "ok") {
						ok("  "+strings.TrimSuffix(key, ":"), detail)
					} else if strings.Contains(detail, "not asked") {
						note("  "+strings.TrimSuffix(key, ":"), "kb asks the terminal itself when it starts (kb doctor in a pane checks it)")
					} else {
						bad("  "+strings.TrimSuffix(key, ":"), detail+chromeHint(key))
					}
				}
			}
		}
		if kbHasMenu(p) {
			ok("  menu", "rex-web's items in the web view's ⋮ menu (this kb has rex-web's patches)")
		} else {
			note("  menu", "this kb's ⋮ menu lacks rex-web's items (New tab, Copy page…): rex-web install puts in rex-web's own kb, which has them")
		}
		doctorRelay(cfg, ok, note)
	}

	if block := os.Getenv("REX_BLOCK"); block != "" && rex.Available() {
		v := scale.Find(block, 300*time.Millisecond)
		s, why := scale.Choose(cfg.Scale, v)
		who := v.Platform
		if v.Label != "" {
			who = v.Label + " (" + v.Platform + ")"
		}
		if who == "" {
			who = "no client yet"
		}
		ok("scale", fmt.Sprintf("%g for %s: %s", s, who, why))
	}

	if b, err := os.ReadFile(initLua()); err == nil && strings.Contains(string(b), includeBegin) {
		ok("actions", "init.lua loads "+luaPath())
	} else {
		note("actions", "not set up: rex-web setup adds Web: Open… and Shift+Cmd+O")
	}
	for _, dir := range skillDirs() {
		switch skillState(dir) {
		case "current":
			ok("skill", filepath.Join(dir, "SKILL.md"))
		case "old":
			note("skill", "older than this rex-web in "+dir+": rex-web setup updates it")
		default:
			note("skill", "not installed in "+dir+": rex-web setup installs it")
		}
	}
	if b := os.Getenv("BROWSER"); strings.Contains(b, "rex-web") {
		ok("browser", "BROWSER="+b)
	} else {
		note("browser", "BROWSER="+b+": rex-web setup --browser opens other programs' links in Rex too")
	}
	ok("config", config.Path())
	fmt.Println()
	if problems > 0 {
		fmt.Printf("%d thing(s) to fix.\n", problems)
		return 1
	}
	fmt.Println("Everything rex-web needs is here. Try: rex-web example.com")
	return 0
}

// kbDoctor is kb doctor, checking the browser rex-web gives kb (see
// useRelay) rather than one kb finds itself: it may be one kb wouldn't find,
// such as the Chromium rex-web install gets on NixOS.
func kbDoctor(kb string, cfg config.Config) *exec.Cmd {
	cmd := exec.Command(kb, "doctor")
	if os.Getenv("KB_CHROME") != "" {
		return cmd
	}
	real := cfg.Chrome.Path
	if real == "" {
		real, _ = browser.FindChrome()
	}
	if real != "" {
		cmd.Env = append(os.Environ(), "KB_CHROME="+real)
	}
	return cmd
}

func chromeHint(key string) string {
	if key != "browser:" {
		return ""
	}
	switch runtime.GOOS {
	case "darwin":
		return " (brew install --cask google-chrome)"
	case "linux":
		// NixOS first: NixOS-WSL is WSL too, and has no apt.
		if _, err := os.Stat("/etc/NIXOS"); err == nil {
			return " (NixOS: rex-web install gets Chromium through Nix, or add chromium to environment.systemPackages or home.packages)"
		}
		if isWSL() {
			return " (in WSL: download google-chrome-stable_current_amd64.deb from google.com/chrome and sudo apt install ./it)"
		}
		return " (install google-chrome-stable or chromium from your distribution)"
	}
	return ""
}

func isWSL() bool {
	b, _ := os.ReadFile("/proc/version")
	return strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// kbHasMenu reports whether the kb at path reads its ⋮ menu items from
// KB_MENU, as kb-patches/menu-items.patch makes it.
func kbHasMenu(path string) bool {
	b, err := os.ReadFile(path)
	return err == nil && bytes.Contains(b, []byte("KB_MENU"))
}

// installUpstreamKB makes sure this machine has a kb, installing
// KittyBrowser's own if rex-web finds none: with Homebrew on a Mac that has
// it, otherwise kb's GitHub release, checked against its SHA-256.
func installUpstreamKB() (string, error) {
	cfg, _ := config.Load()
	if p, err := engine.New(cfg).Find(); err == nil {
		return p, nil
	}
	if runtime.GOOS == "darwin" {
		if brew, err := exec.LookPath("brew"); err == nil {
			fmt.Println("Installing kb with Homebrew (graiz/tap/kittybrowser)…")
			cmd := exec.Command(brew, "install", "graiz/tap/kittybrowser")
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err := cmd.Run(); err == nil {
				if p := engine.LookPath("kb"); p != "" {
					return p, nil
				}
			}
			fmt.Println("Homebrew failed; trying the GitHub release instead.")
		}
	}
	triple, err := kbTriple()
	if err != nil {
		return "", err
	}
	home, _ := os.UserHomeDir()
	dest := filepath.Join(home, ".local", "bin", "kb")
	fmt.Printf("Downloading kb for %s from github.com/graiz/KittyBrowser…\n", triple)
	if err := downloadKB(triple, dest); err != nil {
		return "", err
	}
	if out, err := exec.Command(dest, "--help").CombinedOutput(); err != nil {
		os.Remove(dest)
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("KittyBrowser's kb doesn't run here (%s).\n"+
			"This machine probably lacks a standard glibc loader (NixOS, Alpine). rex-web's own kb is static and\n"+
			"runs anywhere: rex-web install, without --upstream-kb, gets it from rex-web's release (%s)", msg, release.Page)
	}
	if !strings.Contains(":"+os.Getenv("PATH")+":", ":"+filepath.Dir(dest)+":") {
		fmt.Printf("note  %s isn't on PATH; rex-web finds kb there anyway\n", filepath.Dir(dest))
	}
	return dest, nil
}

func kbTriple() (string, error) {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	if arch == "" {
		return "", fmt.Errorf("kb has no release for %s", runtime.GOARCH)
	}
	switch runtime.GOOS {
	case "darwin":
		return arch + "-apple-darwin", nil
	case "linux":
		return arch + "-unknown-linux-gnu", nil
	}
	return "", fmt.Errorf("kb doesn't run on %s; on Windows, run Rex's server in WSL", runtime.GOOS)
}

func fetch(url string) ([]byte, error) {
	client := &http.Client{Timeout: 2 * time.Minute}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

func downloadKB(triple, dest string) error {
	base := "https://github.com/graiz/KittyBrowser/releases/latest/download/kb-" + triple + ".tar.gz"
	archive, err := fetch(base)
	if err != nil {
		return err
	}
	sumFile, err := fetch(base + ".sha256")
	if err != nil {
		return err
	}
	want := strings.Fields(string(sumFile))
	got := sha256.Sum256(archive)
	if len(want) == 0 || !strings.EqualFold(want[0], hex.EncodeToString(got[:])) {
		return errors.New("the download doesn't match its published SHA-256; not installing it")
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return errors.New("the release archive has no kb in it")
		}
		if err != nil {
			return err
		}
		if filepath.Base(h.Name) != "kb" || h.Typeflag != tar.TypeReg {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		tmp := dest + ".download"
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, io.LimitReader(tr, 64<<20)); err != nil {
			f.Close()
			return err
		}
		f.Close()
		return os.Rename(tmp, dest)
	}
}

// doctorRelay reports how kb's browser runs: through rex-web or not, and
// with which extensions.
func doctorRelay(cfg config.Config, ok, note func(what, detail string)) {
	if !cfg.Chrome.RelayEnabled() {
		note("  relay", "off (chrome.relay is false): closing a web pane can lose sign-ins of its last 30 seconds")
		return
	}
	real := cfg.Chrome.Path
	if real == "" {
		real, _ = browser.FindChrome()
	}
	if real == "" {
		return
	}
	share := "web views open together share cookies"
	if !cfg.Chrome.ShareEnabled() {
		share = "cookies not shared (chrome.share_cookies is false)"
	}
	ok("  relay", fmt.Sprintf("%s runs through rex-web: closing a pane keeps sign-ins; %s", filepath.Base(real), share))
	exts := browser.List(extDir())
	if len(exts) == 0 {
		note("  extensions", "none (rex-web ext add 1password adds one)")
		return
	}
	var names []string
	for _, e := range exts {
		names = append(names, e.Name+" "+e.Version)
	}
	ok("  extensions", strings.Join(names, ", "))
}
