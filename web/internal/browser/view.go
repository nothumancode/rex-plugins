package browser

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Views: how kb's pages present themselves. kb sets every page up as a
// desktop Chrome; in the mobile view the relay changes those settings on
// their way to Chrome, so pages get a phone's: its user agent and client
// hints, a viewport that honours <meta name="viewport">, and touch.
const (
	ViewAuto    = "auto"    // mobile while an iPhone sizes the pane
	ViewDesktop = "desktop" // as kb sets pages up
	ViewMobile  = "mobile"
)

// MobileWidth is the widest a pane may be, in CSS pixels on its shorter
// side, for the automatic view to make it mobile: an iPhone's pane always
// is, an iPad's is unless split small (Safari gives iPads desktop pages).
const MobileWidth = 700

// ViewState is what the relay says about the view in force, for
// rex-web mode to read.
type ViewState struct {
	Mode   string `json:"mode"`   // asked for: auto, desktop or mobile
	Mobile bool   `json:"mobile"` // in force
	Why    string `json:"why"`
	// Scale is the pixel scale the device sizing the pane needs, 0 if not
	// known: rex-web view starts kb again at it when kb has another.
	Scale float64   `json:"scale,omitempty"`
	Pid   int       `json:"pid"`
	At    time.Time `json:"at"`
}

// ViewFiles are where a pane's view is asked for (rex-web mode writes it,
// the relay reads it) and where the relay says what is in force.
func ViewFiles(stateDir, pane string) (mode, state string) {
	name := strings.NewReplacer(":", "-", "/", "-", "\\", "-").Replace(pane)
	dir := filepath.Join(stateDir, "views")
	return filepath.Join(dir, name+".mode"), filepath.Join(dir, name+".json")
}

// Who is the device that sizes the pane.
type Who struct {
	Platform string  // macos, ios, windows, linux
	Label    string  // the Rex client's label
	Scale    float64 // the pixel scale pages need there, 0 if not known
}

// Viewer says who sizes the pane. ok is false when nobody does or it can't
// be told.
type Viewer func() (who Who, ok bool)

type views struct {
	conn                *Conn
	modeFile, stateFile string
	viewer              Viewer

	mu       sync.Mutex
	mode     string // asked for
	mobile   bool   // in force
	why      string
	platform string // of who sizes the pane, as last seen
	label    string
	scale    float64 // the scale they need
	width    int     // the viewport kb last asked for, in CSS pixels
	height   int
	// kb's own settings, by session, to send again changed when the view
	// changes.
	metrics map[string]map[string]any
	agents  map[string]map[string]any
	touch   map[string]bool // sessions given touch, and whether it is on
	asked   time.Time       // the mode file's time when last read
	checks  chan struct{}
}

// startViews sets the view up for the pane; pane may be empty (kb not in a
// Rex pane), when only the configured mode applies.
func startViews(conn *Conn, stateDir, pane, mode string, viewer Viewer) *views {
	v := &views{conn: conn, viewer: viewer, mode: mode,
		metrics: map[string]map[string]any{}, agents: map[string]map[string]any{}, touch: map[string]bool{},
		checks: make(chan struct{}, 1)}
	if v.mode != ViewDesktop && v.mode != ViewMobile {
		v.mode = ViewAuto
	}
	if pane != "" && stateDir != "" {
		v.modeFile, v.stateFile = ViewFiles(stateDir, pane)
		_ = os.MkdirAll(filepath.Dir(v.modeFile), 0o700)
		if m, at, ok := readMode(v.modeFile); ok {
			v.mode, v.asked = m, at // kb started again in the same pane
		}
	}
	if v.viewer != nil {
		if who, ok := v.viewer(); ok {
			v.platform, v.label, v.scale = who.Platform, who.Label, who.Scale
		}
	}
	v.mobile, v.why = v.decide()
	v.writeState()
	if v.modeFile != "" {
		go v.watch()
	}
	if v.viewer != nil {
		go v.checking()
	}
	return v
}

// decide says whether pages should be mobile, and why. v.mu is held, or v
// not yet shared.
func (v *views) decide() (bool, string) {
	switch v.mode {
	case ViewMobile:
		return true, "mobile view asked for"
	case ViewDesktop:
		return false, "desktop view asked for"
	}
	who := platformName(v.platform)
	if v.label != "" {
		who += fmt.Sprintf(" (%s)", v.label)
	}
	switch {
	case v.platform == "":
		return false, "automatic: no client sizes the pane"
	case v.platform != "ios":
		return false, "automatic: " + who + " sizes the pane"
	case v.width > 0 && min(v.width, v.height) >= MobileWidth:
		return false, fmt.Sprintf("automatic: %s sizes the pane, %dx%d, a tablet's", who, v.width, v.height)
	}
	return true, "automatic: " + who + " sizes the pane"
}

func platformName(p string) string {
	switch p {
	case "ios":
		return "an iPhone or iPad"
	case "macos":
		return "a Mac"
	case "windows":
		return "a Windows PC"
	case "linux":
		return "a Linux computer"
	}
	return "a " + p + " client"
}

var (
	metricsMethod = []byte(`"Emulation.setDeviceMetricsOverride"`)
	agentMethod   = []byte(`"Emulation.setUserAgentOverride"`)
)

// send passes a message from kb to Chrome, changed for the view in force.
// It keeps kb's settings to send again when the view changes.
func (v *views) send(msg []byte) error {
	isMetrics, isAgent := bytes.Contains(msg, metricsMethod), bytes.Contains(msg, agentMethod)
	if !isMetrics && !isAgent {
		return v.conn.Send(msg)
	}
	var m map[string]json.RawMessage
	var params map[string]any
	var method, session string
	if json.Unmarshal(bytes.TrimRight(msg, "\x00"), &m) != nil || json.Unmarshal(m["params"], &params) != nil ||
		json.Unmarshal(m["method"], &method) != nil {
		return v.conn.Send(msg)
	}
	_ = json.Unmarshal(m["sessionId"], &session)

	v.mu.Lock()
	defer v.mu.Unlock()
	check := false
	switch method {
	case "Emulation.setDeviceMetricsOverride":
		v.metrics[session] = params
		w, h := number(params["width"]), number(params["height"])
		check = w != v.width || h != v.height
		v.width, v.height = w, h
		if v.mode == ViewAuto && v.platform == "ios" {
			// A pane resized on an iPad can change sides.
			v.settle(false)
		}
	case "Emulation.setUserAgentOverride":
		v.agents[session] = params
	default:
		return v.conn.Send(msg)
	}
	var err error
	if v.mobile {
		err = v.conn.Send(rewrite(msg, m, mobileParams(method, params)))
	} else {
		err = v.conn.Send(msg) // kb's own, as it wrote it
	}
	if v.touch[session] != v.mobile {
		v.touch[session] = v.mobile
		_ = v.conn.Notify(session, "Emulation.setTouchEmulationEnabled", touchParams(v.mobile))
	}
	if check && v.viewer != nil {
		// A pane is laid out anew when another client takes it over.
		select {
		case v.checks <- struct{}{}:
		default:
		}
	}
	return err
}

// forget drops a session that has ended.
func (v *views) forget(session string) {
	v.mu.Lock()
	delete(v.metrics, session)
	delete(v.agents, session)
	delete(v.touch, session)
	v.mu.Unlock()
}

// settle decides again, and if pages should now be the other kind, sends
// every session its settings for it, reloading the pages if asked. v.mu is
// held.
func (v *views) settle(reload bool) {
	mobile, why := v.decide()
	v.why = why
	if mobile == v.mobile {
		return
	}
	v.mobile = mobile
	for session, params := range v.agents {
		_ = v.conn.Notify(session, "Emulation.setUserAgentOverride", v.shape("Emulation.setUserAgentOverride", params))
	}
	for session, params := range v.metrics {
		_ = v.conn.Notify(session, "Emulation.setDeviceMetricsOverride", v.shape("Emulation.setDeviceMetricsOverride", params))
		v.touch[session] = mobile
		_ = v.conn.Notify(session, "Emulation.setTouchEmulationEnabled", touchParams(mobile))
		if reload {
			_ = v.conn.Notify(session, "Page.reload", map[string]any{})
		}
	}
}

func (v *views) shape(method string, params map[string]any) map[string]any {
	if v.mobile {
		return mobileParams(method, params)
	}
	return params
}

// rewrite is kb's message m with params in place of its own, or msg as it
// was if that can't be written.
func rewrite(msg []byte, m map[string]json.RawMessage, params map[string]any) []byte {
	b, err := json.Marshal(params)
	if err != nil {
		return msg
	}
	out := make(map[string]json.RawMessage, len(m))
	for k, val := range m {
		out[k] = val
	}
	out["params"] = b
	changed, err := json.Marshal(out)
	if err != nil {
		return msg
	}
	return changed
}

func touchParams(on bool) map[string]any {
	if on {
		return map[string]any{"enabled": true, "maxTouchPoints": 5}
	}
	return map[string]any{"enabled": false}
}

var chromeMajor = regexp.MustCompile(`Chrome/(\d+)`)

// mobileParams are kb's settings changed to a phone's: Chrome on Android,
// since the engine is Chrome's (a Safari user agent would promise WebKit).
func mobileParams(method string, params map[string]any) map[string]any {
	out := make(map[string]any, len(params)+2)
	for k, val := range params {
		out[k] = val
	}
	switch method {
	case "Emulation.setDeviceMetricsOverride":
		w, h := number(params["width"]), number(params["height"])
		out["mobile"] = true
		// A phone's screen is its viewport, not the laptop's kb claims.
		out["screenWidth"], out["screenHeight"] = w, h
		if w > h {
			out["screenOrientation"] = map[string]any{"type": "landscapePrimary", "angle": 90}
		} else {
			out["screenOrientation"] = map[string]any{"type": "portraitPrimary", "angle": 0}
		}
	case "Emulation.setUserAgentOverride":
		agent, _ := params["userAgent"].(string)
		major := "130"
		if m := chromeMajor.FindStringSubmatch(agent); m != nil {
			major = m[1]
		}
		// Chrome's reduced user agent string, as Android phones send it.
		out["userAgent"] = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" +
			major + ".0.0.0 Mobile Safari/537.36"
		out["platform"] = "Linux armv8l"
		meta := map[string]any{}
		if old, ok := params["userAgentMetadata"].(map[string]any); ok {
			for k, val := range old {
				meta[k] = val
			}
		}
		meta["platform"] = "Android"
		meta["platformVersion"] = "14.0.0"
		meta["architecture"] = ""
		meta["bitness"] = ""
		meta["model"] = "Pixel 8"
		meta["mobile"] = true
		meta["wow64"] = false
		if _, ok := meta["brands"]; !ok {
			meta["brands"] = []any{map[string]any{"brand": "Chromium", "version": major}}
		}
		out["userAgentMetadata"] = meta
	}
	return out
}

func number(x any) int {
	f, _ := x.(float64)
	return int(f)
}

// watch takes the view rex-web mode asks for, and reloads the pages when
// that changes their kind.
func (v *views) watch() {
	for range time.Tick(500 * time.Millisecond) {
		m, at, ok := readMode(v.modeFile)
		if !ok {
			continue
		}
		v.mu.Lock()
		if !at.Equal(v.asked) {
			v.asked = at
			v.mode = m
			if m == ViewAuto && v.viewer != nil {
				v.mu.Unlock()
				who, ok := v.viewer()
				v.mu.Lock()
				if ok {
					v.platform, v.label, v.scale = who.Platform, who.Label, who.Scale
				}
			}
			v.settle(true)
			v.writeState()
		}
		v.mu.Unlock()
	}
}

// checking looks again at who sizes the pane when kb resizes it, and every
// 20 seconds. It says the scale they need, for rex-web view to start kb
// again at it; in the automatic view, pages turn mobile when an iPhone takes
// the pane over. Pages aren't reloaded (what was typed would be lost); new
// pages, and reloaded ones, come as the server sends them to a phone.
func (v *views) checking() {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-v.checks:
			time.Sleep(300 * time.Millisecond) // the resize settles
		case <-tick.C:
		}
		who, ok := v.viewer()
		if !ok {
			continue
		}
		v.mu.Lock()
		if who.Platform != v.platform || who.Label != v.label || who.Scale != v.scale {
			v.platform, v.label, v.scale = who.Platform, who.Label, who.Scale
			if v.mode == ViewAuto {
				v.settle(false)
			}
			v.writeState()
		}
		v.mu.Unlock()
	}
}

// writeState says what is in force. v.mu is held, or v not yet shared.
func (v *views) writeState() {
	if v.stateFile == "" {
		return
	}
	b, _ := json.Marshal(ViewState{Mode: v.mode, Mobile: v.mobile, Why: v.why, Scale: v.scale, Pid: os.Getpid(), At: time.Now()})
	tmp := v.stateFile + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, v.stateFile)
	}
}

// close removes what the relay says. The view asked for stays, for kb
// started again in the pane; rex-web view removes it when the pane ends.
func (v *views) close() {
	if v.stateFile != "" {
		_ = os.Remove(v.stateFile)
	}
}

func readMode(path string) (string, time.Time, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return "", time.Time{}, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", time.Time{}, false
	}
	m := strings.TrimSpace(string(b))
	if m != ViewAuto && m != ViewDesktop && m != ViewMobile {
		return "", time.Time{}, false
	}
	return m, info.ModTime(), true
}

// endedSession reads the session of a Target.detachedFromTarget event
// from Chrome, or "".
func endedSession(msg []byte) string {
	if !bytes.Contains(msg, []byte(`"Target.detachedFromTarget"`)) {
		return ""
	}
	var e struct {
		Params struct {
			SessionID string `json:"sessionId"`
		} `json:"params"`
	}
	_ = json.Unmarshal(bytes.TrimRight(msg, "\x00"), &e)
	return e.Params.SessionID
}
