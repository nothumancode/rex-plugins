package capture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rex-plugins/t-rex/pane"
	"rex-plugins/t-rex/target"
)

func at(lines []string, row int) pane.Point {
	return pane.Point{X: pane.Width(lines[row]), Y: row}
}

var rule80 = strings.Repeat("─", 80)

func TestParseBoxClaudeCode(t *testing.T) {
	lines := []string{
		rule80,
		"❯ show me which process uses the most memory",
		"  and then also kill it if it is above two gigabytes of resident memory and",
		"  was started more than an hour ago by me",
		rule80,
		"",
		"  ⏵⏵ auto mode on (shift+tab to cycle)",
	}
	b, err := ParseBox(lines, at(lines, 3))
	if err != nil {
		t.Fatal(err)
	}
	// The first line break was typed; the second is where the box wrapped.
	want := "show me which process uses the most memory\nand then also kill it if it is above two gigabytes of resident memory and was started more than an hour ago by me"
	if b.Text != want || b.First != 1 || b.Last != 3 {
		t.Fatalf("got %+v", b)
	}
	if _, err := ParseBox(lines, pane.Point{X: 5, Y: 2}); err == nil || !strings.Contains(err.Error(), "end of your text") {
		t.Fatalf("a cursor in the middle should be refused, got %v", err)
	}
}

// A blank line between paragraphs is part of the text, up to the rule.
func TestParseBoxBlankLine(t *testing.T) {
	lines := []string{
		rule80,
		"❯ first paragraph",
		"",
		"  second paragraph",
		rule80,
		"",
		"  ⏵⏵ auto mode on (shift+tab to cycle)",
	}
	b, err := ParseBox(lines, at(lines, 3))
	if err != nil || b.Text != "first paragraph\n\nsecond paragraph" {
		t.Fatalf("got %+v %v", b, err)
	}
	// The cursor on a new, empty last line.
	lines = []string{rule80, "❯ first", "", rule80}
	b, err = ParseBox(lines, pane.Point{X: 2, Y: 2})
	if err != nil || b.Text != "first\n" {
		t.Fatalf("trailing newline: got %+v %v", b, err)
	}
}

// Text taller than the box scrolls it: the prompt line is out of sight.
func TestParseBoxScrolled(t *testing.T) {
	lines := []string{
		"─── ↑ 2 more ─────────────────────",
		"  word104 word105",
		rule80,
	}
	if _, err := ParseBox(lines, at(lines, 1)); err != errScrolled {
		t.Fatalf("want errScrolled, got %v", err)
	}
	v, err := viewBox(lines, at(lines, 1))
	if err != nil || v.above != 2 || len(v.rows) != 1 || v.rows[0] != "word104 word105" {
		t.Fatalf("got %+v %v", v, err)
	}
	// The cursor up in the text: the rule below says so.
	lines = []string{"─── ↑ 2 more ───", "  a", "─── ↓ 1 more ───"}
	v, _ = viewBox(lines, at(lines, 1))
	if v.below != 1 {
		t.Fatalf("below: got %+v", v)
	}
}

// An earlier answer's ❯ above the box is not the input.
func TestParseBoxStopsAtTheRule(t *testing.T) {
	lines := []string{
		"❯ an earlier prompt",
		"",
		"⏺ the answer",
		"─── ↑ 1 more ───",
		"  the rest",
		rule80,
	}
	if _, err := ParseBox(lines, at(lines, 4)); err != errScrolled {
		t.Fatalf("want errScrolled, got %v", err)
	}
	lines[3] = rule80
	if _, err := ParseBox(lines, at(lines, 4)); err == nil || !strings.Contains(err.Error(), "could not find") {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestBoxText(t *testing.T) {
	cases := []struct {
		rows []string
		want string
	}{
		// Claude Code at 63 columns wraps where a row would pass 60 cells.
		{[]string{"processing configuration we x processing we configuration", "we rewrite"}, "processing configuration we x processing we configuration we rewrite"},
		{[]string{strings.TrimSpace(strings.Repeat("long ", 11)), "long end"}, strings.Repeat("long ", 12) + "end"},
		{[]string{"processing we we to approval rewrite approval we multiline", "multiline"}, "processing we we to approval rewrite approval we multiline multiline"},
		{[]string{"short line", "next line"}, "short line\nnext line"},
		{[]string{strings.Repeat("x", 58), "yyy"}, strings.Repeat("x", 58) + "yyy"},
		{[]string{"para", "", "two"}, "para\n\ntwo"},
	}
	for _, c := range cases {
		if got := boxText(c.rows, 2, 63); got != c.want {
			t.Errorf("boxText(%q) = %q, want %q", c.rows, got, c.want)
		}
	}
}

// Claude Code puts a no-break space after its prompt mark.
func TestParseBoxNoBreakSpace(t *testing.T) {
	lines := []string{
		"────────────────────────────────────────",
		"❯\u00a0list the go files",
		"────────────────────────────────────────",
	}
	b, err := ParseBox(lines, at(lines, 1))
	if err != nil {
		t.Fatal(err)
	}
	if b.Text != "list the go files" || b.EndColumn != 19 {
		t.Fatalf("got %+v", b)
	}
}

func TestParseBoxCodex(t *testing.T) {
	lines := []string{
		"  Local  ⌃. b cycle",
		"",
		"› list the go files",
		"  sorted by size",
		"",
		"  GPT-6.2-Astra xhigh · Context 100% left",
	}
	b, err := ParseBox(lines, at(lines, 3))
	if err != nil || b.Text != "list the go files\nsorted by size" {
		t.Fatalf("got %+v %v", b, err)
	}
}

func TestParseBoxOldClaudeCode(t *testing.T) {
	lines := []string{
		"╭──────────────────────────────╮",
		"│ > fix the tests              │",
		"╰──────────────────────────────╯",
	}
	b, err := ParseBox(lines, pane.Point{X: 17, Y: 1})
	if err != nil || b.Text != "fix the tests" {
		t.Fatalf("got %+v %v", b, err)
	}
}

func TestParseBoxRefusesWhatItCannotSee(t *testing.T) {
	lines := []string{"❯ explain this [Pasted text #1 +40 lines]"}
	if _, err := ParseBox(lines, at(lines, 0)); err == nil || !strings.Contains(err.Error(), "pasted block") {
		t.Fatalf("want a refusal, got %v", err)
	}
	empty := []string{"❯ "}
	if _, err := ParseBox(empty, pane.Point{X: 2, Y: 0}); err != ErrNothing {
		t.Fatalf("empty box: %v", err)
	}
}

func TestFindMarkAfterScroll(t *testing.T) {
	before := []string{"one", "two", ":%s/foo/bar", "four"}
	// Two lines scrolled off the top; the mark's line is now row 0.
	after := []string{":%s/foo/bar/g and more", "four", "five"}
	// At the top row there is no line above left to compare.
	row, ok := FindMark(after, pane.Point{X: 3, Y: 2}, before[2], before[1])
	if !ok || row != 0 {
		t.Fatalf("row %d ok %v", row, ok)
	}
	moved := []string{"zero", "two", ":%s/foo/bar", "x"}
	if row, ok := FindMark(moved, pane.Point{X: 3, Y: 2}, before[2], "one"); ok {
		t.Fatalf("the line above differs, so row %d should not match", row)
	}
	same := []string{"one", "two", ":%s/foo/bar typed more"}
	if row, ok := FindMark(same, pane.Point{X: 3, Y: 2}, before[2], before[1]); !ok || row != 2 {
		t.Fatalf("unscrolled: row %d ok %v", row, ok)
	}
}

func TestChoose(t *testing.T) {
	editors := []string{"zsh", "psql"}
	cases := []struct {
		info target.Info
		want Kind
	}{
		{target.Info{Process: "zsh", Tree: []string{"zsh"}}, Line},
		{target.Info{Process: "-zsh", Tree: []string{"-zsh"}}, Line},
		{target.Info{Process: "psql", Tree: []string{"psql"}}, Line},
		{target.Info{Process: "claude", Tree: []string{"claude"}}, Box},
		{target.Info{Process: "node", Apps: []string{"codex"}, Tree: []string{"node"}}, Box},
		{target.Info{Process: "vim", Tree: []string{"vim"}}, Mark},
	}
	for _, c := range cases {
		if got := Choose(Options{Info: c.info, LineEditors: editors}); got != c.want {
			t.Errorf("%s: got %s, want %s", c.info.Process, got, c.want)
		}
	}

	// Any program that registered its process ID gets the hook, here only.
	dir := t.TempDir()
	t.Setenv("T_REX_HOOK_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "4242.pid"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	pi := target.Info{Process: "pi", PID: 4242, Apps: []string{"pi"}, Tree: []string{"pi"}}
	if got := Choose(Options{Info: pi, Local: true, LineEditors: editors}); got != Hook {
		t.Errorf("pi with its extension: got %s, want hook", got)
	}
	if got := Choose(Options{Info: pi, LineEditors: editors}); got == Hook {
		t.Errorf("pi on another machine: got hook")
	}
}

func TestWidth(t *testing.T) {
	if pane.Width("❯ ok") != 4 || pane.Width("日本") != 4 || pane.CutCells("日本語", 4) != "日本" {
		t.Fatal("cell widths")
	}
}

func TestFlatten(t *testing.T) {
	cases := map[string]string{
		"SELECT a\nFROM t\n  WHERE x = 1\nLIMIT 3;": "SELECT a FROM t WHERE x = 1 LIMIT 3;",
		"find . -type f \\\n  | sort\n\n":           "find . -type f | sort",
		"one line":                                  "one line",
	}
	for in, want := range cases {
		if got := pane.Flatten(in); got != want {
			t.Errorf("Flatten(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEnds(t *testing.T) {
	lines := []string{
		"❯\u00a0Show me which process is using the most resident memory. Then terminate it",
		"  only if it uses more than 2 GB, and has been running for more than an hour.",
	}
	result := "Show me which process is using the most resident memory. Then terminate it only if it uses more than 2 GB, and has been running for more than an hour."
	end := pane.Point{X: pane.Width(lines[1]), Y: 1}
	if !Ends(lines, end, result) {
		t.Fatal("the result is just before the cursor")
	}
	if Ends(lines, pane.Point{X: 10, Y: 1}, result) {
		t.Fatal("the cursor moved into the text")
	}
	if Ends([]string{"$ ls -la"}, pane.Point{X: 8, Y: 0}, "find . -type f") {
		t.Fatal("other text before the cursor")
	}
	if !Ends([]string{"$ ls"}, pane.Point{X: 4, Y: 0}, "ls") {
		t.Fatal("a short result after a prompt")
	}
}
