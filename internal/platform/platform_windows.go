//go:build windows

package platform

import (
	"errors"
	"strings"
	"sync"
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
	procFindWindowExW       = user32.NewProc("FindWindowExW")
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
// The buffer starts at MAX_PATH-ish and grows only for longer paths: this
// runs for many processes on every scan.
func (Windows) ImagePath(pid uint32) (string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	for size := 1024; ; size *= 4 {
		buf := make([]uint16, size)
		n := uint32(len(buf))
		err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n)
		if err == nil {
			return windows.UTF16ToString(buf[:n]), nil
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) || size >= windows.MAX_LONG_PATH {
			return "", err
		}
	}
}

// created remembers the creation time CreateTime last reported for each
// PID. The enforcer reads it before deciding to kill a process, so
// Terminate can check that the PID still names that process: Windows
// reuses PIDs, and between the two calls the game could exit and an
// unrelated program get its PID.
var (
	createdMu sync.Mutex
	created   = map[uint32]time.Time{}
)

// CreateTime uses GetProcessTimes.
func (Windows) CreateTime(pid uint32) (time.Time, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return time.Time{}, err
	}
	defer windows.CloseHandle(h)
	t, err := processCreated(h)
	if err != nil {
		return time.Time{}, err
	}
	createdMu.Lock()
	if len(created) > 4096 { // only recent answers matter
		clear(created)
	}
	created[pid] = t
	createdMu.Unlock()
	return t, nil
}

func processCreated(h windows.Handle) (time.Time, error) {
	var c, e, k, u windows.Filetime
	if err := windows.GetProcessTimes(h, &c, &e, &k, &u); err != nil {
		return time.Time{}, err
	}
	return time.Unix(0, c.Nanoseconds()), nil
}

// Terminate uses TerminateProcess. It fails with ERROR_ACCESS_DENIED for
// elevated or protected processes (anti-cheat) when we are not elevated.
//
// If CreateTime was asked about pid, the process is only killed if it is
// still the one that started then. The check is made on the handle that
// kills it: a handle pins the process, so its PID can't be reused between
// the check and TerminateProcess.
func (Windows) Terminate(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	createdMu.Lock()
	want, known := created[pid]
	createdMu.Unlock()
	if known {
		if got, err := processCreated(h); err == nil && !got.Equal(want) {
			// The process asked about has exited and its PID now names
			// another one: there is nothing left to kill. (An error would
			// make the enforcer minimize the stranger instead.)
			return nil
		}
	}
	return windows.TerminateProcess(h, 1)
}

func enumWindowsProc(hwnd uintptr, _ uintptr) uintptr {
	var owner uint32
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &owner)
	if owner != enumTarget && !framesApp(hwnd, enumTarget) {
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

// framesApp reports whether hwnd is the frame of a Store (UWP) app run by
// pid. Such an app's top-level window belongs to ApplicationFrameHost.exe;
// the app itself only owns the CoreWindow inside it, which can't be
// minimized on its own.
func framesApp(hwnd uintptr, pid uint32) bool {
	if windowText(hwnd, procGetClassNameW) != "ApplicationFrameWindow" {
		return false
	}
	class, _ := windows.UTF16PtrFromString("Windows.UI.Core.CoreWindow")
	var child uintptr
	for {
		child, _, _ = procFindWindowExW.Call(hwnd, child, uintptr(unsafe.Pointer(class)), 0)
		if child == 0 {
			return false
		}
		var owner uint32
		windows.GetWindowThreadProcessId(windows.HWND(child), &owner)
		if owner == pid {
			return true
		}
	}
}

// Minimize minimizes visible, unowned top-level windows of pid that are not
// already minimized, and the frames of pid's Store app windows.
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
