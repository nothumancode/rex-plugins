package browser

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// wire keeps what is written to Chrome, one message per NUL.
type wire struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *wire) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *wire) Close() error { return nil }

type sent struct {
	ID        uint64         `json:"id"`
	Method    string         `json:"method"`
	Params    map[string]any `json:"params"`
	SessionID string         `json:"sessionId"`
}

func (w *wire) take(t *testing.T) []sent {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []sent
	for _, m := range bytes.Split(w.buf.Bytes(), []byte{0}) {
		if len(m) == 0 {
			continue
		}
		var s sent
		if err := json.Unmarshal(m, &s); err != nil {
			t.Fatalf("not JSON: %q", m)
		}
		out = append(out, s)
	}
	w.buf.Reset()
	return out
}

const (
	kbMetrics = `{"id":7,"method":"Emulation.setDeviceMetricsOverride","params":{"width":390,"height":700,"deviceScaleFactor":2,"mobile":false,"screenWidth":1512,"screenHeight":982},"sessionId":"S1"}` + "\x00"
	kbAgent   = `{"id":8,"method":"Emulation.setUserAgentOverride","params":{"userAgent":"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/158.0.7000.1 Safari/537.36","userAgentMetadata":{"brands":[{"brand":"Chromium","version":"158"}],"fullVersion":"158.0.7000.1","platform":"macOS","platformVersion":"15.0.0","architecture":"arm","model":"","mobile":false}},"sessionId":"S1"}` + "\x00"
)

func newTestViews(t *testing.T, mode, platform string) (*views, *wire) {
	t.Helper()
	w := &wire{}
	viewer := func() (Who, bool) { return Who{Platform: platform, Label: "phone", Scale: 3}, platform != "" }
	v := startViews(NewConn(w), "", "", mode, viewer)
	return v, w
}

func TestDesktopPassesKbsMessagesUntouched(t *testing.T) {
	v, w := newTestViews(t, ViewDesktop, "ios")
	for _, msg := range []string{kbMetrics, kbAgent, `{"id":9,"method":"Page.navigate","params":{"url":"https://example.com"}}` + "\x00"} {
		if err := v.send([]byte(msg)); err != nil {
			t.Fatal(err)
		}
	}
	w.mu.Lock()
	got := w.buf.String()
	w.mu.Unlock()
	want := kbMetrics + kbAgent + `{"id":9,"method":"Page.navigate","params":{"url":"https://example.com"}}` + "\x00"
	if got != want {
		t.Fatalf("desktop changed kb's messages or added some:\n%s\nwant\n%s", got, want)
	}
}

func TestMobileRewritesKbsSettings(t *testing.T) {
	v, w := newTestViews(t, ViewMobile, "")
	_ = v.send([]byte(kbMetrics))
	_ = v.send([]byte(kbAgent))
	msgs := w.take(t)
	byMethod := map[string]sent{}
	for _, m := range msgs {
		byMethod[m.Method] = m
	}
	metrics := byMethod["Emulation.setDeviceMetricsOverride"]
	if metrics.ID != 7 || metrics.SessionID != "S1" {
		t.Fatalf("kb's id and session must stay: %+v", metrics)
	}
	if metrics.Params["mobile"] != true || metrics.Params["screenWidth"] != 390.0 || metrics.Params["screenHeight"] != 700.0 {
		t.Fatalf("metrics not a phone's: %v", metrics.Params)
	}
	if metrics.Params["deviceScaleFactor"] != 2.0 {
		t.Fatalf("kb's scale must stay: %v", metrics.Params)
	}
	agent := byMethod["Emulation.setUserAgentOverride"]
	ua, _ := agent.Params["userAgent"].(string)
	if agent.ID != 8 || !strings.Contains(ua, "Android") || !strings.Contains(ua, "Chrome/158.0.0.0 Mobile") {
		t.Fatalf("user agent not Android Chrome 158: %q", ua)
	}
	meta := agent.Params["userAgentMetadata"].(map[string]any)
	if meta["mobile"] != true || meta["platform"] != "Android" || meta["fullVersion"] != "158.0.7000.1" {
		t.Fatalf("client hints: %v", meta)
	}
	touch := byMethod["Emulation.setTouchEmulationEnabled"]
	if touch.SessionID != "S1" || touch.Params["enabled"] != true || touch.ID < firstID {
		t.Fatalf("touch not turned on for the session, with an id of the relay's: %+v", touch)
	}
}

func TestAutomaticView(t *testing.T) {
	for _, c := range []struct {
		platform      string
		width, height int
		mobile        bool
	}{
		{"ios", 390, 700, true},    // iPhone, portrait
		{"ios", 840, 360, true},    // iPhone, landscape
		{"ios", 1024, 1300, false}, // iPad, a big pane
		{"ios", 500, 1300, true},   // iPad, split small
		{"ios", 0, 0, true},        // not laid out yet
		{"macos", 390, 700, false}, // a narrow pane on a Mac stays desktop
		{"windows", 390, 700, false},
		{"", 390, 700, false}, // nobody sizes it
	} {
		v := &views{mode: ViewAuto, platform: c.platform, width: c.width, height: c.height}
		if got, why := v.decide(); got != c.mobile {
			t.Errorf("%s %dx%d: mobile %v (%s), want %v", c.platform, c.width, c.height, got, why, c.mobile)
		}
	}
}

func TestSwitchSendsEverySessionAndReloads(t *testing.T) {
	v, w := newTestViews(t, ViewDesktop, "")
	_ = v.send([]byte(kbMetrics))
	_ = v.send([]byte(kbAgent))
	_ = v.send([]byte(strings.ReplaceAll(kbMetrics, `"S1"`, `"S2"`)))
	w.take(t)

	v.mu.Lock()
	v.mode = ViewMobile
	v.settle(true)
	v.mu.Unlock()
	count := map[string]int{}
	for _, m := range w.take(t) {
		count[m.Method+" "+m.SessionID]++
		if m.Method == "Emulation.setDeviceMetricsOverride" && m.Params["mobile"] != true {
			t.Fatalf("switched metrics not mobile: %v", m.Params)
		}
	}
	for _, want := range []string{
		"Emulation.setUserAgentOverride S1",
		"Emulation.setDeviceMetricsOverride S1", "Emulation.setDeviceMetricsOverride S2",
		"Emulation.setTouchEmulationEnabled S1", "Emulation.setTouchEmulationEnabled S2",
		"Page.reload S1", "Page.reload S2",
	} {
		if count[want] != 1 {
			t.Errorf("%s sent %d times, want once (all: %v)", want, count[want], count)
		}
	}

	// A session that ended is left alone.
	v.forget("S2")
	v.mu.Lock()
	v.mode = ViewDesktop
	v.settle(true)
	v.mu.Unlock()
	for _, m := range w.take(t) {
		if m.SessionID == "S2" {
			t.Fatalf("sent %s to an ended session", m.Method)
		}
	}
}

func TestViewAskedForThroughItsFile(t *testing.T) {
	dir := t.TempDir()
	w := &wire{}
	v := startViews(NewConn(w), dir, "block:abc", ViewAuto, nil)
	defer v.close()
	_ = v.send([]byte(kbMetrics))
	modeFile, stateFile := ViewFiles(dir, "block:abc")
	if strings.Contains(modeFile, ":") {
		t.Fatalf("pane id kept in a file name: %s", modeFile)
	}
	if err := os.WriteFile(modeFile, []byte("mobile\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var st ViewState
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		b, _ := os.ReadFile(stateFile)
		if json.Unmarshal(b, &st) == nil && st.Mobile {
			break
		}
	}
	if !st.Mobile || st.Mode != ViewMobile {
		t.Fatalf("state after asking for mobile: %+v", st)
	}
	reloaded := false
	for _, m := range w.take(t) {
		reloaded = reloaded || (m.Method == "Page.reload" && m.SessionID == "S1")
	}
	if !reloaded {
		t.Fatal("asking for a view didn't reload the page")
	}
	v.close()
	if _, err := os.Stat(stateFile); !os.IsNotExist(err) {
		t.Fatal("the state outlived the relay")
	}
	// kb started again in the pane keeps the view asked for.
	again := startViews(NewConn(&wire{}), dir, "block:abc", ViewAuto, nil)
	defer again.close()
	if again.mode != ViewMobile || !again.mobile {
		t.Fatalf("restarted relay: mode %s, mobile %v", again.mode, again.mobile)
	}
}

func TestEndedSession(t *testing.T) {
	if s := endedSession([]byte(`{"method":"Target.detachedFromTarget","params":{"sessionId":"S9","targetId":"T"}}` + "\x00")); s != "S9" {
		t.Fatalf("got %q", s)
	}
	if s := endedSession([]byte(`{"method":"Page.loadEventFired","params":{}}`)); s != "" {
		t.Fatalf("got %q", s)
	}
}

func TestStateSaysTheScaleTheViewerNeeds(t *testing.T) {
	dir := t.TempDir()
	var mu sync.Mutex
	who := Who{Platform: "macos", Label: "studio", Scale: 1}
	viewer := func() (Who, bool) { mu.Lock(); defer mu.Unlock(); return who, true }
	v := startViews(NewConn(&wire{}), dir, "block:s", ViewDesktop, viewer)
	defer v.close()
	_, stateFile := ViewFiles(dir, "block:s")
	read := func() ViewState {
		var st ViewState
		b, _ := os.ReadFile(stateFile)
		_ = json.Unmarshal(b, &st)
		return st
	}
	if st := read(); st.Scale != 1 {
		t.Fatalf("start: %+v", st)
	}
	// The iPhone takes the pane over: kb resizes, and the relay looks again,
	// whatever the view asked for.
	mu.Lock()
	who = Who{Platform: "ios", Label: "iPhone", Scale: 3}
	mu.Unlock()
	_ = v.send([]byte(kbMetrics))
	var st ViewState
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if st = read(); st.Scale == 3 {
			break
		}
	}
	if st.Scale != 3 || st.Mobile {
		t.Fatalf("after the iPhone took over (desktop asked for): %+v", st)
	}
}
