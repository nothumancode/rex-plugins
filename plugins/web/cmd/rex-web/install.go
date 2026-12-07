package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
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

	"rex-plugins/web/internal/browser"
	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/engine"
	"rex-plugins/web/internal/release"
	"rex-plugins/web/internal/rex"
)

const installUsage = `usage: rex-web install [--upstream-kb] [HOST]

Installs rex-web on this machine, or on HOST: a Rex host by its label in
"rex hosts" (a Linux server, Rex in WSL, another Mac), reached through Rex
itself, no SSH. Running it again updates what it installed to this
rex-web's version. Neither machine needs Go or Rust: rex-web and kb for
each kind of machine come from rex-web's release on GitHub.

  1. rex-web, into ~/.local/bin (installed with Nix, it stays where Nix
     put it)
  2. kb, which draws the pages: rex-web's own, built from KittyBrowser's
     source with rex-web's patch, which adds rex-web's items to the web
     view's ⋮ menu. It goes in ~/.local/share/rex-web/kb (with Nix, Nix's)
  3. on NixOS with no browser, Chromium, through Nix (nixpkgs#chromium),
     linked from ~/.local/share/rex-web/chromium
  4. the Web actions, keys and palette entries in Rex, and the agent skill
     (rex-web setup)
  5. a check of it all (rex-web doctor)

Pages are drawn on the machine that runs the session, so install it on each
machine that runs your Rex sessions; Rex for Mac, Windows and iOS only show
them.

  --upstream-kb  install KittyBrowser's own kb instead (Homebrew on a Mac,
                 else its GitHub release), whose menu lacks those items; a
                 kb installed before stays in use until you delete
                 ~/.local/share/rex-web/kb
`

type installOpts struct {
	upstreamKB bool // KittyBrowser's kb instead of rex-web's
	keepKB     bool // install HOST has put kb in place already
}

func runInstall(args []string) int {
	var o installOpts
	host := ""
	for _, a := range args {
		switch {
		case a == "-h" || a == "--help" || a == "help":
			fmt.Print(installUsage)
			return 0
		case a == "--upstream-kb":
			o.upstreamKB = true
		case a == "--keep-kb":
			o.keepKB = true
		case strings.HasPrefix(a, "-") || host != "":
			fmt.Fprint(os.Stderr, installUsage)
			return 2
		default:
			host = a
		}
	}
	if host != "" {
		return installOn(host, o)
	}
	return installHere(o)
}

// fromNix reports whether path is in the Nix store.
func fromNix(path string) bool { return strings.HasPrefix(path, "/nix/store/") }

// installHere installs rex-web, kb, the actions and the skill on this
// machine.
func installHere(o installOpts) int {
	home, _ := os.UserHomeDir()
	bin := filepath.Join(home, ".local", "bin")
	dest := filepath.Join(bin, "rex-web")
	self := selfPath()
	real, err := filepath.EvalSymlinks(dest)
	switch {
	case fromNix(self):
		fmt.Printf("ok    rex-web from Nix: %s\n", self)
		if err == nil && real != self {
			fmt.Printf("note  %s is another rex-web, which a shell may find first: delete it to use Nix's\n", dest)
		}
	case err == nil && real == self:
		fmt.Printf("ok    rex-web is %s\n", dest)
	default:
		b, err := os.ReadFile(self)
		if err != nil {
			return fail("%v", err)
		}
		if err := writeFile(dest, string(b), 0o755); err != nil {
			return fail("%v", err)
		}
		fmt.Printf("ok    %s\n", dest)
	}

	upstream := o.upstreamKB
	built := config.BuiltKB()
	switch {
	case upstream:
	case engine.BundledKB != "" && isExecutable(engine.BundledKB):
		fmt.Printf("ok    kb from Nix: %s\n", engine.BundledKB)
	case o.keepKB && isExecutable(built):
		fmt.Printf("ok    %s\n", built)
	case kbCurrent(built):
		fmt.Printf("ok    %s, with rex-web's patches (installed before)\n", built)
	default:
		platform, ok := release.GoPlatform(runtime.GOOS, runtime.GOARCH)
		if !ok {
			return fail("rex-web isn't released for %s/%s", runtime.GOOS, runtime.GOARCH)
		}
		from, err := kbFor(platform, "", built)
		switch {
		case err == nil:
			fmt.Printf("ok    %s, with rex-web's patches (%s)\n", built, from)
		case isExecutable(built):
			fmt.Printf("note  %v\nnote  keeping %s, from an earlier rex-web install\n", err, built)
		default:
			fmt.Printf("note  %v\nnote  installing KittyBrowser's kb instead: the web view's ⋮ menu won't have rex-web's items (New tab, Copy page…)\n", err)
			upstream = true
		}
	}
	if upstream {
		p, err := installUpstreamKB()
		if err != nil {
			return fail("%v", err)
		}
		fmt.Printf("ok    kb: %s\n", p)
	}

	installChromium()

	fmt.Println("Adding the Web actions and the agent skill…")
	if code := runSetup(nil); code != 0 {
		return code
	}
	fmt.Println()
	code := runDoctor(nil)
	if !fromNix(self) && !strings.Contains(":"+os.Getenv("PATH")+":", ":"+bin+":") {
		fmt.Printf("\nTo run rex-web in a shell, add %s to your PATH (the Web actions work without it):\n"+
			"  echo 'export PATH=\"$HOME/.local/bin:$PATH\"' >> ~/.zshrc   # or ~/.bashrc\n", bin)
	}
	return code
}

// installChromium gets Chromium through Nix on NixOS when no other browser is
// there, or updates the one it got before. NixOS has a browser only if its
// configuration adds one, and kb draws nothing without one. Elsewhere rex-web
// doctor says what to install.
func installChromium() {
	p, err := browser.FindChrome()
	if err == nil && p != config.FetchedChromium() {
		return
	}
	if _, err := os.Stat("/etc/NIXOS"); err != nil {
		return
	}
	nix, err := exec.LookPath("nix")
	if err != nil {
		fmt.Println("note  no browser, and no nix command to get Chromium with: add chromium to environment.systemPackages or home.packages")
		return
	}
	fmt.Println("Getting Chromium through Nix, for kb (NixOS has no browser here)…")
	link := config.ChromiumLink()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		fmt.Printf("note  %v\n", err)
		return
	}
	// --max-jobs 0: Chromium only comes from a binary cache. Built from
	// source it takes hours and can stall the machine.
	cmd := exec.Command(nix, "--extra-experimental-features", "nix-command flakes",
		"build", "nixpkgs#chromium", "--max-jobs", "0", "--out-link", link)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		if isExecutable(config.FetchedChromium()) {
			fmt.Printf("note  updating Chromium through Nix: %v; keeping the one from before\n", err)
		} else {
			fmt.Printf("note  getting Chromium through Nix: %v; add chromium to environment.systemPackages or home.packages\n", err)
		}
		return
	}
	fmt.Printf("ok    Chromium from nixpkgs: %s\n", config.FetchedChromium())
}

// rexWebFor returns a rex-web for another kind of machine: built from
// source when this rex-web is (it may differ from its version's release)
// and Go and the source are here, else from the release.
func rexWebFor(platform, goos, goarch, work string) (string, error) {
	if build == "" {
		if src := sourceDir(); src != "" {
			if _, err := exec.LookPath("go"); err == nil {
				fmt.Printf("Building rex-web for %s from source…\n", platform)
				exe := filepath.Join(work, "rex-web")
				cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", exe, "./cmd/rex-web")
				cmd.Dir = src
				cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+goarch)
				cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
				if err := cmd.Run(); err != nil {
					return "", fmt.Errorf("building rex-web for %s: %v", platform, err)
				}
				return exe, nil
			}
		}
	}
	rel, err := openRelease()
	if err != nil {
		return "", fmt.Errorf("rex-web for %s comes from rex-web %s's release: %v", platform, version, err)
	}
	fmt.Printf("Getting rex-web for %s from rex-web %s's release…\n", platform, version)
	return rel.Fetch("rex-web-" + platform)
}

// installOn installs rex-web on another Rex host: it copies rex-web and kb
// there, then runs rex-web install there.
func installOn(host string, o installOpts) int {
	if !rex.Found() {
		return fail("installing on %s needs the rex command", host)
	}
	h := &remote{host: host}
	defer h.close()
	// Interrupted, it removes the sessions it opened there before leaving.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sig)
	go func() {
		if _, ok := <-sig; ok {
			h.close()
			os.Exit(130)
		}
	}()

	fmt.Printf("Looking at %s…\n", host)
	out, status, err := h.run(`echo "os=$(uname -s)"; echo "arch=$(uname -m)"; [ -e /etc/NIXOS ] && echo nixos=1; `+
		`grep -qi microsoft /proc/version 2>/dev/null && echo wsl=1; `+
		`cat ~/.local/share/rex-web/kb/kb.stamp 2>/dev/null | sed 's/^/stamp=/'; mkdir -p ~/.local/bin ~/.local/share/rex-web/kb`, time.Minute)
	if err != nil {
		return fail("can't run commands on %s: %v", host, err)
	}
	if status != 0 {
		return fail("can't run commands on %s:\n%s", host, out)
	}
	f := parseFacts(out)
	platform, ok := release.Platform(f["os"], f["arch"])
	if !ok {
		if f["os"] != "Linux" && f["os"] != "Darwin" {
			return fail("%s runs %q; rex-web needs macOS or Linux (on Windows, run Rex's server in WSL)", host, f["os"])
		}
		return fail("%s is %s; kb has no build for it", host, f["arch"])
	}
	goos := strings.ToLower(f["os"])
	goarch := "amd64"
	if strings.HasSuffix(platform, "arm64") || strings.HasSuffix(platform, "aarch64") {
		goarch = "arm64"
	}
	kind := f["os"] + " " + f["arch"]
	if f["nixos"] != "" {
		kind += ", NixOS"
	}
	if f["wsl"] != "" {
		kind += ", WSL"
	}
	fmt.Printf("%s: %s\n", host, kind)

	work, err := os.MkdirTemp("", "rex-web-install-")
	if err != nil {
		return fail("%v", err)
	}
	defer os.RemoveAll(work)

	// rex-web for HOST: this one when HOST is of the same kind.
	exe := selfPath()
	if goos != runtime.GOOS || goarch != runtime.GOARCH || fromNix(exe) {
		if exe, err = rexWebFor(platform, goos, goarch, work); err != nil {
			return fail("%v", err)
		}
	}
	if err := h.put(exe, ".local/bin/rex-web"); err != nil {
		return fail("%v", err)
	}
	fmt.Printf("ok    ~/.local/bin/rex-web on %s\n", host)

	// kb, put in place from here: HOST may not reach GitHub, and
	// KittyBrowser's own kb doesn't run on NixOS or Alpine.
	if !o.upstreamKB {
		const kbDst = ".local/share/rex-web/kb/kb"
		arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[goarch]
		target := arch + "-unknown-linux-musl"
		if goos == "darwin" {
			target = arch + "-apple-darwin"
		}
		if f["stamp"] == kbStamp() {
			fmt.Printf("ok    ~/%s on %s, with rex-web's patches (installed before)\n", kbDst, host)
			o.keepKB = true
		} else if from, err := kbFor(platform, target, filepath.Join(work, "kb")); err != nil {
			fmt.Printf("note  %v\n", err)
		} else {
			stamp, _ := os.ReadFile(filepath.Join(work, "kb.stamp"))
			if err := h.put(filepath.Join(work, "kb"), kbDst); err != nil {
				return fail("%v", err)
			}
			if _, status, err := h.run(fmt.Sprintf("$HOME/%s --version && printf '%%s\\n' '%s' > $HOME/%s.stamp", kbDst, strings.TrimSpace(string(stamp)), kbDst), time.Minute); err != nil || status != 0 {
				_, _, _ = h.run("rm -f $HOME/"+kbDst, time.Minute)
				fmt.Printf("note  that kb doesn't run on %s\n", host)
			} else {
				fmt.Printf("ok    ~/%s on %s, with rex-web's patches (%s)\n", kbDst, host, from)
				o.keepKB = true
			}
		}
	}

	fmt.Printf("Installing on %s…\n", host)
	cmd := "$HOME/.local/bin/rex-web install"
	if o.upstreamKB {
		cmd += " --upstream-kb"
	} else if o.keepKB {
		cmd += " --keep-kb"
	}
	out, status, err = h.run(cmd, 10*time.Minute)
	fmt.Print(indent(out))
	if err != nil {
		return fail("%v", err)
	}
	if status == 0 {
		fmt.Printf("\nDone. In a session on %s: Shift+Cmd+O (Ctrl+Shift+O on Windows), or rex-web URL.\n", host)
	}
	return status
}

func indent(s string) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return ""
	}
	return "  " + strings.ReplaceAll(s, "\n", "\n  ") + "\n"
}

// parseFacts reads KEY=VALUE lines.
func parseFacts(out string) map[string]string {
	f := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && k != "" && !strings.ContainsAny(k, " \t") {
			f[k] = v
		}
	}
	return f
}

// sourceDir finds rex-web's source, rex-plugins/web, from the working
// directory: in it, under it or above it. In the repository it is
// plugins/web.
func sourceDir() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for d := dir; ; d = filepath.Dir(d) {
		for _, c := range []string{d, filepath.Join(d, "web"), filepath.Join(d, "plugins", "web")} {
			b, err := os.ReadFile(filepath.Join(c, "go.mod"))
			if err == nil && strings.HasPrefix(strings.TrimSpace(string(b)), "module rex-plugins/web") {
				return c
			}
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

// remote runs commands on a Rex host and copies files to it, through Rex:
// Rex has no remote exec, so each command runs as the program of a new
// session there, whose screen is read until the command says it is done.
// Each session is removed afterwards.
type remote struct {
	host     string
	mu       sync.Mutex
	sessions []string
}

func (h *remote) rex(limit time.Duration, args ...string) ([]byte, error) {
	return rex.RunFor(limit, append([]string{"-S", h.host}, args...)...)
}

func (h *remote) close() {
	h.mu.Lock()
	sessions := h.sessions
	h.sessions = nil
	h.mu.Unlock()
	for _, s := range sessions {
		_, _ = h.rex(30*time.Second, "session", "kill", s)
	}
}

// start runs command (argv) in a new session on the host, and returns the
// session's name and its terminal.
func (h *remote) start(argv ...string) (name, block string, err error) {
	name = fmt.Sprintf("rex-web-install-%d-%d", os.Getpid(), rand.Intn(1<<30))
	out, err := h.rex(time.Minute, append([]string{"new", name, "--json", "--"}, argv...)...)
	if err != nil {
		return "", "", fmt.Errorf("can't start a terminal on %s: %v", h.host, err)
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
		return name, "", fmt.Errorf("rex new on %s: unexpected answer %q", h.host, out)
	}
	return name, s.Windows[0].Blocks[0], nil
}

func (h *remote) kill(name string) {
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
func (h *remote) waitFor(block string, done *regexp.Regexp, limit time.Duration) (string, bool) {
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

var exitLine = regexp.MustCompile(`(?m)^REX-WEB-EXIT-(\d+)\s*$`)

// run runs a shell command on the host in a login shell, and returns what
// it printed and its exit status.
func (h *remote) run(command string, limit time.Duration) (string, int, error) {
	name, block, err := h.start("bash", "-lc", "(\n"+command+"\n); echo REX-WEB-EXIT-$?; exec sleep 3600")
	if name != "" {
		defer h.kill(name)
	}
	if err != nil {
		return "", 0, err
	}
	screen, ok := h.waitFor(block, exitLine, limit)
	if !ok {
		return screen, 0, fmt.Errorf("%q on %s didn't finish in %s", command, h.host, limit)
	}
	m := exitLine.FindAllStringSubmatch(screen, -1)
	status, _ := strconv.Atoi(m[len(m)-1][1])
	return strings.TrimRight(exitLine.ReplaceAllString(screen, ""), "\n") + "\n", status, nil
}

var hashLine = regexp.MustCompile(`(?m)^([0-9a-f]{64})\b`)

// put copies the executable file src to dst, a path under the home
// directory on the host, and checks what arrived.
func (h *remote) put(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(b)
	want := hex.EncodeToString(sum[:])
	hash := "{ sha256sum ~/" + dst + ".part 2>/dev/null || shasum -a 256 ~/" + dst + ".part; }"
	var got string
	if _, err := h.rex(10*time.Minute, "cp", rex.Path(src), ":"+dst+".part"); err == nil {
		out, _, err := h.run("chmod +x ~/"+dst+".part && "+hash+" && mv ~/"+dst+".part ~/"+dst, time.Minute)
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
		zw.Write(b)
		zw.Close()
		data := base64.StdEncoding.EncodeToString(gz.Bytes())
		name, block, err := h.start("bash", "-c", fmt.Sprintf("stty raw -echo; head -c %d | base64 -d | gunzip > ~/%s.part; stty sane; "+
			"chmod +x ~/%s.part; echo; %s | cut -d' ' -f1; mv ~/%s.part ~/%s; echo REX-WEB-COPIED; exec sleep 3600",
			len(data), dst, dst, hash, dst, dst))
		if name != "" {
			defer h.kill(name)
		}
		if err != nil {
			return err
		}
		time.Sleep(2 * time.Second)
		chunk := filepath.Join(os.TempDir(), fmt.Sprintf("rex-web-chunk-%d.json", os.Getpid()))
		defer os.Remove(chunk)
		for i := 0; i < len(data); i += 200000 {
			j, _ := json.Marshal(map[string]string{"data": data[i:min(i+200000, len(data))]})
			if err := os.WriteFile(chunk, j, 0o600); err != nil {
				return err
			}
			if _, err := h.rex(time.Minute, "block", "call", "-b", block, "write", "@"+rex.Path(chunk)); err != nil {
				return fmt.Errorf("copying %s to %s: %v", filepath.Base(src), h.host, err)
			}
		}
		screen, _ := h.waitFor(block, regexp.MustCompile(`(?m)^REX-WEB-COPIED`), time.Minute)
		if m := hashLine.FindAllStringSubmatch(screen, -1); len(m) > 0 {
			got = m[len(m)-1][1]
		}
	}
	if got != want {
		if got == "" {
			got = "missing"
		}
		return errors.New("copying " + filepath.Base(src) + " to " + h.host + " failed (checksum " + got + ")")
	}
	return nil
}
