// Package clipboard puts text on the clipboard of whoever is using Rex.
package clipboard

import (
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"rex-plugins/t-rex/sys"
)

// Copy puts text on the clipboard. With a terminal, it asks the terminal to
// (OSC 52), which reaches the clipboard of the device Rex is shown on, even
// when this process runs on another machine. It also uses this machine's
// clipboard tool, when there is one.
func Copy(text string, terminal io.Writer) error {
	if text == "" {
		return nil
	}
	if terminal != nil {
		fmt.Fprintf(terminal, "\x1b]52;c;%s\x07", base64.StdEncoding.EncodeToString([]byte(text)))
	}
	argv := tool()
	if argv == nil {
		if terminal != nil {
			return nil
		}
		return fmt.Errorf("no clipboard on this machine")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = sys.Env()
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// tool is the command that sets this machine's clipboard from its input.
func tool() []string {
	switch runtime.GOOS {
	case "darwin":
		return []string{"/usr/bin/pbcopy"}
	case "windows":
		return []string{"powershell", "-NoProfile", "-NonInteractive", "-Command",
			"[Console]::InputEncoding = [Text.Encoding]::UTF8; Set-Clipboard -Value ([Console]::In.ReadToEnd())"}
	}
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if p := sys.LookPath("wl-copy"); p != "" {
			return []string{p}
		}
	}
	if os.Getenv("DISPLAY") != "" {
		if p := sys.LookPath("xclip"); p != "" {
			return []string{p, "-selection", "clipboard"}
		}
		if p := sys.LookPath("xsel"); p != "" {
			return []string{p, "--clipboard", "--input"}
		}
	}
	return nil
}
