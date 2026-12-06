package capture

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// findKB is a kb to run the scripts in, or "" (the test is then skipped):
// $KB, rex-web's own build, or kb on the PATH.
func findKB() string {
	if p := os.Getenv("KB"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	if p := filepath.Join(home, ".local", "share", "rex-web", "kb", "kb"); fileExists(p) {
		return p
	}
	p, _ := exec.LookPath("kb")
	return p
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// A flex or grid container makes its children blocks; the Markdown must
// still show the fields, links and buttons in it, with their state.
func TestMarkdownOfFlexAndGridInABrowser(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a browser")
	}
	kb := findKB()
	if kb == "" {
		t.Skip("kb isn't installed")
	}
	page := filepath.Join(t.TempDir(), "flex.html")
	os.WriteFile(page, []byte(`<!DOCTYPE html><html><head><title>Flex</title>
<style>.row{display:flex;gap:8px}.col{display:flex;flex-direction:column}.grid{display:grid;grid-template-columns:1fr 1fr}</style></head>
<body><main>
<nav class="row"><a href="/home">Home</a><a href="/docs">Docs</a></nav>
<form>
<label class="row"><input type="radio" name="d" value="Thu"> Thursday</label>
<label class="row"><input type="radio" name="d" value="Fri" checked> Friday</label>
<label class="row"><input type="checkbox"> Send me the newsletter</label>
<div class="col"><label for="e">Email</label><input id="e" type="email" value="ada@example.com"></div>
<div class="row"><button type="button">Save</button><button type="button">Cancel</button></div>
</form>
<div class="grid"><a href="/a"><h3>Card A</h3></a><a href="/b"><h3>Card B</h3></a></div>
<div class="row"><div><p>Left column.</p></div><div><p>Right column.</p></div></div>
</main></body></html>`), 0o644)

	out, err := exec.Command(kb, "--headless").Output()
	if err != nil {
		t.Skipf("kb --headless: %v", err)
	}
	// "kb 2-e310, headless" on its first line.
	f := strings.Fields(string(out))
	if len(f) < 2 {
		t.Fatalf("kb --headless said %q", out)
	}
	id := strings.TrimSuffix(f[1], ",")
	defer exec.Command(kb, "ctl", "-i", id, "quit").Run()
	if out, err := exec.Command(kb, "ctl", "-i", id, "open", page).CombinedOutput(); err != nil {
		t.Fatalf("open: %v: %s", err, out)
	}
	script, err := Script(Options{Format: Markdown, Main: true})
	if err != nil {
		t.Fatal(err)
	}
	got, err := exec.Command(kb, "ctl", "-i", id, "eval", script).CombinedOutput()
	if err != nil {
		t.Fatalf("eval: %v: %s", err, got)
	}
	md := string(got)
	for _, want := range []string{
		"[Home](file:///home) [Docs](file:///docs)",
		"( ) Thursday",
		"(•) Friday",
		"[ ] Send me the newsletter",
		`[email field: "ada@example.com"]`,
		"[button: Save] [button: Cancel]",
		"[Card A](file:///a)",
		"[Card B](file:///b)",
		"Left column.\n\nRight column.",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in:\n%s", want, md)
		}
	}
}
