package browser

import (
	"bufio"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var syscallZero = syscall.Signal(0)

// logf notes what the relay does in StateDir/chrome/relay.log: events and
// counts, never cookies. The log starts over past 1 MB.
var (
	logMu   sync.Mutex
	logPath string
)

func setLog(path string) {
	logMu.Lock()
	logPath = path
	logMu.Unlock()
}

func logf(format string, a ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	if logPath == "" {
		return
	}
	if st, err := os.Stat(logPath); err == nil && st.Size() > 1<<20 {
		_ = os.Remove(logPath)
	}
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %d %s\n", time.Now().Format("15:04:05.000"), os.Getpid(), fmt.Sprintf(format, a...))
}

// Sharing cookies.
//
// kb gives each kb running beside the first a profile of its own (profile,
// profile-2, ...), so each Chrome keeps its own cookies. Every relay here
// listens on a socket in StateDir/chrome; while others are running, each
// asks its Chrome for its cookies every PollEvery and sends what changed
// (new, changed and removed cookies) to the others, which set the same in
// theirs. A Chrome starting while others run is first made to hold their
// cookies. A Chrome starting alone takes the cookies of the profile that
// was used last, if that wasn't its own, by opening it in a Chrome of its
// own for a moment; so the newest sign-ins carry over whichever profile kb
// picks next. Named kbs (kb --name) keep their own profile and don't share.
//
// Only cookies are shared, which is how most sites keep a sign-in; a site
// that keeps it in localStorage or IndexedDB is signed in only in the
// profile that signed in.

// PollEvery is how often cookies are compared while other Chromes run.
var PollEvery = 2 * time.Second

// Cookie is a cookie as Chrome's DevTools protocol gives it.
type Cookie map[string]any

func (c Cookie) str(k string) string { s, _ := c[k].(string); return s }
func (c Cookie) bool(k string) bool  { b, _ := c[k].(bool); return b }
func (c Cookie) num(k string) float64 {
	f, _ := c[k].(float64)
	return f
}

// key identifies a cookie: a cookie with the same key replaces it.
func (c Cookie) key() string {
	pk, _ := json.Marshal(c["partitionKey"])
	return c.str("name") + "\x00" + c.str("domain") + "\x00" + c.str("path") + "\x00" + string(pk)
}

func (c Cookie) session() bool { return c.bool("session") || c.num("expires") <= 0 }

// same reports whether two cookies with one key say the same.
func same(a, b Cookie) bool {
	if a.str("value") != b.str("value") || a.bool("secure") != b.bool("secure") ||
		a.bool("httpOnly") != b.bool("httpOnly") || a.str("sameSite") != b.str("sameSite") ||
		a.session() != b.session() {
		return false
	}
	return a.session() || math.Abs(a.num("expires")-b.num("expires")) < 2
}

// param turns a cookie into what Storage.setCookies takes. A host-only
// cookie (its domain without a leading dot) is set by URL, as a Domain
// would widen it to subdomains. Cookies Chrome won't let be set (an opaque
// partition) are skipped.
func param(c Cookie) (map[string]any, bool) {
	if c.bool("partitionKeyOpaque") || c.str("name") == "" && c.str("value") == "" {
		return nil, false
	}
	p := map[string]any{"name": c.str("name"), "value": c.str("value"), "path": c.str("path")}
	domain := c.str("domain")
	if strings.HasPrefix(domain, ".") {
		p["domain"] = domain
	} else {
		scheme := "http"
		if c.bool("secure") {
			scheme = "https"
		}
		p["url"] = scheme + "://" + domain + c.str("path")
	}
	for _, k := range []string{"secure", "httpOnly"} {
		p[k] = c.bool(k)
	}
	for _, k := range []string{"sameSite", "priority", "sourceScheme"} {
		if s := c.str(k); s != "" {
			p[k] = s
		}
	}
	if port, ok := c["sourcePort"].(float64); ok {
		p["sourcePort"] = port
	}
	if pk, ok := c["partitionKey"].(map[string]any); ok {
		p["partitionKey"] = pk
	}
	if !c.session() {
		p["expires"] = c.num("expires")
	}
	return p, true
}

// removal is the param that removes c: the same cookie, expired.
func removal(c Cookie) (map[string]any, bool) {
	p, ok := param(c)
	if ok {
		p["value"] = ""
		p["expires"] = 1
	}
	return p, ok
}

// diff returns the cookies new or changed in now, and those gone from it,
// against before.
func diff(before, now map[string]Cookie) (set, gone []Cookie) {
	for k, c := range now {
		if b, ok := before[k]; !ok || !same(b, c) {
			set = append(set, c)
		}
	}
	for k, c := range before {
		if _, ok := now[k]; !ok {
			gone = append(gone, c)
		}
	}
	return set, gone
}

func jarOf(list []Cookie) map[string]Cookie {
	m := make(map[string]Cookie, len(list))
	for _, c := range list {
		m[c.key()] = c
	}
	return m
}

func getCookies(c *Conn) ([]Cookie, error) {
	raw, err := call(c, "Storage.getCookies", nil)
	if err != nil {
		return nil, err
	}
	var r struct {
		Cookies []Cookie `json:"cookies"`
	}
	err = json.Unmarshal(raw, &r)
	return r.Cookies, err
}

// apply sets cookies and removes others in Chrome. Chrome refuses a whole
// batch for one bad cookie, so a refused batch is retried a cookie at a
// time.
func apply(c *Conn, set, gone []Cookie) {
	var params []map[string]any
	for _, ck := range set {
		if p, ok := param(ck); ok {
			params = append(params, p)
		}
	}
	for _, ck := range gone {
		if p, ok := removal(ck); ok {
			params = append(params, p)
		}
	}
	for i := 0; i < len(params); i += 200 {
		batch := params[i:min(i+200, len(params))]
		_, err := call(c, "Storage.setCookies", map[string]any{"cookies": batch})
		if err == nil {
			continue
		}
		logf("setCookies batch of %d: %v; one at a time", len(batch), err)
		failed := 0
		for _, p := range batch {
			if _, err := call(c, "Storage.setCookies", map[string]any{"cookies": []map[string]any{p}}); err != nil {
				failed++
			}
		}
		logf("setCookies: %d of %d refused", failed, len(batch))
	}
}

var profileName = regexp.MustCompile(`^profile(-[0-9]+)?$`)

// family returns the group of profiles that share cookies with profile:
// kb's numbered profiles in one data directory. Named ones share nothing.
func family(profile string) (string, bool) {
	if profile == "" || !profileName.MatchString(filepath.Base(profile)) {
		return "", false
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(filepath.Dir(filepath.Clean(profile))))
	return fmt.Sprintf("%08x", h.Sum32()), true
}

// Sync shares one Chrome's cookies with the others of its family.
type Sync struct {
	conn    *Conn
	real    string
	profile string
	dir     string
	fam     string
	ln      net.Listener
	sock    string

	mu    sync.Mutex
	jar   map[string]Cookie // what the others were last told, or told us
	peers bool              // whether others ran at the last look

	once sync.Once
	stop chan struct{}
}

// StartSync starts sharing for the Chrome on conn, whose profile is
// profile; it returns nil when the profile doesn't share. It first makes
// the Chrome hold the family's newest cookies, and returns once it has.
func StartSync(conn *Conn, real, profile, stateDir string) *Sync {
	fam, ok := family(profile)
	if !ok {
		return nil
	}
	s := &Sync{conn: conn, real: real, profile: filepath.Clean(profile), dir: filepath.Join(stateDir, "chrome"), fam: fam,
		jar: map[string]Cookie{}, stop: make(chan struct{})}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil
	}
	setLog(filepath.Join(s.dir, "relay.log"))
	logf("start %s", filepath.Base(s.profile))
	src, fromPeer := s.seed()
	s.markUsed()
	s.sock = filepath.Join(s.dir, fmt.Sprintf("%s-%d-%d.sock", fam, os.Getpid(), syncs.Add(1)))
	_ = os.Remove(s.sock)
	ln, err := net.Listen("unix", s.sock)
	if err != nil {
		return nil
	}
	_ = os.Chmod(s.sock, 0o600)
	s.ln = ln
	if fromPeer {
		// The others hold src: what this profile has besides is news to
		// them, which the first poll sends.
		s.jar, s.peers = jarOf(src), true
	}
	go s.serve()
	go s.poll()
	return s
}

// seed adds the family's newest cookies to the Chrome's: those of a
// Chrome running now, else of the profile used last. It adds and updates
// and never removes, so cookies only this profile has are kept; a cookie
// removed elsewhere while this profile wasn't open stays here (most sites
// end a session on their server, which makes it useless). It returns the
// cookies it took, and whether they came from a running Chrome. It gives
// up after a few seconds rather than hold kb up.
func (s *Sync) seed() (src []Cookie, fromPeer bool) {
	type found struct {
		list []Cookie
		peer bool
	}
	ch := make(chan found, 1)
	go func() {
		for _, peer := range s.livePeers() {
			var r struct {
				Cookies []Cookie `json:"cookies"`
			}
			err := ask(peer, map[string]any{"op": "jar"}, &r, 3*time.Second)
			logf("seed from %s: %d cookies, %v", filepath.Base(peer), len(r.Cookies), err)
			if err == nil {
				ch <- found{r.Cookies, true}
				return
			}
		}
		if last := s.lastUsed(); last != "" && last != s.profile {
			if inUse(last) {
				logf("seed: %s, used last, is open elsewhere", filepath.Base(last))
			} else {
				list, err := cookiesOfProfile(s.real, last)
				logf("seed from %s (used last): %d cookies, %v", filepath.Base(last), len(list), err)
				if err == nil {
					ch <- found{list, false}
					return
				}
			}
		}
		ch <- found{}
	}()
	select {
	case f := <-ch:
		if len(f.list) > 0 {
			s.merge(f.list)
		}
		return f.list, f.peer
	case <-time.After(8 * time.Second):
		logf("seed: no answer in 8s")
		return nil, false
	}
}

// merge adds the cookies of list to the Chrome's, replacing those that
// differ, and removes none.
func (s *Sync) merge(list []Cookie) {
	mine, err := getCookies(s.conn)
	if err != nil {
		return
	}
	set, _ := diff(jarOf(mine), jarOf(list))
	logf("merge: set %d of %d", len(set), len(list))
	apply(s.conn, set, nil)
}

// inUse reports whether a Chrome has profile open: Chrome holds it with a
// link named SingletonLock, to "host-pid".
func inUse(profile string) bool {
	target, err := os.Readlink(filepath.Join(profile, "SingletonLock"))
	if err != nil {
		return false
	}
	i := strings.LastIndexByte(target, '-')
	pid, err := strconv.Atoi(target[i+1:])
	if err != nil {
		return true // a lock we can't read: leave the profile alone
	}
	host, _ := os.Hostname()
	return target[:max(i, 0)] != host || alive(pid)
}

// livePeers returns the sockets of the family's other Chromes running now;
// those left by Chromes that are gone are removed.
func (s *Sync) livePeers() []string {
	paths, _ := filepath.Glob(filepath.Join(s.dir, s.fam+"-*.sock"))
	var live []string
	for _, p := range paths {
		if p == s.sock {
			continue
		}
		c, err := net.DialTimeout("unix", p, 500*time.Millisecond)
		if err != nil {
			if pid, ok := sockPID(filepath.Base(p)); ok && !alive(pid) {
				_ = os.Remove(p)
			}
			continue
		}
		c.Close()
		live = append(live, p)
	}
	return live
}

// syncs numbers the sockets of one process.
var syncs atomic.Int64

// sockPID reads the process from a socket's name, family-pid-n.sock.
func sockPID(name string) (int, bool) {
	parts := strings.Split(strings.TrimSuffix(name, ".sock"), "-")
	if len(parts) != 3 {
		return 0, false
	}
	pid, err := strconv.Atoi(parts[1])
	return pid, err == nil
}

func alive(pid int) bool {
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(syscallZero) == nil
}

// marker records when a profile was last used; lastUsed reads the newest.
func (s *Sync) marker(profile string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(profile))
	return filepath.Join(s.dir, fmt.Sprintf("%s-used-%08x", s.fam, h.Sum32()))
}

func (s *Sync) markUsed() {
	_ = os.WriteFile(s.marker(s.profile), []byte(s.profile+"\n"), 0o600)
}

func (s *Sync) lastUsed() string {
	paths, _ := filepath.Glob(filepath.Join(s.dir, s.fam+"-used-*"))
	type used struct {
		profile string
		at      time.Time
	}
	var all []used
	for _, p := range paths {
		st, err := os.Stat(p)
		b, err2 := os.ReadFile(p)
		if err != nil || err2 != nil {
			continue
		}
		all = append(all, used{strings.TrimSpace(string(b)), st.ModTime()})
	}
	if len(all) == 0 {
		return ""
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.After(all[j].at) })
	return all[0].profile
}

// poll sends the Chrome's cookie changes to the others while there are any.
func (s *Sync) poll() {
	t := time.NewTicker(PollEvery)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.push(s.livePeers())
		}
	}
}

// push tells peers what changed since the last push.
func (s *Sync) push(peers []string) {
	if len(peers) == 0 {
		// Alone: nothing to compare. A Chrome that starts asks for all.
		s.mu.Lock()
		s.peers = false
		s.mu.Unlock()
		return
	}
	list, err := getCookies(s.conn)
	if err != nil {
		logf("poll: %v", err)
		return
	}
	now := jarOf(list)
	s.mu.Lock()
	if !s.peers {
		// The others have just started, and took all of this when they
		// did. Only what changes from here on is news.
		s.peers = true
		s.jar = now
		s.mu.Unlock()
		return
	}
	set, gone := diff(s.jar, now)
	s.jar = now
	s.mu.Unlock()
	if len(set)+len(gone) == 0 {
		return
	}
	msg := map[string]any{"op": "apply", "set": set, "gone": gone}
	for _, p := range peers {
		err := ask(p, msg, nil, 3*time.Second)
		logf("push to %s: set %d, remove %d, %v", filepath.Base(p), len(set), len(gone), err)
	}
}

// serve answers the others: with all cookies, or by taking their changes.
func (s *Sync) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.answer(c)
	}
}

func (s *Sync) answer(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	var req struct {
		Op   string   `json:"op"`
		Path string   `json:"path"`
		Set  []Cookie `json:"set"`
		Gone []Cookie `json:"gone"`
	}
	if err := json.NewDecoder(bufio.NewReader(c)).Decode(&req); err != nil {
		return
	}
	enc := json.NewEncoder(c)
	switch req.Op {
	case "load":
		_, err := s.conn.Call("Extensions.loadUnpacked", map[string]any{"path": req.Path}, 20*time.Second)
		logf("load %s on request: %v", filepath.Base(req.Path), err)
		if err != nil {
			_ = enc.Encode(map[string]any{"error": err.Error()})
		} else {
			_ = enc.Encode(map[string]any{"ok": true})
		}
	case "jar":
		list, err := getCookies(s.conn)
		if err != nil {
			_ = enc.Encode(map[string]any{"error": err.Error()})
			return
		}
		s.mu.Lock()
		s.peers = true // someone is starting: from here on, changes are news
		s.jar = jarOf(list)
		s.mu.Unlock()
		_ = enc.Encode(map[string]any{"cookies": list})
	case "apply":
		logf("apply: set %d, remove %d", len(req.Set), len(req.Gone))
		apply(s.conn, req.Set, req.Gone)
		s.mu.Lock()
		// What we were told isn't news to tell back.
		for _, ck := range req.Set {
			s.jar[ck.key()] = ck
		}
		for _, ck := range req.Gone {
			delete(s.jar, ck.key())
		}
		s.peers = true
		s.mu.Unlock()
		_ = enc.Encode(map[string]any{"ok": true})
	}
}

// ask sends a request to a peer and decodes its answer into out.
func ask(sock string, req any, out any, timeout time.Duration) error {
	c, err := net.DialTimeout("unix", sock, timeout)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	if err := json.NewEncoder(c).Encode(req); err != nil {
		return err
	}
	var r json.RawMessage
	if err := json.NewDecoder(c).Decode(&r); err != nil {
		return err
	}
	if out != nil {
		return json.Unmarshal(r, out)
	}
	return nil
}

// Close sends the last changes to the others, records the profile as the
// one used last, and stops sharing. It is quick: kb gives Chrome two
// seconds to exit.
func (s *Sync) Close() {
	s.once.Do(func() {
		close(s.stop)
		done := make(chan struct{})
		go func() {
			defer close(done)
			if peers := s.livePeers(); len(peers) > 0 {
				s.push(peers)
			}
		}()
		select {
		case <-done:
		case <-time.After(1200 * time.Millisecond):
		}
		s.markUsed()
		logf("close %s", filepath.Base(s.profile))
		if s.ln != nil {
			s.ln.Close()
		}
		_ = os.Remove(s.sock)
	})
}

// cookiesOfProfile opens profile in a Chrome of its own for a moment and
// returns its cookies. It fails if the profile is in use.
func cookiesOfProfile(real, profile string) ([]Cookie, error) {
	toR, toW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	fromR, fromW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(real, "--headless=new", "--remote-debugging-pipe", "--user-data-dir="+profile,
		"--no-first-run", "--no-default-browser-check", "--disable-extensions", "about:blank")
	cmd.ExtraFiles = []*os.File{toR, fromW}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	toR.Close()
	fromW.Close()
	conn := NewConn(toW)
	go func() {
		_ = readMessages(fromR, func(msg []byte) { conn.Deliver(msg) })
		conn.Fail(fmt.Errorf("Chrome exited"))
	}()
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	list, err := getCookies(conn)
	_, _ = conn.Call("Browser.close", nil, 2*time.Second)
	_ = conn.Close()
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		<-exited
	}
	return list, err
}

// Announce asks every Chrome running through a relay to load the
// extension e, and returns how many did. A Chrome started without
// extensions (kb keeps them out) can't load one, and loads it at its next
// start.
func Announce(stateDir string, e Extension) int {
	socks, _ := filepath.Glob(filepath.Join(stateDir, "chrome", "*.sock"))
	n := 0
	for _, sock := range socks {
		var r struct {
			OK bool `json:"ok"`
		}
		if ask(sock, map[string]any{"op": "load", "path": e.Dir}, &r, 25*time.Second) == nil && r.OK {
			n++
		}
	}
	return n
}
