// Package preview shows a rewrite before it replaces your text, in a
// floating Rex pane: what you wrote, what it becomes, and buttons to
// replace, edit, try another mode, copy, or keep yours. Every button works
// with a key and with a click or tap.
package preview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/term"

	"rex-plugins/t-rex/capture"
	"rex-plugins/t-rex/clipboard"
	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/modes"
	"rex-plugins/t-rex/rewrite"
	"rex-plugins/t-rex/rex"
	"rex-plugins/t-rex/sys"
)

type Options struct {
	Cfg   *config.Config
	Modes *modes.Set
	Rex   rex.Client
	Block string
	// EditFirst opens the result in the editor before showing it.
	EditFirst bool
	// Restart runs the preview again from scratch with EditFirst set. The
	// key reader can't be stopped while it waits for a key, and an editor
	// must not share the terminal with it, so on Unix this replaces the
	// process.
	Restart func() error
}

const editAgain = -1

type region struct {
	row, from, to int
	action        string
}

type view struct {
	o       Options
	out     io.Writer
	p       capture.Pending
	list    []modes.Mode
	busy    string // what is being done, while it is
	note    string // a passing message, such as "copied"
	err     string
	started time.Time
	scroll  int // the first row of the result in sight
	regions []region
	actions chan string
	results chan again
}

type again struct {
	out rewrite.Outcome
	err error
}

// Run shows the waiting rewrite for the block until it is replaced or
// dropped. It returns the exit code.
func Run(o Options) int {
	p, err := capture.LoadPending(o.Block)
	if err != nil {
		fmt.Fprintln(os.Stderr, "t-rex:", err)
		return 1
	}
	v := &view{o: o, out: os.Stdout, p: p, list: o.Modes.List(), actions: make(chan string, 16), results: make(chan again, 1), started: time.Now()}
	if o.EditFirst {
		v.edit()
	}
	restore, err := v.setup()
	if err != nil {
		fmt.Fprintln(os.Stderr, "t-rex:", err)
		return 1
	}
	go v.read()
	code := v.loop()
	restore()
	if code == editAgain {
		if err := o.Restart(); err != nil {
			fmt.Fprintln(os.Stderr, "t-rex:", err)
			return 1
		}
	}
	return code
}

func (v *view) setup() (func(), error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return nil, errors.New("the preview needs a terminal")
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	// Alternate screen, hidden cursor, mouse clicks in SGR form, a title.
	fmt.Fprint(v.out, "\x1b[?1049h\x1b[?25l\x1b[?1000h\x1b[?1006h\x1b]2;T-Rex\x07")
	return func() {
		fmt.Fprint(v.out, "\x1b[?1006l\x1b[?1000l\x1b[?25h\x1b[?1049l")
		_ = term.Restore(fd, old)
	}, nil
}

func (v *view) loop() int {
	ctx := context.Background()
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	v.render()
	for {
		select {
		case <-tick.C:
			if v.busy != "" {
				v.render()
			}
			continue
		case r := <-v.results:
			v.busy = ""
			if r.err != nil {
				v.err = r.err.Error()
			} else {
				v.p.Result, v.p.Mode = r.out.Result, r.out.Mode
				v.scroll = 0
			}
		case a := <-v.actions:
			if code, done := v.act(ctx, a); done {
				return code
			}
		}
		v.render()
	}
}

func (v *view) act(ctx context.Context, a string) (int, bool) {
	if v.busy != "" && a != "cancel" {
		return 0, false
	}
	switch a {
	case "up", "down", "pgup", "pgdn", "home", "end":
		v.scrollBy(a)
		return 0, false
	}
	v.note, v.err = "", ""
	switch {
	case a == "replace":
		text := v.p.Result
		if err := rewrite.Apply(ctx, v.o.Rex, v.o.Block, &text); err != nil {
			v.err = err.Error()
			return 0, false
		}
		return 0, true
	case a == "cancel":
		rewrite.Cancel(v.o.Block)
		return 130, true
	case a == "copy":
		_ = clipboard.Copy(v.p.Result, v.out)
		v.note = "copied"
	case a == "edit":
		if v.o.Restart != nil {
			return editAgain, true
		}
		v.err = "editing is not available here"
	case a == "next" || a == "prev":
		v.switchMode(ctx, v.step(a == "next"))
	case strings.HasPrefix(a, "mode:"):
		v.switchMode(ctx, strings.TrimPrefix(a, "mode:"))
	}
	return 0, false
}

func (v *view) step(forward bool) string {
	for i, m := range v.list {
		if m.Name == v.p.Mode {
			d := 1
			if !forward {
				d = len(v.list) - 1
			}
			return v.list[(i+d)%len(v.list)].Name
		}
	}
	return v.list[0].Name
}

func (v *view) switchMode(ctx context.Context, name string) {
	if name == v.p.Mode {
		return
	}
	title := name
	if m, ok := v.o.Modes.Get(name); ok {
		title = m.Title
	}
	v.busy = "rewriting as " + title
	v.started = time.Now()
	v.render()
	go func() {
		out, err := rewrite.Again(ctx, v.o.Cfg, v.o.Modes, v.o.Rex, v.o.Block, name)
		v.results <- again{out, err}
	}()
}

// edit opens the result in the user's editor, before the preview takes
// the terminal.
func (v *view) edit() {
	f, err := os.CreateTemp("", "t-rex-*.txt")
	if err != nil {
		v.err = err.Error()
		return
	}
	defer os.Remove(f.Name())
	_, _ = f.WriteString(v.p.Result)
	f.Close()
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		for _, e := range []string{"nvim", "vim", "nano", "vi", "edit", "notepad"} {
			if sys.LookPath(e) != "" {
				editor = e
				break
			}
		}
	}
	fields := strings.Fields(editor)
	if len(fields) == 0 {
		v.err = "set $EDITOR to edit"
		return
	}
	cmd := exec.Command(fields[0], append(fields[1:], f.Name())...)
	if p := sys.LookPath(fields[0]); p != "" {
		cmd.Path = p
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = sys.Env()
	if err := cmd.Run(); err != nil {
		v.err = fmt.Sprintf("%s: %v", fields[0], err)
		return
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		v.err = err.Error()
		return
	}
	edited := strings.TrimRight(string(data), "\n")
	if edited != v.p.Result {
		v.p.Result = edited
		_ = capture.SavePending(v.p)
		v.note = "edited: ⏎ replaces your text with it"
	}
}

// --- input ---

func (v *view) read() {
	buf := make([]byte, 256)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			v.actions <- "cancel"
			return
		}
		for _, a := range v.parse(buf[:n]) {
			v.actions <- a
		}
	}
}

func (v *view) parse(b []byte) []string {
	var out []string
	for len(b) > 0 {
		switch {
		case b[0] == 0x1b && len(b) == 1:
			out = append(out, "cancel")
			b = b[1:]
		case strings.HasPrefix(string(b), "\x1b[<"):
			end := strings.IndexAny(string(b), "Mm")
			if end < 0 {
				return out
			}
			var btn, x, y int
			_, _ = fmt.Sscanf(string(b[3:end]), "%d;%d;%d", &btn, &x, &y)
			switch {
			case b[end] == 'M' && btn == 0:
				if a := v.hit(y, x); a != "" {
					out = append(out, a)
				}
			case btn == 64: // the wheel
				out = append(out, "up", "up", "up")
			case btn == 65:
				out = append(out, "down", "down", "down")
			}
			b = b[end+1:]
		case strings.HasPrefix(string(b), "\x1b[Z"):
			out = append(out, "prev")
			b = b[3:]
		case scrollKey(b) != "":
			k := scrollKey(b)
			out = append(out, scrollKeys[k])
			b = b[len(k):]
		case b[0] == 0x1b:
			i := 1
			for i < len(b) && !(b[i] >= 0x40 && b[i] <= 0x7e && i > 1) {
				i++
			}
			b = b[min(i+1, len(b)):]
		default:
			c := b[0]
			b = b[1:]
			switch {
			case c == '\r' || c == '\n':
				out = append(out, "replace")
			case c == 0x03 || c == 'q':
				out = append(out, "cancel")
			case c == '\t':
				out = append(out, "next")
			case c == 'e':
				out = append(out, "edit")
			case c == 'k':
				out = append(out, "up")
			case c == 'j':
				out = append(out, "down")
			case c == ' ':
				out = append(out, "pgdn")
			case c == 'c':
				out = append(out, "copy")
			case c >= '1' && c <= '9':
				if i := int(c - '1'); i < len(v.list) {
					out = append(out, "mode:"+v.list[i].Name)
				}
			}
		}
	}
	return out
}

var scrollKeys = map[string]string{
	"\x1b[A": "up", "\x1bOA": "up", "\x1b[B": "down", "\x1bOB": "down",
	"\x1b[5~": "pgup", "\x1b[6~": "pgdn",
	"\x1b[H": "home", "\x1b[1~": "home", "\x1b[F": "end", "\x1b[4~": "end",
}

func scrollKey(b []byte) string {
	for k := range scrollKeys {
		if strings.HasPrefix(string(b), k) {
			return k
		}
	}
	return ""
}

// scrollBy moves the result in sight; render keeps it in range.
func (v *view) scrollBy(a string) {
	_, h := v.size()
	page := max(1, h-8)
	switch a {
	case "up":
		v.scroll--
	case "down":
		v.scroll++
	case "pgup":
		v.scroll -= page
	case "pgdn":
		v.scroll += page
	case "home":
		v.scroll = 0
	case "end":
		v.scroll = 1 << 20
	}
	v.scroll = max(0, v.scroll)
}

func (v *view) size() (int, int) {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w < 20 || h < 6 {
		return 80, 20
	}
	return w, h
}

func (v *view) hit(row, col int) string {
	for _, r := range v.regions {
		if r.row == row && col >= r.from && col < r.to {
			return r.action
		}
	}
	return ""
}

// --- drawing ---

const (
	reset = "\x1b[0m"
	bold  = "\x1b[1m"
	dim   = "\x1b[2m"
	red   = "\x1b[31m"
	green = "\x1b[32m"
	cyan  = "\x1b[36m"
	inv   = "\x1b[7m"
)

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type line struct {
	b       strings.Builder
	col     int
	width   int
	row     int
	regions *[]region
}

func (l *line) text(style, s string) {
	room := l.width - l.col + 1
	if room <= 0 {
		return
	}
	if n := utf8.RuneCountInString(s); n > room {
		s = string([]rune(s)[:max(0, room-1)]) + "…"
	}
	if style != "" {
		l.b.WriteString(style)
	}
	l.b.WriteString(s)
	if style != "" {
		l.b.WriteString(reset)
	}
	l.col += utf8.RuneCountInString(s)
}

func (l *line) button(style, s, action string) {
	from := l.col
	l.text(style, s)
	*l.regions = append(*l.regions, region{row: l.row, from: from, to: l.col, action: action})
}

func (v *view) render() {
	w, h := v.size()
	v.regions = nil
	var rows []*line
	add := func() *line {
		l := &line{width: w, col: 1, row: len(rows) + 1, regions: &v.regions}
		rows = append(rows, l)
		return l
	}

	// The modes, the current one highlighted.
	top := add()
	top.text(bold+cyan, " T-Rex ")
	for i, m := range v.list {
		label := fmt.Sprintf(" %d %s ", i+1, m.Title)
		style := dim
		if m.Name == v.p.Mode {
			style = inv + bold
		}
		top.button(style, label, "mode:"+m.Name)
	}

	// The buttons and the status take the last two rows; the texts share
	// the rest, yours getting at most a third.
	room := h - len(rows) - 4
	orig := wrapAll(v.p.Original, w-2)
	res := wrapAll(v.p.Result, w-2)
	origRows := min(len(orig), max(1, room/3))
	resRows := max(1, room-origRows-1)

	l := add()
	l.text(dim, " yours")
	for i := 0; i < origRows; i++ {
		l := add()
		s := orig[i]
		if i == origRows-1 && len(orig) > origRows {
			s = fmt.Sprintf("… %d more lines", len(orig)-origRows+1)
		}
		l.text(dim, " "+s)
	}
	// The result scrolls: ↑ ↓, Page Up and Down, the wheel.
	v.scroll = min(v.scroll, max(0, len(res)-resRows))
	l = add()
	l.text(green, " becomes")
	if len(res) > resRows {
		last := min(len(res), v.scroll+resRows)
		l.text(dim, fmt.Sprintf("   lines %d–%d of %d · ↑↓ or the wheel to scroll", v.scroll+1, last, len(res)))
	}
	for i := v.scroll; i < v.scroll+resRows && i < len(res); i++ {
		add().text("", " "+res[i])
	}
	for len(rows) < h-2 {
		add()
	}

	status := add()
	switch {
	case v.busy != "":
		frame := spinner[int(time.Since(v.started)/(80*time.Millisecond))%len(spinner)]
		status.text(cyan, " "+frame+" "+v.busy+"…")
	case v.err != "":
		status.text(red, " "+v.err)
	case v.note != "":
		status.text(green, " "+v.note)
	}
	bar := add()
	bar.text("", " ")
	bar.button(inv+bold, " ⏎ Replace ", "replace")
	bar.text("", "  ")
	bar.button(inv, " e Edit ", "edit")
	bar.text("", "  ")
	bar.button(inv, " ⇥ Another mode ", "next")
	bar.text("", "  ")
	bar.button(inv, " c Copy ", "copy")
	bar.text("", "  ")
	bar.button(inv, " esc Keep mine ", "cancel")

	var b strings.Builder
	b.WriteString("\x1b[H")
	for i, r := range rows {
		if i >= h {
			break
		}
		b.WriteString(r.b.String())
		b.WriteString("\x1b[K")
		if i < len(rows)-1 && i < h-1 {
			b.WriteString("\r\n")
		}
	}
	fmt.Fprint(v.out, b.String())
}

func wrapAll(s string, w int) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		out = append(out, wrap(para, w)...)
	}
	return out
}

func wrap(s string, w int) []string {
	if w < 10 {
		w = 10
	}
	if utf8.RuneCountInString(s) <= w {
		return []string{s}
	}
	var out []string
	var cur []rune
	for _, word := range strings.SplitAfter(s, " ") {
		r := []rune(word)
		if len(cur)+len(r) > w && len(cur) > 0 {
			out = append(out, strings.TrimRight(string(cur), " "))
			cur = nil
		}
		for len(r) > w {
			out = append(out, string(r[:w]))
			r = r[w:]
		}
		cur = append(cur, r...)
	}
	if len(cur) > 0 {
		out = append(out, strings.TrimRight(string(cur), " "))
	}
	return out
}
