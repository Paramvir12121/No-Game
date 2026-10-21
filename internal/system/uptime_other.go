//go:build !windows

package system

import "time"

var started = time.Now()

// Uptime stands in for the system's uptime: how long this process has run
// (sleep not counted), enough for tests and other systems.
func Uptime() time.Duration { return time.Since(started) }

// BootID: none off Windows.
func BootID() (uint32, bool) { return 0, false }
