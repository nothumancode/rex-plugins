// Package host installs t-rex and rex-dictate on another Rex host, through
// Rex itself: no SSH, and the host needs neither Go nor access to GitHub.
// It copies the programs for the host's kind of machine into ~/.local/bin
// there (this machine's own, one from the release on GitHub, or one built
// from source here), then runs the first one's install command there.
// rex-web's install HOST works the same way
// (plugins/web/cmd/rex-web/install.go).
package host

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"rex-plugins/t-rex/install"
	"rex-plugins/t-rex/rex"
	"rex-plugins/t-rex/sys"
)

// Program is one program to put in ~/.local/bin on the host.
type Program struct {
	Name string // t-rex or rex-dictate
	// Local is the program on this machine, sent when the host is the
	// same kind of machine ("" for none).
	Local string
	// Tag is the release on GitHub that has it for every kind of machine,
	// as Name-<goos>-<goarch>: t-rex-v0.1.0.
	Tag string
	// Module and Package build it from source here, for a kind of machine
	// the release lacks or when Local was built from source: the Go module
	// (rex-plugins/t-rex) and its main package in it (./cmd/t-rex).
	Module, Package string
	// Dev means Local was built from source, not by the release workflow,
	// so the release may differ from it: build from source for the host
	// too, when the source and Go are here.
	Dev bool
	// Mic means the program records through cgo, which a build from
	// source here for another kind of machine leaves out.
	Mic bool
}

// Install puts the programs on host, in ~/.local/bin there, then runs the
// first one there with args, such as install --no-pi.
func Install(name string, programs []Program, args []string, log install.Log) error {
	h, err := Open(name)
	if err != nil {
		return err
	}
	defer h.Close()
	fmt.Printf("%s: Rex on %s_%s\n", name, h.GOOS, h.GOARCH)

	work, err := os.MkdirTemp("", "rex-plugins-install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	for _, p := range programs {
		src, from, err := h.programFor(p, work, log)
		if err != nil {
			return err
		}
		if err := h.Put(src, ".local/bin/"+p.Name); err != nil {
			return err
		}
		log("ok", "~/.local/bin/%s on %s (%s)", p.Name, name, from)
	}

	fmt.Printf("Installing on %s…\n", name)
	out, status, err := h.Run("$HOME/.local/bin/"+programs[0].Name+" "+strings.Join(args, " "), 10*time.Minute)
	fmt.Print(indent(out))
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("%s %s on %s failed (exit status %d)", programs[0].Name, args[0], name, status)
	}
	return nil
}

// Uninstall runs program uninstall there, with args.
func Uninstall(name, program string, args []string) error {
	h, err := Open(name)
	if err != nil {
		return err
	}
	defer h.Close()
	cmd := `p=$(command -v ` + program + ` || echo "$HOME/.local/bin/` + program + `"); ` +
		`if [ ! -x "$p" ]; then echo "` + program + ` isn't installed here"; exit 3; fi; "$p" uninstall ` + strings.Join(args, " ")
	out, status, err := h.Run(cmd, 5*time.Minute)
	fmt.Print(indent(out))
	if err != nil {
		return err
	}
	if status != 0 {
		return fmt.Errorf("%s uninstall on %s failed (exit status %d)", program, name, status)
	}
	return nil
}

// Host is a Rex host reached with rex -S. Rex has no remote exec, so each
// command runs as the program of a new session there, whose screen is read
// until the command says it is done. Each session is removed afterwards,
// also when this program is interrupted.
type Host struct {
	Name         string
	GOOS, GOARCH string // as the host's Rex server says
	mu           sync.Mutex
	sessions     []string
	sig          chan os.Signal
}

// Open asks the host which kind of machine it is. Windows hosts are
// refused: the installer there is the program itself.
func Open(name string) (*Host, error) {
	if rex.Bin() == "" {
		return nil, fmt.Errorf("installing on %s needs the rex command", name)
	}
	h := &Host{Name: name}
	out, err := h.rex(30*time.Second, "api", "call", "server.version")
	if err != nil {
		return nil, fmt.Errorf("can't reach %s: is it in `rex hosts`, and connected? (%v)", name, err)
	}
	var v struct {
		Platform string `json:"platform"`
	}
	_ = json.Unmarshal(out, &v)
	goos, goarch, ok := strings.Cut(v.Platform, "_")
	if !ok {
		return nil, fmt.Errorf("%s answered server.version with %q, which names no platform", name, out)
	}
	if goos == "windows" {
		return nil, fmt.Errorf("%s runs Windows: install there with the Windows program from the release (%s), as the README says", name, ReleasesPage)
	}
	h.GOOS, h.GOARCH = goos, goarch
	// Interrupted, it removes the sessions it opened there before leaving.
	sig := make(chan os.Signal, 1)
	h.sig = sig
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		if _, ok := <-sig; ok {
			h.closeSessions()
			os.Exit(130)
		}
	}()
	return h, nil
}

// Close removes the sessions still open on the host.
func (h *Host) Close() {
	h.mu.Lock()
	sig := h.sig
	h.sig = nil
	h.mu.Unlock()
	if sig != nil {
		signal.Stop(sig)
		close(sig)
	}
	h.closeSessions()
}

func (h *Host) closeSessions() {
	h.mu.Lock()
	sessions := h.sessions
	h.sessions = nil
	h.mu.Unlock()
	for _, s := range sessions {
		_, _ = h.rex(30*time.Second, "session", "kill", s)
	}
}

// rex runs rex -S HOST with args, for at most limit.
func (h *Host) rex(limit time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, rex.Bin(), append([]string{"-S", h.Name}, args...)...)
	cmd.Env = sys.Env()
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("rex %s: timed out", args[0])
	}
	if err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.Bytes(), fmt.Errorf("rex %s: %s", args[0], msg)
	}
	return out.Bytes(), nil
}

// programFor returns the program p for the host's kind of machine, and
// where it came from.
func (h *Host) programFor(p Program, work string, log install.Log) (path, from string, err error) {
	if p.Local != "" && h.GOOS == runtime.GOOS && h.GOARCH == runtime.GOARCH && portable(p.Local, h.GOOS) {
		return p.Local, "this machine's", nil
	}
	src := SourceDir(p.Module)
	_, gerr := exec.LookPath("go")
	canBuild := src != "" && p.Package != "" && gerr == nil
	if p.Dev && canBuild {
		return h.build(p, src, work, log)
	}
	if p.Tag != "" {
		fmt.Printf("Getting %s for %s_%s from the release %s…\n", p.Name, h.GOOS, h.GOARCH, p.Tag)
		path, err := Fetch(p.Tag, p.Name+"-"+h.GOOS+"-"+h.GOARCH, work)
		if err == nil {
			return path, "from the release " + p.Tag, nil
		}
		if !canBuild {
			return "", "", err
		}
		log("note", "%v", err)
	}
	if canBuild {
		return h.build(p, src, work, log)
	}
	return "", "", fmt.Errorf("no %s for %s_%s: it isn't released, and building it needs Go and its source (run this from a copy of the repository)", p.Name, h.GOOS, h.GOARCH)
}

// build builds p from source for the host, without cgo, so it runs on any
// machine of that kind.
func (h *Host) build(p Program, src, work string, log install.Log) (string, string, error) {
	fmt.Printf("Building %s for %s_%s from source…\n", p.Name, h.GOOS, h.GOARCH)
	exe := filepath.Join(work, p.Name+"-"+h.GOOS+"-"+h.GOARCH)
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", exe, p.Package)
	cmd.Dir = src
	cmd.Env = append(sys.Env(), "CGO_ENABLED=0", "GOOS="+h.GOOS, "GOARCH="+h.GOARCH)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("building %s for %s_%s: %v", p.Name, h.GOOS, h.GOARCH, err)
	}
	if p.Mic && h.GOOS != "linux" {
		log("note", "%s built here for %s has no microphone: install it there to record there", p.Name, h.GOOS)
	}
	return exe, "built from source here", nil
}

// portable reports whether the program at path runs on any machine of its
// kind. On Linux, one linked to the C library (rex-dictate built with the
// microphone) runs only where that library is, which NixOS hasn't.
func portable(path, goos string) bool {
	if goos != "linux" {
		return true
	}
	f, err := elf.Open(path)
	if err != nil {
		return true // not a program we can read: leave it to the host
	}
	defer f.Close()
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP {
			return false
		}
	}
	return true
}

// SourceDir finds the source of the Go module mod (rex-plugins/t-rex) from
// the working directory: in it, under it or above it. In the repository
// it is plugins/<name>.
func SourceDir(mod string) string {
	if mod == "" {
		return ""
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	name := mod[strings.LastIndex(mod, "/")+1:]
	for d := dir; ; d = filepath.Dir(d) {
		for _, c := range []string{d, filepath.Join(d, name), filepath.Join(d, "plugins", name)} {
			b, err := os.ReadFile(filepath.Join(c, "go.mod"))
			if err == nil && firstLine(b) == "module "+mod {
				return c
			}
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

func firstLine(b []byte) string {
	s, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(s)
}

// start runs argv in a new session on the host, and returns the session's
// name and its terminal.
func (h *Host) start(argv ...string) (name, block string, err error) {
	name = fmt.Sprintf("rex-plugins-install-%d-%d", os.Getpid(), rand.Intn(1<<30))
	out, err := h.rex(time.Minute, append([]string{"new", name, "--json", "--"}, argv...)...)
	if err != nil {
		return "", "", fmt.Errorf("can't start a terminal on %s: %v", h.Name, err)
	}
	h.mu.Lock()
	h.sessions = append(h.sessions, name)
	h.mu.Unlock()
	var s struct {
		Windows []struct {
			Blocks []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := json.Unmarshal(out, &s); err != nil || len(s.Windows) == 0 || len(s.Windows[0].Blocks) == 0 {
		return name, "", fmt.Errorf("rex new on %s: unexpected answer %q", h.Name, out)
	}
	return name, s.Windows[0].Blocks[0], nil
}

func (h *Host) kill(name string) {
	_, _ = h.rex(30*time.Second, "session", "kill", name)
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, s := range h.sessions {
		if s == name {
			h.sessions = append(h.sessions[:i], h.sessions[i+1:]...)
			break
		}
	}
}

// waitFor reads the terminal until a line matches done, and returns the
// screen.
func (h *Host) waitFor(block string, done *regexp.Regexp, limit time.Duration) (string, bool) {
	var screen string
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(time.Second) {
		out, err := h.rex(30*time.Second, "capture", "-b", block, "--trim", "--unwrap")
		if err != nil {
			continue
		}
		screen = string(out)
		if done.MatchString(screen) {
			return screen, true
		}
	}
	return screen, false
}

var exitLine = regexp.MustCompile(`(?m)^REX-PLUGINS-EXIT-(\d+)\s*$`)

// shell runs a script in a login shell, bash where there is one, so that
// it finds what the host's own shells find.
const shell = `if command -v bash >/dev/null 2>&1; then exec bash -lc "$1"; else exec sh -lc "$1"; fi`

// Run runs a shell command on the host and returns what it printed and its
// exit status.
func (h *Host) Run(command string, limit time.Duration) (string, int, error) {
	name, block, err := h.start("sh", "-c", shell, "sh", "(\n"+command+"\n); echo REX-PLUGINS-EXIT-$?; exec sleep 3600")
	if name != "" {
		defer h.kill(name)
	}
	if err != nil {
		return "", 0, err
	}
	screen, ok := h.waitFor(block, exitLine, limit)
	if !ok {
		return screen, 0, fmt.Errorf("%q on %s didn't finish in %s", command, h.Name, limit)
	}
	m := exitLine.FindAllStringSubmatch(screen, -1)
	status, _ := strconv.Atoi(m[len(m)-1][1])
	return strings.TrimRight(exitLine.ReplaceAllString(screen, ""), "\n") + "\n", status, nil
}

var hashLine = regexp.MustCompile(`(?m)^([0-9a-f]{64})\b`)

// Put copies the program src to dst, a path under the home directory on
// the host, and checks what arrived. It replaces a program already there
// by renaming over it, so one that is running carries on.
func (h *Host) Put(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	want := hex.EncodeToString(sum[:])
	part := "$HOME/" + dst + ".part"
	hash := `{ sha256sum "` + part + `" 2>/dev/null || shasum -a 256 "` + part + `"; }`
	if _, _, err := h.Run(`mkdir -p "$(dirname "$HOME/`+dst+`")"`, time.Minute); err != nil {
		return err
	}
	var got string
	if _, err := h.rex(10*time.Minute, "cp", src, ":"+dst+".part"); err == nil {
		out, _, err := h.Run(`chmod +x "`+part+`" && `+hash+` && mv "`+part+`" "$HOME/`+dst+`"`, time.Minute)
		if err != nil {
			return err
		}
		if m := hashLine.FindAllStringSubmatch(out, -1); len(m) > 0 {
			got = m[len(m)-1][1]
		}
	} else {
		// Servers before `rex cp`: type the file, compressed and in base64,
		// into a terminal there that decodes it.
		var gz bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&gz, gzip.BestCompression)
		_, _ = zw.Write(b)
		_ = zw.Close()
		data := base64.StdEncoding.EncodeToString(gz.Bytes())
		script := fmt.Sprintf(`stty raw -echo; head -c %d | base64 -d | gunzip > "%s"; stty sane; `+
			`chmod +x "%s"; echo; %s | cut -d' ' -f1; mv "%s" "$HOME/%s"; echo REX-PLUGINS-COPIED; exec sleep 3600`,
			len(data), part, part, hash, part, dst)
		name, block, err := h.start("sh", "-c", script)
		if name != "" {
			defer h.kill(name)
		}
		if err != nil {
			return err
		}
		time.Sleep(2 * time.Second)
		chunk := filepath.Join(os.TempDir(), fmt.Sprintf("rex-plugins-chunk-%d.json", os.Getpid()))
		defer os.Remove(chunk)
		for i := 0; i < len(data); i += 200000 {
			j, _ := json.Marshal(map[string]string{"data": data[i:min(i+200000, len(data))]})
			if err := os.WriteFile(chunk, j, 0o600); err != nil {
				return err
			}
			if _, err := h.rex(time.Minute, "block", "call", "-b", block, "write", "@"+chunk); err != nil {
				return fmt.Errorf("copying %s to %s: %v", filepath.Base(src), h.Name, err)
			}
		}
		screen, _ := h.waitFor(block, regexp.MustCompile(`(?m)^REX-PLUGINS-COPIED`), time.Minute)
		if m := hashLine.FindAllStringSubmatch(screen, -1); len(m) > 0 {
			got = m[len(m)-1][1]
		}
	}
	if got != want {
		if got == "" {
			got = "missing"
		}
		return errors.New("copying " + filepath.Base(src) + " to " + h.Name + " failed (checksum " + got + ")")
	}
	return nil
}

func indent(s string) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return ""
	}
	return "  " + strings.ReplaceAll(s, "\n", "\n  ") + "\n"
}
