//go:build windows

package platform

import (
	"errors"
	"fmt"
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
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
	procGetActiveWindow     = user32.NewProc("GetActiveWindow")
	procIsZoomed            = user32.NewProc("IsZoomed")
	procQueryNotifyState    = windows.NewLazySystemDLL("shell32.dll").NewProc("SHQueryUserNotificationState")
	procGetTickCount64      = kernel32.NewProc("GetTickCount64")
	enumWindowsCallback     = windows.NewCallback(enumWindowsProc)
	enumTarget              uint32 // pid being minimized; guarded by enumMu
	enumCount               int    //
	enumMu                  = make(chan struct{}, 1)
)

const (
	swMinimize              = 6
	gwOwner                 = 4
	mbIconAsterisk          = 0x40
	monitorDefaultToNull    = 0
	monitorDefaultToPrimary = 1
	qunsRunningD3DFull      = 3 // QUNS_RUNNING_D3D_FULL_SCREEN
	qunsPresentationMode    = 4 // QUNS_PRESENTATION_MODE
)

// Windows is the Win32 implementation of Controller.
type Windows struct{}

// New returns the controller for this OS.
func New() Controller { return Windows{} }

// osFolders asks Windows, once, where its folders are.
var osFolders = sync.OnceValue(func() folders {
	var f folders
	f.windows, _ = windows.GetSystemWindowsDirectory()
	f.programFiles, _ = windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	f.programData, _ = windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	return f
})

// originals fills in Proc.Original for Snapshot.
var originals = originalNames{
	path: func(pid uint32) string { p, _ := (Windows{}).ImagePath(pid); return p },
	read: originalName,
	stat: statFile,
}

// longPath expands short (8.3) names in path ("TASKS_~1" → "Tasks"), as
// the folder checks compare long names; path as it is if that fails.
func longPath(path string) string {
	if !strings.Contains(path, "~") {
		return path
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(p, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return path
	}
	return windows.UTF16ToString(buf[:n])
}

// Snapshot uses one CreateToolhelp32Snapshot call; no child process is
// spawned. Only processes that are new since the last one are opened, for
// their file's original name.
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
	originals.fill(out)
	return out, nil
}

// originalName reads the name a program's file details give it: the
// OriginalFilename of its version information, or else its InternalName
// (which seldom has .exe), in the languages the file lists. It is "" for a
// file without them.
func originalName(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 || size > 1<<20 {
		return ""
	}
	buf := make([]byte, size)
	block := unsafe.Pointer(&buf[0])
	if err := windows.GetFileVersionInfo(path, 0, size, block); err != nil {
		return ""
	}
	var langs []string
	var p unsafe.Pointer
	var n uint32
	if windows.VerQueryValue(block, `\VarFileInfo\Translation`, unsafe.Pointer(&p), &n) == nil && p != nil && n >= 4 {
		for _, t := range unsafe.Slice((*[2]uint16)(p), n/4) { // language, code page
			langs = append(langs, fmt.Sprintf("%04x%04x", t[0], t[1]))
		}
	}
	// For files without the table, what most use: US English, Unicode or
	// the Windows code page.
	langs = append(langs, "040904b0", "040904e4")
	for _, field := range []string{"OriginalFilename", "InternalName"} {
		for _, l := range langs {
			v := verString(block, `\StringFileInfo\`+l+`\`+field)
			// An internal name counts only as a file name: a bare word
			// ("Launcher", "Game") would make a rule for it catch others.
			if v != "" && (field == "OriginalFilename" || strings.HasSuffix(strings.ToLower(v), ".exe")) {
				return originalExe(v)
			}
		}
	}
	return ""
}

// verString reads a string from version information.
func verString(block unsafe.Pointer, sub string) string {
	var p unsafe.Pointer
	var n uint32 // in characters
	if windows.VerQueryValue(block, sub, unsafe.Pointer(&p), &n) != nil || p == nil || n == 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(unsafe.Slice((*uint16)(p), n)))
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

// xinputGetState is XInputGetState from the newest XInput there is, or nil
// without one. XInput 1.4 comes with Windows 8 and later, 9.1.0 with
// Windows 7, 1.3 with the DirectX runtime games install.
var xinputGetState = sync.OnceValue(func() *windows.LazyProc {
	for _, dll := range []string{"xinput1_4.dll", "xinput9_1_0.dll", "xinput1_3.dll"} {
		if p := windows.NewLazySystemDLL(dll).NewProc("XInputGetState"); p.Find() == nil {
			return p
		}
	}
	return nil
})

var (
	padMu    sync.Mutex
	padSlots pads
)

// GamepadInput polls XInput's four controller slots.
func (Windows) GamepadInput() bool {
	get := xinputGetState()
	if get == nil {
		return false
	}
	padMu.Lock()
	defer padMu.Unlock()
	return padSlots.poll(time.Now(), func(i int, s *xinputState) bool {
		r, _, _ := get.Call(uintptr(i), uintptr(unsafe.Pointer(s)))
		return r == 0 // ERROR_DEVICE_NOT_CONNECTED for an empty slot
	})
}

// monitorInfo is MONITORINFO.
type monitorInfo struct {
	cbSize  uint32
	monitor windows.Rect
	work    windows.Rect
	flags   uint32
}

// FullScreen reports whether the foreground window covers its monitor, or
// Windows says a Direct3D full-screen game or presentation mode is on. The
// desktop, the taskbar, this app, the lock screen and screen savers don't
// count: they fill the screen while nobody is there.
func (Windows) FullScreen() bool {
	hwnd, pid := foregroundWindow()
	if hwnd == 0 || pid == windows.GetCurrentProcessId() {
		return false
	}
	if !coversMonitor(hwnd) && !d3dFullScreen() {
		return false
	}
	switch windowText(hwnd, procGetClassNameW) {
	case "Progman", "WorkerW", "Shell_TrayWnd":
		return false
	}
	if path, err := (Windows{}).ImagePath(pid); err == nil {
		exe := ExeBase(path)
		if exe == "lockapp.exe" || exe == "logonui.exe" || strings.HasSuffix(exe, ".scr") {
			return false
		}
	}
	return true
}

// ScreenRoom is the work area (the monitor less the taskbar) of the
// monitor the calling thread's active window is on: the app's window, as
// the UI thread calls it. With no active window, the main monitor's.
func (Windows) ScreenRoom() (int, int, bool) {
	hwnd, _, _ := procGetActiveWindow.Call()
	mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToPrimary)
	if mon == 0 {
		return 0, 0, false
	}
	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return 0, 0, false
	}
	w, h := int(mi.work.Right-mi.work.Left), int(mi.work.Bottom-mi.work.Top)
	return w, h, w > 0 && h > 0
}

// coversMonitor reports whether hwnd covers the whole of its monitor.
func coversMonitor(hwnd uintptr) bool {
	var r windows.Rect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return false
	}
	mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNull)
	if mon == 0 { // minimised (off every monitor)
		return false
	}
	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi))); ok == 0 {
		return false
	}
	m := mi.monitor
	if r.Left > m.Left || r.Top > m.Top || r.Right < m.Right || r.Bottom < m.Bottom {
		return false
	}
	// A maximised window overhangs its monitor by its borders when the
	// taskbar hides itself: that is not full screen. A borderless one that
	// is exactly the monitor is.
	if zoomed, _, _ := procIsZoomed.Call(hwnd); zoomed != 0 && r != m {
		return false
	}
	return true
}

// d3dFullScreen asks the shell whether an exclusive full-screen game or
// presentation mode is on.
var (
	procGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
	procSystemParametersInfo = user32.NewProc("SystemParametersInfoW")
)

// systemPowerStatus is SYSTEM_POWER_STATUS.
type systemPowerStatus struct {
	ACLineStatus        byte // 0 offline (battery), 1 online, 255 unknown
	BatteryFlag         byte // 128: no battery
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

// OnBattery: the AC line is off (a desktop with no battery says online).
func (Windows) OnBattery() bool {
	var s systemPowerStatus
	if r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return false
	}
	return s.ACLineStatus == 0
}

// ReduceMotion: Settings > Accessibility > Visual effects > Animation
// effects is off (SPI_GETCLIENTAREAANIMATION).
func (Windows) ReduceMotion() bool {
	const spiGetClientAreaAnimation = 0x1042
	var on int32 = 1
	if r, _, _ := procSystemParametersInfo.Call(spiGetClientAreaAnimation, 0, uintptr(unsafe.Pointer(&on)), 0); r == 0 {
		return false
	}
	return on == 0
}

func d3dFullScreen() bool {
	if procQueryNotifyState.Find() != nil {
		return false
	}
	var state uint32
	if hr, _, _ := procQueryNotifyState.Call(uintptr(unsafe.Pointer(&state))); hr != 0 {
		return false
	}
	return state == qunsRunningD3DFull || state == qunsPresentationMode
}

// Beep plays the default "asterisk" sound.
func (Windows) Beep() { procMessageBeep.Call(mbIconAsterisk) }
