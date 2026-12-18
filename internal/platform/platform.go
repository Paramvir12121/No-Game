// Package platform is the only place that talks to the operating system
// about processes and windows. Everything else uses the Controller interface,
// so the engine can be unit-tested with Fake on any OS.
package platform

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrUnsupported is returned for operations the OS backend cannot do.
var ErrUnsupported = errors.New("not supported on this platform")

// Proc is one entry of a process snapshot.
type Proc struct {
	PID  uint32
	PPID uint32
	Exe  string // lower-case image name, e.g. "steam.exe"
	// Original is the lower-case name the program's file details give
	// (its version information's original file name, e.g. "steam.exe"),
	// "" if it has none or it couldn't be read. Renaming the file doesn't
	// change it, so a name rule still finds a renamed copy.
	Original string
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
	// ScreenRoom is the room on the screen the app's window is on (less
	// the taskbar), in pixels; ok false where it can't be known. Called
	// from the window's thread.
	ScreenRoom() (w, h int, ok bool)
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
	"nogame.exe": true, "voxel-study.exe": true,
	// Unix equivalents so local runs on Linux cannot hurt the session either.
	"init": true, "systemd": true, "sshd": true, "xorg": true, "xvfb": true, "gnome-shell": true, "kwin_x11": true,
	"kwin_wayland": true, "plasmashell": true, "dbus-daemon": true, "nogame": true, "voxel-study": true,
}

// IsProtected reports whether an exe name is one that must never be acted
// on. A name alone can be faked (a game renamed svchost.exe): when the
// process's path is known, use ProtectedProcess.
func IsProtected(exe string) bool { return protected[strings.ToLower(exe)] }

// ProtectedProcess reports whether a running process must be left alone.
// Windows' own programs are (in System32, SysWOW64, SystemApps,
// explorer.exe, …), whatever their name, so a name or pattern rule like
// "*host*.exe" cannot hit dllhost.exe; so is No-Game itself. A protected
// name only counts where that program really lives, so a game renamed
// svchost.exe or nogame.exe in its own folder can still be blocked.
// imagePath is "" when it could not be read; the name decides then, erring
// on the safe side.
func ProtectedProcess(exe, imagePath string) bool {
	if imagePath == "" {
		return IsProtected(exe)
	}
	return IsProtectedPath(imagePath)
}

// IsProtectedPath reports whether the program at path must never be acted
// on: it is one of Windows' own (see inSystemFolder), it is No-Game itself,
// or it has a protected name and is where that program is installed.
func IsProtectedPath(path string) bool {
	p := normPath(longPath(path))
	if isSelf(p) { // exactly No-Game's own path: whatever is in it (a user name with ~)
		return true
	}
	// A file's stream (C:\Windows\Tasks:x.exe) or a short name left
	// unexpanded (TASKS_~1) would get round the folder checks below, and
	// Windows' own programs have neither.
	if strings.Contains(p[min(2, len(p)):], ":") || slices.ContainsFunc(strings.Split(p, `\`), shortName.MatchString) {
		return false
	}
	if inSystemFolder(p) {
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

// shortName is a short (8.3) file name, as Windows makes them: up to six
// characters, ~ and a number, and an extension (PROGRA~1, TASKS_~1.EXE).
var shortName = regexp.MustCompile(`^[^.]{1,6}~[0-9]{1,6}(\.[^.]{1,3})?$`)

// systemFolders are the folders in the Windows folder that hold Windows'
// own programs, and that only Windows can write to. Others there, like
// Temp, Tasks, tracing or Debug, can be written to by anyone, so a program
// copied into one would not be left alone just for being there.
var systemFolders = map[string]bool{
	"system32": true, "syswow64": true, "systemapps": true, "winsxs": true, "immersivecontrolpanel": true,
	"servicing": true, "microsoft.net": true, "printdialog": true, "uus": true,
}

// writableSystemFolders are folders inside System32 and SysWOW64 that
// anyone can write to. (In Microsoft.NET, "Temporary ASP.NET Files" is.)
var writableSystemFolders = []string{`tasks\`, `tasks_migrated\`, `spool\printers\`, `spool\servers\`,
	`spool\drivers\color\`, `com\dmp\`, `fxstmp\`, `microsoft\crypto\rsa\machinekeys\`}

// inSystemFolder reports whether p (from normPath) is a file directly in
// the Windows folder (explorer.exe) or in one of its systemFolders.
func inSystemFolder(p string) bool {
	root := strings.TrimSuffix(systemRoot(), `\`)
	if !inDir(p, root) {
		return false
	}
	folder, rest, sub := strings.Cut(p[len(root)+1:], `\`)
	if !sub {
		return true
	}
	if !systemFolders[folder] {
		return false
	}
	for _, w := range writableSystemFolders {
		if strings.HasPrefix(rest, w) {
			return false
		}
	}
	return !strings.Contains(rest, `\temporary asp.net files\`)
}

// InWindowsFolder returns where in the Windows folder (the folder itself,
// System32 or SysWOW64) a program named exe is installed, if it is. That
// copy is never acted on (see IsProtectedPath), so a name rule only catches
// copies that run from somewhere else.
func InWindowsFolder(exe string) (string, bool) {
	if exe == "" || strings.ContainsAny(exe, `/\`) {
		return "", false
	}
	root := windowsFolder()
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

// folders are where Windows says its folders are, "" where it couldn't
// say. Each OS has its osFolders; off Windows they are all "".
type folders struct{ windows, programFiles, programData string }

// knownDir is a folder as Windows says it is (known), failing that (as
// always off Windows) the environment variable env, or def.
func knownDir(known, env, def string) string {
	if known != "" {
		return known
	}
	if v := os.Getenv(env); v != "" {
		return v
	}
	return def
}

var windowsOverride atomic.Pointer[string]

// SetWindowsFolder makes dir the Windows folder until restore is called.
// It is for tests: otherwise, on Windows, it is where Windows says, never
// %SystemRoot%, which whoever starts the app could point at a folder of
// their own to have everything in it left alone.
func SetWindowsFolder(dir string) (restore func()) {
	old := windowsOverride.Swap(&dir)
	return func() { windowsOverride.Store(old) }
}

// windowsFolder is the Windows folder, e.g. C:\Windows.
func windowsFolder() string {
	if d := windowsOverride.Load(); d != nil {
		return *d
	}
	return knownDir(osFolders().windows, "SystemRoot", `C:\Windows`)
}

// systemRoot is the Windows folder, from normPath, with short names
// expanded as the paths compared with it are (IsProtectedPath).
func systemRoot() string { return normPath(longPath(windowsFolder())) }

// trustedDirs are where programs with protected names really live, besides
// the Windows folder: Windows Defender and, for local runs on Linux, the
// system folders.
func trustedDirs() []string {
	f := osFolders()
	return []string{
		normPath(longPath(knownDir(f.programFiles, "ProgramFiles", `C:\Program Files`))) + `\windows defender`,
		normPath(longPath(knownDir(f.programData, "ProgramData", `C:\ProgramData`))) + `\microsoft\windows defender`,
		`\usr`, `\bin`, `\sbin`, `\lib`, `\lib64`,
	}
}

// selfPaths are No-Game's own program, as started and with links and short
// names resolved; the app and its watchdog both run from it. Only that
// file is left alone, not everything in its folder, which may be one
// anyone can write to.
var selfPaths = sync.OnceValue(func() []string {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	out := []string{normPath(exe)}
	add := func(p string) {
		if p = normPath(p); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	add(longPath(exe))
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		add(real)
	}
	return out
})

func isSelf(p string) bool { return slices.Contains(selfPaths(), p) }

// originalExe tidies a name from a program's file details the way
// Proc.Original keeps it: the file name only, in lower case, with .exe
// added when it has no extension ("Steam" → "steam.exe"). Windows' own
// programs give the name of their language file ("NOTEPAD.EXE.MUI").
func originalExe(v string) string {
	v = strings.TrimSpace(strings.TrimRight(v, "\x00"))
	if v == "" {
		return ""
	}
	v = strings.ToLower(path.Base(strings.ReplaceAll(v, `\`, "/")))
	v = strings.TrimSuffix(v, ".mui")
	if v == "." || v == "/" || v == "" {
		return ""
	}
	if path.Ext(v) == "" {
		v += ".exe"
	}
	return v
}

// originalNames fills in Proc.Original for snapshots. Reading it means
// opening the process for its path and the file for its details, so only
// processes the previous snapshot didn't have are opened, and a file is
// read once while any copy of it runs (a browser starts dozens). It keeps
// only what the latest snapshot saw, so it doesn't grow.
type originalNames struct {
	path func(pid uint32) string     // a process's full path, "" if unknown
	read func(path string) string    // a file's original name (originalExe), "" if none
	stat func(path string) fileStamp // when the file last changed; nil: not checked

	mu     sync.Mutex
	byProc map[procKey]procFile
	byPath map[string]pathInfo // lower-case path → what was read there
}

// fileStamp tells a file from another put at the same path since: a
// running program's file can be renamed, and another copied in its place.
type fileStamp struct {
	//lint:ignore U1000 set and compared on Windows (platform_windows.go)
	mod  time.Time
	size int64
}

type pathInfo struct {
	original string
	stamp    fileStamp
}

// pathTries is how many snapshots a process whose path can't be read is
// asked again: reading it can fail while the process is starting.
const pathTries = 5

// procKey names a process across snapshots. Windows reuses PIDs, but
// seldom for a process with the same parent and name.
type procKey struct {
	pid, ppid uint32
	exe       string
}

type procFile struct {
	path, original string
	tries          int // snapshots its path was asked for
}

func (c *originalNames) fill(procs []Proc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	byProc := make(map[procKey]procFile, len(procs))
	byPath := make(map[string]pathInfo, len(c.byPath))
	for i := range procs {
		p := &procs[i]
		k := procKey{p.PID, p.PPID, p.Exe}
		f, seen := c.byProc[k]
		// One that couldn't be opened is asked again a few times.
		if !seen || (f.path == "" && f.tries < pathTries) {
			f.tries++
			f.path = strings.ToLower(c.path(p.PID))
			if f.path != "" {
				var stamp fileStamp
				if c.stat != nil {
					stamp = c.stat(f.path)
				}
				info, known := byPath[f.path]
				if !known {
					info, known = c.byPath[f.path]
				}
				if !known || info.stamp != stamp {
					info = pathInfo{original: c.read(f.path), stamp: stamp}
				}
				f.original = info.original
				byPath[f.path] = info
			}
		}
		if f.path != "" {
			if _, ok := byPath[f.path]; !ok {
				byPath[f.path] = c.byPath[f.path]
			}
		}
		byProc[k] = f
		p.Original = f.original
	}
	c.byProc, c.byPath = byProc, byPath
}

// statFile is a file's fileStamp (zero if it can't be read).
//
//lint:ignore U1000 used on Windows (platform_windows.go)
func statFile(path string) fileStamp {
	fi, err := os.Stat(path)
	if err != nil {
		return fileStamp{}
	}
	return fileStamp{mod: fi.ModTime(), size: fi.Size()}
}
