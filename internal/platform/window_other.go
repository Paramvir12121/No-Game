//go:build !windows

package platform

// The window helpers do nothing here: only Windows lets an app keep its
// window on top, drag it by its body or place it (see window_windows.go).

func KeepOnTop(uintptr, bool)            {}
func DragWindow(uintptr)                 {}
func WindowPos(uintptr) (int, int, bool) { return 0, 0, false }
func MoveWindow(uintptr, int, int)       {}
