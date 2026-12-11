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

// ShowInfo shows a message box with the information icon.
func ShowInfo(title, text string) {
	t, err := windows.UTF16PtrFromString(strings.ReplaceAll(title, "\x00", ""))
	if err != nil {
		return
	}
	m, err := windows.UTF16PtrFromString(strings.ReplaceAll(text, "\x00", ""))
	if err != nil {
		return
	}
	windows.MessageBox(0, m, t, windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_SETFOREGROUND)
}

const idYes = 6 // IDYES: MessageBox's answer for Yes

// AskYesNo asks a question in a message box, No by default, and reports
// whether Yes was chosen.
func AskYesNo(title, text string) bool {
	t, err := windows.UTF16PtrFromString(strings.ReplaceAll(title, "\x00", ""))
	if err != nil {
		return false
	}
	m, err := windows.UTF16PtrFromString(strings.ReplaceAll(text, "\x00", ""))
	if err != nil {
		return false
	}
	r, _ := windows.MessageBox(0, m, t, windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2|windows.MB_SETFOREGROUND)
	return r == idYes
}
