package capture

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"rex-plugins/t-rex/pane"
)

// An agent's input box, read off the screen. Claude Code draws it between
// two rules, as a ❯ line with the rows under it indented; once the text is
// taller than the box, the box scrolls and its rules say how many rows are
// out of sight ("─── ↑ 3 more ───"). Codex draws a › line, and the box ends
// at a blank line.

var (
	promptMarks = []string{"❯ ", "› ", "> "}
	placeholder = regexp.MustCompile(`\[(Pasted text|Image|Pasted image) #\d+`)
	moreRows    = regexp.MustCompile(`([↑↓])\s*(\d+)\s+more`)
)

var errNotAtEnd = errors.New("put the cursor at the end of your text first")

// BoxText is an agent's input box as read off the screen.
type BoxText struct {
	Text      string
	First     int // the row of the prompt line
	Last      int // the last row of the input
	EndColumn int // the cell just after the last character
}

// boxView is what the screen shows of an input box.
type boxView struct {
	rows   []string // the rows in sight, without the prompt mark or indent
	first  int      // the screen row of rows[0]
	indent int      // the prompt mark's width, which the rows under it are indented by
	border int      // the width of a side border, as older Claude Code draws
	above  int      // rows scrolled out of sight above
	below  int      // and below
	ruled  bool     // the box is between rules, so a blank row is part of the text
	width  int      // the rules' width, where the box wraps rows
}

func (v boxView) last() int { return v.first + len(v.rows) - 1 }

func (v boxView) end() int {
	return pane.Width(v.rows[len(v.rows)-1]) + v.indent + v.border
}

// viewBox finds the input box around the cursor.
func viewBox(lines []string, cur pane.Point) (boxView, error) {
	if cur.Y < 0 || cur.Y >= len(lines) {
		return boxView{}, errors.New("the cursor is not on the screen")
	}
	v := boxView{first: -1}
	for y := cur.Y; y >= 0 && y >= cur.Y-60; y-- {
		l := unborder(lines[y])
		if m := promptMark(l); m != "" {
			v.first, v.indent = y, utf8.RuneCountInString(m)
			if y > 0 {
				if above := unborder(lines[y-1]); isRule(above) {
					v.ruled, v.width = true, pane.Width(strings.TrimSpace(above))
				}
			}
			break
		}
		if y == cur.Y || !isRule(l) {
			continue
		}
		// A rule above the cursor, and no prompt between them: the top of
		// a box that scrolled, or not an input box at all.
		n := more(l, "↑")
		if n == 0 {
			break
		}
		v.first, v.indent, v.above, v.ruled, v.width = y+1, 2, n, true, pane.Width(strings.TrimSpace(l))
		break
	}
	if v.first < 0 {
		return boxView{}, errors.New("could not find the input box: put the cursor at the end of your text in it")
	}
	v.border = borderWidth(lines[v.first])
	pad := strings.Repeat(" ", v.indent)
	for y := v.first; y < len(lines); y++ {
		l := unborder(lines[y])
		if y == v.first && v.above == 0 {
			head := []rune(l)
			v.rows = append(v.rows, strings.TrimRight(string(head[min(v.indent, len(head)):]), " "))
			continue
		}
		if isRule(l) {
			v.below = more(l, "↓")
			break
		}
		if strings.TrimSpace(l) == "" {
			if !v.ruled {
				break
			}
			v.rows = append(v.rows, "")
			continue
		}
		if !strings.HasPrefix(l, pad) {
			break
		}
		v.rows = append(v.rows, strings.TrimRight(strings.TrimPrefix(l, pad), " "))
	}
	// Blank rows under the cursor are the box's padding, not text.
	for len(v.rows) > 1 && v.rows[len(v.rows)-1] == "" && v.last() > cur.Y {
		v.rows = v.rows[:len(v.rows)-1]
	}
	return v, nil
}

// text is the box's rows as the text they show. Rows the box wrapped are
// joined again: where the next row's first word would not have fit on this
// one, the box broke the line, not you.
func boxText(rows []string, indent, width int) string {
	if len(rows) == 0 {
		return ""
	}
	limit := width - 3 // Claude Code keeps three cells free on the right
	var b strings.Builder
	b.WriteString(rows[0])
	for i := 1; i < len(rows); i++ {
		prev, next := rows[i-1], rows[i]
		word, _, _ := strings.Cut(next, " ")
		used := indent + pane.Width(prev)
		switch {
		case width <= 0 || prev == "" || word == "":
			b.WriteByte('\n')
		case !strings.Contains(strings.TrimSpace(prev), " ") && used >= limit-1:
			// One word too long for a row, broken in the middle.
		case used+1+pane.Width(word) > limit:
			b.WriteByte(' ')
		default:
			b.WriteByte('\n')
		}
		b.WriteString(next)
	}
	return b.String()
}

// ParseBox reads the input box around the cursor, which must be at the end
// of the text. A box that scrolled can't be read from one screen: see
// readScrolled.
func ParseBox(lines []string, cur pane.Point) (BoxText, error) {
	v, err := viewBox(lines, cur)
	if err != nil {
		return BoxText{}, err
	}
	if v.above > 0 {
		return BoxText{}, errScrolled
	}
	return v.result(cur, v.rows)
}

var errScrolled = errors.New("the input box scrolled")

// result checks the cursor is at the end of the text and puts rows together.
func (v boxView) result(cur pane.Point, rows []string) (BoxText, error) {
	text := boxText(rows, v.indent, v.width)
	if placeholder.MatchString(text) {
		return BoxText{}, errors.New("the input holds a pasted block or an image, which the screen does not show: rewrite it before pasting, or use the palette")
	}
	if strings.TrimSpace(text) == "" {
		return BoxText{}, ErrNothing
	}
	if v.below > 0 || cur.Y != v.last() || cur.X < v.end() {
		return BoxText{}, errNotAtEnd
	}
	return BoxText{Text: text, First: v.first, Last: v.last(), EndColumn: v.end()}, nil
}

func takeBox(ctx context.Context, p pane.Pane) (Grab, error) {
	lines, err := p.Lines(ctx)
	if err != nil {
		return Grab{}, err
	}
	cur, err := p.Cursor(ctx)
	if err != nil {
		return Grab{}, err
	}
	b, err := ParseBox(lines, cur)
	if errors.Is(err, errScrolled) {
		b, err = readScrolled(ctx, p, lines, cur)
	}
	if err != nil {
		return Grab{}, err
	}
	return Grab{Text: b.Text, Plan: Plan{Kind: Box, Delete: pane.Chars(b.Text)}}, nil
}

// readScrolled reads a box too tall to show whole. Moving the cursor up
// scrolls it, so t-rex moves up a box's height at a time, reading each
// view, until the prompt line shows; never further, as one more ↑ would
// bring back an earlier prompt. Then it moves the cursor back down to the
// end of the text.
func readScrolled(ctx context.Context, p pane.Pane, lines []string, cur pane.Point) (BoxText, error) {
	v, err := viewBox(lines, cur)
	if err != nil {
		return BoxText{}, err
	}
	if len(v.rows) == 0 || v.below > 0 || cur.Y != v.last() || cur.X < v.end() {
		return BoxText{}, errNotAtEnd
	}
	start, first := cur, v
	total := v.above + len(v.rows)
	rows := make([]string, total)
	seen := make([]bool, total)
	keep := func(v boxView) {
		for i, r := range v.rows {
			if j := v.above + i; j >= 0 && j < total {
				rows[j], seen[j] = r, true
			}
		}
	}
	keep(v)

	ups := 0
	back := func() error {
		if ups == 0 {
			return nil
		}
		if err := p.Keys(ctx, pane.Repeat("down", ups)...); err != nil {
			return err
		}
		ups = 0
		for range 10 {
			time.Sleep(30 * time.Millisecond)
			if now, err := p.Cursor(ctx); err == nil && now == start {
				return nil
			}
		}
		// Up and down may not keep the column: end of line puts it back.
		if err := p.Keys(ctx, "ctrl+e"); err != nil {
			return err
		}
		time.Sleep(60 * time.Millisecond)
		if now, err := p.Cursor(ctx); err != nil || now != start {
			return errors.New("could not put the cursor back at the end of your text: put it there, then try again")
		}
		return nil
	}

	step := cur.Y - v.first // to the top row in sight, which scrolls nothing
	for v.above > 0 {
		if ups > total {
			_ = back()
			return BoxText{}, errors.New("the input box did not scroll as expected")
		}
		n := step + min(v.above, max(1, len(v.rows)-1))
		if err := p.Keys(ctx, pane.Repeat("up", n)...); err != nil {
			_ = back()
			return BoxText{}, err
		}
		ups += n
		step = 0
		time.Sleep(40 * time.Millisecond)
		lines, err := p.Lines(ctx)
		if err == nil {
			var at pane.Point
			if at, err = p.Cursor(ctx); err == nil {
				v, err = viewBox(lines, at)
			}
		}
		if err != nil {
			_ = back()
			return BoxText{}, err
		}
		keep(v)
	}
	top := v
	if err := back(); err != nil {
		return BoxText{}, err
	}
	for i, ok := range seen {
		if !ok {
			return BoxText{}, errors.New("could not read row " + strconv.Itoa(i+1) + " of the input box")
		}
	}
	// The indent and width are the prompt view's; the end is checked
	// against the view the cursor started in.
	first.indent, first.width = top.indent, top.width
	b, err := first.result(start, rows)
	if err != nil {
		return BoxText{}, err
	}
	b.First = -1 // out of sight
	return b, nil
}

func promptMark(l string) string {
	for _, m := range promptMarks {
		if strings.HasPrefix(l, m) || l == strings.TrimSpace(m) {
			return m
		}
	}
	return ""
}

// more is the count in a rule's "↑ 3 more" (dir "↑") or "↓ 3 more".
func more(l, dir string) int {
	for _, m := range moreRows.FindAllStringSubmatch(l, -1) {
		if m[1] == dir {
			n, _ := strconv.Atoi(m[2])
			return n
		}
	}
	return 0
}

// unborder drops a box's side borders, as older Claude Code draws them,
// and reads no-break spaces, which Claude Code puts after its ❯, as spaces.
func unborder(l string) string {
	l = strings.ReplaceAll(l, " ", " ")
	l = strings.TrimRight(l, " ")
	if strings.HasPrefix(l, "│") {
		l = strings.TrimPrefix(l, "│")
		l = strings.TrimSuffix(strings.TrimRight(l, " "), "│")
		l = strings.TrimPrefix(l, " ")
	}
	return l
}

func borderWidth(l string) int {
	if strings.HasPrefix(l, "│") {
		return 2
	}
	return 0
}

// isRule reports whether l is a horizontal rule, plain or with a note in
// it such as "─── ↑ 3 more ───".
func isRule(l string) bool {
	t := strings.TrimSpace(l)
	if t == "" {
		return false
	}
	const rule = "─━-═╭╮╰╯"
	if strings.Trim(t, rule) == "" {
		return true
	}
	return strings.HasPrefix(t, "──") && strings.HasSuffix(t, "──")
}
