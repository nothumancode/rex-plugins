// Package release fetches rex-web's release files: rex-web and kb for each
// kind of machine, built by the release workflow on GitHub
// (.github/workflows/rex-web.yml), so installing needs neither Go nor Rust.
//
// A release is tagged rex-web-v<version> and holds:
//
//	rex-web-<OS>-<arch>   rex-web, OS and arch as uname -s and uname -m say
//	kb-<OS>-<arch>        kb with rex-web's patches (static on Linux)
//	kb.stamp              the source those kb are built from (see kbStamp)
//	SHA256SUMS            the checksums of all of them
package release

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rex-plugins/web/internal/config"
)

// Repo is the GitHub repository rex-web is released from.
const Repo = "nothumancode/rex-plugins"

// Page is where people find the releases.
const Page = "https://github.com/" + Repo + "/releases"

// ErrNotReleased means the release, or the file asked for, isn't there.
var ErrNotReleased = errors.New("not released")

// Base is the URL the release tags are under. REX_WEB_RELEASES overrides it,
// for a mirror or a test.
func Base() string {
	if v := os.Getenv("REX_WEB_RELEASES"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return Page + "/download"
}

// Tag is the release tag of a version.
func Tag(version string) string { return "rex-web-v" + version }

// Platform names a kind of machine as uname -s and uname -m do, as the
// release's file names do: Darwin-arm64, Darwin-x86_64, Linux-x86_64,
// Linux-aarch64. ok is false for one rex-web isn't released for.
func Platform(unameS, unameM string) (name string, ok bool) {
	arch := map[string]string{"x86_64": "x86_64", "amd64": "x86_64", "aarch64": "aarch64", "arm64": "aarch64"}[unameM]
	switch {
	case arch == "":
		return "", false
	case unameS == "Darwin":
		if arch == "aarch64" {
			arch = "arm64"
		}
		return "Darwin-" + arch, true
	case unameS == "Linux":
		return "Linux-" + arch, true
	}
	return "", false
}

// GoPlatform is Platform for Go's GOOS and GOARCH.
func GoPlatform(goos, goarch string) (string, bool) {
	s := map[string]string{"darwin": "Darwin", "linux": "Linux"}[goos]
	return Platform(s, goarch)
}

var client = &http.Client{Timeout: 10 * time.Minute}

// get downloads url into w.
func get(url string, w io.Writer, userAgent string) error {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotReleased
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	_, err = io.Copy(w, resp.Body)
	return err
}

// Release is one release, whose files are kept in the cache once
// downloaded.
type Release struct {
	Version string
	dir     string
	sums    map[string]string
	agent   string
}

// Open reads the checksums of the release of version. agent is the
// User-Agent to send, such as "rex-web/0.2.0".
func Open(version, agent string) (*Release, error) {
	r := &Release{Version: version, agent: agent, dir: filepath.Join(config.CacheDir(), "releases", Tag(version))}
	var b strings.Builder
	err := get(Base()+"/"+Tag(version)+"/SHA256SUMS", &b, agent)
	if errors.Is(err, ErrNotReleased) {
		return nil, fmt.Errorf("rex-web %s isn't released (%s): %w", version, Page, ErrNotReleased)
	}
	if err != nil {
		// Offline: the checksums kept from before still check the files kept.
		old, rerr := os.ReadFile(filepath.Join(r.dir, "SHA256SUMS"))
		if rerr != nil {
			return nil, fmt.Errorf("can't reach rex-web's releases: %v", err)
		}
		b.Reset()
		b.Write(old)
	} else if err := os.MkdirAll(r.dir, 0o755); err == nil {
		_ = os.WriteFile(filepath.Join(r.dir, "SHA256SUMS"), []byte(b.String()), 0o644)
	}
	r.sums = parseSums(b.String())
	if len(r.sums) == 0 {
		return nil, fmt.Errorf("rex-web %s's SHA256SUMS lists no files", version)
	}
	return r, nil
}

func parseSums(s string) map[string]string {
	m := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && len(f[0]) == 64 {
			m[strings.TrimPrefix(f[1], "*")] = f[0]
		}
	}
	return m
}

// Has reports whether the release has the file name.
func (r *Release) Has(name string) bool { _, ok := r.sums[name]; return ok }

// Fetch returns the path of the release's file name in the cache,
// downloading it if the cache lacks it, and checks it against SHA256SUMS.
func (r *Release) Fetch(name string) (string, error) {
	want, ok := r.sums[name]
	if !ok {
		return "", fmt.Errorf("rex-web %s's release has no %s: %w", r.Version, name, ErrNotReleased)
	}
	path := filepath.Join(r.dir, name)
	if sum, err := fileSum(path); err == nil && sum == want {
		return path, nil
	}
	if err := os.MkdirAll(r.dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(r.dir, name+".*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	err = get(Base()+"/"+Tag(r.Version)+"/"+name, io.MultiWriter(tmp, h), r.agent)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("downloading %s: %w", name, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return "", fmt.Errorf("%s from rex-web %s's release doesn't match its checksum (got %s, want %s)", name, r.Version, got, want)
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return path, nil
}

// Text returns a small file of the release, such as kb.stamp.
func (r *Release) Text(name string) (string, error) {
	p, err := r.Fetch(name)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(p)
	return strings.TrimSpace(string(b)), err
}

func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
