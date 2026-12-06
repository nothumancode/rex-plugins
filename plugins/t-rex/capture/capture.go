// Package capture finds the text you have just written in a Rex pane, and
// later puts new text in its place.
//
// Rex shows a program's screen and cursor, not what the program holds as
// your input, so each kind of program gets its own way in:
//
//   - A shell with the t-rex hook hands over its whole line, and takes the
//     new one back, exactly.
//   - Other line editors (shells, database shells, REPLs) are asked to move
//     to the start of the line, which shows where your text starts; the
//     cursor goes straight back.
//   - Agent input boxes (Claude Code, Codex) are read off the screen.
//   - Anywhere else, the first press marks where your text starts, and the
//     second takes everything from the mark to the cursor.
package capture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/pane"
	"rex-plugins/t-rex/rex"
	"rex-plugins/t-rex/target"
)

type Kind string

const (
	Hook Kind = "hook" // the t-rex hook, in a shell or pi
	Line Kind = "line" // a line editor, through its start-of-line key
	Box  Kind = "box"  // an agent's input box, read off the screen
	Mark Kind = "mark" // from a mark to the cursor
)

// Plan says how to put new text where the old text is.
type Plan struct {
	Kind Kind `json:"kind"`
	// Delete is how many backspaces, from the cursor, remove the old text.
	Delete int `json:"delete,omitempty"`
	// PID is the shell that has the hook.
	PID int `json:"pid,omitempty"`
	// OneLine is set when a newline in a paste would press Enter, because
	// the program has not turned on bracketed paste: the text then goes in
	// on one line.
	OneLine bool `json:"one_line,omitempty"`
	// Lines is set for Claude Code, which collapses a long paste into a
	// placeholder: the text goes in a line at a time.
	Lines bool `json:"lines,omitempty"`
}

// Grab is the text found, and how to replace it. Marked means this press
// only marked where the text starts.
type Grab struct {
	Text   string `json:"text"`
	Plan   Plan   `json:"plan"`
	Marked bool   `json:"marked,omitempty"`
}

// ErrNothing means there was no text to take.
var ErrNothing = errors.New("there is no text before the cursor to rewrite: type something first")

type Options struct {
	Pane pane.Pane
	Info target.Info
	// Local is true when the pane's programs run on this machine, so the
	// shell hook's files can be read.
	Local bool
	// How forces one way in: hook, line, box or mark. Empty chooses.
	How         Kind
	LineEditors []string
	MarkTTL     time.Duration
}

// Choose says which way in suits the pane.
func Choose(o Options) Kind {
	if o.How != "" {
		return o.How
	}
	fg := target.Normalize(o.Info.Process)
	// A program that loaded a t-rex hook (a shell, or pi with its
	// extension) hands over its text exactly. Its files are on this
	// machine, so only for panes here.
	if o.Local && o.Info.PID > 0 && HasHook(o.Info.PID) {
		return Hook
	}
	if boxApp(o.Info) {
		return Box
	}
	for _, e := range o.LineEditors {
		if strings.EqualFold(e, fg) {
			return Line
		}
	}
	return Mark
}

var boxApps = map[string]bool{"claude": true, "claude-code": true, "codex": true}

func boxApp(i target.Info) bool {
	for _, s := range i.Signals() {
		if boxApps[s] {
			return true
		}
	}
	return false
}

func claudeCode(i target.Info) bool {
	for _, s := range i.Signals() {
		if s == "claude" || s == "claude-code" {
			return true
		}
	}
	return false
}

// Take finds the text.
func Take(ctx context.Context, o Options) (Grab, error) {
	var g Grab
	var err error
	how := Choose(o)
	// Every way but the hook types keys, which older servers can't.
	if how != Hook && !o.Pane.Rex.HasInput(ctx, o.Pane.Block) {
		return Grab{}, fmt.Errorf("%w; until then, t-rex works in shells that load its hook (`t-rex hook install`)", rex.ErrOldServer)
	}
	switch how {
	case Hook:
		return takeHook(ctx, o)
	case Box:
		g, err = takeBox(ctx, o.Pane)
		g.Plan.Lines = claudeCode(o.Info)
	case Line:
		g, err = takeLine(ctx, o.Pane, homeKeys(o.Info))
	default:
		g, err = takeMark(ctx, o)
	}
	if err == nil && !g.Marked {
		g.Plan.OneLine = o.Info.OneLine
	}
	return g, err
}

// homeKeys move a line editor to the start of the line, tried in turn:
// ctrl+a, which zsh binds and Home does not, then Home, for shells in vi
// mode. PowerShell's PSReadLine uses ctrl+a to select everything, so it
// gets Home alone.
func homeKeys(i target.Info) []string {
	switch target.Normalize(i.Process) {
	case "pwsh", "powershell":
		return []string{"home"}
	}
	return []string{"ctrl+a", "home"}
}

func takeLine(ctx context.Context, p pane.Pane, homes []string) (Grab, error) {
	end, err := p.Cursor(ctx)
	if err != nil {
		return Grab{}, err
	}
	start := end
	for _, home := range homes {
		if err := p.Keys(ctx, home); err != nil {
			return Grab{}, err
		}
		at, err := p.WaitMove(ctx, end, 400*time.Millisecond)
		if err != nil {
			return Grab{}, err
		}
		if at.Before(end) {
			start = at
			break
		}
		if end.Before(at) {
			// The key went in as text, as ctrl+a does in vi mode, where it
			// shows as ^A: take it out again.
			if err := p.Keys(ctx, "backspace"); err != nil {
				return Grab{}, err
			}
			if _, err := p.WaitMove(ctx, at, 400*time.Millisecond); err != nil {
				return Grab{}, err
			}
		}
	}
	if !start.Before(end) {
		return Grab{}, ErrNothing
	}
	last, err := p.Prev(ctx, end)
	if err != nil {
		return Grab{}, err
	}
	text, err := rawText(ctx, p, start, last)
	if err != nil {
		return Grab{}, err
	}
	n := pane.Chars(text)
	// Back to where the cursor was. Never End or ctrl+e: with
	// zsh-autosuggestions, those accept the grey suggestion.
	if err := p.Keys(ctx, pane.Repeat("right", n)...); err != nil {
		return Grab{}, err
	}
	if strings.TrimSpace(text) == "" {
		return Grab{}, ErrNothing
	}
	return Grab{Text: text, Plan: Plan{Kind: Line, Delete: n}}, nil
}

// rawText is the text between two cells, keeping spaces at its end: a line
// editor holds them, so they are part of what a backspace removes.
func rawText(ctx context.Context, p pane.Pane, from, to pane.Point) (string, error) {
	var out struct {
		Content string `json:"content"`
	}
	err := p.Rex.Terminal(ctx, p.Block, "format", map[string]any{
		"format": "text",
		"unwrap": true,
		"area": map[string]any{
			"from": map[string]any{"tag": "active", "x": from.X, "y": from.Y},
			"to":   map[string]any{"tag": "active", "x": to.X, "y": to.Y},
		},
	}, &out)
	return strings.TrimRight(out.Content, "\n"), err
}

// mark is where the first press found the cursor, with the screen around it
// to find the spot again if the screen scrolled.
type mark struct {
	Block string     `json:"block"`
	At    pane.Point `json:"at"`
	Line  string     `json:"line"`
	Above string     `json:"above"`
	Time  time.Time  `json:"time"`
}

func markPath(block string) string {
	return filepath.Join(config.StateDir(), "marks", fileName(block)+".json")
}

func fileName(block string) string {
	return strings.NewReplacer(":", "-", "/", "-", `\`, "-").Replace(block)
}

// HasMark reports whether a mark waits in the block.
func HasMark(block string, ttl time.Duration) bool {
	m, ok := loadMark(block)
	return ok && time.Since(m.Time) < ttl
}

// ClearMark forgets the block's mark.
func ClearMark(block string) { _ = os.Remove(markPath(block)) }

func loadMark(block string) (mark, bool) {
	data, err := os.ReadFile(markPath(block))
	if err != nil {
		return mark{}, false
	}
	var m mark
	return m, json.Unmarshal(data, &m) == nil && m.Block == block
}

func takeMark(ctx context.Context, o Options) (Grab, error) {
	p := o.Pane
	lines, err := p.Lines(ctx)
	if err != nil {
		return Grab{}, err
	}
	cur, err := p.Cursor(ctx)
	if err != nil {
		return Grab{}, err
	}
	m, ok := loadMark(p.Block)
	if !ok || time.Since(m.Time) > o.MarkTTL {
		m = mark{Block: p.Block, At: cur, Time: time.Now()}
		if cur.Y < len(lines) {
			m.Line = lines[cur.Y]
		}
		if cur.Y > 0 && cur.Y-1 < len(lines) {
			m.Above = lines[cur.Y-1]
		}
		if err := writeJSON(markPath(p.Block), m); err != nil {
			return Grab{}, err
		}
		return Grab{Marked: true, Plan: Plan{Kind: Mark}}, nil
	}
	ClearMark(p.Block)
	row, ok := FindMark(lines, m.At, m.Line, m.Above)
	if !ok {
		return Grab{}, errors.New("the mark has scrolled away: press again to mark where your text starts")
	}
	from := pane.Point{X: m.At.X, Y: row}
	if from == cur {
		// Pressed twice in a row: keep the mark for when there is text.
		_ = writeJSON(markPath(p.Block), m)
		return Grab{}, errors.New("nothing typed since the mark: type your text, then press again")
	}
	if !from.Before(cur) {
		return Grab{}, errors.New("the cursor is before the mark: press again to mark where your text starts")
	}
	last, err := p.Prev(ctx, cur)
	if err != nil {
		return Grab{}, err
	}
	text, err := p.Text(ctx, from, last)
	if err != nil {
		return Grab{}, err
	}
	text = strings.TrimRight(text, "\n")
	if strings.TrimSpace(text) == "" {
		return Grab{}, ErrNothing
	}
	return Grab{Text: text, Plan: Plan{Kind: Mark, Delete: pane.Chars(text)}}, nil
}

// FindMark finds the row the mark is on now: the row it was on, or one
// above if the screen scrolled, where the line still starts the way it did
// up to the mark and the line above it is unchanged.
func FindMark(lines []string, at pane.Point, line, above string) (int, bool) {
	prefix := pane.CutCells(line, at.X)
	for row := min(at.Y, len(lines)-1); row >= 0; row-- {
		if !strings.HasPrefix(lines[row], prefix) {
			continue
		}
		if above != "" && row > 0 && lines[row-1] != above {
			continue
		}
		return row, true
	}
	return 0, false
}

// Apply puts text where the grabbed text was.
func Apply(ctx context.Context, p pane.Pane, plan Plan, text string) error {
	if plan.OneLine {
		text = pane.Flatten(text)
	}
	switch plan.Kind {
	case Hook:
		return applyHook(ctx, p, plan.PID, text)
	case Box:
		if err := p.Replace(ctx, plan.Delete, ""); err != nil {
			return err
		}
		// What the screen showed may be a character or two short of what
		// the box holds, where it wrapped a line: delete what is left.
		for i := 0; i < 2; i++ {
			time.Sleep(60 * time.Millisecond)
			lines, err := p.Lines(ctx)
			if err != nil {
				break
			}
			cur, err := p.Cursor(ctx)
			if err != nil {
				break
			}
			b, err := ParseBox(lines, cur)
			if err != nil || b.Text == "" {
				break
			}
			if err := p.Replace(ctx, pane.Chars(b.Text), ""); err != nil {
				return err
			}
		}
		if plan.Lines {
			return p.ReplaceLines(ctx, 0, text)
		}
		return p.Replace(ctx, 0, text)
	default:
		if plan.Lines {
			return p.ReplaceLines(ctx, plan.Delete, text)
		}
		return p.Replace(ctx, plan.Delete, text)
	}
}

func writeJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Pending is a rewrite waiting for approval, and Last the rewrite most
// recently applied, kept per block so they can be finished or undone.
type Pending struct {
	Block    string      `json:"block"`
	Session  string      `json:"session"`
	Server   string      `json:"server,omitempty"`
	Original string      `json:"original"`
	Result   string      `json:"result"`
	Mode     string      `json:"mode"`
	Plan     Plan        `json:"plan"`
	Target   target.Info `json:"target"`
	Time     time.Time   `json:"time"`
}

func pendingPath(block string) string {
	return filepath.Join(config.StateDir(), "pending", fileName(block)+".json")
}
func lastPath(block string) string {
	return filepath.Join(config.StateDir(), "last", fileName(block)+".json")
}

func SavePending(p Pending) error { return writeJSON(pendingPath(p.Block), p) }
func SaveLast(p Pending) error    { return writeJSON(lastPath(p.Block), p) }
func DropPending(block string)    { _ = os.Remove(pendingPath(block)) }
func DropLast(block string)       { _ = os.Remove(lastPath(block)) }

func LoadPending(block string) (Pending, error) { return load(pendingPath(block)) }
func LoadLast(block string) (Pending, error)    { return load(lastPath(block)) }

func load(path string) (Pending, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Pending{}, fmt.Errorf("nothing to do here: no rewrite is waiting in this pane")
		}
		return Pending{}, err
	}
	var p Pending
	return p, json.Unmarshal(data, &p)
}
