package browser

import (
	"archive/zip"
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func protoBytes(num int, v []byte) []byte {
	b := binary.AppendUvarint(nil, uint64(num<<3|2))
	b = binary.AppendUvarint(b, uint64(len(v)))
	return append(b, v...)
}

func zipOf(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// crx3 packs archive as the store does, signed with key.
func crx3(t *testing.T, key *rsa.PrivateKey, archive []byte) (crx []byte, id string) {
	pub, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	sum := sha256.Sum256(pub)
	signed := protoBytes(1, sum[:16])
	msg := []byte("CRX3 SignedData\x00")
	msg = binary.LittleEndian.AppendUint32(msg, uint32(len(signed)))
	msg = append(append(msg, signed...), archive...)
	digest := sha256.Sum256(msg)
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	header := protoBytes(2, append(protoBytes(1, pub), protoBytes(2, sig)...))
	header = append(header, protoBytes(10000, signed)...)
	crx = []byte("Cr24")
	crx = binary.LittleEndian.AppendUint32(crx, 3)
	crx = binary.LittleEndian.AppendUint32(crx, uint32(len(header)))
	crx = append(append(crx, header...), archive...)
	return crx, idFor(pub)
}

func TestVerifyCRX(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	archive := zipOf(t, map[string]string{"manifest.json": `{"name":"x","version":"1"}`})
	crx, id := crx3(t, key, archive)
	pub, got, err := verifyCRX(crx, id)
	if err != nil || !bytes.Equal(got, archive) || len(pub) == 0 {
		t.Fatalf("a good file: %v", err)
	}
	if _, _, err := verifyCRX(crx, strings.Repeat("a", 32)); err == nil {
		t.Error("a file for another id passed")
	}
	bad := bytes.Clone(crx)
	bad[len(bad)-30] ^= 1
	if _, _, err := verifyCRX(bad, id); err == nil || !strings.Contains(err.Error(), "signature") {
		t.Errorf("a changed archive passed: %v", err)
	}
	if _, _, err := verifyCRX([]byte("PK\x03\x04 a zip"), id); err == nil {
		t.Error("a zip passed as an extension file")
	}
}

func TestUnzipStaysInside(t *testing.T) {
	dir := t.TempDir()
	if err := unzip(zipOf(t, map[string]string{"../evil.js": "x"}), dir); err == nil {
		t.Error("a file outside was written")
	}
	if err := unzip(zipOf(t, map[string]string{"a/b.js": "x"}), dir); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a", "b.js")); err != nil {
		t.Error(err)
	}
}

func TestReadIDsAndNames(t *testing.T) {
	dir := t.TempDir()
	key := []byte("not a real key, but Chrome only hashes it")
	m := map[string]any{"name": "__MSG_extName__", "version": "8.1", "default_locale": "en",
		"action": map[string]any{"default_popup": "popup/index.html"}}
	b, _ := json.Marshal(m)
	_ = os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "_locales", "en"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "_locales", "en", "messages.json"), []byte(`{"extName":{"message":"Vault"}}`), 0o644)
	if err := addKey(filepath.Join(dir, "manifest.json"), key); err != nil {
		t.Fatal(err)
	}
	e, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != idFor(key) || e.Name != "Vault" || e.Popup != "popup/index.html" || e.Version != "8.1" {
		t.Errorf("%+v", e)
	}
	b, _ = os.ReadFile(filepath.Join(dir, "manifest.json"))
	if !bytes.Contains(b, []byte(base64.StdEncoding.EncodeToString(key))) {
		t.Error("the key isn't in the manifest")
	}
	if e.URL(e.Popup) != "chrome-extension://"+e.ID+"/popup/index.html" {
		t.Error(e.URL(e.Popup))
	}
}

func TestWebStoreID(t *testing.T) {
	op := "aeblfdkhhhdcdjpifhhbdiojplfjncoa"
	for _, ref := range []string{"1password", "1Password", op,
		"https://chromewebstore.google.com/detail/1password-password-manager/" + op + "?hl=en"} {
		if id, ok := WebStoreID(ref); !ok || id != op {
			t.Errorf("%s: %s %v", ref, id, ok)
		}
	}
	for _, ref := range []string{"lastpass", "https://example.com/" + op, "./my-extension"} {
		if _, ok := WebStoreID(ref); ok {
			t.Errorf("%s isn't a store extension", ref)
		}
	}
}

func TestExtensionOf(t *testing.T) {
	op := "aeblfdkhhhdcdjpifhhbdiojplfjncoa"
	if id, ok := extensionOf("chrome-extension://" + op + "/app/app.html#/page/welcome"); !ok || id != op {
		t.Error(id, ok)
	}
	if _, ok := extensionOf("https://1password.com/"); ok {
		t.Error("a web page isn't an extension's")
	}
}

// fakeTabs is a Chrome with pages, for pageWatch.
type fakeTabs struct {
	mu     sync.Mutex
	pages  map[string]page
	closed []string
	conn   *Conn
}

func newTabs(pages map[string]page) *fakeTabs {
	r, w := io.Pipe()
	f := &fakeTabs{pages: pages}
	f.conn = NewConn(w)
	go readMessages(r, func(msg []byte) {
		var m struct {
			ID     uint64
			Method string
			Params struct{ TargetID string }
		}
		_ = json.Unmarshal(bytes.TrimRight(msg, "\x00"), &m)
		result := map[string]any{}
		f.mu.Lock()
		switch m.Method {
		case "Target.getTargets":
			infos := []map[string]any{{"targetId": "worker", "type": "service_worker", "url": "chrome-extension://" + strings.Repeat("a", 32) + "/bg.js"}}
			for id, p := range f.pages {
				info := map[string]any{"targetId": id, "type": "page", "url": p.URL}
				if p.Opener != "" {
					info["openerId"] = p.Opener
				}
				infos = append(infos, info)
			}
			result["targetInfos"] = infos
		case "Target.closeTarget":
			delete(f.pages, m.Params.TargetID)
			f.closed = append(f.closed, m.Params.TargetID)
		}
		f.mu.Unlock()
		b, _ := json.Marshal(map[string]any{"id": m.ID, "result": result})
		f.conn.Deliver(b)
	})
	return f
}

func (f *fakeTabs) open(id string, p page) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pages[id] = p
}

func (f *fakeTabs) closedSoFar() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.closed...)
}

func TestPageWatch(t *testing.T) {
	ext := strings.Repeat("a", 32)
	welcome := "chrome-extension://" + ext + "/app/app.html#/page/welcome"
	watch := func(f *fakeTabs, marks map[string][]string) *pageWatch {
		before, err := pages(f.conn)
		if err != nil {
			t.Fatal(err)
		}
		return &pageWatch{conn: f.conn, before: before, marks: marks, opened: map[string]string{},
			profile: t.TempDir(), dir: t.TempDir(), start: time.Now()}
	}

	// A profile the extension opened its page in before: each copy it
	// opens is closed, however many; the user's are left.
	f := newTabs(map[string]page{"kb": {URL: "about:blank"}})
	w := watch(f, map[string][]string{ext: {welcome}})
	f.open("ext1", page{URL: welcome})
	w.check()
	f.open("ext2", page{URL: welcome}) // opened again once the first closed
	f.open("asked", page{URL: welcome, Opener: "kb"})
	w.check()
	if got := strings.Join(f.closedSoFar(), " "); got != "ext1 ext2" {
		t.Errorf("marked profile: closed %q, want %q", got, "ext1 ext2")
	}
	// kb's first page, there before the watch, can go to the page too.
	f.open("kb", page{URL: welcome})
	w.check()
	if got := len(f.closedSoFar()); got != 2 {
		t.Errorf("closed kb's own page")
	}

	// A new profile: the first copy is left and noted, a second closed.
	f = newTabs(map[string]page{"kb": {URL: "about:blank"}})
	w = watch(f, map[string][]string{})
	f.open("ext1", page{URL: welcome})
	w.check()
	f.open("ext2", page{URL: welcome})
	w.check()
	if got := strings.Join(f.closedSoFar(), " "); got != "ext2" {
		t.Errorf("new profile: closed %q, want %q", got, "ext2")
	}
	if marks := readMarks(filepath.Join(w.profile, marksFile)); len(marks[ext]) != 1 {
		t.Errorf("new profile: marks %v, want the page noted", marks)
	}
	if SetupPage(w.dir, ext) != welcome {
		t.Errorf("setup page %q, want %q", SetupPage(w.dir, ext), welcome)
	}
}

// TestLoadWaitsOnlyForPagesThatCame: Load holds kb back for an extension's
// page only if the extension opened one at the last start in the profile.
func TestLoadWaitsOnlyForPagesThatCame(t *testing.T) {
	defer func(w, f time.Duration) { waitFor, watchFor = w, f }(waitFor, watchFor)
	waitFor, watchFor = 600*time.Millisecond, 900*time.Millisecond
	dir, profile := t.TempDir(), t.TempDir()
	extDir := filepath.Join(dir, "vault")
	_ = os.MkdirAll(extDir, 0o755)
	_ = os.WriteFile(filepath.Join(extDir, "manifest.json"), []byte(`{"name":"Vault","version":"1"}`), 0o644)
	if err := addKey(filepath.Join(extDir, "manifest.json"), []byte("vault key")); err != nil {
		t.Fatal(err)
	}
	id := idFor([]byte("vault key"))
	welcome := "chrome-extension://" + id + "/welcome.html"
	writeJSON(filepath.Join(profile, marksFile), map[string][]string{id: {welcome}})
	quiet := func() []string { return readMarks(filepath.Join(profile, marksFile))[quietKey] }
	load := func(f *fakeTabs) time.Duration {
		start := time.Now()
		Load(f.conn, dir, profile)
		took := time.Since(start)
		time.Sleep(watchFor + 300*time.Millisecond) // the watch ends
		return took
	}

	// It opened its page before, and now opens none: Load waits the
	// whole time, once, and notes it.
	if took := load(newTabs(map[string]page{"kb": {URL: "about:blank"}})); took < waitFor {
		t.Errorf("waited %s, want %s", took, waitFor)
	}
	if q := quiet(); len(q) != 1 || q[0] != id {
		t.Fatalf("quiet %v, want [%s]", q, id)
	}
	// So the next start doesn't wait.
	if took := load(newTabs(map[string]page{"kb": {URL: "about:blank"}})); took > waitFor/2 {
		t.Errorf("waited %s for an extension that opened no page last time", took)
	}
	// If it opens one again, the page is still closed, and the next
	// start waits for it again.
	f := newTabs(map[string]page{"kb": {URL: "about:blank"}})
	go func() { time.Sleep(200 * time.Millisecond); f.open("ext", page{URL: welcome}) }()
	load(f)
	if got := f.closedSoFar(); len(got) != 1 || got[0] != "ext" {
		t.Errorf("closed %v, want [ext]", got)
	}
	if q := quiet(); len(q) != 0 {
		t.Errorf("quiet %v after the page came, want none", q)
	}
	if marks := readMarks(filepath.Join(profile, marksFile)); len(marks[id]) != 1 {
		t.Errorf("marks %v lost the page", marks)
	}
}
