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
	"os"
	"path/filepath"
	"strings"
	"testing"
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
