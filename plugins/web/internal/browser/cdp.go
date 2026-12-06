// Package browser stands between kb and the Chrome it runs. kb starts it as
// its browser (KB_CHROME); it starts the real Chrome and relays kb's DevTools
// pipe to it. That lets it:
//
//   - keep Chrome out of the pane's terminal session, so closing the pane
//     ends Chrome cleanly, with its cookies and storage written, rather than
//     killing it with whatever it hadn't written yet;
//   - share sign-in cookies between the Chromes of one machine, which Chrome
//     can't do itself: one profile can be open in one Chrome at a time, so a
//     second web view runs on a profile of its own.
package browser

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"sync"
	"time"
)

// firstID is the first id of a call made here. kb numbers its calls from 1,
// so replies with ids this high are ours, and kb never sees them.
const firstID = 2_000_000_000 // Chrome takes ids that fit in 32 bits

// Conn sends calls to Chrome over its DevTools pipe, where each JSON
// message ends with a NUL byte, and takes the replies to them.
type Conn struct {
	w   io.WriteCloser
	wmu sync.Mutex

	mu      sync.Mutex
	next    uint64
	pending map[uint64]chan reply
	err     error
}

type reply struct {
	result json.RawMessage
	err    error
}

// NewConn writes to Chrome through w.
func NewConn(w io.WriteCloser) *Conn {
	return &Conn{w: w, next: firstID, pending: map[uint64]chan reply{}}
}

// Send writes one message, which may already end with its NUL.
func (c *Conn) Send(msg []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if _, err := c.w.Write(msg); err != nil {
		return err
	}
	if len(msg) == 0 || msg[len(msg)-1] != 0 {
		_, err := c.w.Write([]byte{0})
		return err
	}
	return nil
}

// Close closes the pipe to Chrome, which then exits as it does when kb
// quits: cleanly.
func (c *Conn) Close() error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.w.Close()
}

// Call calls a browser-level method and waits for its result.
func (c *Conn) Call(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	return c.CallIn("", method, params, timeout)
}

// Notify calls a method in a page's session (or the browser's, for "")
// without waiting: its reply, or error, is dropped.
func (c *Conn) Notify(session, method string, params any) error {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	id := c.next
	c.next++
	c.mu.Unlock()
	msg, err := message(id, session, method, params)
	if err != nil {
		return err
	}
	return c.Send(msg)
}

func message(id uint64, session, method string, params any) ([]byte, error) {
	if params == nil {
		params = struct{}{}
	}
	m := map[string]any{"id": id, "method": method, "params": params}
	if session != "" {
		m["sessionId"] = session
	}
	return json.Marshal(m)
}

// CallIn is Call in a page's session (or the browser's, for "").
func (c *Conn) CallIn(session, method string, params any, timeout time.Duration) (json.RawMessage, error) {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return nil, c.err
	}
	id := c.next
	c.next++
	ch := make(chan reply, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	msg, err := message(id, session, method, params)
	if err != nil {
		c.forget(id)
		return nil, err
	}
	if err := c.Send(msg); err != nil {
		c.forget(id)
		return nil, err
	}
	select {
	case r := <-ch:
		return r.result, r.err
	case <-time.After(timeout):
		c.forget(id)
		return nil, fmt.Errorf("%s: no answer in %s", method, timeout)
	}
}

func (c *Conn) forget(id uint64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Deliver takes a message from Chrome. It reports whether the message was
// the reply to a call made here, which nobody else should see.
func (c *Conn) Deliver(msg []byte) bool {
	id, ok := replyID(msg)
	if !ok || id < firstID {
		return false
	}
	c.mu.Lock()
	ch := c.pending[id]
	delete(c.pending, id)
	c.mu.Unlock()
	if ch == nil {
		return true // a reply that came after its call gave up
	}
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(bytes.TrimRight(msg, "\x00"), &r); err != nil {
		ch <- reply{err: err}
	} else if r.Error != nil {
		ch <- reply{err: errors.New(r.Error.Message)}
	} else {
		ch <- reply{result: r.Result}
	}
	return true
}

// Fail ends every call waiting, and later ones, with err: Chrome is gone.
func (c *Conn) Fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = err
	}
	for id, ch := range c.pending {
		ch <- reply{err: err}
		delete(c.pending, id)
	}
}

// replyID reads the id a reply starts with. Chrome writes it first:
// {"id":12,"result":{...}}. Events, which have none, start with "method".
func replyID(msg []byte) (uint64, bool) {
	const prefix = `{"id":`
	if !bytes.HasPrefix(msg, []byte(prefix)) {
		return 0, false
	}
	rest := msg[len(prefix):]
	n := 0
	for n < len(rest) && n < 20 && rest[n] >= '0' && rest[n] <= '9' {
		n++
	}
	if n == 0 {
		return 0, false
	}
	id, err := strconv.ParseUint(string(rest[:n]), 10, 64)
	return id, err == nil
}

// readMessages calls fn with each NUL-ended message read from r, until r
// ends. The slice is fn's only until it returns.
func readMessages(r io.Reader, fn func([]byte)) error {
	br := bufio.NewReaderSize(r, 1<<16)
	for {
		msg, err := br.ReadBytes(0)
		if len(msg) > 0 {
			fn(msg)
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

// pipeFile wraps a descriptor this process was started with, or nil if
// it isn't open.
func pipeFile(fd uintptr, name string) *os.File {
	f := os.NewFile(fd, name)
	if f == nil {
		return nil
	}
	if _, err := f.Stat(); err != nil {
		return nil
	}
	return f
}
