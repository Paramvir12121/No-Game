package platform

import (
	"fmt"
	"image/color"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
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
	procCreateRoundRectRgn  = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateRoundRectRgn")
	procDeleteObject        = windows.NewLazySystemDLL("gdi32.dll").NewProc("DeleteObject")
	procSetWindowRgn        = user32.NewProc("SetWindowRgn")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procSetWindowLongPtrW   = user32.NewProc("SetWindowLongPtrW")
	procGetWindowLongPtrW   = user32.NewProc("GetWindowLongPtrW")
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
// hidden and shown again, without being activated. It is also given a
// hidden owner (widgetOwner): Windows never gives an owned window a
// taskbar button, whatever else changes its styles.
func SetWidgetStyle(hwnd uintptr, noActivate bool) {
	if owner := widgetOwner(); owner != 0 {
		const gwlpHwndParent = ^uintptr(7) // GWLP_HWNDPARENT (-8): the owner, for a top-level window
		if cur, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlpHwndParent); cur != owner {
			procSetWindowLongPtrW.Call(hwnd, gwlpHwndParent, owner)
		}
	}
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

// RoundWindow cuts the window hwnd to a rectangle with corners rounded at
// radius pixels, as the panel it shows is: Windows draws nothing of it
// outside, and clicks there go to what is under it. (Windows won't show
// an OpenGL window's own transparency, so its corners can't be left out
// by drawing nothing there.) Call it again as the window's size changes.
func RoundWindow(hwnd uintptr, radius int) {
	r, ok := WindowRect(hwnd)
	if !ok || r.W <= 0 || r.H <= 0 {
		return
	}
	d := uintptr(2 * max(radius, 0)) // the corners' ellipse
	rgn, _, _ := procCreateRoundRectRgn.Call(0, 0, uintptr(r.W+1), uintptr(r.H+1), d, d)
	if rgn == 0 {
		return
	}
	if ok, _, _ := procSetWindowRgn.Call(hwnd, rgn, 1); ok == 0 {
		procDeleteObject.Call(rgn) // Windows owns it only once it is set
	}
}

// The widgets' owner: a window never shown, made once, on the UI thread,
// and kept at the bottom of the windows' order (an owned window is always
// above its owner, so Behind windows can put the widgets low only if the
// owner is lower still).
var (
	ownerOnce sync.Once
	ownerHwnd uintptr
)

func widgetOwner() uintptr {
	ownerOnce.Do(func() {
		const wsPopup = 0x80000000
		class, _ := windows.UTF16PtrFromString("STATIC")
		h, _, err := procCreateWindowExW.Call(wsExToolWindow, uintptr(unsafe.Pointer(class)), 0, wsPopup,
			0, 0, 0, 0, 0, 0, 0, 0)
		if h == 0 {
			slog.Warn("widgets: can't make their owner window", "err", err)
			return
		}
		procSetWindowPos.Call(h, hwndBottom, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
		ownerHwnd = h
	})
	return ownerHwnd
}

// CursorPos is where the mouse pointer is on the screen, in pixels.
func CursorPos() (x, y int, ok bool) {
	var p struct{ X, Y int32 }
	if r, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); r == 0 {
		return 0, 0, false
	}
	return int(p.X), int(p.Y), true
}

// SendToBack puts the window hwnd under every other window (and no longer
// on top of them).
func SendToBack(hwnd uintptr) {
	procSetWindowPos.Call(hwnd, hwndNotTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	if ownerHwnd != 0 {
		procSetWindowPos.Call(ownerHwnd, hwndBottom, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	}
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

// MonitorRect is the whole of the monitor the window hwnd is on (most
// of), in pixels: where the wallpaper is laid out for it.
func MonitorRect(hwnd uintptr) (Rect, bool) {
	const monitorDefaultToNearest = 2
	mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if mon == 0 {
		return Rect{}, false
	}
	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return Rect{}, false
	}
	m := mi.monitor
	return Rect{int(m.Left), int(m.Top), int(m.Right - m.Left), int(m.Bottom - m.Top)}, true
}

var procSystemParametersInfoW = user32.NewProc("SystemParametersInfoW")

// DesktopWallpaper is the desktop's background as Windows shows it: the
// picture (or, if it has gone, Windows' own copy of it), how it is laid
// out, and the colour round it or alone.
func DesktopWallpaper() Wallpaper {
	const spiGetDeskWallpaper = 0x0073
	buf := make([]uint16, windows.MAX_PATH)
	procSystemParametersInfoW.Call(spiGetDeskWallpaper, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])), 0)
	w := Wallpaper{Path: windows.UTF16ToString(buf), Color: color.NRGBA{A: 0xff}}
	if w.Path != "" {
		if _, err := os.Stat(w.Path); err != nil {
			w.Path = filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Themes", "TranscodedWallpaper")
			if _, err := os.Stat(w.Path); err != nil {
				w.Path = ""
			}
		}
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Control Panel\Desktop`, registry.QUERY_VALUE); err == nil {
		style, _, _ := k.GetStringValue("WallpaperStyle")
		tile, _, _ := k.GetStringValue("TileWallpaper")
		k.Close()
		switch {
		case tile == "1":
			w.Style = WallTile
		case style == "0":
			w.Style = WallCenter
		case style == "2":
			w.Style = WallStretch
		case style == "6":
			w.Style = WallFit
		case style == "22":
			w.Style = WallSpan
		default: // "10", and anything unknown
			w.Style = WallFill
		}
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Control Panel\Colors`, registry.QUERY_VALUE); err == nil {
		bg, _, _ := k.GetStringValue("Background") // "r g b"
		k.Close()
		var r, g, b uint8
		if n, _ := fmt.Sscanf(bg, "%d %d %d", &r, &g, &b); n == 3 {
			w.Color = color.NRGBA{R: r, G: g, B: b, A: 0xff}
		}
	}
	return w
}

// The desktop watch: Windows calls back (on the thread that asked, the
// UI thread, as it handles its messages) each time another window comes
// to the front. Show desktop (the corner of the taskbar, or Win+D) brings
// the desktop's own window to the front, over every other: the widgets
// are told, to come up over it, and told again when a program comes back.
var (
	desktopOnce sync.Once
	desktopCB   uintptr
	desktopTell func(desktop bool)
	desktopSeen int // the first few windows are logged, to tell what Windows does
)

const (
	eventSystemForeground = 0x0003
	wineventOutOfContext  = 0x0000
	wineventSkipOwnProc   = 0x0002
)

var procSetWinEventHook = user32.NewProc("SetWinEventHook")

// WatchDesktop calls tell(true) when the desktop comes to the front (Show
// desktop, Win+D, a click on the wallpaper) and tell(false) when another
// program's window does; this app's own windows are left out. Call it once,
// on the UI thread; later calls only change what is told.
func WatchDesktop(tell func(desktop bool)) {
	desktopTell = tell
	desktopOnce.Do(func() {
		desktopCB = windows.NewCallback(func(hook, event, hwnd, idObject, idChild, thread, at uintptr) uintptr {
			class := windowText(hwnd, procGetClassNameW)
			desk := class == "WorkerW" || class == "Progman"
			if desktopSeen < 8 {
				desktopSeen++
				slog.Info("widgets: a window came to the front", "class", class, "desktop", desk)
			}
			if desktopTell != nil && class != "Shell_TrayWnd" { // the taskbar, on the way to Show desktop
				desktopTell(desk)
			}
			return 0
		})
		h, _, err := procSetWinEventHook.Call(eventSystemForeground, eventSystemForeground, 0, desktopCB, 0, 0,
			wineventOutOfContext|wineventSkipOwnProc)
		if h == 0 {
			slog.Warn("widgets: can't watch for Show desktop", "err", err)
		}
	})
}
