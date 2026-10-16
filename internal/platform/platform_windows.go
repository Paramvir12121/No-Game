//go:build windows

package platform

import (
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	kernel32                = windows.NewLazySystemDLL("kernel32.dll")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procGetLastInputInfo    = user32.NewProc("GetLastInputInfo")
	procEnumWindows         = user32.NewProc("EnumWindows")
	procShowWindowAsync     = user32.NewProc("ShowWindowAsync")
	procIsWindowVisible     = user32.NewProc("IsWindowVisible")
	procIsIconic            = user32.NewProc("IsIconic")
	procGetWindow           = user32.NewProc("GetWindow")
	procMessageBeep         = user32.NewProc("MessageBeep")
	procGetTickCount64      = kernel32.NewProc("GetTickCount64")
	enumWindowsCallback     = windows.NewCallback(enumWindowsProc)
	enumTarget              uint32 // pid being minimized; guarded by enumMu
	enumCount               int    //
	enumMu                  = make(chan struct{}, 1)
)

const (
	swMinimize     = 6
	gwOwner        = 4
	mbIconAsterisk = 0x40
)

// Windows is the Win32 implementation of Controller.
type Windows struct{}

// New returns the controller for this OS.
func New() Controller { return Windows{} }

// Snapshot uses one CreateToolhelp32Snapshot call; no child process is spawned.
func (Windows) Snapshot() ([]Proc, error) {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	out := make([]Proc, 0, 256)
	for err = windows.Process32First(h, &e); err == nil; err = windows.Process32Next(h, &e) {
		out = append(out, Proc{PID: e.ProcessID, PPID: e.ParentProcessID, Exe: strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))})
	}
	return out, nil
}

// ImagePath uses QueryFullProcessImageName with the least access right.
func (Windows) ImagePath(pid uint32) (string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:n]), nil
}

// CreateTime uses GetProcessTimes.
func (Windows) CreateTime(pid uint32) (time.Time, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return time.Time{}, err
	}
	defer windows.CloseHandle(h)
	var c, e, k, u windows.Filetime
	if err := windows.GetProcessTimes(h, &c, &e, &k, &u); err != nil {
		return time.Time{}, err
	}
	return time.Unix(0, c.Nanoseconds()), nil
}

// Terminate uses TerminateProcess. It fails with ERROR_ACCESS_DENIED for
// elevated or protected processes (anti-cheat) when we are not elevated.
func (Windows) Terminate(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

func enumWindowsProc(hwnd uintptr, _ uintptr) uintptr {
	var owner uint32
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &owner)
	if owner != enumTarget {
		return 1
	}
	if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
		return 1
	}
	if ownerWnd, _, _ := procGetWindow.Call(hwnd, gwOwner); ownerWnd != 0 {
		return 1 // owned popups follow their owner
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		return 1
	}
	// Async: ShowWindow on another process's window waits for it to handle
	// the request, forever if it is "Not responding" (a game loading), which
	// would stall all blocking. ShowWindowAsync posts it and returns.
	procShowWindowAsync.Call(hwnd, swMinimize)
	enumCount++
	return 1
}

// Minimize minimizes visible, unowned top-level windows of pid that are not
// already minimized.
func (Windows) Minimize(pid uint32) (int, error) {
	enumMu <- struct{}{}
	defer func() { <-enumMu }()
	enumTarget, enumCount = pid, 0
	procEnumWindows.Call(enumWindowsCallback, 0)
	return enumCount, nil
}

// ForegroundPID returns the owner of the focused window.
func (Windows) ForegroundPID() uint32 {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0
	}
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	return pid
}

// IdleTime uses GetLastInputInfo.
func (Windows) IdleTime() time.Duration {
	type lastInputInfo struct{ cbSize, dwTime uint32 }
	li := lastInputInfo{cbSize: uint32(unsafe.Sizeof(lastInputInfo{}))}
	if r, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&li))); r == 0 {
		return 0
	}
	now, _, _ := procGetTickCount64.Call()
	// dwTime is a 32-bit tick count; compare in 32 bits so wrap-around is harmless.
	return time.Duration(uint32(now)-li.dwTime) * time.Millisecond
}

// Beep plays the default "asterisk" sound.
func (Windows) Beep() { procMessageBeep.Call(mbIconAsterisk) }
