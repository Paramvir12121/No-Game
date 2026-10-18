package system

import (
	"os"
	"os/exec"
	"strconv"
	"time"
)

// FlagRestartAfter <pid> starts the app once the instance with that PID,
// which is restarting it, has exited (until then it holds the
// single-instance lock).
const FlagRestartAfter = "--restart-after"

// Relaunch starts a new instance that waits for this one to exit. Quit
// right after it, with the clean-exit marker set so the watchdog doesn't
// start a third.
func Relaunch() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, FlagRestartAfter, strconv.Itoa(os.Getpid()))
	detach(cmd) // not ended with this instance's process tree
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// WaitForExit waits up to timeout for pid to exit, and reports whether it
// did.
func WaitForExit(pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for PIDAlive(pid) {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true
}
