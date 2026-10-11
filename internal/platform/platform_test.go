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
