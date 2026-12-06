package capture

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rex-plugins/t-rex/pane"
	"rex-plugins/t-rex/proc"
	"rex-plugins/t-rex/target"
)

// The sequences the hook binds, in a shell or in pi's extension: the first
// hands t-rex the line, the second takes the new one. They are private
// sequences no key sends.
const (
	HookRead  = "\x1b[7577~"
	HookWrite = "\x1b[7578~"
)

// HookDir is where the shell hook and t-rex trade lines. It is fixed rather
// than following XDG_STATE_HOME, which a shell may set where Rex can't see.
func HookDir() string {
	if d := os.Getenv("T_REX_HOOK_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "t-rex", "hook")
}

func hookFile(pid int, ext string) string {
	return filepath.Join(HookDir(), strconv.Itoa(pid)+"."+ext)
}

// HasHook reports whether the program with this PID, a shell or pi,
// loaded the hook. A file written before the program started was left by
// an earlier one with the same PID, killed before it could remove it: it
// is removed, so the program now using the PID is read another way.
func HasHook(pid int) bool {
	st, err := os.Stat(hookFile(pid, "pid"))
	if err != nil {
		return false
	}
	if start, ok := proc.Started(pid); ok && st.ModTime().Before(start.Add(-2*time.Second)) {
		for _, ext := range []string{"pid", "buffer", "replace"} {
			_ = os.Remove(hookFile(pid, ext))
		}
		return false
	}
	return true
}

func takeHook(ctx context.Context, o Options) (Grab, error) {
	pid := o.Info.PID
	out := hookFile(pid, "buffer")
	_ = os.Remove(out)
	if err := o.Pane.Write(ctx, HookRead); err != nil {
		return Grab{}, err
	}
	data, err := waitFile(ctx, out, 1500*time.Millisecond)
	if err != nil {
		return Grab{}, errors.New("the t-rex hook did not answer: is the shell busy?")
	}
	_ = os.Remove(out)
	text := string(data)
	if text == "" {
		return Grab{}, ErrNothing
	}
	return Grab{Text: text, Plan: Plan{Kind: Hook, PID: pid}}, nil
}

// HookLine is the line the shell with the hook is editing now.
func HookLine(ctx context.Context, p pane.Pane, pid int) (string, error) {
	g, err := takeHook(ctx, Options{Pane: p, Info: target.Info{PID: pid}})
	if errors.Is(err, ErrNothing) {
		return "", nil
	}
	return g.Text, err
}

// Ends reports whether the text before the cursor still ends the way text
// does: its last characters are on the cursor's row, just before it. Only
// the end is compared, as the row may hold a prompt or the end of a
// wrapped line.
func Ends(lines []string, cur pane.Point, text string) bool {
	if cur.Y < 0 || cur.Y >= len(lines) {
		return false
	}
	norm := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\u00a0", " ")) }
	before := []rune(norm(pane.CutCells(lines[cur.Y], cur.X)))
	parts := strings.Split(text, "\n")
	last := []rune(norm(parts[len(parts)-1]))
	k := min(16, len(last), len(before))
	if k == 0 {
		return len(last) == 0
	}
	return string(last[len(last)-k:]) == string(before[len(before)-k:])
}

func applyHook(ctx context.Context, p pane.Pane, pid int, text string) error {
	in := hookFile(pid, "replace")
	tmp := in + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, in); err != nil {
		return err
	}
	if err := p.Write(ctx, HookWrite); err != nil {
		return err
	}
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(in); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = os.Remove(in)
	return errors.New("the t-rex hook did not take the new line")
}

func waitFile(ctx context.Context, path string, limit time.Duration) ([]byte, error) {
	deadline := time.Now().Add(limit)
	for {
		if data, err := os.ReadFile(path); err == nil {
			return data, nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return nil, errors.New("timed out")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
