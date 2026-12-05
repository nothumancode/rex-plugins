package browser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestReplyID(t *testing.T) {
	cases := map[string]uint64{
		`{"id":12,"result":{}}`:         12,
		`{"id":2000000000,"result":{}}`: firstID,
	}
	for msg, want := range cases {
		if id, ok := replyID([]byte(msg)); !ok || id != want {
			t.Errorf("replyID(%s) = %d %v", msg, id, ok)
		}
	}
	for _, msg := range []string{`{"method":"Page.frameNavigated","params":{}}`, `{"id":"x"}`, ``} {
		if _, ok := replyID([]byte(msg)); ok {
			t.Errorf("replyID(%s) should fail", msg)
		}
	}
}

type sink struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *sink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *sink) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func (s *sink) Close() error { return nil }

// Calls made here get their replies; kb's replies and events pass by.
func TestConnKeepsItsRepliesFromKB(t *testing.T) {
	w := &sink{}
	c := NewConn(w)
	got := make(chan json.RawMessage, 1)
	go func() {
		r, err := c.Call("Storage.getCookies", nil, time.Second)
		if err != nil {
			t.Error(err)
		}
		got <- r
	}()
	time.Sleep(50 * time.Millisecond)
	sent := w.String()
	if !bytes.HasSuffix([]byte(sent), []byte{0}) || !bytes.Contains([]byte(sent), []byte(`"method":"Storage.getCookies"`)) {
		t.Fatalf("sent %q", sent)
	}
	if c.Deliver([]byte(`{"id":7,"result":{}}` + "\x00")) {
		t.Error("kb's reply was taken")
	}
	if c.Deliver([]byte(`{"method":"Target.targetCreated","params":{}}` + "\x00")) {
		t.Error("an event was taken")
	}
	if !c.Deliver([]byte(`{"id":2000000000,"result":{"cookies":[]}}` + "\x00")) {
		t.Error("our reply wasn't taken")
	}
	if r := <-got; string(r) != `{"cookies":[]}` {
		t.Errorf("result %s", r)
	}
	c.Fail(io.EOF)
	if _, err := c.Call("Browser.getVersion", nil, time.Second); err == nil {
		t.Error("a call after Chrome went should fail")
	}
}

func TestReadMessages(t *testing.T) {
	var got []string
	_ = readMessages(bytes.NewReader([]byte("a\x00bb\x00ccc")), func(m []byte) { got = append(got, string(m)) })
	if len(got) != 3 || got[0] != "a\x00" || got[2] != "ccc" {
		t.Errorf("%q", got)
	}
}

func TestCookieParams(t *testing.T) {
	host := Cookie{"name": "sid", "value": "v", "domain": "app.example.com", "path": "/", "secure": true,
		"httpOnly": true, "sameSite": "Lax", "expires": 2e9, "session": false, "size": 5.0, "priority": "Medium",
		"sourceScheme": "Secure", "sourcePort": 443.0}
	p, ok := param(host)
	if !ok || p["url"] != "https://app.example.com/" || p["domain"] != nil || p["expires"] != 2e9 || p["size"] != nil {
		t.Errorf("host-only cookie: %v", p)
	}
	dom := Cookie{"name": "pref", "value": "1", "domain": ".example.com", "path": "/", "session": true, "expires": -1.0}
	p, _ = param(dom)
	if p["domain"] != ".example.com" || p["url"] != nil || p["expires"] != nil {
		t.Errorf("domain session cookie: %v", p)
	}
	gone, _ := removal(host)
	if gone["value"] != "" || gone["expires"] != 1 || gone["url"] != "https://app.example.com/" {
		t.Errorf("removal: %v", gone)
	}
	if _, ok := param(Cookie{"name": "x", "domain": "a.b", "path": "/", "partitionKeyOpaque": true}); ok {
		t.Error("an opaque partition can't be set")
	}
}

func TestDiff(t *testing.T) {
	a := Cookie{"name": "a", "value": "1", "domain": "x", "path": "/", "expires": 100.0}
	a2 := Cookie{"name": "a", "value": "1", "domain": "x", "path": "/", "expires": 100.6}
	b := Cookie{"name": "b", "value": "1", "domain": "x", "path": "/", "session": true}
	b2 := Cookie{"name": "b", "value": "2", "domain": "x", "path": "/", "session": true}
	c := Cookie{"name": "c", "value": "1", "domain": "x", "path": "/", "session": true}
	set, gone := diff(jarOf([]Cookie{a, b, c}), jarOf([]Cookie{a2, b2}))
	if len(set) != 1 || set[0].str("value") != "2" {
		t.Errorf("set %v", set)
	}
	if len(gone) != 1 || gone[0].str("name") != "c" {
		t.Errorf("gone %v", gone)
	}
}

func TestFamily(t *testing.T) {
	f1, ok1 := family("/home/u/.kittybrowser/profile")
	f2, ok2 := family("/home/u/.kittybrowser/profile-3")
	_, ok3 := family("/home/u/.kittybrowser/profiles/work")
	f4, _ := family("/home/v/.kittybrowser/profile")
	if !ok1 || !ok2 || f1 != f2 || ok3 || f4 == f1 {
		t.Errorf("family: %v %v %v %v %v", f1, f2, ok3, f4, ok1 && ok2)
	}
}

func TestLinks(t *testing.T) {
	cases := map[string]string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome":   "rex-web-chrome",
		"/etc/profiles/per-user/u/bin/chromium":                          "rex-web-chromium",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge": "rex-web-edge",
		"/usr/bin/brave-browser":                                         "rex-web-brave",
	}
	for real, want := range cases {
		if got := linkName(real); got != want || !IsLink(got) {
			t.Errorf("linkName(%s) = %s", real, got)
		}
	}
	if IsLink("rex-web") || IsLink("rex-web-browser") {
		t.Error("rex-web's own names aren't browser links")
	}
}

// fakeChrome keeps a cookie jar and answers the calls the relay makes.
type fakeChrome struct {
	mu   sync.Mutex
	jar  map[string]Cookie
	conn *Conn
}

func newFake() *fakeChrome {
	r, w := io.Pipe()
	f := &fakeChrome{jar: map[string]Cookie{}}
	f.conn = NewConn(w)
	go readMessages(r, func(msg []byte) {
		var m struct {
			ID     uint64
			Method string
			Params struct{ Cookies []map[string]any }
		}
		_ = json.Unmarshal(bytes.TrimRight(msg, "\x00"), &m)
		result := map[string]any{}
		f.mu.Lock()
		switch m.Method {
		case "Storage.getCookies":
			list := []Cookie{}
			for _, c := range f.jar {
				list = append(list, c)
			}
			result["cookies"] = list
		case "Storage.setCookies":
			for _, p := range m.Params.Cookies {
				c := Cookie{"name": p["name"], "value": p["value"], "path": p["path"], "domain": p["domain"]}
				if u, ok := p["url"].(string); ok {
					c["domain"] = strings.Split(strings.SplitN(u, "://", 2)[1], "/")[0]
				}
				if p["expires"] == nil {
					c["session"], c["expires"] = true, -1.0
				} else {
					c["expires"] = p["expires"]
				}
				if p["expires"] == 1.0 {
					delete(f.jar, c.key())
				} else {
					f.jar[c.key()] = c
				}
			}
		}
		f.mu.Unlock()
		b, _ := json.Marshal(map[string]any{"id": m.ID, "result": result})
		f.conn.Deliver(b)
	})
	return f
}

func (f *fakeChrome) put(name, value, domain string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := Cookie{"name": name, "value": value, "domain": domain, "path": "/", "session": true, "expires": -1.0}
	f.jar[c.key()] = c
}

func (f *fakeChrome) del(name, domain string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.jar, Cookie{"name": name, "domain": domain, "path": "/"}.key())
}

func (f *fakeChrome) value(name, domain string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.jar[Cookie{"name": name, "domain": domain, "path": "/"}.key()].str("value")
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("never: %s", what)
}

func TestSyncSharesCookies(t *testing.T) {
	PollEvery = 30 * time.Millisecond
	state, err := os.MkdirTemp("", "rw") // short: socket paths have a length limit
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(state)
	kbdir := t.TempDir()

	a, b := newFake(), newFake()
	a.put("old", "1", "x.test")
	sa := StartSync(a.conn, "/nonexistent", filepath.Join(kbdir, "profile"), state)
	if sa == nil {
		t.Fatal("profile doesn't share")
	}
	defer sa.Close()
	b.put("old", "stale", "x.test")
	b.put("mine", "b", "y.test")
	sb := StartSync(b.conn, "/nonexistent", filepath.Join(kbdir, "profile-2"), state)
	defer sb.Close()

	if b.value("old", "x.test") != "1" || b.value("mine", "y.test") != "b" {
		t.Errorf("seed: old=%q mine=%q", b.value("old", "x.test"), b.value("mine", "y.test"))
	}
	eventually(t, "a gets the cookie only b had", func() bool { return a.value("mine", "y.test") == "b" })

	a.put("sid", "signed-in", ".example.test")
	eventually(t, "a sign-in reaches b", func() bool { return b.value("sid", ".example.test") == "signed-in" })
	b.put("sid", "renewed", ".example.test")
	eventually(t, "b's change reaches a", func() bool { return a.value("sid", ".example.test") == "renewed" })
	a.del("sid", ".example.test")
	eventually(t, "a sign-out reaches b", func() bool { return b.value("sid", ".example.test") == "" })

	if _, err := os.Stat(filepath.Join(state, "chrome")); err != nil {
		t.Fatal(err)
	}
	if _, ok := family(filepath.Join(kbdir, "profiles", "work")); ok {
		t.Error("named profiles don't share")
	}
}

func TestSockPID(t *testing.T) {
	if pid, ok := sockPID("1d0fd2cd-4381-2.sock"); !ok || pid != 4381 {
		t.Errorf("%d %v", pid, ok)
	}
	if _, ok := sockPID("1d0fd2cd-used-ce76858b"); ok {
		t.Error("a marker isn't a socket")
	}
}

func TestInUse(t *testing.T) {
	dir := t.TempDir()
	host, _ := os.Hostname()
	lock := filepath.Join(dir, "SingletonLock")
	if inUse(dir) {
		t.Error("no lock")
	}
	for target, want := range map[string]bool{
		fmt.Sprintf("%s-%d", host, os.Getpid()): true,
		host + "-999999":                        false,
		"elsewhere-1":                           true,
	} {
		_ = os.Remove(lock)
		_ = os.Symlink(target, lock)
		if inUse(dir) != want {
			t.Errorf("lock %s: want %v", target, want)
		}
	}
}
