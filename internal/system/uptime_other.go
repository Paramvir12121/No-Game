//go:build !windows

package system

import "time"

var started = time.Now()

// Uptime stands in for the system's uptime: how long this process has run
// (sleep not counted), enough for tests and other systems.
func Uptime() time.Duration { return time.Since(started) }

// BootID: as Uptime is this process's, each run counts as a start of the
// system of its own, so that the clock guard doesn't take the time the app
// was closed for a change of the clock.
func BootID() (uint32, bool) { return runID, true }

var runID = uint32(started.UnixNano()) | 1 // never 0 (unknown)
