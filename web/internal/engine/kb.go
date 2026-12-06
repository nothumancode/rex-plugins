package engine

import (
	"errors"
	"strconv"
	"strings"

	neturl "net/url"
	"rex-plugins/web/internal/config"
)

// BundledKB is the kb built together with rex-web, which the Nix flake sets
// with -X rex-plugins/web/internal/engine.BundledKB=/nix/store/...-kb/bin/kb.
var BundledKB string

// KB is KittyBrowser (https://github.com/graiz/KittyBrowser): headless
// Chrome drawn with the Kitty graphics protocol, with an agent control
// interface, kb ctl.
type KB struct {
	cfg     config.EngineConfig
	program string
}

func (k *KB) Name() string { return "kb" }

func (k *KB) Find() (string, error) {
	if k.program != "" {
		return k.program, nil
	}
	// An earlier rex-web named the kb it built in the settings; once that
	// kb is removed (rex-web uninstall), look elsewhere.
	if k.cfg.Path != "" && (k.cfg.Path != config.BuiltKB() || isProgram(k.cfg.Path)) {
		k.program = k.cfg.Path
		return k.program, nil
	}
	// The kb built with this rex-web (Nix), then the one rex-web install
	// put in place, both with rex-web's patches (the ⋮ menu items).
	if BundledKB != "" && isProgram(BundledKB) {
		k.program = BundledKB
		return BundledKB, nil
	}
	if p := config.BuiltKB(); isProgram(p) {
		k.program = p
		return p, nil
	}
	if p := lookPath("kb"); p != "" {
		k.program = p
		return p, nil
	}
	return "", errors.New("kb (KittyBrowser) is not installed on this machine: run `rex-web install`, " +
		"or `brew install graiz/tap/kittybrowser`, or `cargo install kittybrowser`")
}

func (k *KB) ViewArgv(program, url string, scale float64) []string {
	argv := []string{program}
	if scale > 0 {
		argv = append(argv, "--scale", formatScale(scale))
	}
	argv = append(argv, k.cfg.Args...)
	if url != "" {
		argv = append(argv, url)
	}
	return argv
}

// List parses kb list: number, page, pane, id, tab separated, one kb a line.
func (k *KB) List(panes map[string]bool) ([]Instance, error) {
	program, err := k.Find()
	if err != nil {
		return nil, nil
	}
	out, err := output(program, "list")
	if err != nil {
		// kb list fails when no kb runs.
		return nil, nil
	}
	return parseList(out, panes), nil
}

// parseList reads kb list's lines, keeping kbs drawn in the given panes (all
// panes when nil).
func parseList(out string, panes map[string]bool) []Instance {
	var list []Instance
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 4 {
			continue
		}
		pane := strings.TrimSpace(f[2])
		if !strings.HasPrefix(pane, "block:") {
			continue // headless, or a kb in another terminal
		}
		if panes != nil && !panes[pane] {
			continue
		}
		list = append(list, Instance{Engine: "kb", ID: strings.TrimSpace(f[3]), Pane: pane, URL: strings.TrimSpace(f[1])})
	}
	return list
}

func (k *KB) ctl(inst Instance, args ...string) (string, error) {
	program, err := k.Find()
	if err != nil {
		return "", err
	}
	return output(program, append([]string{"ctl", "-i", inst.ID}, args...)...)
}

func (k *KB) Open(inst Instance, url string, newWindow bool) error {
	if url == "" {
		return nil
	}
	if newWindow {
		// A page already open in a window is shown again and reloaded, so
		// opening the same report twice doesn't pile up windows.
		if list, err := k.ctl(inst, "window"); err == nil {
			if n := windowWith(list, url); n > 0 {
				if _, err := k.ctl(inst, "window", strconv.Itoa(n)); err == nil {
					_, err = k.ctl(inst, "reload")
					return err
				}
			}
		}
		// A window the page opens is a tab of kb: shown at once, with the
		// first window kept behind it (Ctrl+Tab switches). Opening about:blank
		// and then navigating lets the new window go anywhere, files included,
		// which a page may not open itself. If it is blocked, the page
		// replaces the one shown.
		_, _ = k.ctl(inst, "eval", `window.open("about:blank", "_blank") ? "opened" : "blocked"`)
	}
	_, err := k.ctl(inst, "open", url)
	return err
}

// windowWith returns the number of the window showing url in kb ctl
// window's list ("2. https://example.com/ (shown)"), or 0.
func windowWith(list, url string) int {
	for _, line := range strings.Split(list, "\n") {
		num, rest, ok := strings.Cut(strings.TrimSpace(line), ". ")
		n, err := strconv.Atoi(num)
		if !ok || err != nil || n <= 0 {
			continue
		}
		if samePage(strings.TrimSuffix(strings.TrimSpace(rest), " (shown)"), url) {
			return n
		}
	}
	return 0
}

// samePage reports whether two URLs name the same page, ignoring the
// fragment and the slash a bare host gets.
func samePage(a, b string) bool {
	norm := func(s string) string {
		u, err := neturl.Parse(strings.TrimSpace(s))
		if err != nil {
			return s
		}
		u.Fragment, u.RawFragment = "", ""
		if u.Path == "" && u.Host != "" {
			u.Path = "/"
		}
		u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
		return u.String()
	}
	return norm(a) == norm(b)
}

func (k *KB) Reload(inst Instance) error {
	_, err := k.ctl(inst, "reload")
	return err
}

func (k *KB) CurrentURL(inst Instance) (string, error) {
	out, err := k.ctl(inst, "status")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(line, "url: "); ok {
			return strings.TrimSpace(v), nil
		}
	}
	return "", errors.New("kb status gave no url")
}

// WaitForPane polls kb list until a kb is drawn in pane, and returns it.
func (k *KB) WaitForPane(pane string, tries int, sleep func()) (Instance, bool) {
	for i := 0; i < tries; i++ {
		list, _ := k.List(map[string]bool{pane: true})
		if len(list) > 0 {
			return list[0], true
		}
		sleep()
	}
	return Instance{}, false
}

// Number orders kbs by the number kb list gives them.
func Number(id string) int {
	n, _ := strconv.Atoi(strings.SplitN(id, "-", 2)[0])
	return n
}
