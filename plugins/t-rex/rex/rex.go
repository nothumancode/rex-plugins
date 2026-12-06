// Package rex runs the rex CLI to read from and type into Rex terminals.
package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"rex-plugins/t-rex/sys"
)

// Bin finds the rex CLI: the one Rex names in REX_BIN_DIR for programs it
// runs, else the one on PATH, else where Rex installs it.
func Bin() string {
	if p := os.Getenv("REX_DICTATE_REX"); p != "" {
		return p
	}
	if d := os.Getenv("REX_BIN_DIR"); d != "" {
		if p := sys.LookPath(filepath.Join(d, "rex")); p != "" {
			return p
		}
	}
	if p := sys.LookPath("rex"); p != "" {
		return p
	}
	home, _ := os.UserHomeDir()
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{filepath.Join(home, "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex")}
	case "windows":
		local, programs := os.Getenv("LOCALAPPDATA"), os.Getenv("ProgramFiles")
		candidates = []string{
			filepath.Join(local, "Programs", "Rex", "rex.exe"),
			filepath.Join(local, "Rex", "rex.exe"),
			filepath.Join(programs, "Rex", "rex.exe"),
		}
	}
	for _, p := range candidates {
		if sys.Executable(p) {
			return p
		}
	}
	return ""
}

func Available() bool { return Bin() != "" }

// Client talks to one Rex server: the local one unless Server is set.
type Client struct {
	Server  string // a host label or address for -S
	Session string
}

func (c Client) base() []string {
	var a []string
	if c.Server != "" {
		a = append(a, "-S", c.Server)
	}
	return a
}

// Run runs rex with args and returns its standard output.
func (c Client) Run(ctx context.Context, stdin string, args ...string) ([]byte, error) {
	bin := Bin()
	if bin == "" {
		return nil, fmt.Errorf("the rex CLI was not found")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append(c.base(), args...)...)
	cmd.Env = sys.Env()
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.Bytes(), fmt.Errorf("rex %s: %s", args[0], msg)
	}
	return out.Bytes(), nil
}

// Call calls a server API method and decodes its JSON result into out.
func (c Client) Call(ctx context.Context, method string, args map[string]any, out any) error {
	if args == nil {
		args = map[string]any{}
	}
	if c.Session != "" {
		if _, ok := args["session_id"]; !ok {
			args["session_id"] = c.Session
		}
	}
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	cmd := []string{"api", "call", method, "-"}
	// Without a session, the session holding the block: Rex takes a block
	// ID wherever a session goes, and some servers need one for every call.
	block, _ := args["block_id"].(string)
	if block != "" && c.Session == "" {
		cmd = append(cmd, "--session", block)
	}
	raw, err := c.Run(ctx, string(data), cmd...)
	if err != nil && block != "" && c.Session == "" && strings.Contains(err.Error(), "is a block ID, not a session") {
		// Older servers take only sessions: find the block's.
		if s, serr := c.SessionOf(ctx, block); serr == nil {
			cmd[len(cmd)-1] = s
			args["session_id"] = s
			if data, err = json.Marshal(args); err != nil {
				return err
			}
			raw, err = c.Run(ctx, string(data), cmd...)
		}
	}
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// Terminal calls a method of a terminal block.
func (c Client) Terminal(ctx context.Context, block, method string, args map[string]any, out any) error {
	return c.Call(ctx, "com.superlogical.terminal."+method,
		map[string]any{"block_id": block, "args": orEmpty(args)}, out)
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// Send pastes text into a terminal, and presses Enter after it if submit.
func (c Client) Send(ctx context.Context, block, text string, submit bool) error {
	// A paste, not keystrokes: programs that ask for bracketed paste, as
	// shells and coding agents do, take several lines as one piece of text
	// instead of running each line. Enter, if asked for, comes after it.
	var parts []map[string]any
	if text != "" {
		parts = append(parts, map[string]any{"paste": text})
	}
	if submit {
		parts = append(parts, map[string]any{"key": "enter"})
	}
	return c.Input(ctx, block, parts)
}

// ErrOldServer is returned for input an older Rex server cannot take.
var ErrOldServer = errors.New("this Rex server is too old to edit text in place: update Rex on it (it needs the terminal's input method)")

// tooOld reports whether err says the server lacks the method: an older
// rex CLI passes the call on and the server doesn't know it, a newer one
// refuses it for the server's API revision.
func tooOld(err error) bool {
	return strings.Contains(err.Error(), "method_not_found") || strings.Contains(err.Error(), "needs API revision")
}

// HasInput reports whether the server has the terminal's input method,
// which editing text in place needs. It asks with an empty input, which a
// server that has the method refuses as empty.
func (c Client) HasInput(ctx context.Context, block string) bool {
	err := c.Terminal(ctx, block, "input", map[string]any{"parts": []any{}}, nil)
	return err == nil || !tooOld(err)
}

// Input sends key presses ({"key": "ctrl+a"}) and pastes ({"paste": "…"})
// to a terminal in one write, so nothing else lands between them. Older
// servers have no input method: there pastes and Enter go as events, in
// order, and other keys are refused with ErrOldServer.
func (c Client) Input(ctx context.Context, block string, parts []map[string]any) error {
	if len(parts) == 0 {
		return nil
	}
	err := c.Terminal(ctx, block, "input", map[string]any{"parts": parts}, nil)
	if err == nil || !tooOld(err) {
		return err
	}
	// Their key events take only some key names, so of the keys only Enter
	// is sent; anything else is refused before any of it is sent.
	for _, p := range parts {
		if k, ok := p["key"]; ok && k != "enter" {
			return ErrOldServer
		}
	}
	for _, p := range parts {
		if text, ok := p["paste"]; ok {
			if err := c.event(ctx, block, "paste", map[string]any{"text": text}); err != nil {
				return err
			}
			continue
		}
		for _, a := range []string{"press", "release"} {
			if err := c.event(ctx, block, "key", map[string]any{"action": a, "key": p["key"]}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c Client) event(ctx context.Context, block, kind string, payload map[string]any) error {
	return c.Call(ctx, "block.event", map[string]any{
		"block_id": block,
		"event":    map[string]any{"type": kind, "payload": payload},
	}, nil)
}

// Focus focuses a block.
func (c Client) Focus(ctx context.Context, block string) error {
	return c.Call(ctx, "session.focus_block", map[string]any{"block_id": block}, nil)
}

var (
	sessionMu sync.Mutex
	sessionOf = map[string]string{}
)

// SessionOf finds the session that holds a block, by looking in each
// session's view.
func (c Client) SessionOf(ctx context.Context, block string) (string, error) {
	sessionMu.Lock()
	s, ok := sessionOf[block]
	sessionMu.Unlock()
	if ok {
		return s, nil
	}
	raw, err := c.Run(ctx, "", "ls", "--json")
	if err != nil {
		return "", err
	}
	var list struct {
		Sessions []struct {
			ID string `json:"session_id"`
		} `json:"sessions"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return "", err
	}
	for _, it := range list.Sessions {
		view, err := c.Run(ctx, "{}", "api", "call", "session.view", "-", "--session", it.ID)
		if err == nil && strings.Contains(string(view), `"`+block+`"`) {
			sessionMu.Lock()
			sessionOf[block] = it.ID
			sessionMu.Unlock()
			return it.ID, nil
		}
	}
	return "", fmt.Errorf("no session holds %s", block)
}
