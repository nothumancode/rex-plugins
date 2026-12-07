package rex

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// fakeCLIs puts a stand-in rex (WSL's, whose server has block:linux) and,
// with exe, a stand-in rex.com (Rex for Windows' CLI) on a PATH of their own.
// rex.com writes its arguments, one per line, and its REX_BLOCK and WSLENV
// to the file it returns.
func fakeCLIs(t *testing.T, exe bool) (dir, log string) {
	t.Helper()
	dir = t.TempDir()
	log = filepath.Join(dir, "rex.com.log")
	linux := `#!/bin/sh
case "$*" in
  *whoami*) printf '{"block_id":"block:linux","session_id":"session:linux"}\n' ;;
  *) printf 'Error: block target "%s" not found\n' "$REX_BLOCK" >&2; exit 3 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(linux), 0o755); err != nil {
		t.Fatal(err)
	}
	if exe {
		win := `#!/bin/sh
{ for a in "$@"; do printf '%s\n' "$a"; done; printf 'REX_BLOCK=%s\nWSLENV=%s\n' "$REX_BLOCK" "$WSLENV"; } > "` + log + `"
case "$*" in
  *whoami*) printf '{"block_id":"%s","session_id":"session:win"}\n' "$REX_BLOCK" ;;
  *) printf '{"block_ids":["block:new"],"window_id":"window:win"}\n' ;;
esac
`
		if err := os.WriteFile(filepath.Join(dir, "rex.com"), []byte(win), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir, log
}

// inPane sets the environment of a terminal: block REX_BLOCK, in WSL
// distribution distro ("" for none), with WSLENV wslenv.
func inPane(t *testing.T, path, block, distro, wslenv string) {
	t.Helper()
	t.Setenv("PATH", path)
	t.Setenv("REX_BLOCK", block)
	t.Setenv("REX_SERVER", "")
	t.Setenv("REX_SESSION", "")
	t.Setenv("REX_CLIENT", "")
	t.Setenv("WSL_DISTRO_NAME", distro)
	t.Setenv("WSLENV", wslenv)
	for _, k := range paneEnv[1:] {
		t.Setenv(k, "")
	}
	resetCLI(t)
}

func resetCLI(t *testing.T) {
	reset := func() {
		cliMu.Lock()
		cliResolved = false
		cliMu.Unlock()
		sessions = map[string]string{}
	}
	reset()
	t.Cleanup(reset)
}

func TestWindowsPaneRunsRexCom(t *testing.T) {
	dir, log := fakeCLIs(t, true)
	inPane(t, dir, "block:win", "NixOS", "COLORTERM:TERM_PROGRAM:REX_BLOCK")
	if got := Bin(); got != filepath.Join(dir, "rex.com") {
		t.Fatalf("Bin() = %q, want rex.com", got)
	}
	if !Windows() || !Available() {
		t.Fatalf("Windows() = %v, Available() = %v, want true", Windows(), Available())
	}

	url := "https://example.com/?a=1&b=$HOME"
	created, err := Open(Placement{Where: "right", Size: 40, Cwd: "/home/me/src"}, []string{"/home/me/.local/bin/rex-web", "view", "--", url})
	if err != nil {
		t.Fatal(err)
	}
	if created.BlockID != "block:new" {
		t.Errorf("created %+v", created)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	var args []string
	var env []string
	for _, l := range lines {
		if strings.HasPrefix(l, "REX_BLOCK=") || strings.HasPrefix(l, "WSLENV=") {
			env = append(env, l)
		} else {
			args = append(args, l)
		}
	}
	sep := 0
	for i, a := range args {
		if a == "--" {
			sep = i
			break
		}
	}
	if args[0] != "split" || !contains(args[:sep], "block:win") || contains(args[:sep], "-c") {
		t.Errorf("rex.com options = %q: want split -b block:win, and no -c (a WSL directory means nothing to Windows)", args[:sep])
	}
	want := []string{"wsl.exe", "-d", "NixOS", "--cd", "/home/me/src", "--exec", "/usr/bin/env", "PATH=" + dir, "/home/me/.local/bin/rex-web", "view", "--", url}
	if !reflect.DeepEqual(args[sep+1:], want) {
		t.Errorf("pane command = %q, want %q", args[sep+1:], want)
	}
	if !contains(env, "REX_BLOCK=block:win") {
		t.Errorf("rex.com saw %q, want REX_BLOCK=block:win", env)
	}
}

func TestWindowsPaneSessionAndFloat(t *testing.T) {
	dir, log := fakeCLIs(t, true)
	inPane(t, dir, "block:win", "Debian", "REX_BLOCK/u")
	// The stand-in rex.com answers for the REX_BLOCK it sees, so the block
	// asked about resolves only if REX_BLOCK reached Windows.
	if s := Session("block:other"); s != "session:win" {
		t.Errorf("Session = %q, want session:win", s)
	}
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "REX_BLOCK=block:other") {
		t.Errorf("rex.com whoami saw %q, want REX_BLOCK=block:other", b)
	}

	if _, err := Open(Placement{Where: "float", Cwd: "/tmp"}, []string{"/bin/rex-web", "view"}); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(log)
	if !strings.Contains(string(b), `"command":["wsl.exe","-d","Debian","--cd","/tmp","--exec","/usr/bin/env","PATH=`+dir+`","/bin/rex-web","view"]`) ||
		strings.Contains(string(b), `"cwd"`) {
		t.Errorf("new_layer got %s", b)
	}
}

func TestLinuxServerPaneRunsRex(t *testing.T) {
	dir, _ := fakeCLIs(t, true)
	// The server in WSL has the block: WSLENV came from somewhere else.
	inPane(t, dir, "block:linux", "NixOS", "REX_BLOCK")
	if Bin() != "rex" || Windows() {
		t.Fatalf("Bin() = %q, Windows() = %v, want rex", Bin(), Windows())
	}
	argv, cwd := paneCommand([]string{"rex-web", "view"}, "/home/me")
	if !reflect.DeepEqual(argv, []string{"rex-web", "view"}) || cwd != "/home/me" {
		t.Errorf("paneCommand = %q, %q", argv, cwd)
	}
}

func TestNotAWindowsPane(t *testing.T) {
	dir, _ := fakeCLIs(t, true)
	cases := map[string]func(){
		"not WSL":        func() { inPane(t, dir, "block:win", "", "REX_BLOCK") },
		"no WSLENV":      func() { inPane(t, dir, "block:win", "NixOS", "") },
		"other WSLENV":   func() { inPane(t, dir, "block:win", "NixOS", "COLORTERM:REX_BLOCKS") },
		"REX_SERVER set": func() { inPane(t, dir, "block:win", "NixOS", "REX_BLOCK"); t.Setenv("REX_SERVER", "unix:///x") },
		"no REX_BLOCK":   func() { inPane(t, dir, "", "NixOS", "REX_BLOCK") },
	}
	for name, set := range cases {
		set()
		if Bin() != "rex" {
			t.Errorf("%s: Bin() = %q, want rex", name, Bin())
		}
	}
}

func TestWindowsPaneWithoutRexCom(t *testing.T) {
	dir, _ := fakeCLIs(t, false)
	inPane(t, dir, "block:win", "NixOS", "REX_BLOCK")
	if Bin() != "rex" {
		t.Fatalf("Bin() = %q, want rex", Bin())
	}
	_, err := Run("split", "-b", "block:win")
	if err == nil || !strings.Contains(err.Error(), "not found") || !strings.Contains(err.Error(), `Superlogical\Rex`) {
		t.Errorf("error = %v, want rex's own and where rex.com is", err)
	}
}

func TestCrossEnv(t *testing.T) {
	got := crossEnv([]string{"PATH=/bin", "WSLENV=COLORTERM:REX_BLOCK/u", "REX_BLOCK=block:a", "REX_SESSION=session:b"})
	if got[len(got)-1] != "WSLENV=COLORTERM:REX_BLOCK/u:REX_SESSION" {
		t.Errorf("crossEnv = %q", got)
	}
	got = crossEnv([]string{"REX_BLOCK=block:a"})
	if got[len(got)-1] != "WSLENV=REX_BLOCK" {
		t.Errorf("crossEnv = %q", got)
	}
	env := []string{"WSLENV=REX_BLOCK", "REX_BLOCK=block:a"}
	if got := crossEnv(env); len(got) != len(env) {
		t.Errorf("crossEnv = %q, want it unchanged", got)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestWindowsPaneCommandFullPath(t *testing.T) {
	dir, _ := fakeCLIs(t, true)
	inPane(t, dir, "block:win", "NixOS", "REX_BLOCK")
	// WSL's default PATH has none of Nix's directories: the pane gets ours,
	// and the browser setting.
	t.Setenv("KB_CHROME", "/nix/store/x-chromium/bin/chromium")
	argv, cwd := paneCommand([]string{"rex", "x"}, "")
	want := []string{"wsl.exe", "-d", "NixOS", "--exec", "/usr/bin/env", "PATH=" + dir, "KB_CHROME=/nix/store/x-chromium/bin/chromium", filepath.Join(dir, "rex"), "x"}
	if !reflect.DeepEqual(argv, want) || cwd != "" {
		t.Errorf("paneCommand = %q, %q, want %q", argv, cwd, want)
	}
}

// pe returns the start of a Windows program for subsystem (2 GUI, 3 console).
func pe(subsystem uint16) []byte {
	b := make([]byte, 0x200)
	copy(b, "MZ")
	binary.LittleEndian.PutUint32(b[0x3c:], 0x80)
	copy(b[0x80:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(b[0x80+4+20+68:], subsystem)
	return b
}

func TestGUIProgram(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		data []byte
		gui  bool
	}{
		"gui.exe":     {pe(2), true},
		"console.com": {pe(3), false},
		"script":      {[]byte("#!/bin/sh\n"), false},
		"short":       {[]byte("MZ"), false},
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, c.data, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := guiProgram(p); got != c.gui {
			t.Errorf("guiProgram(%s) = %v, want %v", name, got, c.gui)
		}
	}
}

// Rex for Windows' rex.exe is the app, a GUI program: run as the CLI, each
// call opens and closes a rex-server.exe window. Only rex.com is run.
func TestWindowsPaneNeverRunsTheApp(t *testing.T) {
	dir, _ := fakeCLIs(t, false)
	if err := os.WriteFile(filepath.Join(dir, "rex.exe"), pe(2), 0o755); err != nil {
		t.Fatal(err)
	}
	inPane(t, dir, "block:win", "NixOS", "REX_BLOCK")
	if Bin() != "rex" {
		t.Fatalf("Bin() = %q, want rex: rex.exe is the GUI app", Bin())
	}

	dir, _ = fakeCLIs(t, true)
	if err := os.WriteFile(filepath.Join(dir, "rex.exe"), pe(3), 0o755); err != nil {
		t.Fatal(err)
	}
	inPane(t, dir, "block:win", "NixOS", "REX_BLOCK")
	if got := Bin(); got != filepath.Join(dir, "rex.com") {
		t.Fatalf("Bin() = %q, want rex.com before rex.exe", got)
	}
}
