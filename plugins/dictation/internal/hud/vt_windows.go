//go:build windows

package hud

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableVT makes the console interpret the escape sequences the recorder
// draws with. Rex's terminals on Windows do already; a console may not.
func enableVT() {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) == nil {
		_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING|windows.DISABLE_NEWLINE_AUTO_RETURN)
	}
}
