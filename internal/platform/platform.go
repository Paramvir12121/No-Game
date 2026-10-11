// Package platform is the only place that talks to the operating system
// about processes and windows. Everything else uses the Controller interface,
// so the engine can be unit-tested with Fake on any OS.
package platform

import (
	"errors"
	"path/filepath"
	"strings"
	"time"
)

// ErrUnsupported is returned for operations the OS backend cannot do.
var ErrUnsupported = errors.New("not supported on this platform")

// Proc is one entry of a process snapshot.
type Proc struct {
	PID  uint32
	PPID uint32
	Exe  string // lower-case image name, e.g. "steam.exe"
}

// Controller lists, inspects and acts on processes.
type Controller interface {
	// Snapshot lists running processes. It must be cheap: it runs every poll.
	Snapshot() ([]Proc, error)
	// ImagePath returns the full executable path of pid.
	ImagePath(pid uint32) (string, error)
	// CreateTime returns when pid started; it disambiguates reused PIDs.
	CreateTime(pid uint32) (time.Time, error)
	// Terminate kills pid.
	Terminate(pid uint32) error
	// Minimize minimizes the visible top-level windows of pid and returns how many.
	Minimize(pid uint32) (int, error)
	// ForegroundPID returns the PID owning the focused window (0 if unknown).
	ForegroundPID() uint32
	// IdleTime is the time since the last keyboard or mouse input.
	IdleTime() time.Duration
	// Beep plays a short system sound.
	Beep()
}

// ExeBase returns the lower-case base name of a path ("C:\\X\\Steam.exe" → "steam.exe").
func ExeBase(path string) string {
	path = strings.ReplaceAll(path, `\`, "/")
	return strings.ToLower(filepath.Base(path))
}

// protected are processes that must never be terminated or minimized.
// Killing them would log the user out, crash the desktop, or kill this app.
var protected = map[string]bool{
	"system": true, "system idle process": true, "registry": true, "smss.exe": true, "csrss.exe": true,
	"wininit.exe": true, "winlogon.exe": true, "services.exe": true, "lsass.exe": true, "lsaiso.exe": true,
	"svchost.exe": true, "dwm.exe": true, "explorer.exe": true, "fontdrvhost.exe": true, "conhost.exe": true,
	"sihost.exe": true, "ctfmon.exe": true, "taskhostw.exe": true, "runtimebroker.exe": true,
	"startmenuexperiencehost.exe": true, "shellexperiencehost.exe": true, "searchhost.exe": true,
	"securityhealthservice.exe": true, "msmpeng.exe": true, "audiodg.exe": true, "spoolsv.exe": true,
	"taskmgr.exe": true, "logonui.exe": true, "lockapp.exe": true, "userinit.exe": true, "wudfhost.exe": true,
	"nogame.exe": true,
	// Unix equivalents so local runs on Linux cannot hurt the session either.
	"init": true, "systemd": true, "sshd": true, "xorg": true, "xvfb": true, "gnome-shell": true, "kwin_x11": true,
	"kwin_wayland": true, "plasmashell": true, "dbus-daemon": true, "nogame": true,
}

// IsProtected reports whether an exe name must never be acted on.
func IsProtected(exe string) bool { return protected[strings.ToLower(exe)] }

// IsProtectedPath reports whether a full path is inside the Windows system directories.
func IsProtectedPath(path string) bool {
	p := strings.ToLower(strings.ReplaceAll(path, "/", `\`))
	for _, dir := range []string{`\windows\system32\`, `\windows\syswow64\`, `\windows\systemapps\`} {
		if strings.Contains(p, dir) {
			return true
		}
	}
	return IsProtected(ExeBase(path))
}
