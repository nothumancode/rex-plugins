// Package hud is the recorder: it listens, shows a level meter and the mode
// in a small floating Rex pane, then transcribes, cleans up and types the
// result into the target pane. Everything in it works with a key, a click,
// or a signal from a second press of the dictation shortcut.
package hud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/term"

	"rex-plugins/dictation/internal/audio"
	"rex-plugins/dictation/internal/localstt"
	"rex-plugins/dictation/internal/pipeline"
	"rex-plugins/dictation/internal/session"
	"rex-plugins/t-rex/clipboard"
	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/modes"
	"rex-plugins/t-rex/rex"
	"rex-plugins/t-rex/secret"
	"rex-plugins/t-rex/target"
)

type Options struct {
	Cfg    *config.Config
	Modes  *modes.Set
	Rex    rex.Client
	Target string // the block that receives the text
	Mode   string // a mode name, "auto", or "" for the default
	Source audio.Source
	// Audio is a recording to process again instead of recording.
	Audio []byte
	// Headless runs without a screen, controlled by signals only.
	Headless bool
	// Result is where a headless run writes its result as JSON.
	Result string
	// NoDeliver leaves the text for the caller instead of typing it.
	NoDeliver bool
	// Shortcut names the dictation key, for the hint line.
	Shortcut string
}

type phase int

const (
	recording phase = iota
	processing
	done
	failed
	cancelled
)

type state struct {
	mu          sync.Mutex
	phase       phase
	mode        string // the chosen mode
	pendingMode string // a mode a stop request asked for
	auto        bool   // mode came from the target
	because     string // why auto chose it
	modeList    []modes.Mode
	target      target.Info
	targetOK    bool
	started     time.Time
	levels      []float64
	heard       bool // speech has been heard
	lastLoud    time.Time
	stage       string
	raw         string
	result      pipeline.Result
	err         error
	note        string
	submit      bool
	deviceErr   error
	device      string
	finished    time.Time
}

type ui struct {
	o       Options
	s       *state
	out     *os.File
	regions []region
	stop    chan bool // true: also press Enter
	cancel  context.CancelFunc
	actions chan string
}

type region struct {
	row, from, to int
	action        string
}

// Run records and processes one dictation and returns the exit status.
func Run(o Options) int {
	u := &ui{o: o, s: &state{started: time.Now()}, out: os.Stdout, stop: make(chan bool, 1), actions: make(chan string, 16)}
	u.s.modeList = o.Modes.List()
	u.s.mode, u.s.auto = u.initialMode()

	ctx, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	defer cancel()

	if err := session.Claim(session.Active{
		Block: os.Getenv("REX_BLOCK"), Target: o.Target, Session: o.Rex.Session,
		Mode: u.s.mode, Result: o.Result, Started: u.s.started, Recording: o.Audio == nil,
	}); err != nil {
		fmt.Fprintln(os.Stderr, "rex-dictate:", err)
		return 3
	}
	defer session.Release()

	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sigs)
	go func() {
		for range sigs {
			u.actions <- "cancel"
		}
	}()
	// Stop and cancel requests from `rex-dictate stop` and `cancel`.
	go session.Watch(ctx, func(c session.Control) {
		if c.Mode != "" {
			u.s.mu.Lock()
			u.s.pendingMode = c.Mode
			u.s.mu.Unlock()
		}
		u.actions <- c.Action
	})

	if !o.Headless {
		restore, err := u.setupTerminal()
		if err != nil {
			fmt.Fprintln(os.Stderr, "rex-dictate:", err)
			return 1
		}
		defer restore()
		go u.readInput()
		go u.renderLoop(ctx)
	}

	u.warmUp(ctx)
	code := u.loop(ctx)
	if !o.Headless {
		u.render()
		if code == 0 {
			time.Sleep(450 * time.Millisecond)
		}
	}
	return code
}

func (u *ui) initialMode() (string, bool) {
	m := u.o.Mode
	if m == "" {
		m = u.o.Cfg.DefaultMode
	}
	if m == "auto" {
		return u.o.Cfg.Auto.Fallback, true
	}
	if _, ok := u.o.Modes.Get(m); !ok {
		return "generic", false
	}
	return m, false
}

// warmUp does the slow lookups while the user speaks: what the target is,
// the API keys, and the local model.
func (u *ui) warmUp(ctx context.Context) {
	cfg := u.o.Cfg
	go func() {
		lines := cfg.ContextLines
		info := target.Capture(ctx, u.o.Rex, u.o.Target, lines)
		u.s.mu.Lock()
		u.s.target, u.s.targetOK = info, true
		if u.s.auto && u.o.Target != "" {
			if m, because := target.AutoMode(info, cfg.Auto); m != "" {
				if _, ok := u.o.Modes.Get(m); ok {
					u.s.mode, u.s.because = m, because
				}
			}
		}
		recording := u.s.phase == recording
		u.s.mu.Unlock()
		session.Update(u.activeRecord(recording))
	}()
	for _, name := range []string{cfg.Transcription.Provider, cfg.LLM.Provider} {
		if p, err := cfg.ProviderFor(name); err == nil {
			go func() { _, _ = secret.Key(ctx, name, p) }()
		}
	}
	if p, err := cfg.ProviderFor(cfg.Transcription.Provider); err == nil && p.Managed {
		go func() { _ = localstt.Start(ctx, cfg) }()
	}
}

func (u *ui) loop(ctx context.Context) int {
	var samples []int16
	submit := false
	if u.o.Audio == nil {
		src := u.o.Source
		err := src.Start(u.onChunk)
		u.s.mu.Lock()
		u.s.device = src.Name()
		u.s.mu.Unlock()
		if err != nil {
			return u.failNow(err)
		}
		maxDur := time.Duration(u.o.Cfg.MaxSeconds) * time.Second
		if maxDur <= 0 {
			maxDur = 10 * time.Minute
		}
		timeout := time.After(maxDur)
		tick := time.NewTicker(100 * time.Millisecond)
	listen:
		for {
			select {
			case a := <-u.actions:
				switch a {
				case "stop":
					break listen
				case "stop_submit":
					submit = true
					break listen
				case "cancel":
					src.Stop()
					return u.cancelled()
				default:
					u.act(a)
				}
			case <-timeout:
				break listen
			case <-tick.C:
				if u.silentLongEnough() {
					break listen
				}
			}
		}
		tick.Stop()
		samples = src.Stop()
	}
	u.s.mu.Lock()
	if m := u.s.pendingMode; m != "" {
		if _, ok := u.o.Modes.Get(m); ok {
			u.s.mode, u.s.auto = m, false
		}
	}
	u.s.mu.Unlock()
	return u.process(ctx, samples, submit)
}

// process runs the pipeline; a failure can be retried from the saved audio.
func (u *ui) process(ctx context.Context, samples []int16, submit bool) int {
	u.setPhase(processing, "Preparing")
	session.Update(u.activeRecord(false))
	wav := u.o.Audio
	var secs float64
	if wav == nil {
		var err error
		wav, secs, err = pipeline.Prepare(samples)
		if err != nil {
			return u.failNow(err)
		}
		pipeline.SaveAudio(wav)
	}
	for {
		stopWatch := u.watchCancel()
		res, err := u.runPipeline(ctx, wav, secs)
		res.Submit = res.Submit || submit
		if err == nil {
			err = u.deliver(ctx, res)
		}
		stopWatch()
		pipeline.Record(res, err)
		if err == nil {
			u.s.mu.Lock()
			u.s.result, u.s.phase, u.s.finished = res, done, time.Now()
			u.s.mu.Unlock()
			u.writeResult(res, nil)
			return 0
		}
		if errors.Is(err, context.Canceled) {
			return u.cancelled()
		}
		u.fail(err, &res)
		if u.o.Headless {
			return 1
		}
		// Wait for the user to retry, insert the raw text, or close.
		switch u.waitChoice() {
		case "retry":
			u.setPhase(processing, "Retrying")
			continue
		case "raw":
			res.Text = res.Raw
			if err := u.deliver(ctx, res); err != nil {
				u.fail(err, &res)
				u.waitChoiceFor(5 * time.Second)
				return 1
			}
			u.s.mu.Lock()
			u.s.result, u.s.phase, u.s.err = res, done, nil
			u.s.mu.Unlock()
			return 0
		default:
			return 1
		}
	}
}

func (u *ui) runPipeline(ctx context.Context, wav []byte, secs float64) (pipeline.Result, error) {
	u.waitTarget(2 * time.Second)
	u.s.mu.Lock()
	info, mode, raw := u.s.target, u.s.mode, u.s.raw
	u.s.mu.Unlock()
	r := &pipeline.Runner{Cfg: u.o.Cfg, Modes: u.o.Modes, Target: info, OnStage: func(st pipeline.Stage, detail string) {
		if st == pipeline.Cleaning {
			u.setPhase(processing, "Writing as "+detail)
		}
	}}
	res := pipeline.Result{Mode: mode, Seconds: secs}
	if raw == "" {
		u.setPhase(processing, "Transcribing")
		start := time.Now()
		var err error
		raw, err = r.Transcribe(ctx, wav)
		res.STTMS = time.Since(start).Milliseconds()
		if err != nil {
			return res, err
		}
		if strings.TrimSpace(raw) == "" {
			return res, pipeline.ErrNoSpeech
		}
		u.s.mu.Lock()
		u.s.raw = raw
		u.s.mu.Unlock()
	}
	out, err := r.Finish(ctx, raw, mode)
	out.Seconds, out.STTMS = secs, res.STTMS
	if out.SpokenMode {
		u.s.mu.Lock()
		u.s.mode, u.s.auto = out.Mode, false
		u.s.mu.Unlock()
	}
	return out, err
}

func (u *ui) waitTarget(d time.Duration) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		u.s.mu.Lock()
		ok := u.s.targetOK
		u.s.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (u *ui) deliver(ctx context.Context, res pipeline.Result) error {
	if u.o.Cfg.Clipboard {
		u.copy(res.Text)
	}
	if u.o.NoDeliver {
		return nil
	}
	if u.o.Target == "" {
		if res.Text != "" {
			u.copy(res.Text)
			u.s.mu.Lock()
			u.s.note = "copied to the clipboard"
			u.s.mu.Unlock()
		}
		return nil
	}
	if res.Text == "" && !res.Submit {
		return pipeline.ErrNoSpeech
	}
	if err := u.o.Rex.Send(ctx, u.o.Target, res.Text, res.Submit); err != nil {
		u.copy(res.Text)
		return fmt.Errorf("%w (the text is on the clipboard)", err)
	}
	if !u.o.Headless {
		_ = u.o.Rex.Focus(ctx, u.o.Target)
	}
	return nil
}

func (u *ui) writeResult(res pipeline.Result, err error) {
	if u.o.Result == "" {
		if u.o.Headless || u.o.NoDeliver {
			out := map[string]any{"ok": err == nil, "result": res}
			if err != nil {
				out["error"] = err.Error()
			}
			data, _ := json.Marshal(out)
			fmt.Println(string(data))
		}
		return
	}
	out := map[string]any{"ok": err == nil, "result": res}
	if err != nil {
		out["error"] = err.Error()
	}
	data, _ := json.Marshal(out)
	tmp := u.o.Result + ".tmp"
	if os.WriteFile(tmp, data, 0o600) == nil {
		_ = os.Rename(tmp, u.o.Result)
	}
}

func (u *ui) activeRecord(recording bool) session.Active {
	u.s.mu.Lock()
	defer u.s.mu.Unlock()
	return session.Active{
		Block: os.Getenv("REX_BLOCK"), Target: u.o.Target, Session: u.o.Rex.Session,
		Mode: u.s.mode, Result: u.o.Result, Started: u.s.started, Recording: recording,
	}
}

// fail shows an error and reports it.
func (u *ui) fail(err error, res *pipeline.Result) {
	u.s.mu.Lock()
	u.s.err, u.s.phase = err, failed
	if res != nil && res.Raw != "" {
		u.s.raw = res.Raw
	}
	u.s.mu.Unlock()
	if res == nil {
		res = &pipeline.Result{}
	}
	u.writeResult(*res, err)
	if u.o.Headless {
		fmt.Fprintln(os.Stderr, "rex-dictate:", err)
	}
}

// failNow handles an error before there is anything to retry.
func (u *ui) failNow(err error) int {
	if !errors.Is(err, pipeline.ErrNoSpeech) {
		pipeline.Record(pipeline.Result{}, err)
	}
	u.fail(err, nil)
	if u.o.Headless {
		return 1
	}
	if errors.Is(err, pipeline.ErrNoSpeech) || errors.Is(err, audio.ErrNoMic) {
		// Show why for a moment, then close.
		u.waitChoiceFor(3 * time.Second)
	} else {
		u.waitChoice()
	}
	return 1
}

// watchCancel lets Esc or a cancel signal stop work in progress.
func (u *ui) watchCancel() func() {
	quit, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		for {
			select {
			case <-quit:
				return
			case a := <-u.actions:
				if a == "cancel" {
					u.cancel()
				}
			}
		}
	}()
	return func() { close(quit); <-finished }
}

func (u *ui) cancelled() int {
	u.setPhase(cancelled, "")
	u.writeResult(pipeline.Result{}, context.Canceled)
	return 130
}

func (u *ui) setPhase(p phase, stage string) {
	u.s.mu.Lock()
	u.s.phase, u.s.stage = p, stage
	u.s.mu.Unlock()
}

// waitChoice waits for what to do after a failure.
func (u *ui) waitChoice() string { return u.waitChoiceFor(0) }

func (u *ui) waitChoiceFor(d time.Duration) string {
	var timeout <-chan time.Time
	if d > 0 {
		timeout = time.After(d)
	}
	for {
		select {
		case a := <-u.actions:
			switch a {
			case "retry", "raw":
				u.s.mu.Lock()
				canRaw := u.s.raw != ""
				u.s.mu.Unlock()
				if a == "raw" && !canRaw {
					continue
				}
				return a
			case "copy":
				u.s.mu.Lock()
				text := u.s.raw
				u.s.mu.Unlock()
				u.copy(text)
				u.s.mu.Lock()
				u.s.note = "transcript copied"
				u.s.mu.Unlock()
			case "cancel", "stop", "stop_submit", "close":
				return "close"
			default:
				// Another mode, for a retry.
				u.act(a)
			}
		case <-timeout:
			return "close"
		}
	}
}

func (u *ui) onChunk(chunk []int16) {
	lvl := audio.Level(chunk)
	u.s.mu.Lock()
	defer u.s.mu.Unlock()
	u.s.levels = append(u.s.levels, lvl)
	if len(u.s.levels) > 400 {
		u.s.levels = u.s.levels[len(u.s.levels)-400:]
	}
	if lvl > audio.SpeechThreshold(u.s.levels) && lvl > -45 {
		u.s.heard = true
		u.s.lastLoud = time.Now()
	}
}

func (u *ui) silentLongEnough() bool {
	limit := u.o.Cfg.AutoStopSilence
	if limit <= 0 {
		return false
	}
	u.s.mu.Lock()
	defer u.s.mu.Unlock()
	return u.s.heard && time.Since(u.s.lastLoud) > time.Duration(limit*float64(time.Second))
}

// act handles an action while recording.
func (u *ui) act(a string) {
	u.s.mu.Lock()
	defer u.s.mu.Unlock()
	list := u.s.modeList
	if len(list) == 0 {
		return
	}
	idx := 0
	for i, m := range list {
		if m.Name == u.s.mode {
			idx = i
		}
	}
	switch {
	case a == "next":
		idx = (idx + 1) % len(list)
	case a == "prev":
		idx = (idx - 1 + len(list)) % len(list)
	case strings.HasPrefix(a, "mode:"):
		name := strings.TrimPrefix(a, "mode:")
		for i, m := range list {
			if m.Name == name {
				idx = i
			}
		}
	default:
		return
	}
	u.s.mode, u.s.auto, u.s.because = list[idx].Name, false, ""
}

// copy puts text on the clipboard: the Rex client's, through the terminal,
// when there is one.
func (u *ui) copy(text string) {
	var w io.Writer
	if !u.o.Headless {
		w = u.out
	}
	_ = clipboard.Copy(text, w)
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// --- terminal ---

func (u *ui) setupTerminal() (func(), error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return nil, errors.New("the recorder needs a terminal; use --headless to run without one")
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	enableVT()
	// Alternate screen, hidden cursor, mouse clicks in SGR form, a title.
	fmt.Fprint(u.out, "\x1b[?1049h\x1b[?25l\x1b[?1000h\x1b[?1006h\x1b]2;Dictation\x07")
	return func() {
		fmt.Fprint(u.out, "\x1b[?1006l\x1b[?1000l\x1b[?25h\x1b[?1049l")
		_ = term.Restore(fd, old)
	}, nil
}

func (u *ui) readInput() {
	buf := make([]byte, 256)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			u.actions <- "cancel"
			return
		}
		for _, a := range u.parse(buf[:n]) {
			u.actions <- a
		}
	}
}

// parse turns bytes from the terminal into actions.
func (u *ui) parse(b []byte) []string {
	var out []string
	u.s.mu.Lock()
	ph := u.s.phase
	u.s.mu.Unlock()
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
			if b[end] == 'M' && btn == 0 {
				if a := u.hit(y, x); a != "" {
					out = append(out, a)
				}
			}
			b = b[end+1:]
		case strings.HasPrefix(string(b), "\x1b[Z"):
			out = append(out, "prev")
			b = b[3:]
		case strings.HasPrefix(string(b), "\x1b[C"), strings.HasPrefix(string(b), "\x1b[B"):
			out = append(out, "next")
			b = b[3:]
		case strings.HasPrefix(string(b), "\x1b[D"), strings.HasPrefix(string(b), "\x1b[A"):
			out = append(out, "prev")
			b = b[3:]
		case b[0] == 0x1b:
			// An unknown sequence: drop it.
			i := 1
			for i < len(b) && !(b[i] >= 0x40 && b[i] <= 0x7e && i > 1) {
				i++
			}
			b = b[min(i+1, len(b)):]
		default:
			c := b[0]
			b = b[1:]
			switch {
			case c == '\r' || c == '\n' || c == ' ':
				if ph == recording {
					out = append(out, "stop")
				} else {
					out = append(out, "close")
				}
			case c == 0x03 || c == 'q':
				out = append(out, "cancel")
			case c == '\t':
				out = append(out, "next")
			case c == 's' && ph == recording:
				out = append(out, "stop_submit")
			case c >= '1' && c <= '9' && (ph == recording || ph == failed):
				u.s.mu.Lock()
				i := int(c - '1')
				if i < len(u.s.modeList) {
					out = append(out, "mode:"+u.s.modeList[i].Name)
				}
				u.s.mu.Unlock()
			case c == 'r' && ph == failed:
				out = append(out, "retry")
			case c == 't' && ph == failed:
				out = append(out, "raw")
			case c == 'c' && ph == failed:
				out = append(out, "copy")
			}
		}
	}
	return out
}

func (u *ui) hit(row, col int) string {
	u.s.mu.Lock()
	defer u.s.mu.Unlock()
	for _, r := range u.regions {
		if r.row == row && col >= r.from && col < r.to {
			return r.action
		}
	}
	return ""
}

func (u *ui) renderLoop(ctx context.Context) {
	t := time.NewTicker(60 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			u.render()
		}
	}
}

const (
	reset  = "\x1b[0m"
	bold   = "\x1b[1m"
	dim    = "\x1b[2m"
	red    = "\x1b[31m"
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
	cyan   = "\x1b[36m"
	inv    = "\x1b[7m"
)

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
var bars = []rune("▁▂▃▄▅▆▇█")

// line builds one row of the screen and remembers where its buttons are.
type line struct {
	b       strings.Builder
	col     int // 1-based column of the next cell
	width   int
	regions []region
	row     int
}

func (l *line) text(style, s string) {
	room := l.width - l.col + 1
	if room <= 0 {
		return
	}
	if n := utf8.RuneCountInString(s); n > room {
		r := []rune(s)
		s = string(r[:max(0, room-1)]) + "…"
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
	l.regions = append(l.regions, region{row: l.row, from: from, to: l.col, action: action})
}

func (u *ui) render() {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w < 10 || h < 1 {
		w, h = 80, 4
	}
	u.s.mu.Lock()
	s := u.s
	var rows []*line
	newLine := func() *line {
		l := &line{width: w, col: 1, row: len(rows) + 1}
		rows = append(rows, l)
		return l
	}
	frame := spinner[int(time.Since(s.started)/(80*time.Millisecond))%len(spinner)]
	target := "the focused pane"
	if s.targetOK {
		target = s.target.Describe()
	}
	if u.o.Target == "" {
		target = "the clipboard"
	}

	switch s.phase {
	case recording:
		l := newLine()
		dot := "●"
		if time.Since(s.started)%time.Second > 600*time.Millisecond {
			dot = " "
		}
		l.text(red+bold, " "+dot+" ")
		l.text(bold, "Listening ")
		el := time.Since(s.started)
		l.text("", fmt.Sprintf("%d:%02d  ", int(el.Minutes()), int(el.Seconds())%60))
		l.text(cyan, meter(s.levels, min(24, max(8, w/4))))
		l.text(dim, "  → "+target)

		l = newLine()
		l.text(dim, " Mode ")
		for i, m := range s.modeList {
			label := fmt.Sprintf(" %d %s ", i+1, m.Title)
			if w < 70 {
				label = " " + m.Title + " "
			}
			if m.Name == s.mode {
				l.button(inv+bold, label, "mode:"+m.Name)
			} else {
				l.button("", label, "mode:"+m.Name)
			}
			l.text("", " ")
		}
		if s.auto {
			why := "auto"
			if s.because != "" {
				why = "auto: " + s.because
			}
			l.text(dim, "("+why+")")
		}

		l = newLine()
		l.text("", " ")
		l.button(green+bold, "[⏎ Insert]", "stop")
		l.text("", " ")
		l.button(green, "[s Insert + Enter]", "stop_submit")
		l.text("", " ")
		l.button("", "[⇥ Mode]", "next")
		l.text("", " ")
		l.button(red, "[esc Cancel]", "cancel")

		if h >= 4 {
			l = newLine()
			hint := ` Say "<mode> mode, …" to switch · end with "send it" to press Enter`
			if u.o.Shortcut != "" {
				hint += " · " + u.o.Shortcut + " stops"
			}
			l.text(dim, hint)
		}
	case processing:
		l := newLine()
		l.text(yellow+bold, " "+frame+" ")
		l.text(bold, s.stage+"…")
		if m, ok := u.o.Modes.Get(s.mode); ok {
			l.text(dim, "  mode "+m.Title+" → "+target)
		}
		if s.raw != "" {
			l = newLine()
			l.text(dim, " “"+oneLine(s.raw)+"”")
		}
		l = newLine()
		l.text("", " ")
		l.button(red, "[esc Cancel]", "cancel")
	case done:
		l := newLine()
		what := "Inserted into " + target
		if s.result.Submit {
			what = "Sent to " + target
		}
		if s.note != "" {
			what = "Done: " + s.note
		}
		l.text(green+bold, " ✓ "+what)
		if m, ok := u.o.Modes.Get(s.result.Mode); ok {
			l.text(dim, "  ("+m.Title+")")
		}
		if s.result.Text != "" {
			l = newLine()
			l.text(dim, " "+oneLine(s.result.Text))
		}
	case failed:
		l := newLine()
		l.text(red+bold, " ✗ ")
		msg := "failed"
		if s.err != nil {
			msg = s.err.Error()
		}
		if errors.Is(s.err, pipeline.ErrNoSpeech) {
			msg = "No speech heard. Check the microphone (" + s.device + ") and try again."
			if s.device == "" {
				msg = "No speech heard."
			}
		}
		for i, part := range wrap(msg, w-4) {
			if i > 0 {
				l = newLine()
				l.text("", "   ")
			}
			l.text("", part)
			if i >= 2 {
				break
			}
		}
		retryable := !errors.Is(s.err, pipeline.ErrNoSpeech) && !errors.Is(s.err, audio.ErrNoMic)
		if s.raw != "" {
			l = newLine()
			l.text(dim, " “"+oneLine(s.raw)+"”")
		}
		if retryable && h >= 5 {
			l = newLine()
			l.text(dim, " Retry as ")
			for _, m := range s.modeList {
				if m.Name == s.mode {
					l.button(inv+bold, " "+m.Title+" ", "mode:"+m.Name)
				} else {
					l.button("", " "+m.Title+" ", "mode:"+m.Name)
				}
				l.text("", " ")
			}
		}
		l = newLine()
		l.text("", " ")
		if retryable {
			l.button(yellow, "[r Retry]", "retry")
			l.text("", " ")
			if s.raw != "" {
				l.button("", "[t Insert transcript]", "raw")
				l.text("", " ")
				l.button("", "[c Copy]", "copy")
				l.text("", " ")
			}
		}
		l.button("", "[esc Close]", "close")
		if s.note != "" {
			l.text(dim, "  "+s.note)
		}
	case cancelled:
		l := newLine()
		l.text(dim, " Cancelled")
	}

	// Keep the content in the middle rows of a taller pane.
	top := 0
	if h > len(rows) {
		top = (h - len(rows)) / 2
	}
	var regions []region
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[2J")
	for i, l := range rows {
		if top+i >= h {
			break
		}
		fmt.Fprintf(&b, "\x1b[%d;1H%s", top+i+1, l.b.String())
		for _, r := range l.regions {
			r.row = top + i + 1
			regions = append(regions, r)
		}
	}
	u.regions = regions
	u.s.mu.Unlock()
	// Synchronized output, so the frame never tears.
	fmt.Fprint(u.out, "\x1b[?2026h"+b.String()+"\x1b[?2026l")
}

func meter(levels []float64, n int) string {
	out := make([]rune, n)
	for i := range out {
		j := len(levels) - n + i
		v := -100.0
		if j >= 0 {
			v = levels[j]
		}
		// -60 dBFS and below is the bottom bar, -15 and above the top.
		f := (v + 60) / 45
		k := int(f * float64(len(bars)-1))
		out[i] = bars[max(0, min(len(bars)-1, k))]
	}
	return string(out)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func wrap(s string, w int) []string {
	if w < 10 {
		w = 10
	}
	var out []string
	var cur string
	for _, word := range strings.Fields(s) {
		if cur != "" && utf8.RuneCountInString(cur)+1+utf8.RuneCountInString(word) > w {
			out = append(out, cur)
			cur = word
			continue
		}
		if cur != "" {
			cur += " "
		}
		cur += word
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}
