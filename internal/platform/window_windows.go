package platform

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Window helpers for a window of the app's own (the mini timer), by its
// HWND: kept above other windows, dragged by its body, and placed where
// it was left.

var (
	procSetWindowPos   = user32.NewProc("SetWindowPos")
	procReleaseCapture = user32.NewProc("ReleaseCapture")
	procSendMessageW   = user32.NewProc("SendMessageW")
	procGetWindowLongW = user32.NewProc("GetWindowLongW")
	procSetWindowLongW = user32.NewProc("SetWindowLongW")
	procSetLayeredWA   = user32.NewProc("SetLayeredWindowAttributes")
	procGetCursorPos   = user32.NewProc("GetCursorPos")
)

const (
	hwndTopmost     = ^uintptr(0) // HWND_TOPMOST (-1)
	hwndNotTopmost  = ^uintptr(1) // HWND_NOTOPMOST (-2)
	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	wmNCLButtonDown = 0x00A1
	htCaption       = 2
)

// KeepOnTop keeps the window hwnd above other windows (on), or lets them
// cover it again.
func KeepOnTop(hwnd uintptr, on bool) {
	after := hwndNotTopmost
	if on {
		after = hwndTopmost
	}
	procSetWindowPos.Call(hwnd, after, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

// DragWindow lets the mouse, pressed on the window hwnd, move it as if it
// had been pressed on a title bar: Windows moves it until the button is
// let go. Called as the button goes down.
func DragWindow(hwnd uintptr) {
	procReleaseCapture.Call()
	procSendMessageW.Call(hwnd, wmNCLButtonDown, htCaption, 0)
}

// WindowPos is where the window hwnd is on the screen, in pixels.
func WindowPos(hwnd uintptr) (x, y int, ok bool) {
	var r windows.Rect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return 0, 0, false
	}
	return int(r.Left), int(r.Top), true
}

const (
	gwlExStyle  = ^uintptr(19) // GWL_EXSTYLE (-20)
	wsExLayered = 0x00080000
	lwaAlpha    = 0x2
)

// SetOpacity makes the whole window hwnd see-through: alpha 255 is
// opaque, 0 invisible. The window becomes a layered window for it. Call it
// on the window's own thread (the UI thread).
func SetOpacity(hwnd uintptr, alpha uint8) error {
	ex, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
	if ex&wsExLayered == 0 {
		procSetWindowLongW.Call(hwnd, gwlExStyle, ex|wsExLayered)
	}
	if ok, _, err := procSetLayeredWA.Call(hwnd, 0, uintptr(alpha), lwaAlpha); ok == 0 {
		return fmt.Errorf("SetLayeredWindowAttributes: %w", err)
	}
	return nil
}

// CursorOver reports whether the mouse pointer is over the window hwnd.
func CursorOver(hwnd uintptr) bool {
	var p struct{ X, Y int32 }
	if ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		return false
	}
	var r windows.Rect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return false
	}
	return p.X >= r.Left && p.X < r.Right && p.Y >= r.Top && p.Y < r.Bottom
}

// MoveWindow puts the window hwnd at x, y on the screen, in pixels.
func MoveWindow(hwnd uintptr, x, y int) {
	procSetWindowPos.Call(hwnd, 0, uintptr(int32(x)), uintptr(int32(y)), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
}
