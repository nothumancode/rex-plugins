package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"rex-plugins/web/internal/browser"
	"rex-plugins/web/internal/config"
)

const extUsage = `rex-web ext: browser extensions in kb's web views

usage:
  rex-web ext [ls] [--json]        the extensions web views load
  rex-web ext add EXTENSION...     add one: 1password, bitwarden, an id or Chrome Web Store
                                   address (fetched from the store), or a folder holding an
                                   unpacked extension
  rex-web ext update [EXTENSION]   fetch the store's newest version (default: all)
  rex-web ext rm EXTENSION         take one out
  rex-web ext open EXTENSION [--setup|--options] [open options]
                                   open its toolbar page in the web view; --setup: the page
                                   it opened when first loaded (1Password's sign-in);
                                   --options: its settings

kb's web views have no toolbar: an extension's toolbar page opens as a page of
its own. An extension that opens a page when installed (1Password: welcome and
sign-in) shows it in the first web view that loads it, and not again; --setup
brings it back. Extensions work in kb only (Ladybird has none). Each keeps its
data in the web view's profile, so sign in to a password manager once in each:
a second web view open at the same time runs on a profile of its own.
`

func extDir() string { return filepath.Join(config.StateDir(), "extensions") }

func runExt(args []string) int {
	if len(args) == 0 {
		args = []string{"ls"}
	}
	switch args[0] {
	case "ls", "list", "--json":
		return extList(args)
	case "add", "install":
		return extAdd(args[1:])
	case "update":
		return extUpdate(args[1:])
	case "rm", "remove":
		return extRemove(args[1:])
	case "open":
		return extOpen(args[1:])
	case "help", "-h", "--help":
		fmt.Print(extUsage)
		return 0
	}
	fmt.Fprint(os.Stderr, extUsage)
	return 2
}

func extList(args []string) int {
	all := browser.List(extDir())
	for _, a := range args {
		if a == "--json" {
			if all == nil {
				all = []browser.Extension{}
			}
			b, _ := json.MarshalIndent(all, "", "  ")
			fmt.Println(string(b))
			return 0
		}
	}
	if len(all) == 0 {
		fmt.Println("no extensions; add one with: rex-web ext add 1password")
		return 0
	}
	for _, e := range all {
		from := "Chrome Web Store"
		if e.Linked != "" {
			from = e.Linked
		}
		fmt.Printf("%-28s %-12s %s  %s\n", e.Name, e.Version, e.ID, from)
	}
	return 0
}

func extAdd(refs []string) int {
	if len(refs) == 0 {
		return fail("ext add: which extension? e.g. rex-web ext add 1password")
	}
	code := 0
	for _, ref := range refs {
		var e browser.Extension
		var err error
		if st, serr := os.Stat(ref); serr == nil && st.IsDir() {
			e, err = browser.Link(extDir(), ref)
		} else if id, ok := browser.WebStoreID(ref); ok {
			fmt.Fprintf(os.Stderr, "fetching %s from the Chrome Web Store...\n", ref)
			e, err = browser.Install(extDir(), id, realChrome())
		} else {
			err = fmt.Errorf("%q is neither a folder with an extension, an extension id, a Chrome Web Store address, nor one of: %s",
				ref, strings.Join(knownNames(), ", "))
		}
		if err != nil {
			code = fail("ext add: %v", err)
			continue
		}
		fmt.Printf("added %s %s (%s)\n", e.Name, e.Version, e.ID)
		announce(e)
	}
	return code
}

func extUpdate(refs []string) int {
	var todo []browser.Extension
	if len(refs) == 0 {
		todo = browser.List(extDir())
	}
	for _, ref := range refs {
		e, err := browser.Find(extDir(), ref)
		if err != nil {
			return fail("ext update: %v", err)
		}
		todo = append(todo, e)
	}
	code := 0
	for _, e := range todo {
		if e.Linked != "" {
			fmt.Printf("%s is your own folder (%s); nothing to fetch\n", e.Name, e.Linked)
			continue
		}
		n, err := browser.Install(extDir(), e.ID, realChrome())
		if err != nil {
			code = fail("ext update %s: %v", e.Name, err)
			continue
		}
		if n.Version == e.Version {
			fmt.Printf("%s %s is the newest\n", n.Name, n.Version)
		} else {
			fmt.Printf("updated %s %s to %s; web views started from now on load it\n", n.Name, e.Version, n.Version)
		}
	}
	return code
}

func extRemove(refs []string) int {
	if len(refs) != 1 {
		return fail("ext rm: name one extension")
	}
	e, err := browser.Find(extDir(), refs[0])
	if err != nil {
		return fail("ext rm: %v", err)
	}
	if err := browser.Remove(extDir(), e); err != nil {
		return fail("ext rm: %v", err)
	}
	fmt.Printf("removed %s; web views running now keep it until they close\n", e.Name)
	return 0
}

func extOpen(args []string) int {
	if len(args) == 0 {
		return fail("ext open: which extension?")
	}
	e, err := browser.Find(extDir(), args[0])
	if err != nil {
		return fail("ext open: %v", err)
	}
	u, what, rest := "", "toolbar page", []string{}
	if e.Popup != "" {
		u = e.URL(e.Popup)
	}
	for _, a := range args[1:] {
		switch a {
		case "--options":
			u, what = "", "settings page"
			if e.Options != "" {
				u = e.URL(e.Options)
			}
		case "--setup":
			u, what = browser.SetupPage(extDir(), e.ID), "setup page (it opens one when a web view first loads it)"
		default:
			rest = append(rest, a)
		}
	}
	if u == "" {
		return fail("ext open: %s has no %s", e.Name, what)
	}
	return runOpen(append(rest, u))
}

// announce asks the web views running now to load an extension just added.
func announce(e browser.Extension) {
	n := browser.Announce(config.StateDir(), e)
	if n > 0 {
		fmt.Printf("loaded it into the %d web view(s) running now\n", n)
	} else {
		fmt.Println("web views load it from their next start")
	}
	fmt.Printf("if it opens a page when installed (1Password: its sign-in), the first web view\nto load it shows the page; to open it again: rex-web ext open %s --setup\n", shortName(e))
}

// shortName is a name rex-web ext finds e by.
func shortName(e browser.Extension) string {
	for n, id := range browser.Known {
		if id == e.ID {
			return n
		}
	}
	if f := strings.Fields(strings.ToLower(e.Name)); len(f) > 0 {
		if found, err := browser.Find(extDir(), f[0]); err == nil && found.ID == e.ID {
			return f[0]
		}
	}
	return e.ID
}

func knownNames() []string {
	var names []string
	for n := range browser.Known {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// realChrome is the browser kb runs, for the store to know its version.
func realChrome() string {
	cfg, _ := config.Load()
	if cfg.Chrome.Path != "" {
		return cfg.Chrome.Path
	}
	c, _ := browser.FindChrome()
	return c
}
