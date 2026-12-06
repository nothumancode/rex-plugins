package main

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"rex-plugins/web/internal/browser"
	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/engine"
	"rex-plugins/web/internal/target"
)

// How long a device needing another scale must have had the pane before kb
// starts again for it, and how long kb runs at least between two starts:
// a glance at the other device doesn't restart it.
var (
	rescaleAfter = 1500 * time.Millisecond
	rescaleGap   = 3 * time.Second
)

// superviseKB runs kb in this pane as its child for as long as the pane
// lasts. kb's pixel scale is fixed when its Chrome starts, so when a device
// with another density takes the pane over (the iPhone after the Mac), it
// starts kb again at that device's scale with the same tabs: pages are then
// laid out for that screen, and drawn sharp. The relay says which scale the
// device needs (browser.ViewState). fixed is set when the scale was given.
func superviseKB(kb *engine.KB, program string, cfg config.Config, t target.Target, s float64, fixed, watch bool) int {
	pane := os.Getenv("REX_BLOCK")
	modeFile, stateFile := browser.ViewFiles(config.StateDir(), pane)
	defer func() {
		// The view asked for lasts as long as the pane.
		_ = os.Remove(modeFile)
		_ = os.Remove(stateFile)
	}()

	// rex-web's items in kb's ⋮ menu (menu.go).
	menu := menuFile(stateFile)
	self, err := os.Executable()
	if err != nil {
		self = "rex-web"
	}
	stopMenu, menuDone := make(chan struct{}), make(chan struct{})
	go keepMenu(menu, stateFile, self, pane, stopMenu, menuDone)
	defer func() {
		close(stopMenu)
		<-menuDone
	}()

	// The terminal's signals reach both processes; kb decides.
	signal.Ignore(syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTSTP)
	var mu sync.Mutex
	var current *exec.Cmd
	ending := false
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for sig := range term {
			mu.Lock()
			ending = true
			if current != nil {
				_ = current.Process.Signal(sig)
			}
			mu.Unlock()
		}
	}()

	stopWatch := make(chan struct{})
	defer close(stopWatch)
	if watch && t.File != "" {
		go watchPage(kb, pane, t, stopWatch)
	}

	url := t.URL
	var restore *savedTabs
	for {
		showIcon(cfg.IconName())
		argv := kb.ViewArgv(program, url, s)
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		cmd.Env = append(os.Environ(), "KB_MENU="+menu)
		started := time.Now()
		if err := cmd.Start(); err != nil {
			return fail("starting %s: %v", argv[0], err)
		}
		mu.Lock()
		current = cmd
		mu.Unlock()
		exited := make(chan error, 1)
		go func() { exited <- cmd.Wait() }()
		if restore != nil {
			go restore.reopen(kb, program, pane)
		}

		rescale := make(chan float64, 1)
		stopScale := make(chan struct{})
		if !fixed {
			go watchScale(stateFile, s, started, rescale, stopScale)
		}
		select {
		case err := <-exited:
			close(stopScale)
			return exitStatus(err)
		case next := <-rescale:
			close(stopScale)
			mu.Lock()
			end := ending
			mu.Unlock()
			if end {
				return exitStatus(<-exited)
			}
			restore = saveTabs(kb, program, pane)
			if !quitKB(kb, program, pane, exited) {
				// kb didn't go: carry on with it as it is.
				return exitStatus(<-exited)
			}
			mu.Lock()
			end = ending
			mu.Unlock()
			if end {
				return 0
			}
			s = next
			if restore != nil && len(restore.URLs) > 0 {
				url = restore.URLs[0]
			}
		}
	}
}

func exitStatus(err error) int {
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode()
	}
	if err != nil {
		return fail("%v", err)
	}
	return 0
}

// watchScale sends on out the scale the relay says the pane's device needs,
// once it has differed from s for rescaleAfter and kb has run rescaleGap.
func watchScale(stateFile string, s float64, started time.Time, out chan<- float64, stop <-chan struct{}) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	var since time.Time
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		want := wantedScale(stateFile, started)
		if want <= 0 || math.Abs(want-s) < 0.05 {
			since = time.Time{}
			continue
		}
		if since.IsZero() {
			since = time.Now()
		}
		if time.Since(since) >= rescaleAfter && time.Since(started) >= rescaleGap {
			out <- want
			return
		}
	}
}

// wantedScale reads the scale from the relay's state, if this kb's relay
// wrote it (after started), or 0.
func wantedScale(stateFile string, started time.Time) float64 {
	b, err := os.ReadFile(stateFile)
	if err != nil {
		return 0
	}
	var st browser.ViewState
	if json.Unmarshal(b, &st) != nil || st.At.Before(started) {
		return 0
	}
	return st.Scale
}

// savedTabs are a kb's tabs, to open again in the kb that replaces it.
type savedTabs struct {
	URLs   []string
	Shown  int // index in URLs
	Scroll int // the shown tab's, in CSS pixels
}

func saveTabs(kb *engine.KB, program, pane string) *savedTabs {
	inst, ok := kb.WaitForPane(pane, 5, func() { time.Sleep(100 * time.Millisecond) })
	if !ok {
		return nil
	}
	list, err := tabs(program, inst)
	if err != nil {
		return nil
	}
	saved := keepTabs(list)
	if out, err := kbCtl(program, inst, "eval", "Math.round(scrollY)"); err == nil {
		saved.Scroll, _ = strconv.Atoi(strings.TrimSpace(out))
	}
	return saved
}

// keepTabs is the tabs worth opening again: not pages of the browser or of
// its extensions (an extension opens its own), nor empty ones.
func keepTabs(list []tab) *savedTabs {
	saved := &savedTabs{}
	for _, t := range list {
		u := t.URL
		if u == "" || u == "about:blank" || strings.HasPrefix(u, "chrome-extension:") ||
			strings.HasPrefix(u, "chrome:") || strings.HasPrefix(u, "devtools:") {
			continue
		}
		if t.Shown {
			saved.Shown = len(saved.URLs)
		}
		saved.URLs = append(saved.URLs, u)
	}
	return saved
}

// quitKB asks kb to quit, as its own Ctrl+Q does, so Chrome writes what it
// holds, and waits for it: true once it has gone.
func quitKB(kb *engine.KB, program, pane string, exited <-chan error) bool {
	if inst, ok := kb.WaitForPane(pane, 5, func() { time.Sleep(100 * time.Millisecond) }); ok {
		_, _ = kbCtl(program, inst, "quit")
	}
	select {
	case <-exited:
		return true
	case <-time.After(8 * time.Second):
		return false
	}
}

// reopen opens the saved tabs in the kb now in the pane, which started with
// the first, then shows the one shown before at its scroll position.
func (saved *savedTabs) reopen(kb *engine.KB, program, pane string) {
	inst, ok := kb.WaitForPane(pane, 100, func() { time.Sleep(100 * time.Millisecond) })
	if !ok {
		return
	}
	for _, u := range saved.URLs[min(1, len(saved.URLs)):] {
		_ = kb.Open(inst, u, true)
	}
	if len(saved.URLs) > 1 {
		_, _ = kbCtl(program, inst, "window", strconv.Itoa(saved.Shown+1))
	}
	if saved.Scroll <= 0 {
		return
	}
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if out, err := kbCtl(program, inst, "eval", "document.readyState"); err == nil && strings.TrimSpace(out) == "complete" {
			_, _ = kbCtl(program, inst, "eval", "scrollTo(0, "+strconv.Itoa(saved.Scroll)+"), 0")
			return
		}
	}
}
