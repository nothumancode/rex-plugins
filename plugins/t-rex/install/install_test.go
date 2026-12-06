package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func quiet(string, string, ...any) {}

// sandbox points the config, state, Rex and shell folders into a
// temporary home.
func sandbox(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("T_REX_STATE_DIR", filepath.Join(home, "state"))
	t.Setenv("T_REX_CONFIG_DIR", filepath.Join(home, ".config", "t-rex"))
	t.Setenv("REX_CONFIG", filepath.Join(home, ".config", "rex", "init.lua"))
	t.Setenv("ZDOTDIR", "")
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(home, ".pi", "agent"))
	return home
}

func TestPluginThenRemove(t *testing.T) {
	sandbox(t)
	mine := "-- my config\nrex.bind(\"cmd+e\", \"pane.zoom\")\n"
	if err := os.MkdirAll(filepath.Dir(InitLua()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(InitLua(), []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"t-rex", "rex-dictate"} {
		if err := Plugin(name, "-- "+name+"\n", quiet); err != nil {
			t.Fatal(err)
		}
	}
	// What the user adds after installing stays.
	f, _ := os.OpenFile(InitLua(), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("rex.bind(\"f6\", \"t_rex_as_sql\")\n")
	f.Close()

	if err := RemovePlugin("rex-dictate", quiet); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(InitLua())
	if strings.Contains(string(data), "rex-dictate") || !strings.Contains(string(data), "-- t-rex: begin") {
		t.Fatalf("after removing rex-dictate:\n%s", data)
	}
	if _, err := os.Stat(LuaPath("rex-dictate")); !os.IsNotExist(err) {
		t.Fatalf("rex-dictate.lua is still there: %v", err)
	}
	if err := RemovePlugin("t-rex", quiet); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(InitLua())
	if want := mine + "rex.bind(\"f6\", \"t_rex_as_sql\")\n"; string(data) != want {
		t.Fatalf("init.lua is not as it was:\n%q\nwant\n%q", data, want)
	}
	// Again, with nothing to do.
	if err := RemovePlugin("t-rex", quiet); err != nil {
		t.Fatal(err)
	}
}

func TestWithoutPluginOnly(t *testing.T) {
	text := includeBlock("t-rex")
	if out, found := WithoutPlugin(text, "t-rex"); !found || out != "" {
		t.Fatalf("got %q, %v", out, found)
	}
	if _, found := WithoutPlugin("-- nothing\n", "t-rex"); found {
		t.Fatal("found a block that isn't there")
	}
}

func TestShellHookThenRemove(t *testing.T) {
	home := sandbox(t)
	rc := filepath.Join(home, ".zshrc")
	mine := "export EDITOR=vi\n"
	os.WriteFile(rc, []byte(mine), 0o644)
	if err := ShellHook("zsh", "/opt/t-rex", quiet); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(rc); !strings.Contains(string(data), hookTag) {
		t.Fatalf("no hook:\n%s", data)
	}
	if err := RemoveShellHooks(quiet); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(rc); string(data) != mine {
		t.Fatalf("rc file not as it was: %q", data)
	}
}

func TestRemovePiOnlyOurs(t *testing.T) {
	sandbox(t)
	path := PiExtension()
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte("// someone else's t-rex.ts\n"), 0o644)
	if err := RemovePi(quiet); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("removed an extension that isn't t-rex's")
	}
	os.WriteFile(path, []byte(piTag+" ours\n"), 0o644)
	if err := RemovePi(quiet); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("t-rex's extension is still there")
	}
}

func TestCopyProgram(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), Exe("t-rex-linux-amd64"))
	os.WriteFile(src, []byte("new"), 0o755)
	dst := filepath.Join(dir, Exe("t-rex"))
	os.WriteFile(dst, []byte("old"), 0o755)
	before, _ := os.Stat(dst)

	got, err := copyProgram(src, "t-rex", dir, quiet)
	if err != nil || got != dst {
		t.Fatalf("got %q, %v", got, err)
	}
	data, _ := os.ReadFile(dst)
	after, _ := os.Stat(dst)
	if string(data) != "new" {
		t.Fatalf("content %q", data)
	}
	if runtime.GOOS != "windows" && os.SameFile(before, after) {
		t.Fatal("the old file was written into, not replaced")
	}
	if runtime.GOOS != "windows" && after.Mode().Perm()&0o111 == 0 {
		t.Fatalf("not executable: %v", after.Mode())
	}
	// Installing the installed copy leaves it be.
	if got, err := copyProgram(dst, "t-rex", dir, quiet); err != nil || got != dst {
		t.Fatalf("again: %q, %v", got, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("left files behind: %v", entries)
	}
}

func TestBeside(t *testing.T) {
	dl, bin := t.TempDir(), t.TempDir()
	self := filepath.Join(dl, Exe("rex-dictate-linux-amd64"))
	os.WriteFile(self, nil, 0o755)
	os.WriteFile(filepath.Join(bin, Exe("t-rex")), nil, 0o755)
	if got := Beside(self, "rex-dictate", "t-rex", bin); len(got) != 1 || got[0] != filepath.Join(bin, Exe("t-rex")) {
		t.Fatalf("only installed: %v", got)
	}
	os.WriteFile(filepath.Join(dl, Exe("t-rex-linux-amd64")), nil, 0o755)
	if got := Beside(self, "rex-dictate", "t-rex", bin); len(got) != 2 || got[0] != filepath.Join(dl, Exe("t-rex-linux-amd64")) {
		t.Fatalf("downloaded first: %v", got)
	}
}

func TestRemovesABlockSetupAdded(t *testing.T) {
	old := "-- mine\n\n-- t-rex: begin (added by `t-rex setup`)\ndo\nend\n-- t-rex: end\n"
	if !hasBlock(old, "t-rex") {
		t.Fatal("setup's block not recognised")
	}
	if out, found := WithoutPlugin(old, "t-rex"); !found || out != "-- mine\n" {
		t.Fatalf("got %q, %v", out, found)
	}
}
