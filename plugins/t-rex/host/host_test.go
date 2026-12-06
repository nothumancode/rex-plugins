package host

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeHost points rex at testdata/fake-rex, whose host is this machine
// with its own home directory and only the system's programs, and returns
// that home and the fake's state. HOME is that home here too, so nothing
// a test runs can reach the real one's programs or config.
func fakeHost(t *testing.T, platform string) (home, state string) {
	t.Helper()
	for _, p := range []string{"bash", "python3"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skipf("the fake rex needs %s", p)
		}
	}
	fake, err := filepath.Abs("../testdata/fake-rex")
	if err != nil {
		t.Fatal(err)
	}
	home, state = t.TempDir(), t.TempDir()
	t.Setenv("REX_DICTATE_REX", fake)
	t.Setenv("FAKE_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("FAKE_DIR", state)
	t.Setenv("FAKE_PLATFORM", platform)
	return home, state
}

// program writes a stand-in program: a script that records how it was run
// in $HOME/ran.
func program(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n# "+name+"\necho \"$(basename \"$0\") $*\" >> \"$HOME/ran\"\necho \"ran $*\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func quiet(string, string, ...any) {}

// sessionsClosed checks that every session the install opened was killed.
func sessionsClosed(t *testing.T, state string) {
	t.Helper()
	pids, _ := filepath.Glob(filepath.Join(state, "*.pid"))
	killed, _ := os.ReadFile(filepath.Join(state, "killed"))
	if n := strings.Count(string(killed), "\n"); n != len(pids) || n == 0 {
		t.Errorf("%d sessions opened, %d killed", len(pids), n)
	}
}

func here() string { return runtime.GOOS + "_" + runtime.GOARCH }

func TestInstallSameKindSendsThisMachinesProgram(t *testing.T) {
	home, state := fakeHost(t, here())
	src := t.TempDir()
	local := program(t, src, "t-rex")
	p := Program{Name: "t-rex", Local: local, Tag: "t-rex-v0.0.0"}
	if err := Install("testhost", []Program{p}, []string{"install", "--no-pi"}, quiet); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(local)
	got, err := os.ReadFile(filepath.Join(home, ".local/bin/t-rex"))
	if err != nil || string(got) != string(want) {
		t.Fatalf("~/.local/bin/t-rex on the host: %q, %v", got, err)
	}
	ran, _ := os.ReadFile(filepath.Join(home, "ran"))
	if strings.TrimSpace(string(ran)) != "t-rex install --no-pi" {
		t.Fatalf("ran on the host: %q", ran)
	}
	if _, err := os.Stat(filepath.Join(home, ".local/bin/t-rex.part")); err == nil {
		t.Error("t-rex.part left on the host")
	}
	sessionsClosed(t, state)
}

// release serves files as the release tag, with their SHA256SUMS; bad
// names a file whose checksum is listed wrong.
func release(t *testing.T, tag string, files map[string]string, bad string) {
	t.Helper()
	var sums strings.Builder
	for name, body := range files {
		sum := sha256.Sum256([]byte(body))
		s := hex.EncodeToString(sum[:])
		if name == bad {
			s = strings.Repeat("0", 64)
		}
		fmt.Fprintf(&sums, "%s  %s\n", s, name)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, "/"+tag+"/")
		switch {
		case ok && name == "SHA256SUMS":
			fmt.Fprint(w, sums.String())
		case ok && files[name] != "":
			fmt.Fprint(w, files[name])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("REX_PLUGINS_RELEASES", srv.URL)
}

func TestInstallOtherKindFromTheRelease(t *testing.T) {
	home, state := fakeHost(t, "linux_riscv64")
	script := "#!/bin/sh\necho \"$(basename \"$0\") $*\" >> \"$HOME/ran\"\n"
	release(t, "rex-dictate-v9.9.9", map[string]string{
		"rex-dictate-linux-riscv64": script + "# rex-dictate\n",
		"t-rex-linux-riscv64":       script + "# t-rex\n",
	}, "")
	src := t.TempDir()
	programs := []Program{
		{Name: "rex-dictate", Local: program(t, src, "rex-dictate"), Tag: "rex-dictate-v9.9.9"},
		{Name: "t-rex", Local: program(t, src, "t-rex"), Tag: "rex-dictate-v9.9.9"},
	}
	if err := Install("testhost", programs, []string{"install"}, quiet); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"rex-dictate", "t-rex"} {
		b, err := os.ReadFile(filepath.Join(home, ".local/bin", name))
		if err != nil || !strings.HasSuffix(string(b), "# "+name+"\n") || strings.Contains(string(b), "ran $*") {
			t.Errorf("%s on the host isn't the release's: %q, %v", name, b, err)
		}
	}
	ran, _ := os.ReadFile(filepath.Join(home, "ran"))
	if strings.TrimSpace(string(ran)) != "rex-dictate install" {
		t.Fatalf("ran on the host: %q", ran)
	}
	sessionsClosed(t, state)
}

func TestInstallRefusesABadChecksumAndAMissingRelease(t *testing.T) {
	fakeHost(t, "linux_riscv64")
	release(t, "t-rex-v9.9.9", map[string]string{"t-rex-linux-riscv64": "#!/bin/sh\n"}, "t-rex-linux-riscv64")
	p := Program{Name: "t-rex", Tag: "t-rex-v9.9.9"}
	err := Install("testhost", []Program{p}, []string{"install"}, quiet)
	if err == nil || !strings.Contains(err.Error(), "doesn't match its checksum") {
		t.Fatalf("bad checksum: %v", err)
	}
	p.Tag = "t-rex-v0.0.1"
	err = Install("testhost", []Program{p}, []string{"install"}, quiet)
	if err == nil || !strings.Contains(err.Error(), "isn't released") {
		t.Fatalf("missing release: %v", err)
	}
}

func TestInstallRefusesWindows(t *testing.T) {
	fakeHost(t, "windows_amd64")
	err := Install("winhost", []Program{{Name: "t-rex"}}, []string{"install"}, quiet)
	if err == nil || !strings.Contains(err.Error(), "runs Windows") {
		t.Fatalf("%v", err)
	}
}

func TestInstallReportsAFailureThere(t *testing.T) {
	_, state := fakeHost(t, here())
	p := filepath.Join(t.TempDir(), "t-rex")
	os.WriteFile(p, []byte("#!/bin/sh\necho no config here\nexit 4\n"), 0o755)
	err := Install("testhost", []Program{{Name: "t-rex", Local: p}}, []string{"install"}, quiet)
	if err == nil || !strings.Contains(err.Error(), "exit status 4") {
		t.Fatalf("%v", err)
	}
	sessionsClosed(t, state)
}

func TestUninstall(t *testing.T) {
	home, state := fakeHost(t, here())
	if err := Uninstall("testhost", "t-rex", []string{"--no-reload"}); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("nothing installed: %v", err)
	}
	os.MkdirAll(filepath.Join(home, ".local/bin"), 0o755)
	program(t, filepath.Join(home, ".local/bin"), "t-rex")
	if err := Uninstall("testhost", "t-rex", []string{"--no-reload"}); err != nil {
		t.Fatal(err)
	}
	ran, _ := os.ReadFile(filepath.Join(home, "ran"))
	if strings.TrimSpace(string(ran)) != "t-rex uninstall --no-reload" {
		t.Fatalf("ran on the host: %q", ran)
	}
	sessionsClosed(t, state)
}

func TestPortable(t *testing.T) {
	script := program(t, t.TempDir(), "t-rex")
	if !portable(script, "linux") || !portable(script, "darwin") {
		t.Error("a script is left to the host")
	}
	if runtime.GOOS == "linux" && portable("/bin/sh", "linux") {
		t.Error("/bin/sh, linked to the C library, counts as portable")
	}
}

func TestSourceDir(t *testing.T) {
	wd, _ := os.Getwd() // plugins/t-rex/host
	want, _ := filepath.Abs("..")
	if got := SourceDir("rex-plugins/t-rex"); got != want {
		t.Fatalf("from %s: %s, want %s", wd, got, want)
	}
	t.Chdir(filepath.Dir(filepath.Dir(want))) // the repository's root
	if got := SourceDir("rex-plugins/t-rex"); got != want {
		t.Fatalf("from the root: %s", got)
	}
	if got := SourceDir("rex-plugins/dictation"); got != filepath.Join(filepath.Dir(want), "dictation") {
		t.Fatalf("dictation from the root: %s", got)
	}
	t.Chdir(t.TempDir())
	if got := SourceDir("rex-plugins/t-rex"); got != "" {
		t.Fatalf("elsewhere: %s", got)
	}
}

func TestParseSums(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	m := parseSums(a + "  t-rex-linux-amd64\n" + b + " *t-rex-darwin-arm64\nshort  x\n")
	if len(m) != 2 || m["t-rex-linux-amd64"] != a || m["t-rex-darwin-arm64"] != b {
		t.Fatalf("%v", m)
	}
}
