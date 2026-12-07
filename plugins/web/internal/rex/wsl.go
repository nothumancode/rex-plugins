package rex

// Rex for Windows and WSL. The Windows app runs WSL in a pane through
// wsl.exe. Such a pane gets REX_BLOCK, which the app names in WSLENV so that
// it crosses into WSL, but no REX_SERVER: the Windows server listens on a
// named pipe, which programs in WSL can't open. The rex in WSL then asks the
// Rex server in WSL, which has no such block, and fails with "block target
// ... not found". In such a pane rex-web runs Rex for Windows' own CLI
// instead, through WSL's interop, and the panes it makes run their command in
// this WSL distribution through wsl.exe.
//
// That CLI is rex.com. Next to it, rex.exe is the Rex app, a GUI program: it
// takes the same commands, but each call starts the app, which runs
// rex-server.exe in a console window of its own that opens and closes. rex-web
// never runs a GUI program as the CLI.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	cliMu       sync.Mutex
	cliResolved bool
	cliBin      string // the rex to run: "rex", or the path of Rex for Windows' CLI (rex.com)
	cliDistro   string // the WSL distribution to run panes in, when cliBin is Rex for Windows'
	cliNoExe    bool   // a pane of Rex for Windows, but its CLI wasn't found
)

// cli returns the rex to run and, when that is Rex for Windows' CLI, the
// WSL distribution this process runs in. It is worked out once.
func cli() (bin, distro string) {
	cliMu.Lock()
	defer cliMu.Unlock()
	if !cliResolved {
		cliBin, cliDistro, cliNoExe = "rex", "", false
		if windowsPane() {
			if exe := findWindowsRex(); exe != "" {
				cliBin, cliDistro = exe, os.Getenv("WSL_DISTRO_NAME")
			} else {
				cliNoExe = true
			}
		}
		cliResolved = true
	}
	return cliBin, cliDistro
}

// Windows reports whether rex-web talks to Rex for Windows from WSL, through
// its CLI.
func Windows() bool {
	_, distro := cli()
	return distro != ""
}

// Bin is the rex CLI rex-web runs: "rex" from PATH, or the path of Rex for
// Windows' CLI.
func Bin() string {
	bin, _ := cli()
	return bin
}

// Found reports whether the rex CLI rex-web would run exists.
func Found() bool {
	if bin, _ := cli(); bin != "rex" {
		return true
	}
	_, err := exec.LookPath("rex")
	return err == nil
}

// windowsPane reports whether this process runs in WSL in a pane of Rex for
// Windows' own server: REX_BLOCK came in through WSLENV, REX_SERVER doesn't
// say otherwise, and the Rex server in WSL doesn't have the block.
func windowsPane() bool {
	block := os.Getenv("REX_BLOCK")
	if block == "" || os.Getenv("REX_SERVER") != "" || os.Getenv("WSL_DISTRO_NAME") == "" || !inWSLENV("REX_BLOCK") {
		return false
	}
	return !linuxHas(block)
}

// inWSLENV reports whether WSLENV names the variable name (with or without
// flags such as /u).
func inWSLENV(name string) bool {
	for _, e := range strings.Split(os.Getenv("WSLENV"), ":") {
		if n, _, _ := strings.Cut(e, "/"); n == name {
			return true
		}
	}
	return false
}

// linuxHas reports whether the rex in WSL reaches a server that has block. It
// never starts a server.
func linuxHas(block string) bool {
	if _, err := exec.LookPath("rex"); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "rex", "--autostart=false", "whoami", "--json")
	cmd.Env = append(os.Environ(), "REX_BLOCK="+block)
	out, err := cmd.Output()
	var w Whoami
	return err == nil && json.Unmarshal(out, &w) == nil && w.BlockID == block
}

// findWindowsRex finds Rex for Windows' CLI: on PATH (WSL adds Windows' PATH,
// and the app adds its own directory to it), else where the app installs it.
// rex.com comes first; rex.exe only when it is a console program, as it may be
// in other builds.
func findWindowsRex() string {
	for _, name := range []string{"rex.com", "rex.exe"} {
		if p, err := exec.LookPath(name); err == nil && !guiProgram(p) {
			return p
		}
	}
	if dir := windowsDir("LOCALAPPDATA"); dir != "" {
		for _, p := range []string{
			filepath.Join(dir, "Superlogical", "Rex", "rex.com"),
			filepath.Join(dir, "Superlogical", "Rex", "rex.exe"),
			filepath.Join(dir, "Superlogical", "Rex", "bin", "rex.exe"),
		} {
			if st, err := os.Stat(p); err == nil && !st.IsDir() && !guiProgram(p) {
				return p
			}
		}
	}
	return ""
}

// guiProgram reports whether the file at path is a Windows program for the
// GUI subsystem, which Windows starts without a console: a console program it
// then starts gets a window of its own.
func guiProgram(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 4096)
	n, _ := io.ReadFull(f, b)
	b = b[:n]
	if len(b) < 0x40 || b[0] != 'M' || b[1] != 'Z' {
		return false
	}
	pe := int(binary.LittleEndian.Uint32(b[0x3c:]))
	// The PE signature, the 20-byte file header, then the optional header,
	// whose Subsystem field is at offset 68 in both PE32 and PE32+.
	at := pe + 4 + 20 + 68
	if pe < 0 || at+2 > len(b) || string(b[pe:pe+4]) != "PE\x00\x00" {
		return false
	}
	return binary.LittleEndian.Uint16(b[at:]) == 2 // IMAGE_SUBSYSTEM_WINDOWS_GUI
}

// windowsDir returns a Windows variable naming a directory, such as
// LOCALAPPDATA, as a path in WSL, or "".
func windowsDir(name string) string {
	if _, err := exec.LookPath("cmd.exe"); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "cmd.exe", "/c", "echo %"+name+"%")
	if st, err := os.Stat("/mnt/c"); err == nil && st.IsDir() {
		cmd.Dir = "/mnt/c" // cmd.exe can't start in a WSL directory
	}
	out, err := cmd.Output()
	win := strings.TrimSpace(string(out))
	if err != nil || win == "" || strings.Contains(win, "%") {
		return ""
	}
	out, err = exec.CommandContext(ctx, "wslpath", "-u", win).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// command makes the command that runs rex with args, with extra variables
// set. For Rex for Windows' CLI, WSLENV names the Rex variables that are set, so that they
// cross into Windows.
func command(ctx context.Context, extra []string, args ...string) *exec.Cmd {
	bin, distro := cli()
	cmd := exec.CommandContext(ctx, bin, args...)
	if len(extra) == 0 && distro == "" {
		return cmd
	}
	env := append(os.Environ(), extra...)
	if distro != "" {
		env = crossEnv(env)
	}
	cmd.Env = env
	return cmd
}

// crossEnv adds to env's WSLENV the Rex variables env sets that it lacks.
func crossEnv(env []string) []string {
	set := map[string]bool{}
	wslenv := ""
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		set[k] = true
		if k == "WSLENV" {
			wslenv = v // the last one wins, as in exec
		}
	}
	names := map[string]bool{}
	for _, e := range strings.Split(wslenv, ":") {
		n, _, _ := strings.Cut(e, "/")
		names[n] = true
	}
	add := wslenv
	for _, n := range []string{"REX_BLOCK", "REX_SESSION", "REX_CLIENT"} {
		if set[n] && !names[n] {
			if add != "" {
				add += ":"
			}
			add += n
		}
	}
	if add == wslenv {
		return env
	}
	return append(env, "WSLENV="+add)
}

// paneEnv are the variables a pane of Rex for Windows takes from this
// process. wsl.exe --exec gives a program WSL's default PATH, which has none of
// Nix's directories: on NixOS the pane would find neither kb nor the browser.
var paneEnv = []string{
	"PATH", "LOCALE_ARCHIVE",
	"KB", "KB_CHROME", "REX_CONFIG", "REX_WEB_SCALE",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME",
}

// paneCommand returns the command a new pane runs to run argv in directory
// cwd, and the directory to give Rex for it. Rex for Windows runs the pane's
// command on Windows, so there argv runs in this WSL distribution through
// wsl.exe. --exec starts it without a shell, so its arguments arrive as they
// are, & and $ included; it doesn't search PATH, so the program goes by its
// full path. env gives it this process's PATH and the other paneEnv.
func paneCommand(argv []string, cwd string) ([]string, string) {
	_, distro := cli()
	if distro == "" || len(argv) == 0 {
		return argv, cwd
	}
	if !filepath.IsAbs(argv[0]) {
		if p, err := exec.LookPath(argv[0]); err == nil {
			if abs, err := filepath.Abs(p); err == nil {
				argv = append([]string{abs}, argv[1:]...)
			}
		}
	}
	w := []string{"wsl.exe", "-d", distro}
	if cwd != "" {
		w = append(w, "--cd", cwd)
	}
	w = append(w, "--exec", "/usr/bin/env")
	for _, k := range paneEnv {
		if v := os.Getenv(k); v != "" {
			w = append(w, k+"="+v)
		}
	}
	return append(w, argv...), ""
}

// Path returns how the rex CLI names the local file p: p itself, or, for Rex
// for Windows' CLI, the file's Windows path (\\wsl.localhost\...).
func Path(p string) string {
	if _, distro := cli(); distro == "" {
		return p
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	out, err := exec.Command("wslpath", "-w", abs).Output()
	if err != nil {
		return p
	}
	return strings.TrimSpace(string(out))
}

// hint adds to a rex error what to do when this is a pane of Rex for Windows
// whose CLI wasn't found.
func hint(msg string) string {
	cliMu.Lock()
	noExe := cliNoExe
	cliMu.Unlock()
	if !noExe {
		return msg
	}
	return msg + " (this terminal belongs to Rex for Windows, which runs WSL in it; rex-web needs Rex for Windows' rex.com " +
		`to reach it, and it isn't on PATH: add %LOCALAPPDATA%\Superlogical\Rex to the Windows PATH)`
}
