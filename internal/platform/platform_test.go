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
	} {
		if got := ProtectedProcess(c.exe, c.path); got != c.want {
			t.Errorf("ProtectedProcess(%q, %q) = %v", c.exe, c.path, got)
		}
	}
	// The app's own folder protects its own name.
	exe, _ := os.Executable()
	if !ProtectedProcess("nogame.exe", filepath.Join(filepath.Dir(exe), "nogame.exe")) {
		t.Error("nogame.exe in the app's folder should be protected")
	}
}
