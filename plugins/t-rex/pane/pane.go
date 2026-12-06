// Package pane reads and edits the text in a Rex terminal pane: where the
// cursor is, what is on the screen, and keys and pastes sent to it.
package pane

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rex-plugins/t-rex/rex"
)

// Point is a cell of the live screen: X is its column and Y its row, both
// counted from 0.
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

func (p Point) Before(q Point) bool { return p.Y < q.Y || (p.Y == q.Y && p.X < q.X) }

// Pane is one terminal block.
type Pane struct {
	Rex   rex.Client
	Block string
}

var cursorSeq = regexp.MustCompile(`\x1b\[(\d+);(\d+)H`)

// Cursor is where the cursor is on the live screen.
func (p Pane) Cursor(ctx context.Context) (Point, error) {
	var out struct {
		Content string `json:"content"`
	}
	err := p.Rex.Terminal(ctx, p.Block, "format", map[string]any{
		"format":       "vt",
		"extra_cursor": true,
		"area":         map[string]any{"from": map[string]any{"tag": "active", "x": 0, "y": 0}},
	}, &out)
	if err != nil {
		return Point{}, err
	}
	m := cursorSeq.FindAllStringSubmatch(out.Content, -1)
	if len(m) == 0 {
		return Point{}, errors.New("rex did not report the cursor")
	}
	last := m[len(m)-1]
	row, _ := strconv.Atoi(last[1])
	col, _ := strconv.Atoi(last[2])
	return Point{X: col - 1, Y: row - 1}, nil
}

// BracketedPaste reports whether the program in the pane has turned on
// bracketed paste. Without it, each newline in a paste is a press of Enter,
// which runs or sends what is there. An error means Rex could not say.
func (p Pane) BracketedPaste(ctx context.Context) (bool, error) {
	var out struct {
		Modes []struct {
			Number int  `json:"number"`
			Set    bool `json:"set"`
		} `json:"modes"`
	}
	if err := p.Rex.Terminal(ctx, p.Block, "modes", nil, &out); err != nil {
		return false, err
	}
	for _, m := range out.Modes {
		if m.Number == 2004 {
			return m.Set, nil
		}
	}
	return false, errors.New("rex did not report bracketed paste")
}

// Lines is the live screen as text, one string per row, without trailing
// blanks.
func (p Pane) Lines(ctx context.Context) ([]string, error) {
	var out struct {
		Content string `json:"content"`
	}
	err := p.Rex.Terminal(ctx, p.Block, "format", map[string]any{
		"format": "text",
		"trim":   true,
		"area":   map[string]any{"from": map[string]any{"tag": "active", "x": 0, "y": 0}},
	}, &out)
	if err != nil {
		return nil, err
	}
	return strings.Split(out.Content, "\n"), nil
}

// Text is the text from one cell to another, both included, with lines the
// terminal wrapped joined again.
func (p Pane) Text(ctx context.Context, from, to Point) (string, error) {
	if to.Before(from) {
		return "", nil
	}
	var out struct {
		Content string `json:"content"`
	}
	err := p.Rex.Terminal(ctx, p.Block, "format", map[string]any{
		"format": "text",
		"trim":   true,
		"unwrap": true,
		"area": map[string]any{
			"from": map[string]any{"tag": "active", "x": from.X, "y": from.Y},
			"to":   map[string]any{"tag": "active", "x": to.X, "y": to.Y},
		},
	}, &out)
	return out.Content, err
}

// Columns is the terminal's width.
func (p Pane) Columns(ctx context.Context) (int, error) {
	var out struct {
		Columns int `json:"columns"`
	}
	err := p.Rex.Terminal(ctx, p.Block, "size", nil, &out)
	if err == nil && out.Columns <= 0 {
		err = errors.New("rex reported no terminal width")
	}
	return out.Columns, err
}

// Prev is the cell just before q, at the end of the previous row when q
// starts one.
func (p Pane) Prev(ctx context.Context, q Point) (Point, error) {
	if q.X > 0 {
		return Point{X: q.X - 1, Y: q.Y}, nil
	}
	if q.Y == 0 {
		return Point{X: -1, Y: -1}, nil
	}
	cols, err := p.Columns(ctx)
	if err != nil {
		return Point{}, err
	}
	return Point{X: cols - 1, Y: q.Y - 1}, nil
}

// Keys presses keys, in one write so nothing lands between them. Each key is
// in Rex's key syntax, such as ctrl+a or backspace.
func (p Pane) Keys(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	parts := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, map[string]any{"key": k})
	}
	return p.Rex.Input(ctx, p.Block, parts)
}

// Repeat is key n times.
func Repeat(key string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = key
	}
	return out
}

// Write sends bytes to the program as if typed, such as an escape sequence
// a shell hook is bound to.
func (p Pane) Write(ctx context.Context, data string) error {
	return p.Rex.Terminal(ctx, p.Block, "write", map[string]any{"data": data}, nil)
}

// Replace deletes n characters before the cursor and pastes text there, in
// one write.
func (p Pane) Replace(ctx context.Context, n int, text string) error {
	parts := make([]map[string]any, 0, n+1)
	for i := 0; i < n; i++ {
		parts = append(parts, map[string]any{"key": "backspace"})
	}
	if text != "" {
		parts = append(parts, map[string]any{"paste": text})
	}
	return p.Rex.Input(ctx, p.Block, parts)
}

// ReplaceLines is Replace for an input that collapses a long paste into a
// placeholder, as Claude Code does ("[Pasted text #1 +5 lines]"): each
// line goes in as pastes of a few hundred characters, with Shift+Enter
// between lines, so the text shows and can be edited.
func (p Pane) ReplaceLines(ctx context.Context, n int, text string) error {
	parts := make([]map[string]any, 0, n+8)
	for i := 0; i < n; i++ {
		parts = append(parts, map[string]any{"key": "backspace"})
	}
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			parts = append(parts, map[string]any{"key": "shift+enter"})
		}
		r := []rune(line)
		for len(r) > 0 {
			k := min(200, len(r))
			parts = append(parts, map[string]any{"paste": string(r[:k])})
			r = r[k:]
		}
	}
	return p.Rex.Input(ctx, p.Block, parts)
}

// WaitMove waits until the cursor leaves from, and returns where it went.
// It returns from when the cursor stays put.
func (p Pane) WaitMove(ctx context.Context, from Point, limit time.Duration) (Point, error) {
	deadline := time.Now().Add(limit)
	for {
		c, err := p.Cursor(ctx)
		if err != nil || c != from || time.Now().After(deadline) {
			return c, err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// Chars counts what a backspace deletes one at a time.
func Chars(s string) int { return utf8.RuneCountInString(s) }

// Width is how many cells s takes on a terminal: two for wide characters,
// such as CJK and most emoji, none for combining marks.
func Width(s string) int {
	n := 0
	for _, r := range s {
		n += runeWidth(r)
	}
	return n
}

// CutCells is the start of s that fills n cells.
func CutCells(s string, n int) string {
	w := 0
	for i, r := range s {
		if w >= n {
			return s[:i]
		}
		w += runeWidth(r)
	}
	return s
}

func runeWidth(r rune) int {
	switch {
	case r == 0, r >= 0x300 && r <= 0x36F, r == 0x200B, r == 0x200D, r >= 0xFE00 && r <= 0xFE0F:
		return 0
	case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF, r >= 0xFE30 && r <= 0xFE4F, r >= 0xFF00 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6, r >= 0x1F300 && r <= 0x1F64F, r >= 0x1F900 && r <= 0x1F9FF,
		r >= 0x20000 && r <= 0x3FFFD:
		return 2
	}
	return 1
}

// Flatten puts text on one line, for a program where a newline would press
// Enter: lines are joined with a space, a shell's trailing backslash and
// blank lines are dropped.
func Flatten(s string) string {
	var parts []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasSuffix(l, "\\") {
			l = strings.TrimSpace(strings.TrimSuffix(l, "\\"))
		}
		if l != "" {
			parts = append(parts, l)
		}
	}
	return strings.Join(parts, " ")
}
