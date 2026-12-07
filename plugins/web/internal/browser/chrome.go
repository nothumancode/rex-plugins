package browser

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// LinkPrefix starts the names of the links kb runs as its browser. The rest
// of the name keeps the real browser's brand, which kb reads from the name
// to describe the browser to sites the way it would describe the real one.
const LinkPrefix = "rex-web-"

var brands = []string{"chromium", "edge", "brave"}

// IsLink reports whether a program name is one of the links: the name
// rex-web was started by when kb starts it as its browser.
func IsLink(name string) bool {
	switch name {
	case LinkPrefix + "chrome", LinkPrefix + "chromium", LinkPrefix + "edge", LinkPrefix + "brave":
		return true
	}
	return false
}

// linkName is the link's name for a real browser.
func linkName(real string) string {
	lower := strings.ToLower(filepath.Base(real))
	for _, b := range brands {
		if strings.Contains(lower, b) {
			return LinkPrefix + b
		}
	}
	return LinkPrefix + "chrome"
}

// NixChromium is the Chromium a Nix-built rex-web brings with it, set at
// build time by the flake (on Linux).
var NixChromium string

// Fetched is where rex-web install puts the Chromium it gets through Nix on
// NixOS, which has no browser unless the configuration adds one. main sets
// it.
var Fetched string

// FindChrome finds the browser kb would start, in kb's order: KB_CHROME,
// the usual applications on a Mac, then names on PATH; then the Chromium
// rex-web brings (NixChromium, Fetched).
func FindChrome() (string, error) {
	if c := os.Getenv("KB_CHROME"); c != "" && !IsLink(filepath.Base(c)) {
		if strings.ContainsRune(c, '/') {
			return c, nil
		}
		if p, err := exec.LookPath(c); err == nil {
			return p, nil
		}
		return "", fmt.Errorf("KB_CHROME is %s, which isn't on PATH", c)
	}
	for _, app := range []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
	} {
		if st, err := os.Stat(app); err == nil && !st.IsDir() {
			return app, nil
		}
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	for _, p := range []string{NixChromium, Fetched} {
		if st, err := os.Stat(p); p != "" && err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("no Chrome, Chromium, Edge or Brave found")
}

// Prepare makes the link kb runs as its browser, in dir, pointing at
// self, for the real browser real, and returns its path.
func Prepare(self, real, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	link := filepath.Join(dir, linkName(real))
	if target, err := os.Readlink(link); err == nil && target == self {
		return link, nil
	}
	tmp := fmt.Sprintf("%s.%d", link, os.Getpid())
	_ = os.Remove(tmp)
	if err := os.Symlink(self, tmp); err != nil {
		return "", err
	}
	return link, os.Rename(tmp, link)
}

// Options are what Run needs besides Chrome's arguments.
type Options struct {
	Real     string // the browser to run
	StateDir string // where the Chromes of this machine find each other
	Share    bool   // share cookies with them
	// Extensions is the directory of the extensions to load (see List).
	Extensions string
	// Pane is the Rex pane kb runs in, if any; View the view its pages
	// start in (see ViewAuto), and Viewer who sizes the pane.
	Pane   string
	View   string
	Viewer Viewer
}

// Run is the program kb runs as its browser. Started with a DevTools pipe
// (kb always asks for one), it runs Chrome in a session of its own and
// relays the pipe; otherwise (kb opening DevTools in a desktop window) it
// becomes the real browser.
func Run(o Options, args []string) int {
	kbIn, kbOut := pipeFile(3, "from kb"), pipeFile(4, "to kb")
	if !hasArg(args, "--remote-debugging-pipe") || kbIn == nil || kbOut == nil {
		err := syscall.Exec(o.Real, append([]string{o.Real}, args...), os.Environ())
		fmt.Fprintf(os.Stderr, "rex-web: starting %s: %v\n", o.Real, err)
		return 1
	}
	// Out of the pane's terminal session: when the pane closes, the hangup
	// reaches kb and not this process or Chrome, which end once kb has.
	_, _ = syscall.Setsid()
	signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE)
	if o.StateDir != "" {
		if dir := filepath.Join(o.StateDir, "chrome"); os.MkdirAll(dir, 0o700) == nil {
			setLog(filepath.Join(dir, "relay.log"))
		}
	}
	exts := o.Extensions != "" && len(List(o.Extensions)) > 0
	if exts {
		// kb keeps extensions out unless asked; these the user asked for.
		args = without(args, "--disable-extensions")
	}

	toChromeR, toChromeW, err := os.Pipe()
	if err != nil {
		return 1
	}
	fromChromeR, fromChromeW, err := os.Pipe()
	if err != nil {
		return 1
	}
	cmd := exec.Command(o.Real, args...)
	// Chrome reads commands on descriptor 3 and writes on 4.
	cmd.ExtraFiles = []*os.File{toChromeR, fromChromeW}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "rex-web: starting %s: %v\n", o.Real, err)
		return 1
	}
	toChromeR.Close()
	fromChromeW.Close()
	go func() {
		// A stop asked of this process is passed on, and Chrome decides.
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGTERM, syscall.SIGINT)
		for s := range ch {
			_ = cmd.Process.Signal(s)
		}
	}()

	conn := NewConn(toChromeW)
	view := startViews(conn, o.StateDir, o.Pane, o.View, o.Viewer)
	defer view.close()
	go func() {
		_ = readMessages(fromChromeR, func(msg []byte) {
			if s := endedSession(msg); s != "" {
				view.forget(s)
			}
			if !conn.Deliver(msg) {
				_, _ = kbOut.Write(msg) // kb may be gone; Chrome still needs reading
			}
		})
		conn.Fail(errors.New("Chrome has exited"))
	}()

	if exts {
		Load(conn, o.Extensions, flagValue(args, "--user-data-dir")) // before kb's first page, so it has them
	}
	var share *Sync
	if o.Share {
		// Before kb's first command, so its first page has the cookies.
		share = StartSync(conn, o.Real, flagValue(args, "--user-data-dir"), o.StateDir)
	}
	go func() {
		_ = readMessages(kbIn, func(msg []byte) {
			if share != nil && isBrowserClose(msg) {
				share.Close() // the last changes, while Chrome can still give them
			}
			_ = view.send(msg)
		})
		// kb is gone, as when its pane closed: Chrome takes the end of its
		// pipe as the sign to exit cleanly.
		if share != nil {
			share.Close()
		}
		_ = conn.Close()
	}()

	err = cmd.Wait()
	if share != nil {
		share.Close()
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode()
	}
	if err != nil {
		return 1
	}
	return 0
}

func hasArg(args []string, name string) bool {
	for _, a := range args {
		if a == name || strings.HasPrefix(a, name+"=") {
			return true
		}
	}
	return false
}

func without(args []string, flag string) []string {
	var out []string
	for _, a := range args {
		if a != flag {
			out = append(out, a)
		}
	}
	return out
}

func flagValue(args []string, name string) string {
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, name+"="); ok {
			return v
		}
	}
	return ""
}

// isBrowserClose reports whether kb's message asks Chrome to exit.
func isBrowserClose(msg []byte) bool {
	return bytes.Contains(msg, []byte(`"method":"Browser.close"`)) && !bytes.Contains(msg, []byte(`"sessionId"`))
}

// call is Conn.Call with the timeout most calls here use.
func call(c *Conn, method string, params any) ([]byte, error) {
	return c.Call(method, params, 5*time.Second)
}
