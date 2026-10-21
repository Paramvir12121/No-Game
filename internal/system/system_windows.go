//go:build windows

package system

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// AutostartSupported reports whether SetAutostart works on this OS.
func AutostartSupported() bool { return true }

// SetAutostart adds or removes the HKCU Run entry that starts the app
// (minimized to the tray) at login.
func SetAutostart(enable bool) error {
	if testing.Testing() {
		return nil // a test binary must never point Windows' start-up entry at itself
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !enable {
		if err := k.DeleteValue(AppName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(AppName, fmt.Sprintf(`"%s" --minimized`, exe))
}

// Instance holds the single-instance mutex.
type Instance struct {
	mutex, event, stop windows.Handle
}

func names() (mutex, event *uint16) {
	m, _ := windows.UTF16PtrFromString(`Local\` + AppName + "-SingleInstance")
	e, _ := windows.UTF16PtrFromString(`Local\` + AppName + "-Show")
	return m, e
}

// Acquire takes the single-instance lock. ok is false if another instance
// already runs; call SignalShow then exit.
func Acquire() (inst *Instance, ok bool, err error) {
	mName, eName := names()
	m, err := windows.CreateMutex(nil, false, mName)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(m)
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	// The show event may outlive a previous instance briefly; we hold the
	// mutex, so reusing it is fine.
	e, err := windows.CreateEvent(nil, 0, 0, eName) // auto-reset
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		windows.CloseHandle(m)
		return nil, false, err
	}
	stop, err := windows.CreateEvent(nil, 1, 0, nil) // private, manual-reset
	if err != nil {
		windows.CloseHandle(e)
		windows.CloseHandle(m)
		return nil, false, err
	}
	return &Instance{mutex: m, event: e, stop: stop}, true, nil
}

// OnShowRequest calls fn whenever a second launch asks us to show the window.
func (i *Instance) OnShowRequest(fn func()) {
	go func() {
		defer logPanic("show request listener")
		handles := []windows.Handle{i.event, i.stop}
		for {
			r, err := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
			if err != nil || r != windows.WAIT_OBJECT_0 {
				return // stop signalled (or error)
			}
			fn()
		}
	}()
}

// Release stops the show listener and frees the lock.
func (i *Instance) Release() {
	windows.SetEvent(i.stop)
	time.Sleep(10 * time.Millisecond) // let the listener return before handles close
	windows.CloseHandle(i.event)
	windows.CloseHandle(i.stop)
	windows.CloseHandle(i.mutex)
}

// SignalShow asks the running instance to show its window.
func SignalShow() error {
	_, eName := names()
	e, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, eName)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(e)
	return windows.SetEvent(e)
}

// WaitPID blocks until pid exits.
func WaitPID(pid int) error {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return nil // already gone
	}
	defer windows.CloseHandle(h)
	_, err = windows.WaitForSingleObject(h, windows.INFINITE)
	return err
}

// PIDAlive reports whether pid is running.
func PIDAlive(pid int) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	r, _ := windows.WaitForSingleObject(h, 0)
	return r == uint32(windows.WAIT_TIMEOUT)
}

func pollInterval() time.Duration { return time.Second }
