// Package platform is the only place that talks to the operating system
// about processes and windows. Everything else uses the Controller interface,
// so the engine can be unit-tested with Fake on any OS.
package platform

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	// GamepadInput reports whether a game controller is in use: moved or
	// pressed since the last call, or held now. IdleTime doesn't see it.
	// It must be cheap: it runs every sample.
	GamepadInput() bool
	// FullScreen reports whether the focused window fills its monitor (a
	// game, a video), the desktop and this app aside.
	FullScreen() bool
	// OnBattery reports whether the computer runs on its battery.
	OnBattery() bool
	// ReduceMotion reports whether the system asks for fewer animations
	// (Windows: "Animation effects" off).
	ReduceMotion() bool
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

// IsProtected reports whether an exe name is one that must never be acted
// on. A name alone can be faked (a game renamed svchost.exe): when the
// process's path is known, use ProtectedProcess.
func IsProtected(exe string) bool { return protected[strings.ToLower(exe)] }

// ProtectedProcess reports whether a running process must be left alone.
// Everything in the Windows folder is (System32, SysWOW64, SystemApps,
// explorer.exe, …), whatever its name, so a name or pattern rule like
// "*host*.exe" cannot hit dllhost.exe. A protected name only counts where
// that program really lives, so a game renamed svchost.exe or nogame.exe in
// its own folder can still be blocked. imagePath is "" when it could not be
// read; the name decides then, erring on the safe side.
func ProtectedProcess(exe, imagePath string) bool {
	if imagePath == "" {
		return IsProtected(exe)
	}
	return IsProtectedPath(imagePath)
}

// IsProtectedPath reports whether the program at path must never be acted
// on: it is in the Windows folder, or it has a protected name and is where
// that program is installed.
func IsProtectedPath(path string) bool {
	p := normPath(path)
	if inDir(p, systemRoot()) {
		return true
	}
	if !IsProtected(ExeBase(path)) {
		return false
	}
	for _, dir := range trustedDirs() {
		if inDir(p, dir) {
			return true
		}
	}
	return false
}

// InWindowsFolder returns where in the Windows folder (the folder itself,
// System32 or SysWOW64) a program named exe is installed, if it is. That
// copy is never acted on (see IsProtectedPath), so a name rule only catches
// copies that run from somewhere else.
func InWindowsFolder(exe string) (string, bool) {
	if exe == "" || strings.ContainsAny(exe, `/\`) {
		return "", false
	}
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	for _, dir := range []string{filepath.Join(root, "System32"), filepath.Join(root, "SysWOW64"), root} {
		// Windows ignores case; lower case finds them elsewhere too.
		if fi, err := os.Stat(filepath.Join(dir, strings.ToLower(exe))); err == nil && fi.Mode().IsRegular() {
			return dir, true
		}
	}
	return "", false
}

// normPath lower-cases a path and uses backslashes, without a \\?\ prefix.
func normPath(path string) string {
	p := strings.ToLower(strings.ReplaceAll(path, "/", `\`))
	return strings.TrimPrefix(p, `\\?\`)
}

func inDir(p, dir string) bool {
	return dir != "" && strings.HasPrefix(p, strings.TrimSuffix(dir, `\`)+`\`)
}

func envDir(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return normPath(v)
	}
	return normPath(def)
}

// systemRoot is the Windows folder (%SystemRoot%).
func systemRoot() string { return envDir("SystemRoot", `C:\Windows`) }

// trustedDirs are where programs with protected names really live, besides
// the Windows folder: Windows Defender, this app's own folder (nogame.exe,
// its watchdog) and, for local runs on Linux, the system folders.
func trustedDirs() []string {
	dirs := []string{
		envDir("ProgramFiles", `C:\Program Files`) + `\windows defender`,
		envDir("ProgramData", `C:\ProgramData`) + `\microsoft\windows defender`,
		`\usr`, `\bin`, `\sbin`, `\lib`, `\lib64`,
	}
	if d := selfDir(); d != "" {
		dirs = append(dirs, d)
	}
	return dirs
}

var selfDir = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return normPath(filepath.Dir(exe))
})
