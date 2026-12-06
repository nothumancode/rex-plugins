package browser

import (
	"archive/zip"
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Extensions.
//
// Chrome's own ways to add an extension don't work here: the Web Store
// installs through a prompt in Chrome's window, which headless Chrome
// hasn't got, and Google Chrome ignores --load-extension. What does work
// is DevTools' Extensions.loadUnpacked, on the pipe the relay holds. An
// extension loaded that way lasts until Chrome exits, so the relay loads
// each again whenever Chrome starts; what the extension keeps (a password
// manager's sign-in) stays in the profile from one start to the next.
//
// rex-web keeps the extensions in one directory, one directory each,
// named by the extension's id: those it fetched from the Web Store, and
// links to unpacked extensions on disk.

// Known names for extensions people ask for by name.
var Known = map[string]string{
	"1password": "aeblfdkhhhdcdjpifhhbdiojplfjncoa",
	"bitwarden": "nngceckbapebfimnlniiiahkandclblb",
}

var idPattern = regexp.MustCompile(`^[a-p]{32}$`)

// Extension is one extension in the directory.
type Extension struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Dir     string `json:"dir"`
	Popup   string `json:"popup,omitempty"`   // the page its toolbar button opens
	Options string `json:"options,omitempty"` // its settings page
	Linked  string `json:"linked,omitempty"`  // the unpacked extension it links to
}

// URL is the address of one of the extension's pages.
func (e Extension) URL(page string) string {
	return "chrome-extension://" + e.ID + "/" + strings.TrimPrefix(page, "/")
}

// WebStoreID reads an extension's id from what the user typed: an id, a
// known name, or a Chrome Web Store address.
func WebStoreID(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	if id, ok := Known[strings.ToLower(ref)]; ok {
		return id, true
	}
	if idPattern.MatchString(ref) {
		return ref, true
	}
	if u, err := url.Parse(ref); err == nil && strings.HasSuffix(u.Host, "google.com") {
		for _, part := range strings.Split(u.Path, "/") {
			if idPattern.MatchString(part) {
				return part, true
			}
		}
	}
	return "", false
}

// List returns the extensions in dir, by name.
func List(dir string) []Extension {
	entries, _ := os.ReadDir(dir)
	var all []Extension
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if ext, err := Read(filepath.Join(dir, e.Name())); err == nil {
			all = append(all, ext)
		}
	}
	sort.Slice(all, func(i, j int) bool { return strings.ToLower(all[i].Name) < strings.ToLower(all[j].Name) })
	return all
}

// Find returns the extension in dir that ref names: its id, its name, a
// known name or the start of one of these.
func Find(dir, ref string) (Extension, error) {
	all := List(dir)
	want := strings.ToLower(ref)
	if id, ok := WebStoreID(ref); ok {
		want = id
	}
	var hits []Extension
	for _, e := range all {
		if e.ID == want || strings.EqualFold(e.Name, ref) {
			return e, nil
		}
		if strings.HasPrefix(strings.ToLower(e.Name), want) || strings.HasPrefix(e.ID, want) {
			hits = append(hits, e)
		}
	}
	if len(hits) == 1 {
		return hits[0], nil
	}
	if len(hits) > 1 {
		return Extension{}, fmt.Errorf("%q could be any of %d extensions; give more of the name or the id", ref, len(hits))
	}
	return Extension{}, fmt.Errorf("no extension %q; rex-web ext ls lists them", ref)
}

// Read reads the extension in dir.
func Read(dir string) (Extension, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return Extension{}, err
	}
	b, err := os.ReadFile(filepath.Join(real, "manifest.json"))
	if err != nil {
		return Extension{}, err
	}
	var m struct {
		Name          string `json:"name"`
		Version       string `json:"version"`
		Key           string `json:"key"`
		DefaultLocale string `json:"default_locale"`
		Action        struct {
			Popup string `json:"default_popup"`
		} `json:"action"`
		BrowserAction struct {
			Popup string `json:"default_popup"`
		} `json:"browser_action"`
		OptionsUI struct {
			Page string `json:"page"`
		} `json:"options_ui"`
		OptionsPage string `json:"options_page"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return Extension{}, fmt.Errorf("%s: %v", filepath.Join(real, "manifest.json"), err)
	}
	e := Extension{Name: localized(real, m.DefaultLocale, m.Name), Version: m.Version, Dir: real,
		Popup: m.Action.Popup, Options: m.OptionsUI.Page}
	if e.Popup == "" {
		e.Popup = m.BrowserAction.Popup
	}
	if e.Options == "" {
		e.Options = m.OptionsPage
	}
	if real != filepath.Clean(dir) {
		e.Linked = real
	}
	// Chrome names an extension by its key, or else by where it is.
	if key, err := base64.StdEncoding.DecodeString(m.Key); m.Key != "" && err == nil {
		e.ID = idFor(key)
	} else {
		e.ID = idFor([]byte(real))
	}
	return e, nil
}

// localized resolves a name such as __MSG_appName__ from the extension's
// messages.
func localized(dir, locale, name string) string {
	key, ok := strings.CutPrefix(name, "__MSG_")
	if !ok || !strings.HasSuffix(key, "__") {
		return name
	}
	key = strings.TrimSuffix(key, "__")
	if locale == "" {
		locale = "en"
	}
	b, err := os.ReadFile(filepath.Join(dir, "_locales", locale, "messages.json"))
	if err != nil {
		return name
	}
	var msgs map[string]struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(b, &msgs)
	for k, v := range msgs {
		if strings.EqualFold(k, key) && v.Message != "" {
			return v.Message
		}
	}
	return name
}

// idFor is Chrome's id for an extension: the first half of the SHA-256 of
// its key (or path), in the letters a to p.
func idFor(b []byte) string {
	sum := sha256.Sum256(b)
	var id strings.Builder
	for _, c := range sum[:16] {
		id.WriteByte('a' + c>>4)
		id.WriteByte('a' + c&15)
	}
	return id.String()
}

// Link adds the unpacked extension at src to dir.
func Link(dir, src string) (Extension, error) {
	abs, err := filepath.Abs(src)
	if err != nil {
		return Extension{}, err
	}
	e, err := Read(abs)
	if err != nil {
		return Extension{}, fmt.Errorf("%s isn't an unpacked extension (a folder with a manifest.json): %v", src, err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Extension{}, err
	}
	link := filepath.Join(dir, e.ID)
	_ = os.Remove(link)
	if err := os.Symlink(e.Dir, link); err != nil {
		return Extension{}, err
	}
	return Read(link)
}

// Remove takes an extension out of dir. A linked extension's own folder
// stays where it is.
func Remove(dir string, e Extension) error {
	return os.RemoveAll(filepath.Join(dir, e.ID))
}

// Install fetches the extension id from the Chrome Web Store into dir,
// replacing the copy there. chrome is the browser it will run in, whose
// version the store wants to know.
func Install(dir, id, chrome string) (Extension, error) {
	if !idPattern.MatchString(id) {
		return Extension{}, fmt.Errorf("%q isn't an extension id", id)
	}
	crx, err := download(id, chromeVersion(chrome))
	if err != nil {
		return Extension{}, err
	}
	key, archive, err := verifyCRX(crx, id)
	if err != nil {
		return Extension{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Extension{}, err
	}
	tmp, err := os.MkdirTemp(dir, ".fetch-")
	if err != nil {
		return Extension{}, err
	}
	defer os.RemoveAll(tmp)
	if err := unzip(archive, tmp); err != nil {
		return Extension{}, err
	}
	// The store's checksums are for a packed extension; Chrome won't load
	// an unpacked one that has them.
	_ = os.RemoveAll(filepath.Join(tmp, "_metadata"))
	if err := addKey(filepath.Join(tmp, "manifest.json"), key); err != nil {
		return Extension{}, err
	}
	final := filepath.Join(dir, id)
	old := final + ".old"
	_ = os.RemoveAll(old)
	if _, err := os.Lstat(final); err == nil {
		if err := os.Rename(final, old); err != nil {
			return Extension{}, err
		}
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Rename(old, final)
		return Extension{}, err
	}
	_ = os.RemoveAll(old)
	e, err := Read(final)
	if err == nil && e.ID != id {
		return e, fmt.Errorf("installed as %s, not %s", e.ID, id)
	}
	return e, err
}

func chromeVersion(chrome string) string {
	if chrome != "" {
		if out, err := exec.Command(chrome, "--version").Output(); err == nil {
			if v := regexp.MustCompile(`[0-9]+(\.[0-9]+)+`).Find(out); v != nil {
				return string(v)
			}
		}
	}
	return "158.0.0.0"
}

func download(id, version string) ([]byte, error) {
	u := fmt.Sprintf("https://clients2.google.com/service/update2/crx?response=redirect&prodversion=%s&acceptformat=crx3&x=%s",
		url.QueryEscape(version), url.QueryEscape("id="+id+"&installsource=ondemand&uc"))
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("the Chrome Web Store has no extension %s", id)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the Chrome Web Store answered %s", resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err == nil && len(b) == 0 {
		err = fmt.Errorf("the Chrome Web Store has no extension %s", id)
	}
	return b, err
}

// verifyCRX checks a CRX3 file: its developer's key must be the one the
// id names, and the key's signature must cover the archive. It returns the
// key and the archive, a zip.
func verifyCRX(crx []byte, id string) (key, archive []byte, err error) {
	if len(crx) < 12 || string(crx[:4]) != "Cr24" {
		return nil, nil, errors.New("not a Chrome extension file")
	}
	if v := binary.LittleEndian.Uint32(crx[4:8]); v != 3 {
		return nil, nil, fmt.Errorf("extension file format %d; only 3 is read", v)
	}
	n := int(binary.LittleEndian.Uint32(crx[8:12]))
	if 12+n > len(crx) {
		return nil, nil, errors.New("extension file is cut short")
	}
	header, archive := crx[12:12+n], crx[12+n:]

	type proof struct {
		key, sig []byte
		ecdsa    bool
	}
	var proofs []proof
	var signed []byte
	err = protoFields(header, func(num int, b []byte) {
		switch num {
		case 2, 3:
			var p proof
			p.ecdsa = num == 3
			_ = protoFields(b, func(num int, v []byte) {
				switch num {
				case 1:
					p.key = v
				case 2:
					p.sig = v
				}
			})
			proofs = append(proofs, p)
		case 10000:
			signed = b
		}
	})
	if err != nil {
		return nil, nil, fmt.Errorf("extension file header: %v", err)
	}
	var crxID []byte
	_ = protoFields(signed, func(num int, v []byte) {
		if num == 1 {
			crxID = v
		}
	})
	if len(crxID) != 16 {
		return nil, nil, errors.New("extension file names no id")
	}
	msg := []byte("CRX3 SignedData\x00")
	msg = binary.LittleEndian.AppendUint32(msg, uint32(len(signed)))
	msg = append(msg, signed...)
	msg = append(msg, archive...)
	digest := sha256.Sum256(msg)
	for _, p := range proofs {
		sum := sha256.Sum256(p.key)
		if !bytes.Equal(sum[:16], crxID) {
			continue // another party's proof, such as the store's own
		}
		if got := idFor(p.key); got != id {
			return nil, nil, fmt.Errorf("the store sent extension %s for %s", got, id)
		}
		pub, err := x509.ParsePKIXPublicKey(p.key)
		if err != nil {
			return nil, nil, err
		}
		switch k := pub.(type) {
		case *rsa.PublicKey:
			err = rsa.VerifyPKCS1v15(k, crypto.SHA256, digest[:], p.sig)
		case *ecdsa.PublicKey:
			if !ecdsa.VerifyASN1(k, digest[:], p.sig) {
				err = errors.New("bad signature")
			}
		default:
			err = fmt.Errorf("unknown key type %T", pub)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("extension %s: its signature doesn't match: %v", id, err)
		}
		return p.key, archive, nil
	}
	return nil, nil, fmt.Errorf("extension file for %s carries no signature by its developer", id)
}

// protoFields calls fn with each length-delimited field of a protobuf
// message; it skips the others.
func protoFields(b []byte, fn func(num int, v []byte)) error {
	for len(b) > 0 {
		tag, n := binary.Uvarint(b)
		if n <= 0 {
			return errors.New("bad tag")
		}
		b = b[n:]
		switch tag & 7 {
		case 0:
			_, n := binary.Uvarint(b)
			if n <= 0 {
				return errors.New("bad varint")
			}
			b = b[n:]
		case 1:
			if len(b) < 8 {
				return errors.New("short field")
			}
			b = b[8:]
		case 5:
			if len(b) < 4 {
				return errors.New("short field")
			}
			b = b[4:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || uint64(len(b)-n) < l {
				return errors.New("bad length")
			}
			fn(int(tag>>3), b[n:n+int(l)])
			b = b[n+int(l):]
		default:
			return fmt.Errorf("wire type %d", tag&7)
		}
	}
	return nil
}

// unzip writes the archive's files under dir, refusing any that would
// land outside it.
func unzip(archive []byte, dir string) error {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		path := filepath.Join(dir, name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("extension archive has a file outside it: %s", f.Name)
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			continue
		}
		if !f.Mode().IsRegular() && f.Mode().Type() != 0 {
			continue // links and the like: an extension has no use for them
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			r.Close()
			return err
		}
		_, err = io.Copy(w, io.LimitReader(r, 1<<30))
		r.Close()
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// addKey writes the developer's key into the manifest, so that Chrome
// gives the unpacked extension the id it has in the store, which the
// extension's own services expect.
func addKey(manifest string, key []byte) error {
	b, err := os.ReadFile(manifest)
	if err != nil {
		return fmt.Errorf("the extension has no manifest: %v", err)
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("manifest: %v", err)
	}
	k, _ := json.Marshal(base64.StdEncoding.EncodeToString(key))
	m["key"] = k
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return err
	}
	return os.WriteFile(manifest, out.Bytes(), 0o644)
}

// Load loads the extensions in dir into the Chrome on conn, whose profile
// is profile.
//
// Chrome installs an extension loaded this way afresh at each start, and
// some open a page when installed (1Password its welcome and sign-in): the
// first time in a profile, the page is left for the user; at later starts
// it is closed before kb shows it, and rex-web ext open --setup opens it.
// Load waits up to waitFor for such pages, and only for extensions that
// opened one at the last start in the profile: 1Password stops once its page
// has been seen, and waiting then would only slow every start. It watches for
// more for watchFor, since 1Password opens its page again a few seconds after
// the first is closed.
func Load(conn *Conn, dir, profile string) {
	exts := List(dir)
	if len(exts) == 0 {
		return
	}
	marks := readMarks(filepath.Join(profile, marksFile))
	before, err := pages(conn)
	if err != nil {
		before = map[string]page{}
	}
	for _, e := range exts {
		_, err := conn.Call("Extensions.loadUnpacked", map[string]any{"path": e.Dir}, 20*time.Second)
		logf("load %s %s: %v", e.Name, e.Version, err)
	}
	quiet := map[string]bool{}
	for _, id := range marks[quietKey] {
		quiet[id] = true
	}
	var wait []string
	for _, e := range exts {
		if len(marks[e.ID]) > 0 && !quiet[e.ID] {
			wait = append(wait, e.ID)
		}
	}
	start, hold, watch := time.Now(), waitFor, watchFor
	w := &pageWatch{conn: conn, before: before, marks: marks, opened: map[string]string{}, profile: profile, dir: dir, start: start}
	for len(wait) > 0 && time.Since(start) < hold && !w.allOpened(wait) {
		w.check()
		time.Sleep(100 * time.Millisecond)
	}
	go func() {
		for time.Since(start) < watch {
			w.check()
			time.Sleep(250 * time.Millisecond)
		}
		w.settle(exts)
	}()
}

const marksFile = "rex-web-extensions.json"

// quietKey, in the marks, lists the extensions that opened no page at the
// last start in the profile, though they opened one before. (Not an
// extension id: those are 32 letters a to p.)
const quietKey = "quiet"

// waitFor is how long Load holds kb back for an extension's page, so that kb
// doesn't show it before it is closed.
var waitFor = 3 * time.Second

// watchFor is how long after loading the extensions Load watches for the
// pages they open. 1Password, its first page closed, opened it again 4.4 s
// later under kb.
var watchFor = 15 * time.Second

// pageWatch notes pages extensions open as they install, and closes those
// of extensions that opened them before in the profile.
//
// An extension's own page (chrome.tabs.create) is a new target that starts
// at the extension's address and has no opener. Pages the user asked for
// aren't: rex-web opens a window from the page shown (window.open, which
// gives it an opener) and then loads the address in it, and a new web view
// loads it in Chrome's first page, which is there before Load starts.
type pageWatch struct {
	conn         *Conn
	before       map[string]page
	marks        map[string][]string
	profile, dir string
	mu           sync.Mutex
	opened       map[string]string // extension id: the page it opened
	start        time.Time
}

func (w *pageWatch) check() {
	now, err := pages(w.conn)
	if err != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for target, p := range now {
		if _, ok := w.before[target]; ok {
			continue
		}
		w.before[target] = p
		id, ok := extensionOf(p.URL)
		if !ok {
			continue
		}
		at := time.Since(w.start).Round(10 * time.Millisecond)
		if p.Opener != "" {
			logf("left %s at %s: a page opened it", p.URL, at)
			continue
		}
		w.opened[id] = p.URL
		if len(w.marks[id]) > 0 {
			_, err := w.conn.Call("Target.closeTarget", map[string]any{"targetId": target}, 5*time.Second)
			logf("closed %s at %s, opened again by %s: %v", p.URL, at, id, err)
		} else {
			w.marks[id] = []string{p.URL}
			logf("left %s at %s, opened by %s for the first time in this profile", p.URL, at, id)
		}
		w.record()
	}
}

func (w *pageWatch) allOpened(ids []string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, id := range ids {
		if _, ok := w.opened[id]; !ok {
			return false
		}
	}
	return true
}

// settle notes which extensions opened no page this start, though they
// had in the profile before, so the next start doesn't wait for them.
func (w *pageWatch) settle(exts []Extension) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var quiet []string
	for _, e := range exts {
		if _, opened := w.opened[e.ID]; !opened && len(w.marks[e.ID]) > 0 {
			quiet = append(quiet, e.ID)
		}
	}
	sort.Strings(quiet)
	if strings.Join(quiet, " ") == strings.Join(w.marks[quietKey], " ") {
		return
	}
	if len(quiet) == 0 {
		delete(w.marks, quietKey)
	} else {
		w.marks[quietKey] = quiet
	}
	logf("extensions that opened no page this start: %v", quiet)
	w.record()
}

// record notes, in the profile and for rex-web ext open --setup, the
// pages the extensions opened. The caller holds w.mu.
func (w *pageWatch) record() {
	if w.profile != "" {
		writeJSON(filepath.Join(w.profile, marksFile), w.marks)
	}
	setup := readSetup(w.dir)
	for id, u := range w.opened {
		setup[id] = u
	}
	writeJSON(filepath.Join(w.dir, ".setup.json"), setup)
}

// SetupPage is the page the extension id opened when installed, if any.
func SetupPage(dir, id string) string { return readSetup(dir)[id] }

func readSetup(dir string) map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(dir, ".setup.json")); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func readMarks(path string) map[string][]string {
	m := map[string][]string{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func writeJSON(path string, v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return
	}
	tmp := fmt.Sprintf("%s.%d", path, os.Getpid())
	if os.WriteFile(tmp, append(b, '\n'), 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

// page is one of Chrome's pages: its address, and the page that opened it.
type page struct{ URL, Opener string }

// pages returns Chrome's pages by target id.
func pages(conn *Conn) (map[string]page, error) {
	raw, err := call(conn, "Target.getTargets", nil)
	if err != nil {
		return nil, err
	}
	var r struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			URL      string `json:"url"`
			OpenerID string `json:"openerId"`
		} `json:"targetInfos"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	m := map[string]page{}
	for _, t := range r.TargetInfos {
		if t.Type == "page" {
			m[t.TargetID] = page{t.URL, t.OpenerID}
		}
	}
	return m, nil
}

// extensionOf returns the extension a page belongs to.
func extensionOf(u string) (string, bool) {
	rest, ok := strings.CutPrefix(u, "chrome-extension://")
	if !ok {
		return "", false
	}
	id, _, _ := strings.Cut(rest, "/")
	return id, idPattern.MatchString(id)
}
