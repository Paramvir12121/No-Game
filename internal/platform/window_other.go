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
