package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rex-plugins/web/internal/browser"
	"rex-plugins/web/internal/config"
)

const modeUsage = `rex-web mode: show pages in a web view as a phone or a computer gets them

usage:
  rex-web mode                 say which view the web view has, and why
  rex-web mode auto            mobile while an iPhone sizes the pane, desktop
                               otherwise (the default)
  rex-web mode mobile          as a phone gets them
  rex-web mode desktop         as a computer gets them

  -b PANE    the web view's pane (default: this session's)
  --json     say it as JSON
  --note     say it in a few words (Mobile view), as the web view's ⋮ menu
             shows it

Mobile pages get Chrome on Android's user agent and client hints, a viewport
that follows the page's <meta name="viewport">, and touch. Choosing a view
reloads the web view's pages, so the server sends them anew. The automatic
view switches without reloading, as you move between devices, so nothing
typed is lost: reload (the ↻ in kb's bar) to have the server send its mobile
or desktop page. A web view starts in the view set as "view" in rex-web's
config.json, auto by default.

The palette has the same as Web: Mobile or Desktop View…, and the web view's
⋮ menu as Mobile view or Desktop view, and Automatic view once one is chosen.
`

func runMode(args []string) int {
	f, rest, err := parsePageFlags("mode", args)
	if err != nil {
		return fail("mode: %v\n\n%s", err, modeUsage)
	}
	if len(rest) > 0 && (rest[0] == "help" || rest[0] == "-h" || rest[0] == "--help") {
		fmt.Print(modeUsage)
		return 0
	}
	if len(rest) > 1 {
		return fail("mode: one view at a time\n\n%s", modeUsage)
	}
	want := ""
	if len(rest) == 1 {
		want = rest[0]
		if want != browser.ViewAuto && want != browser.ViewDesktop && want != browser.ViewMobile {
			return fail("mode: %q isn't a view: auto, mobile or desktop", want)
		}
	}
	_, inst, err := findKB(f.pane)
	if err != nil {
		return fail("mode: %v", err)
	}
	modeFile, stateFile := browser.ViewFiles(config.StateDir(), inst.Pane)
	if want == "" {
		st, err := readViewState(stateFile)
		if err != nil {
			return fail("mode: %v", err)
		}
		return reportView(st, f)
	}

	asked := time.Now()
	if err := os.MkdirAll(filepath.Dir(modeFile), 0o700); err != nil {
		return fail("mode: %v", err)
	}
	tmp := modeFile + ".tmp"
	if err := os.WriteFile(tmp, []byte(want+"\n"), 0o600); err != nil {
		return fail("mode: %v", err)
	}
	if err := os.Rename(tmp, modeFile); err != nil {
		return fail("mode: %v", err)
	}
	// The relay reads it twice a second, and says when it has.
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		st, err := readViewState(stateFile)
		if err == nil && st.Mode == want && !st.At.Before(asked) {
			return reportView(st, f)
		}
	}
	_ = os.Remove(modeFile)
	return fail("mode: the web view's browser didn't take it. A web view opened before rex-web had views " +
		"has to be opened again (close its pane, then rex-web open); one without rex-web's relay " +
		`("relay": false in config.json) has no views`)
}

func readViewState(path string) (browser.ViewState, error) {
	var st browser.ViewState
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, errors.New("the web view says nothing of its view: it was opened before rex-web had views " +
				"(open it again to have them), or runs without rex-web's relay")
		}
		return st, err
	}
	return st, json.Unmarshal(b, &st)
}

func reportView(st browser.ViewState, f pageFlags) int {
	if f.asJSON {
		return printJSON(st)
	}
	kind := "desktop"
	if st.Mobile {
		kind = "mobile"
	}
	if f.note {
		auto := ""
		if st.Mode == browser.ViewAuto {
			auto = " (automatic)"
		}
		fmt.Printf("%s%s view%s\n", strings.ToUpper(kind[:1]), kind[1:], auto)
		return 0
	}
	fmt.Printf("%s (%s)\n", kind, st.Why)
	return 0
}
