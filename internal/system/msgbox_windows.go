//go:build windows

package system

import (
	"strings"

	"golang.org/x/sys/windows"
)

// ShowError shows a message box. The app is built without a console, so
// this is the only way to say why it didn't start.
func ShowError(title, text string) {
	t, err := windows.UTF16PtrFromString(strings.ReplaceAll(title, "\x00", ""))
	if err != nil {
		return
	}
	m, err := windows.UTF16PtrFromString(strings.ReplaceAll(text, "\x00", ""))
	if err != nil {
		return
	}
	windows.MessageBox(0, m, t, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}
