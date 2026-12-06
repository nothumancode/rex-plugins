package host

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
)

// ReleasesPage is where the releases are: t-rex-v<version> with t-rex for
// each kind of machine, rex-dictate-v<version> with rex-dictate and the
// t-rex it installs, each with a SHA256SUMS of its files. The release
// workflows (.github/workflows/t-rex.yml, dictation.yml) publish them.
const ReleasesPage = "https://github.com/nothumancode/rex-plugins/releases"

// ErrNotReleased means the release, or the file asked for, isn't there.
var ErrNotReleased = errors.New("not released")

// Releases is the URL the release tags are under. REX_PLUGINS_RELEASES
// overrides it, for a mirror or a test.
func Releases() string {
	if v := os.Getenv("REX_PLUGINS_RELEASES"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return ReleasesPage + "/download"
}

var client = &http.Client{Timeout: 10 * time.Minute}

func get(url string, w io.Writer) error {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "rex-plugins-installer")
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

// Fetch downloads the file name of the release tag into dir, checks it
// against the release's SHA256SUMS, and returns its path.
func Fetch(tag, name, dir string) (string, error) {
	var sums strings.Builder
	if err := get(Releases()+"/"+tag+"/SHA256SUMS", &sums); errors.Is(err, ErrNotReleased) {
		return "", fmt.Errorf("%s isn't released (%s): %w", tag, ReleasesPage, err)
	} else if err != nil {
		return "", fmt.Errorf("can't reach the releases: %v", err)
	}
	want, ok := parseSums(sums.String())[name]
	if !ok {
		return "", fmt.Errorf("the release %s has no %s: %w", tag, name, ErrNotReleased)
	}
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	err = get(Releases()+"/"+tag+"/"+name, io.MultiWriter(f, h))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
		return "", fmt.Errorf("downloading %s: %w", name, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(path)
		return "", fmt.Errorf("%s from %s doesn't match its checksum (got %s, want %s)", name, tag, got, want)
	}
	return path, nil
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
