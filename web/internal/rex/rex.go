// Package rex runs the rex CLI and decodes its JSON.
package rex

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Available reports whether this process can talk to a Rex server: the rex
// command exists and the process runs in a Rex terminal.
func Available() bool {
	if os.Getenv("REX_BLOCK") == "" {
		return false
	}
	_, err := exec.LookPath("rex")
	return err == nil
}

// Run runs rex with args and returns its standard output.
func Run(args ...string) ([]byte, error) { return RunFor(30*time.Second, args...) }

// RunFor is Run with a time limit of its own, for slow commands such as
// copying a file to another host.
func RunFor(limit time.Duration, args ...string) ([]byte, error) {
	cmd := exec.Command("rex", args...)
	what := args[0]
	if what == "-S" && len(args) > 2 {
		what = args[2] // rex -S HOST COMMAND
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("rex: %w", err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			return stdout.Bytes(), fmt.Errorf("rex %s: %s", what, msg)
		}
	case <-time.After(limit):
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("rex %s: timed out", what)
	}
	return stdout.Bytes(), nil
}

// JSON runs rex and decodes its output into v.
func JSON(v any, args ...string) error {
	out, err := Run(args...)
	if err != nil {
		return err
	}
	if v == nil {
		return nil
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("rex %s: decoding output: %w", args[0], err)
	}
	return nil
}

// Whoami is where this terminal is.
type Whoami struct {
	SessionID string `json:"session_id"`
	WindowID  string `json:"window_id"`
	BlockID   string `json:"block_id"`
	HostID    string `json:"host_id"`
}

func GetWhoami() (Whoami, error) {
	var w Whoami
	err := JSON(&w, "whoami", "--json")
	return w, err
}

// Session returns the session that holds target, for -s. A session ID is
// returned as is; for a block ID, Rex is asked which session holds it, since
// older Rex servers take only session IDs for -s. An empty target, or one
// that can't be resolved, gives "": this terminal's session.
func Session(target string) string {
	if target == "" || strings.HasPrefix(target, "session:") {
		return target
	}
	if s, ok := sessions[target]; ok {
		return s
	}
	cmd := exec.Command("rex", "whoami", "--json")
	cmd.Env = append(os.Environ(), "REX_BLOCK="+target)
	var w Whoami
	if out, err := cmd.Output(); err == nil && json.Unmarshal(out, &w) == nil && w.BlockID == target {
		sessions[target] = w.SessionID
		return w.SessionID
	}
	sessions[target] = ""
	return ""
}

var sessions = map[string]string{}

// sessionArgs returns -s SESSION for target, or nothing for this terminal's
// session.
func sessionArgs(target string) []string {
	if s := Session(target); s != "" {
		return []string{"-s", s}
	}
	return nil
}

// Block is one entry of rex block ls.
type Block struct {
	BlockID   string `json:"block_id"`
	WindowID  string `json:"window_id"`
	Label     string `json:"label"`
	Flavor    string `json:"flavor"`
	Placement string `json:"placement"`
	Owner     string `json:"owner"`
}

// SessionBlocks lists the blocks of the session that holds anchor (a block
// ID); an empty anchor means this terminal's session.
func SessionBlocks(anchor string) ([]Block, error) {
	args := append([]string{"block", "ls", "--json"}, sessionArgs(anchor)...)
	var out struct {
		Blocks []Block `json:"blocks"`
	}
	if err := JSON(&out, args...); err != nil {
		return nil, err
	}
	return out.Blocks, nil
}

// Size is a terminal's size and the client that sets it.
type Size struct {
	Columns    int    `json:"columns"`
	Rows       int    `json:"rows"`
	CellWidth  int    `json:"cell_width_px"`
	CellHeight int    `json:"cell_height_px"`
	Owner      string `json:"owner"`
}

func BlockSize(block string) (Size, error) {
	var s Size
	err := JSON(&s, "block", "call", "-b", block, "size")
	return s, err
}

// Process describes what a terminal runs.
type Process struct {
	LastExit   *struct{ Code int } `json:"last_exit"`
	Foreground *struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Pid  int    `json:"pid"`
	} `json:"foreground"`
}

func BlockProcess(block string) (Process, error) {
	var p Process
	err := JSON(&p, "block", "call", "-b", block, "process")
	return p, err
}

// Client is a connected Rex client.
type Client struct {
	ClientID string `json:"client_id"`
	Info     *struct {
		Kind     string `json:"kind"`
		Platform string `json:"platform"`
		Label    string `json:"label"`
	} `json:"info"`
	Principal struct {
		Kind      string `json:"kind"`
		Transport string `json:"transport"`
	} `json:"principal"`
}

func Clients(anchor string) ([]Client, error) {
	args := append([]string{"client", "ls", "--json"}, sessionArgs(anchor)...)
	var out struct {
		Clients []Client `json:"clients"`
	}
	err := JSON(&out, args...)
	return out.Clients, err
}

// Write types data into a terminal as if the person had typed it.
func Write(block, data string) error {
	args, _ := json.Marshal(map[string]string{"data": data})
	_, err := Run("block", "call", "-b", block, "write", string(args))
	return err
}

// Focus focuses a block, showing its window.
func Focus(block string) error {
	args, _ := json.Marshal(map[string]any{"block_id": block})
	_, err := Run(append(append([]string{"api", "call"}, sessionArgs(block)...), "session.focus_block", string(args))...)
	return err
}

// Placement says where a new pane goes.
type Placement struct {
	Where  string // right, left, below, above, tab or float
	Size   int    // percent of the anchor's space (split) or of the window (float)
	Focus  bool
	Anchor string // block to split beside; empty means REX_BLOCK
	Label  string
	Cwd    string
}

// Created is a new pane.
type Created struct {
	BlockID  string
	WindowID string
}

// Open creates a pane running argv.
func Open(p Placement, argv []string) (Created, error) {
	anchor := p.Anchor
	if anchor == "" {
		anchor = os.Getenv("REX_BLOCK")
	}
	if anchor == "" {
		return Created{}, errors.New("not in a Rex terminal (REX_BLOCK is unset) and no --anchor given")
	}
	size := p.Size
	if size <= 0 || size >= 100 {
		size = 50
	}
	label := p.Label
	if label == "" {
		label = "web"
	}
	focus := fmt.Sprintf("--focus=%t", p.Focus)
	var out struct {
		BlockIDs []string `json:"block_ids"`
		WindowID string   `json:"window_id"`
	}
	switch p.Where {
	case "tab":
		args := append(append([]string{"window", "new", label}, sessionArgs(anchor)...), focus, "--json")
		if p.Cwd != "" {
			args = append(args, "-c", p.Cwd)
		}
		args = append(args, "--")
		args = append(args, argv...)
		if err := JSON(&out, args...); err != nil {
			return Created{}, err
		}
	case "float":
		return openFloat(anchor, label, size, p.Focus, p.Cwd, argv)
	default:
		dir := p.Where
		if dir == "" {
			dir = "right"
		}
		args := []string{"split", "-b", anchor, "--split=" + dir, "--ratio", fmt.Sprint(size), "--label", label, focus, "--json"}
		if p.Cwd != "" {
			args = append(args, "-c", p.Cwd)
		}
		args = append(args, "--")
		args = append(args, argv...)
		if err := JSON(&out, args...); err != nil {
			return Created{}, err
		}
	}
	if len(out.BlockIDs) == 0 {
		return Created{}, errors.New("rex created no pane")
	}
	if p.Where == "tab" {
		// rex window new labels the tab; the pane in it is labelled too, as
		// split panes are, so it is found as a web pane.
		_, _ = Run("block", "rename", out.BlockIDs[0], label)
	}
	return Created{BlockID: out.BlockIDs[0], WindowID: out.WindowID}, nil
}

func openFloat(anchor, label string, size int, focus bool, cwd string, argv []string) (Created, error) {
	// The layer is centred, size percent of the window each way.
	f := float64(size) / 100
	if f < 0.2 {
		f = 0.2
	}
	if f > 0.96 {
		f = 0.96
	}
	opts := map[string]any{"command": argv}
	if cwd != "" {
		opts["cwd"] = cwd
	}
	window := ""
	var info struct {
		Block struct {
			WindowID string `json:"window_id"`
		} `json:"block"`
	}
	if err := JSON(&info, "block", "inspect", anchor, "--json"); err == nil {
		window = info.Block.WindowID
	}
	args := map[string]any{
		"bounds": []float64{(1 - f) / 2, (1 - f) / 2, f, f},
		"layout": map[string]any{"block": map[string]any{
			"flavor":  "com.superlogical.terminal.shell",
			"label":   label,
			"options": opts,
		}},
	}
	if window != "" {
		args["window_id"] = window
	}
	raw, _ := json.Marshal(args)
	var out struct {
		BlockIDs []string `json:"block_ids"`
		LayerID  string   `json:"layer_id"`
	}
	if err := JSON(&out, append(append([]string{"api", "call"}, sessionArgs(anchor)...), "session.new_layer", string(raw))...); err != nil {
		return Created{}, err
	}
	if len(out.BlockIDs) == 0 {
		return Created{}, errors.New("rex created no pane")
	}
	if focus {
		_ = Focus(out.BlockIDs[0])
	}
	return Created{BlockID: out.BlockIDs[0], WindowID: window}, nil
}
