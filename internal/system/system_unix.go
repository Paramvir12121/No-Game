//go:build !windows

package system

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// AutostartSupported reports whether SetAutostart works on this OS.
func AutostartSupported() bool { return false }

// SetAutostart is a no-op outside Windows.
func SetAutostart(bool) error { return nil }

// Instance holds the lock file.
type Instance struct{ f *os.File }

// Acquire takes an exclusive flock on a lock file in the data dir.
func Acquire() (*Instance, bool, error) {
	dir, err := DataDir()
	if err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, false, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "instance.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &Instance{f: f}, true, nil
}

// OnShowRequest is not supported outside Windows.
func (i *Instance) OnShowRequest(func()) {}

// Release frees the lock.
func (i *Instance) Release() { i.f.Close() }

// SignalShow is not supported outside Windows.
func SignalShow() error { return nil }

// PIDAlive reports whether pid is running.
func PIDAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// WaitPID polls until pid exits.
func WaitPID(pid int) error {
	for PIDAlive(pid) {
		time.Sleep(pollInterval())
	}
	return nil
}

func pollInterval() time.Duration { return 500 * time.Millisecond }
