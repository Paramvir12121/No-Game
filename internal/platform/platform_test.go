package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestNativeController checks the real OS backend against this test process.
func TestNativeController(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		t.Skip("no native backend")
	}
	c := New()
	start := time.Now()
	procs, err := c.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("snapshot of %d processes took %v", len(procs), time.Since(start))
	self := uint32(os.Getpid())
	exe, _ := os.Executable()
	want := strings.ToLower(filepath.Base(exe))
	found := false
	for _, p := range procs {
		if p.PID == self {
			found = true
			if p.Exe != want && !strings.HasPrefix(want, p.Exe) {
				t.Errorf("own exe = %q, want %q", p.Exe, want)
			}
		}
	}
	if !found {
		t.Fatal("snapshot does not contain this process")
	}
	path, err := c.ImagePath(self)
	if err != nil || ExeBase(path) != want {
		t.Errorf("ImagePath = %q, %v", path, err)
	}
	ct, err := c.CreateTime(self)
	if err != nil || time.Since(ct) > time.Hour || time.Until(ct) > 5*time.Second {
		t.Errorf("CreateTime = %v, %v", ct, err)
	}
	c.ForegroundPID()
	c.IdleTime()
	if runtime.GOOS == "windows" {
		if _, err := c.Minimize(self); err != nil {
			t.Errorf("Minimize: %v", err)
		}
	}
}

func BenchmarkSnapshot(b *testing.B) {
	c := New()
	for i := 0; i < b.N; i++ {
		if _, err := c.Snapshot(); err != nil {
			b.Fatal(err)
		}
	}
}

func TestProtected(t *testing.T) {
	for _, s := range []string{"explorer.exe", "EXPLORER.EXE", "csrss.exe", "nogame.exe"} {
		if !IsProtected(s) {
			t.Errorf("%s should be protected", s)
		}
	}
	if !IsProtectedPath(`C:\Windows\System32\notepad.exe`) || IsProtectedPath(`D:\Games\steam.exe`) {
		t.Error("IsProtectedPath")
	}
	if ExeBase(`C:\Program Files\Steam\Steam.EXE`) != "steam.exe" {
		t.Error("ExeBase")
	}
}

func TestPrivateWindowMarkers(t *testing.T) {
	for _, c := range []struct {
		exe, name, class string
		want             bool
	}{
		{"chrome.exe", "Incognito", "AvatarToolbarButton", true},
		{"chrome.exe", "Incognito (2)", "", true},
		{"msedge.exe", "InPrivate", "", true},
		{"chrome.exe", "Inkognito", "AvatarToolbarButton", true},
		{"chrome.exe", "Navigation privée", "", true},
		{"brave.exe", "Private", "AvatarToolbarButton", true},    // Brave calls its window "Private"
		{"chrome.exe", "Paramvir", "AvatarToolbarButton", false}, // a normal profile
		{"chrome.exe", "Private", "AvatarToolbarButton", false},  // a profile named "Private"
		{"brave.exe", "Jane (Privat)", "AvatarToolbarButton", false},
		{"brave.exe", "Private", "ToolbarButton", false},         // an extension
		{"chrome.exe", "Privacy Badger", "ToolbarButton", false}, // an extension
		{"chrome.exe", "Reload", "ReloadButton", false},
		{"chrome.exe", "", "", false},
	} {
		if got := IsPrivateBadge(c.exe, c.name, c.class); got != c.want {
			t.Errorf("IsPrivateBadge(%q, %q, %q) = %v", c.exe, c.name, c.class, got)
		}
	}
	if !IsBrowser("Chrome.exe") || !IsBrowser("firefox.exe") || IsBrowser("code.exe") {
		t.Fatal("IsBrowser")
	}
}

func TestTitlePrivate(t *testing.T) {
	for title, want := range map[string]bool{
		"Cats — Mozilla Firefox Private Browsing":                true,
		"Cats — Navigation privée de Mozilla Firefox":            true,
		"Mozilla Firefox Private Browsing":                       true, // a new private window
		"Cats — LibreWolf (Private Browsing)":                    true,
		"New InPrivate tab - [InPrivate] - Microsoft\u200b Edge": true,
		"Cats - Google Chrome":                                   false,
		"Private equity explained - YouTube - Google Chrome":     false,
		"Cats — Mozilla Firefox":                                 false,
		// Only the part the browser adds counts, not the page's title.
		"Notes — Private messages - Google Chrome":                   false,
		"Datenschutz — Privatsphäre - Google Chrome":                 false,
		"Blog – privado - Brave":                                     false,
		"Private Browsing tips — Mozilla Firefox":                    false,
		"Using InPrivate - Microsoft Support - Microsoft\u200b Edge": false,
	} {
		if got := titlePrivate(title); got != want {
			t.Errorf("titlePrivate(%q) = %v", title, got)
		}
	}
}

func TestProtectedProcess(t *testing.T) {
	for _, c := range []struct {
		exe, path string
		want      bool
	}{
		{"dllhost.exe", `C:\Windows\System32\dllhost.exe`, true},
		{"explorer.exe", `C:\WINDOWS\explorer.exe`, true},
		{"textinputhost.exe", `C:\Windows\SystemApps\X_cw5n1h2txyewy\TextInputHost.exe`, true},
		{"svchost.exe", "", true}, // unknown path: by name
		{"steam.exe", "", false},
		{"svchost.exe", `D:\Games\svchost.exe`, false},
		{"explorer.exe", `C:\Users\kid\Desktop\explorer.exe`, false},
		{"nogame.exe", `C:\Games\nogame.exe`, false},
		{"game.exe", `D:\Games\Windows\System32\game.exe`, false}, // not the real Windows folder
		{"steam.exe", `C:\Program Files\Steam\steam.exe`, false},
		{"msmpeng.exe", `C:\ProgramData\Microsoft\Windows Defender\Platform\4.18\MsMpEng.exe`, true},
		{"sshd", "/usr/sbin/sshd", true},
		// Folders in the Windows folder that anyone can write to.
		{"game.exe", `C:\Windows\Temp\game.exe`, false},
		{"svchost.exe", `C:\Windows\Temp\svchost.exe`, false},
		{"game.exe", `C:\Windows\Tasks\game.exe`, false},
		{"game.exe", `C:\Windows\tracing\game.exe`, false},
		{"game.exe", `C:\Windows\Debug\game.exe`, false},
		{"game.exe", `C:\Windows\System32\Tasks\game.exe`, false},
		{"game.exe", `C:\Windows\System32\spool\drivers\color\game.exe`, false},
		{"game.exe", `C:\Windows\SysWOW64\Tasks\game.exe`, false},
		{"game.exe", `C:\Windows\Microsoft.NET\Framework64\v4.0.30319\Temporary ASP.NET Files\game.exe`, false},
		// Windows' own folders.
		{"systemsettings.exe", `C:\Windows\ImmersiveControlPanel\SystemSettings.exe`, true},
		{"tiworker.exe", `C:\Windows\WinSxS\amd64_x\TiWorker.exe`, true},
		{"trustedinstaller.exe", `C:\Windows\servicing\TrustedInstaller.exe`, true},
		{"mscorsvw.exe", `C:\Windows\Microsoft.NET\Framework64\v4.0.30319\mscorsvw.exe`, true},
		{"splwow64.exe", `\\?\C:\Windows\splwow64.exe`, true},
		{"x.exe", `C:\Windows\System32\spool\drivers\x64\3\x.exe`, true}, // a printer driver
	} {
		if got := ProtectedProcess(c.exe, c.path); got != c.want {
			t.Errorf("ProtectedProcess(%q, %q) = %v", c.exe, c.path, got)
		}
	}
	// No-Game's own program is protected, whatever its name, but not
	// everything in its folder: that may be one anyone can write to.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !ProtectedProcess(ExeBase(exe), exe) || !ProtectedProcess(ExeBase(exe), strings.ToUpper(exe)) {
		t.Error("the app's own program should be protected")
	}
	for _, name := range []string{"nogame.exe", "game.exe"} {
		if ProtectedProcess(name, filepath.Join(filepath.Dir(exe), name)) {
			t.Errorf("%s in the app's folder should not be protected", name)
		}
	}
}

// The Windows folder is the one Windows names: %SystemRoot% can be set to
// any folder by whoever starts the app. (Off Windows there is no other
// way to tell, and tests set it.)
func TestWindowsFolder(t *testing.T) {
	restore := SetWindowsFolder(`D:\Win`)
	if !IsProtectedPath(`D:\Win\System32\x.exe`) || IsProtectedPath(`C:\Windows\System32\x.exe`) {
		t.Error("SetWindowsFolder")
	}
	restore()
	if runtime.GOOS != "windows" {
		return
	}
	t.Setenv("SystemRoot", `C:\Users\kid\Games`)
	if IsProtectedPath(`C:\Users\kid\Games\System32\game.exe`) {
		t.Error("%SystemRoot% must not decide what is the Windows folder")
	}
}

func TestOriginalExe(t *testing.T) {
	for in, want := range map[string]string{
		"Steam.exe":             "steam.exe",
		"  Game.EXE \x00":       "game.exe",
		"chrome":                "chrome.exe",
		`C:\build\out\Game.exe`: "game.exe",
		"UnityPlayer.dll":       "unityplayer.dll",
		"NOTEPAD.EXE.MUI":       "notepad.exe",
		"":                      "",
		" ":                     "",
	} {
		if got := originalExe(in); got != want {
			t.Errorf("originalExe(%q) = %q, want %q", in, got, want)
		}
	}
}

// Original names are read only for processes new since the last snapshot,
// once per file, and the cache keeps only what the latest snapshot saw.
func TestOriginalNamesCache(t *testing.T) {
	opened, read := map[uint32]int{}, map[string]int{}
	paths := map[uint32]string{1: `C:\Games\Renamed.exe`, 2: `C:\Chrome\chrome.exe`, 3: `C:\Chrome\chrome.exe`}
	c := originalNames{
		path: func(pid uint32) string { opened[pid]++; return paths[pid] },
		read: func(p string) string {
			read[p]++
			if strings.HasSuffix(p, `renamed.exe`) {
				return "game.exe"
			}
			return "chrome.exe"
		},
	}
	snap := func(pids ...uint32) []Proc {
		var out []Proc
		for _, pid := range pids {
			out = append(out, Proc{PID: pid, Exe: ExeBase(paths[pid])})
		}
		c.fill(out)
		return out
	}
	got := snap(1, 2, 3, 4) // 4: can't be opened
	if got[0].Original != "game.exe" || got[1].Original != "chrome.exe" || got[2].Original != "chrome.exe" || got[3].Original != "" {
		t.Fatalf("originals %+v", got)
	}
	snap(1, 2, 3, 4)
	for pid, n := range opened {
		if want := map[bool]int{true: 2, false: 1}[pid == 4]; n != want {
			t.Errorf("pid %d opened %d times, want %d", pid, n, want)
		}
	}
	// One that can't be opened is asked a few times (it may be starting),
	// then left.
	for i := 0; i < pathTries+3; i++ {
		snap(1, 2, 3, 4)
	}
	if opened[4] != pathTries {
		t.Errorf("pid 4 asked %d times, want %d", opened[4], pathTries)
	}
	if read[`c:\chrome\chrome.exe`] != 1 || read[`c:\games\renamed.exe`] != 1 {
		t.Errorf("files read %v", read)
	}
	// A new copy of a running program isn't read again.
	paths[5] = paths[2]
	if got := snap(1, 2, 5); got[2].Original != "chrome.exe" || read[`c:\chrome\chrome.exe`] != 1 {
		t.Errorf("new copy: %+v, read %v", got, read)
	}
	// Exited processes and files drop out.
	snap(5)
	if len(c.byProc) != 1 || len(c.byPath) != 1 {
		t.Errorf("cache keeps %d processes, %d files", len(c.byProc), len(c.byPath))
	}
	// A PID reused by another program is asked about again.
	paths[5] = `C:\Games\Renamed.exe`
	if got := snap(5); got[0].Original != "game.exe" {
		t.Errorf("reused PID: %+v", got)
	}
}

// A program file replaced at the same path while a copy runs (renamed away,
// another copied in) is read again, not taken for the one before.
func TestOriginalNamesNewFileAtThePath(t *testing.T) {
	paths := map[uint32]string{1: `C:\Games\decoy.exe`}
	stamps := map[string]fileStamp{`c:\games\decoy.exe`: {size: 1}}
	originals := map[string]string{`c:\games\decoy.exe`: "notepad.exe"}
	c := originalNames{
		path: func(pid uint32) string { return paths[pid] },
		read: func(p string) string { return originals[p] },
		stat: func(p string) fileStamp { return stamps[p] },
	}
	c.fill([]Proc{{PID: 1, Exe: "decoy.exe"}})
	// The decoy's file is renamed away and the game copied to its path.
	paths[2] = paths[1]
	stamps[`c:\games\decoy.exe`] = fileStamp{size: 2}
	originals[`c:\games\decoy.exe`] = "game.exe"
	procs := []Proc{{PID: 1, Exe: "decoy.exe"}, {PID: 2, Exe: "decoy.exe"}}
	c.fill(procs)
	if procs[1].Original != "game.exe" {
		t.Fatalf("the new file: %q", procs[1].Original)
	}
}

// A file's stream, or a short name, doesn't pass for one of Windows' own.
func TestProtectedPathTricks(t *testing.T) {
	defer SetWindowsFolder(`C:\Windows`)()
	for _, p := range []string{`C:\Windows\Tasks:x.exe`, `C:\Windows\System32\Tasks:x.exe`,
		`C:\Windows\System32\TASKS_~1\x.exe`, `C:\Windows\Microsoft.NET\TEMPOR~1\x.exe`} {
		if IsProtectedPath(p) {
			t.Errorf("%s counts as Windows' own", p)
		}
	}
	if !IsProtectedPath(`C:\Windows\System32\notepad.exe`) {
		t.Error("notepad")
	}
	// Only short names count: a ~ in a user name is just a character.
	for name, want := range map[string]bool{"progra~1": true, "tasks_~1.exe": true, "ta4f2~12": true,
		"~bob": false, "bob~": false, "my~notes": false, "a~b.txt": false} {
		if shortName.MatchString(name) != want {
			t.Errorf("%s: short name %v", name, !want)
		}
	}
}
