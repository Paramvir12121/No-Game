package platform

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Window helpers for the desktop widgets (internal/ui/deskwidget.go):
// small borderless windows of the app's own that live on the desktop. They
// are kept out of the taskbar and Alt+Tab, kept from taking the focus,
// kept on top or behind other windows, and kept on a monitor.

var (
	procEnumDisplayMonitors = user32.NewProc("EnumDisplayMonitors")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procDwmBlurBehind       = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmEnableBlurBehindWindow")
	procCreateRectRgn       = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateRectRgn")
	procDeleteObject        = windows.NewLazySystemDLL("gdi32.dll").NewProc("DeleteObject")
)

const (
	wsExToolWindow = 0x00000080
	wsExAppWindow  = 0x00040000
	wsExNoActivate = 0x08000000
	hwndBottom     = 1
	swHide         = 0
	swShowNA       = 8 // SW_SHOWNA: show without activating
)

// SetWidgetStyle makes the window hwnd a desktop widget: a tool window, so
// it has no taskbar button and isn't in Alt+Tab, and, with noActivate,
// one that clicking never activates, so it never takes the focus from
// the window being worked in (its buttons still work). Windows only drops
// a taskbar button as a window is shown, so a window already showing is
// hidden and shown again, without being activated. The window is also
// made see-through wherever it draws nothing (see seeThrough).
func SetWidgetStyle(hwnd uintptr, noActivate bool) {
	seeThrough(hwnd)
	ex, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
	want := (ex | wsExToolWindow) &^ wsExAppWindow
	if noActivate {
		want |= wsExNoActivate
	} else {
		want &^= wsExNoActivate
	}
	if want == ex {
		return
	}
	procSetWindowLongW.Call(hwnd, gwlExStyle, want)
	procShowWindow.Call(hwnd, swHide)
	procShowWindow.Call(hwnd, swShowNA)
}

// dwmBlurBehind is DWM_BLURBEHIND.
type dwmBlurBehind struct {
	flags       uint32
	enable      int32
	region      uintptr
	onMaximized int32
}

const (
	dwmBBEnable     = 0x1
	dwmBBBlurRegion = 0x2
)

// seeThrough has Windows show the window hwnd with its own alpha: where
// it draws nothing, the desktop shows; where it draws half see-through
// (the app's glass), the desktop shows through. It is GLFW's way to a
// transparent OpenGL window: blur behind it, over an empty region, so
// nothing is blurred but the window's alpha is kept. The app's theme
// clears every window to a transparent colour (an ordinary window, with
// this off, ignores its alpha).
func seeThrough(hwnd uintptr) {
	rgn, _, _ := procCreateRectRgn.Call(0, 0, ^uintptr(0), ^uintptr(0)) // (0,0)-(-1,-1): empty
	if rgn == 0 {
		return
	}
	defer procDeleteObject.Call(rgn)
	bb := dwmBlurBehind{flags: dwmBBEnable | dwmBBBlurRegion, enable: 1, region: rgn}
	procDwmBlurBehind.Call(hwnd, uintptr(unsafe.Pointer(&bb)))
}

// SendToBack puts the window hwnd under every other window (and no longer
// on top of them).
func SendToBack(hwnd uintptr) {
	procSetWindowPos.Call(hwnd, hwndNotTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	procSetWindowPos.Call(hwnd, hwndBottom, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

// WindowRect is where the window hwnd is and its size, in pixels.
func WindowRect(hwnd uintptr) (Rect, bool) {
	var r windows.Rect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return Rect{}, false
	}
	return Rect{int(r.Left), int(r.Top), int(r.Right - r.Left), int(r.Bottom - r.Top)}, true
}

// The monitors are listed through a callback; Windows allows a program
// only so many callbacks, so there is one, made once, and a lock while it
// collects.
var (
	monitorsMu   sync.Mutex
	monitorsSeen []Rect
	monitorsOnce sync.Once
	monitorsCB   uintptr
)

// WorkAreas is each monitor's work area (the monitor less the taskbar
// and any docked bars), in pixels.
func WorkAreas() []Rect {
	monitorsOnce.Do(func() {
		monitorsCB = windows.NewCallback(func(mon, _ uintptr, _ uintptr, _ uintptr) uintptr {
			mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
			if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
				w := mi.work
				monitorsSeen = append(monitorsSeen, Rect{int(w.Left), int(w.Top), int(w.Right - w.Left), int(w.Bottom - w.Top)})
			}
			return 1 // go on
		})
	})
	monitorsMu.Lock()
	defer monitorsMu.Unlock()
	monitorsSeen = nil
	procEnumDisplayMonitors.Call(0, 0, monitorsCB, 0)
	return append([]Rect(nil), monitorsSeen...)
}

const (
	mfString      = 0x0000
	mfGrayed      = 0x0001
	mfChecked     = 0x0008
	mfSeparator   = 0x0800
	tpmRightBtn   = 0x0002
	tpmReturnCmd  = 0x0100
	tpmNoNotify   = 0x0080
	wmNull        = 0x0000
	menuFirstItem = 1 // menu ids start here: 0 is "nothing chosen"
)

// PopupMenu shows a menu of items at the mouse pointer, as the window
// hwnd's own, and returns the index of the item chosen, or -1 for none
// (the menu dismissed). A Windows menu, not one drawn in the window: a
// widget is too small to hold one. Call it on the window's own thread (the
// UI thread); it returns once the menu closes.
func PopupMenu(hwnd uintptr, items []MenuItem) int {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return -1
	}
	defer procDestroyMenu.Call(menu)
	for i, it := range items {
		if it.Separator {
			procAppendMenuW.Call(menu, mfSeparator, 0, 0)
			continue
		}
		flags := uintptr(mfString)
		if it.Checked {
			flags |= mfChecked
		}
		if it.Disabled {
			flags |= mfGrayed
		}
		label, err := windows.UTF16PtrFromString(it.Label)
		if err != nil {
			continue
		}
		procAppendMenuW.Call(menu, flags, uintptr(i+menuFirstItem), uintptr(unsafe.Pointer(label)))
	}
	var p struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	// The menu closes on a click elsewhere only if its window is in the
	// foreground (and the posted message lets it close at once).
	procSetForegroundWindow.Call(hwnd)
	id, _, _ := procTrackPopupMenu.Call(menu, tpmRightBtn|tpmReturnCmd|tpmNoNotify,
		uintptr(p.X), uintptr(p.Y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
	if id < menuFirstItem || int(id) > len(items) {
		return -1
	}
	return int(id) - menuFirstItem
}
