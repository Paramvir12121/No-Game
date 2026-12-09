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
	procSetWindowPos    = user32.NewProc("SetWindowPos")
	procReleaseCapture  = user32.NewProc("ReleaseCapture")
	procSendMessageW    = user32.NewProc("SendMessageW")
	procGetWindowLongW  = user32.NewProc("GetWindowLongW")
	procSetWindowLongW  = user32.NewProc("SetWindowLongW")
	procSetLayeredWA    = user32.NewProc("SetLayeredWindowAttributes")
	procGetCursorPos    = user32.NewProc("GetCursorPos")
	procWindowFromPoint = user32.NewProc("WindowFromPoint")
	procGetAncestor     = user32.NewProc("GetAncestor")
	procShowWindow      = user32.NewProc("ShowWindow")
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
	lwaColorKey = 0x1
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

// SetOpacityKey is SetOpacity that also makes every pixel of the colour
// r, g, b fully transparent, and lets clicks there through to what is
// under the window: a desktop widget paints its window that colour around
// its panel (round corners) or, with no panel, around its text.
func SetOpacityKey(hwnd uintptr, alpha uint8, r, g, b uint8) error {
	ex, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
	if ex&wsExLayered == 0 {
		procSetWindowLongW.Call(hwnd, gwlExStyle, ex|wsExLayered)
	}
	key := uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 // COLORREF: 0x00bbggrr
	if ok, _, err := procSetLayeredWA.Call(hwnd, key, uintptr(alpha), lwaAlpha|lwaColorKey); ok == 0 {
		return fmt.Errorf("SetLayeredWindowAttributes: %w", err)
	}
	return nil
}

const gaRoot = 2 // GA_ROOT

// CursorOver reports whether the mouse pointer is over the window hwnd:
// whether the window under the pointer is it (or inside it). Windows
// answers in one coordinate system, so display scaling can't make it
// wrong, as comparing the pointer with the window's rectangle can (the two
// may come in scaled and unscaled pixels).
func CursorOver(hwnd uintptr) bool {
	var p struct{ X, Y int32 }
	if ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
		return false
	}
	// POINT goes by value: on amd64 and arm64 in one register, x low.
	under, _, _ := procWindowFromPoint.Call(uintptr(uint32(p.X)) | uintptr(uint32(p.Y))<<32)
	if under == 0 {
		return false
	}
	if under == hwnd {
		return true
	}
	root, _, _ := procGetAncestor.Call(under, gaRoot)
	return root == hwnd
}

// CursorReport says where the pointer and the window hwnd are, and which
// window is under the pointer, for the log when hovering misbehaves.
func CursorReport(hwnd uintptr) string {
	var p struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	var r windows.Rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	under, _, _ := procWindowFromPoint.Call(uintptr(uint32(p.X)) | uintptr(uint32(p.Y))<<32)
	return fmt.Sprintf("pointer %d,%d; window %#x at %d,%d–%d,%d; under the pointer %#x", p.X, p.Y, hwnd,
		r.Left, r.Top, r.Right, r.Bottom, under)
}

// MoveWindow puts the window hwnd at x, y on the screen, in pixels.
func MoveWindow(hwnd uintptr, x, y int) {
	procSetWindowPos.Call(hwnd, 0, uintptr(int32(x)), uintptr(int32(y)), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
}

// MinimizeWindow minimizes the window hwnd to the taskbar.
func MinimizeWindow(hwnd uintptr) {
	const swMinimize = 6
	procShowWindow.Call(hwnd, swMinimize)
}

// RestoreWindow brings the window hwnd back from minimized.
func RestoreWindow(hwnd uintptr) {
	const swRestore = 9
	procShowWindow.Call(hwnd, swRestore)
}

// The mini timer's clip. (Names of their own: the desktop widgets' branch
// has its own region helpers.)
var (
	gdi32Clip         = windows.NewLazySystemDLL("gdi32.dll")
	procClipRectRgn   = gdi32Clip.NewProc("CreateRectRgn")
	procClipCombine   = gdi32Clip.NewProc("CombineRgn")
	procClipDeleteObj = gdi32Clip.NewProc("DeleteObject")
	procClipSetRgn    = user32.NewProc("SetWindowRgn")
)

// ClipWindow shows only the part of the window hwnd at x, y, w by h
// pixels (in the window), its corners rounded at radius: Windows draws
// nothing of the rest, and clicks there go to what is under it. (Windows
// won't show an OpenGL window's own transparency, nor a colour key on it.)
// A region has no soft edge, so its corners are made from the circle
// itself, row by row (roundRows), to fall on the drawn edge.
func ClipWindow(hwnd uintptr, x, y, w, h, radius int) {
	const rgnOr = 2
	rect := func(r RgnRect) uintptr {
		h, _, _ := procClipRectRgn.Call(uintptr(int32(x+r.X0)), uintptr(int32(y+r.Y0)), uintptr(int32(x+r.X1)), uintptr(int32(y+r.Y1)))
		return h
	}
	var rgn uintptr
	for _, r := range roundRows(w, h, float64(radius)) {
		part := rect(r)
		if part == 0 {
			continue
		}
		if rgn == 0 {
			rgn = part
			continue
		}
		procClipCombine.Call(rgn, rgn, part, rgnOr)
		procClipDeleteObj.Call(part)
	}
	if rgn == 0 {
		return
	}
	if ok, _, _ := procClipSetRgn.Call(hwnd, rgn, 1); ok == 0 {
		procClipDeleteObj.Call(rgn) // Windows owns it only once it is set
	}
}
