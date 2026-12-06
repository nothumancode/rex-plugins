package install

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// piTag marks the extension as t-rex's, so setup replaces only its own file.
const piTag = "// t-rex for pi:"

// PiDir is pi's config folder: $PI_CODING_AGENT_DIR, or ~/.pi/agent.
func PiDir() string {
	if d := os.Getenv("PI_CODING_AGENT_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".pi", "agent")
}

// PiExtension is where setup puts the pi extension.
func PiExtension() string { return filepath.Join(PiDir(), "extensions", "t-rex.ts") }

// HasPi reports whether pi is installed: on PATH, or its folder exists.
func HasPi() bool {
	if _, err := exec.LookPath("pi"); err == nil {
		return true
	}
	_, err := os.Stat(PiDir())
	return err == nil
}

// RenderPi is the extension with the path of the t-rex binary filled in.
func RenderPi(src, bin string) string { return strings.ReplaceAll(src, "{{T_REX_BIN}}", bin) }

// Pi writes the pi extension, which is t-rex's hook in pi's editor and
// adds its own keys there. A file of the same name that isn't t-rex's is
// left alone.
func Pi(src, bin string, log Log) error {
	path := PiExtension()
	text := []byte(RenderPi(src, bin))
	old, err := os.ReadFile(path)
	switch {
	case err == nil && bytes.Equal(old, text):
		log("ok", "pi extension: %s, up to date", HomeRel(path))
		return nil
	case err == nil && !bytes.HasPrefix(old, []byte(piTag)):
		log("note", "%s isn't t-rex's: left it alone, so pi has no t-rex keys", HomeRel(path))
		return nil
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, text, 0o644); err != nil {
		return err
	}
	log("ok", "pi extension: %s (start pi again, or /reload, to load it)", HomeRel(path))
	return nil
}

// PiLoaded reports whether the pi extension is there, and whether it runs bin.
func PiLoaded(bin string) (installed, current bool) {
	data, err := os.ReadFile(PiExtension())
	if err != nil || !bytes.HasPrefix(data, []byte(piTag)) {
		return false, false
	}
	return true, bin == "" || bytes.Contains(data, []byte("String.raw`"+bin+"`"))
}
