package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"rex-plugins/web/internal/config"
	"rex-plugins/web/internal/engine"
	"rex-plugins/web/internal/target"
	"rex-plugins/web/internal/watch"
)

// execProgram replaces this process with argv, so the pane runs the browser
// itself: its title, its signals, its exit status.
func execProgram(argv []string) int {
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return fail("%v", err)
	}
	err = syscall.Exec(path, argv, os.Environ())
	return fail("starting %s: %v", argv[0], err)
}

// runAndWatch runs the browser as a child, sharing the terminal, and reloads
// the page when its files change, for as long as the page is the one shown.
func runAndWatch(eng engine.Engine, argv []string, t target.Target) int {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	// The terminal's signals reach both processes; the browser decides.
	signal.Ignore(syscall.SIGINT, syscall.SIGQUIT, syscall.SIGTSTP)
	if err := cmd.Start(); err != nil {
		return fail("starting %s: %v", argv[0], err)
	}
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for s := range term {
			_ = cmd.Process.Signal(s)
		}
	}()

	stop := make(chan struct{})
	pane := os.Getenv("REX_BLOCK")
	go watchPage(eng, pane, t, stop)

	err := cmd.Wait()
	close(stop)
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode()
	}
	if err != nil {
		return fail("%v", err)
	}
	return 0
}

// watchPage reloads the view in pane whenever the page's files change while
// it shows the page.
func watchPage(eng engine.Engine, pane string, t target.Target, stop <-chan struct{}) {
	w := watch.ForPage(t.File)
	var inst engine.Instance
	w.Run(stop, func() bool {
		if inst.ID == "" {
			list, _ := eng.List(map[string]bool{pane: true})
			if len(list) == 0 {
				return true
			}
			inst = list[0]
		}
		cur, err := eng.CurrentURL(inst)
		if err != nil {
			// The view is gone or busy; a gone one ends the watch.
			list, _ := eng.List(map[string]bool{pane: true})
			return len(list) > 0
		}
		if sameURL(cur, t.URL) {
			_ = eng.Reload(inst)
		}
		return true
	})
}

func sameURL(a, b string) bool {
	trim := func(s string) string {
		for _, c := range []string{"#", "?"} {
			if i := strings.Index(s, c); i >= 0 {
				s = s[:i]
			}
		}
		return s
	}
	return trim(a) == trim(b)
}

// startWatcher starts a watcher that outlives this command, for a page shown
// in a web view that was already open.
func startWatcher(engineName, pane string, t target.Target) {
	cmd := exec.Command(selfPath(), "watch", "--engine", engineName, "--pane", pane, "--url", t.URL, t.File)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	detach(cmd)
	if cmd.Start() == nil {
		_ = cmd.Process.Release()
	}
}

// runWatch is the detached watcher: it reloads the page in pane while the
// view there shows it, and ends when the view does, or after a day.
func runWatch(args []string) int {
	cfg, err := config.Load()
	if err != nil {
		return fail("%v", err)
	}
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	engineName := fs.String("engine", cfg.Engine, "")
	pane := fs.String("pane", "", "")
	u := fs.String("url", "", "")
	if err := fs.Parse(interleave(args)); err != nil || fs.NArg() != 1 || *pane == "" {
		return fail("usage: rex-web watch --pane BLOCK --url URL FILE")
	}
	eng, err := engine.New(*engineName, cfg)
	if err != nil {
		return fail("%v", err)
	}
	if !lockWatch(*pane, fs.Arg(0)) {
		return 0 // one watcher per page and pane is enough
	}
	stop := make(chan struct{})
	go func() {
		for {
			time.Sleep(5 * time.Second)
			if list, _ := eng.List(map[string]bool{*pane: true}); len(list) == 0 {
				close(stop)
				return
			}
		}
	}()
	go func() {
		time.Sleep(24 * time.Hour)
		defer func() { recover() }()
		close(stop)
	}()
	watchPage(eng, *pane, target.Target{URL: *u, File: fs.Arg(0)}, stop)
	return 0
}

// lockWatch takes a lock file for a pane and page, held until exit.
func lockWatch(pane, file string) bool {
	dir := config.StateDir() + "/watch"
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return true
	}
	name := fmt.Sprintf("%s/%x.lock", dir, hash(pane+"\x00"+file))
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return true
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return false
	}
	return true // f stays open, and locked, until the process ends
}

func hash(s string) uint64 {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
