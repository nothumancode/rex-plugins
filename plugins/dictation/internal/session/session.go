// Package session tracks the one recording in progress, so a second press of
// the dictation key can stop it from another process. Requests reach the
// recorder through a control file it watches, which works the same on every
// operating system.
package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/proc"
)

// Actions a control request can ask for.
const (
	ActStop       = "stop"        // stop and insert
	ActStopSubmit = "stop_submit" // stop, insert and press Enter
	ActCancel     = "cancel"
)

type Active struct {
	PID     int       `json:"pid"`
	Block   string    `json:"block,omitempty"` // the recorder's own pane
	Target  string    `json:"target,omitempty"`
	Session string    `json:"session,omitempty"`
	Mode    string    `json:"mode,omitempty"`
	Result  string    `json:"result,omitempty"` // where a headless recorder writes its result
	Started time.Time `json:"started"`
	// Recording is false once it has stopped listening and is processing.
	Recording bool `json:"recording"`
}

func path() string        { return filepath.Join(config.DictationStateDir(), "active.json") }
func controlPath() string { return filepath.Join(config.DictationStateDir(), "control.json") }

func alive(pid int) bool { return proc.Alive(pid) }

// Current returns the recording in progress, clearing a stale record.
func Current() (*Active, bool) {
	data, err := os.ReadFile(path())
	if err != nil {
		return nil, false
	}
	var a Active
	if json.Unmarshal(data, &a) != nil || !alive(a.PID) {
		_ = os.Remove(path())
		return nil, false
	}
	return &a, true
}

// ErrBusy means another recording is in progress.
var ErrBusy = errors.New("a dictation is already in progress")

// Claim records this process as the recorder.
func Claim(a Active) error {
	if cur, ok := Current(); ok && cur.PID != os.Getpid() {
		return ErrBusy
	}
	if err := os.MkdirAll(config.DictationStateDir(), 0o700); err != nil {
		return err
	}
	a.PID = os.Getpid()
	_ = os.Remove(controlPath())
	return write(a)
}

func write(a Active) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	tmp := path() + fmt.Sprintf(".%d", os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path())
}

// Update rewrites this process's record.
func Update(a Active) {
	a.PID = os.Getpid()
	_ = write(a)
}

// Release removes the record if it is this process's.
func Release() {
	if cur, ok := Current(); ok && cur.PID == os.Getpid() {
		_ = os.Remove(path())
	}
}

// Control is a request to the recorder.
type Control struct {
	PID    int    `json:"pid"`    // the recorder it is for
	Action string `json:"action"` // ActStop, ActStopSubmit or ActCancel
	Mode   string `json:"mode,omitempty"`
}

func send(c Control) (*Active, error) {
	a, ok := Current()
	if !ok {
		return nil, nil
	}
	c.PID = a.PID
	data, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	tmp := controlPath() + fmt.Sprintf(".%d", os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return nil, err
	}
	return a, os.Rename(tmp, controlPath())
}

// Stop asks the recording in progress to finish, optionally in another mode.
// It returns nil when nothing is recording.
func Stop(submit bool, mode string) (*Active, error) {
	act := ActStop
	if submit {
		act = ActStopSubmit
	}
	return send(Control{Action: act, Mode: mode})
}

// Cancel abandons the recording in progress.
func Cancel() (*Active, error) { return send(Control{Action: ActCancel}) }

// Watch delivers the control requests meant for this process until ctx ends.
func Watch(ctx context.Context, deliver func(Control)) {
	me := os.Getpid()
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		data, err := os.ReadFile(controlPath())
		if err != nil {
			continue
		}
		var c Control
		if json.Unmarshal(data, &c) != nil || (c.PID != me && !alive(c.PID)) {
			_ = os.Remove(controlPath())
			continue
		}
		if c.PID == me {
			_ = os.Remove(controlPath())
			deliver(c)
		}
	}
}
