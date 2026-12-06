// Package rewrite is t-rex's whole job: take the text you just wrote in a
// pane, have a model rewrite it for a mode, and put the result in its place,
// now or once you approve it.
package rewrite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rex-plugins/t-rex/capture"
	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/modes"
	"rex-plugins/t-rex/pane"
	"rex-plugins/t-rex/rex"
	"rex-plugins/t-rex/target"
	"rex-plugins/t-rex/transform"
)

// Request is one press of the rewrite key.
type Request struct {
	Cfg   *config.Config
	Modes *modes.Set
	Rex   rex.Client
	Block string
	// Mode is a mode name, "auto", or "" for the default.
	Mode string
	// How forces a way to find the text; empty chooses.
	How capture.Kind
	// Apply replaces the text at once, whatever the preview setting says.
	Apply bool
}

// Outcome is what a rewrite did, for the Rex actions and the preview.
type Outcome struct {
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
	Marked    bool   `json:"marked,omitempty"`
	Original  string `json:"original,omitempty"`
	Result    string `json:"result,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Title     string `json:"title,omitempty"`
	How       string `json:"how,omitempty"`
	Preview   bool   `json:"preview,omitempty"`
	Multiline bool   `json:"multiline,omitempty"`
	Applied   bool   `json:"applied,omitempty"`
	Target    string `json:"target,omitempty"`
	MS        int64  `json:"ms,omitempty"`
}

func (r Request) pane() pane.Pane { return pane.Pane{Rex: r.Rex, Block: r.Block} }

// Run takes the text, rewrites it, and either keeps the result waiting for
// approval or puts it in place.
func Run(ctx context.Context, r Request) (Outcome, error) {
	if r.Block == "" {
		return Outcome{}, errors.New("no pane to rewrite in (--block)")
	}
	info := target.Capture(ctx, r.Rex, r.Block, r.Cfg.ContextLines)
	g, err := capture.Take(ctx, capture.Options{
		Pane: r.pane(), Info: info, Local: r.Rex.Server == "", How: r.How,
		LineEditors: r.Cfg.Capture.LineEditors, MarkTTL: markTTL(r.Cfg),
	})
	if err != nil {
		return Outcome{}, err
	}
	if g.Marked {
		return Outcome{OK: true, Marked: true, How: string(capture.Mark)}, nil
	}
	name := Resolve(r.Cfg, r.Mode, info)
	m, ok := r.Modes.Get(name)
	if !ok {
		return Outcome{}, fmt.Errorf("no mode named %q", name)
	}
	start := time.Now()
	info.OneLine = g.Plan.OneLine
	result, err := transform.Run(ctx, r.Cfg, m, info, g.Text, transform.Typed)
	if err != nil {
		record(entry{Mode: name, How: string(g.Plan.Kind), Original: g.Text, Error: err.Error()})
		return Outcome{}, err
	}
	if result == "" {
		return Outcome{}, errors.New("the model returned nothing for this text")
	}
	p := capture.Pending{
		Block: r.Block, Session: r.Rex.Session, Server: r.Rex.Server,
		Original: g.Text, Result: result, Mode: name, Plan: g.Plan, Target: info, Time: time.Now(),
	}
	out := Outcome{
		OK: true, Original: g.Text, Result: result, Mode: name, Title: m.Title,
		How: string(g.Plan.Kind), Preview: WantsPreview(r.Cfg, m) && !r.Apply,
		Multiline: strings.Contains(result, "\n") || strings.Contains(g.Text, "\n"),
		Target:    info.Describe(), MS: time.Since(start).Milliseconds(),
	}
	if out.Preview {
		return out, capture.SavePending(p)
	}
	if err := put(ctx, r.Rex, p, result); err != nil {
		return out, err
	}
	out.Applied = true
	return out, nil
}

func markTTL(cfg *config.Config) time.Duration {
	n := cfg.Capture.MarkMinutes
	if n <= 0 {
		n = 10
	}
	return time.Duration(n) * time.Minute
}

// WantsPreview reports whether a rewrite in mode m waits for approval: the
// mode's own preview setting, else the config's.
func WantsPreview(cfg *config.Config, m modes.Mode) bool {
	if m.Preview != nil {
		return *m.Preview
	}
	return cfg.Preview
}

// Resolve turns "" and "auto" into a real mode name for the pane. The
// default is rewrite_mode, not dictation's default_mode.
func Resolve(cfg *config.Config, mode string, info target.Info) string {
	if mode == "" {
		mode = cfg.RewriteMode
	}
	if mode == "" {
		mode = "auto"
	}
	if mode != "auto" {
		return mode
	}
	m, _ := target.AutoMode(info, cfg.Auto)
	return m
}

// put replaces the text and remembers the change, so it can be undone.
func put(ctx context.Context, c rex.Client, p capture.Pending, text string) error {
	pn := pane.Pane{Rex: c, Block: p.Block}
	err := capture.Apply(ctx, pn, p.Plan, text)
	e := entry{Mode: p.Mode, How: string(p.Plan.Kind), Original: p.Original, Result: text, Applied: err == nil}
	if err != nil {
		e.Error = err.Error()
	}
	record(e)
	if err != nil {
		return err
	}
	p.Result = text
	capture.DropPending(p.Block)
	return capture.SaveLast(p)
}

// Again rewrites the waiting text in another mode.
func Again(ctx context.Context, cfg *config.Config, set *modes.Set, c rex.Client, block, mode string) (Outcome, error) {
	p, err := capture.LoadPending(block)
	if err != nil {
		return Outcome{}, err
	}
	m, ok := set.Get(mode)
	if !ok {
		return Outcome{}, fmt.Errorf("no mode named %q", mode)
	}
	// The screen may have moved on; look again for context.
	info := target.Capture(ctx, c, block, cfg.ContextLines)
	info.OneLine = p.Plan.OneLine
	start := time.Now()
	result, err := transform.Run(ctx, cfg, m, info, p.Original, transform.Typed)
	if err != nil {
		return Outcome{}, err
	}
	p.Result, p.Mode, p.Time = result, mode, time.Now()
	if err := capture.SavePending(p); err != nil {
		return Outcome{}, err
	}
	return Outcome{
		OK: true, Original: p.Original, Result: result, Mode: mode, Title: m.Title,
		How: string(p.Plan.Kind), Preview: true,
		Multiline: strings.Contains(result, "\n") || strings.Contains(p.Original, "\n"),
		Target:    p.Target.Describe(), MS: time.Since(start).Milliseconds(),
	}, nil
}

// Apply puts the waiting result in place, or text instead when it is set.
func Apply(ctx context.Context, c rex.Client, block string, text *string) error {
	p, err := capture.LoadPending(block)
	if err != nil {
		return err
	}
	if c.Session == "" {
		c.Session = p.Session
	}
	if c.Server == "" {
		c.Server = p.Server
	}
	result := p.Result
	if text != nil {
		result = *text
	}
	if p.Plan.OneLine {
		result = pane.Flatten(result)
	}
	return put(ctx, c, p, result)
}

// Cancel drops the waiting result and any mark, leaving your text as it is.
func Cancel(block string) {
	capture.DropPending(block)
	capture.ClearMark(block)
}

// Undo puts back the text the last rewrite in the block replaced. The
// cursor must still be just after the rewritten text.
func Undo(ctx context.Context, c rex.Client, block string) error {
	p, err := capture.LoadLast(block)
	if err != nil {
		return errors.New("nothing to undo in this pane")
	}
	if c.Session == "" {
		c.Session = p.Session
	}
	if c.Server == "" {
		c.Server = p.Server
	}
	pn := pane.Pane{Rex: c, Block: block}
	// Undo deletes the result from the cursor back, or, with the hook,
	// replaces the whole line: first make sure the result is still there.
	moved := errors.New("the text changed since the rewrite: put the cursor back just after it, or undo by hand")
	if p.Plan.Kind == capture.Hook {
		line, err := capture.HookLine(ctx, pn, p.Plan.PID)
		if err != nil {
			return err
		}
		if line != p.Result {
			return moved
		}
	} else {
		lines, err := pn.Lines(ctx)
		if err != nil {
			return err
		}
		cur, err := pn.Cursor(ctx)
		if err != nil {
			return err
		}
		if !capture.Ends(lines, cur, p.Result) {
			return moved
		}
	}
	plan := p.Plan
	if plan.Kind != capture.Hook {
		plan = capture.Plan{Kind: capture.Line, Delete: pane.Chars(p.Result), OneLine: p.Plan.OneLine, Lines: p.Plan.Lines}
	}
	if err := capture.Apply(ctx, pn, plan, p.Original); err != nil {
		return err
	}
	capture.DropLast(block)
	record(entry{Mode: p.Mode, How: "undo", Original: p.Result, Result: p.Original, Applied: true})
	return nil
}

type entry struct {
	Time     time.Time `json:"time"`
	Mode     string    `json:"mode"`
	How      string    `json:"how"`
	Original string    `json:"original"`
	Result   string    `json:"result,omitempty"`
	Applied  bool      `json:"applied"`
	Error    string    `json:"error,omitempty"`
}

// HistoryPath is the log of rewrites.
func HistoryPath() string { return filepath.Join(config.StateDir(), "history.jsonl") }

func record(e entry) {
	e.Time = time.Now()
	data, err := json.Marshal(e)
	if err != nil || os.MkdirAll(config.StateDir(), 0o700) != nil {
		return
	}
	f, err := os.OpenFile(HistoryPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(data, '\n'))
}
