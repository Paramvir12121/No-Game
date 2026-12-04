//go:build !windows

package platform

// The window helpers do nothing here: only Windows lets an app keep its
// window on top, drag it by its body, place it or make it see-through
// (see window_windows.go).

func KeepOnTop(uintptr, bool)            {}
func DragWindow(uintptr)                 {}
func WindowPos(uintptr) (int, int, bool) { return 0, 0, false }
func MoveWindow(uintptr, int, int)       {}
func SetOpacity(uintptr, uint8) error    { return nil }
func CursorOver(uintptr) bool            { return false }
func CursorReport(uintptr) string        { return "" }
func MinimizeWindow(uintptr)             {}
func RestoreWindow(uintptr)              {}

// The desktop widgets' helpers (see widget_windows.go). With no work
// areas known, a widget stays where it is put; with no menu of the
// window's own, ok is false and the widget shows Fyne's.
func SetWidgetStyle(uintptr, bool)      {}
func RoundWindow(uintptr, int)          {}
func SendToBack(uintptr)                {}
func WindowRect(uintptr) (Rect, bool)   { return Rect{}, false }
func WorkAreas() []Rect                 { return nil }
func PopupMenu(uintptr, []MenuItem) int { return -1 }

// Elsewhere there is no wallpaper to frost with, and no Show desktop.
func MonitorRect(uintptr) (Rect, bool) { return Rect{}, false }
func DesktopWallpaper() Wallpaper      { return Wallpaper{} }
func WatchDesktop(func(bool))          {}
func CursorPos() (int, int, bool)      { return 0, 0, false }
