//go:build windows

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

func TestMain(m *testing.M) {
	if os.Getenv("NOGAME_TEST_SLEEP") != "" { // a process for the tests to kill
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// Terminate leaves a process alone when its PID no longer names the process
// CreateTime was asked about (Windows reuses PIDs).
func TestTerminateChecksCreationTime(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "NOGAME_TEST_SLEEP=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	t.Cleanup(func() { cmd.Process.Kill() })
	pid := uint32(cmd.Process.Pid)
	w := Windows{}
	if _, err := w.CreateTime(pid); err != nil {
		t.Fatal(err)
	}
	// Pretend the process CreateTime saw started earlier: pid now names
	// another process, which must survive.
	createdMu.Lock()
	created[pid] = created[pid].Add(-time.Hour)
	createdMu.Unlock()
	if err := w.Terminate(pid); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
		t.Fatal("a process with a reused PID was killed")
	case <-time.After(300 * time.Millisecond):
	}
	// Asked about again, it is the same process and is killed.
	if _, err := w.CreateTime(pid); err != nil {
		t.Fatal(err)
	}
	if err := w.Terminate(pid); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("not killed")
	}
}

// monitorInfo is passed to GetMonitorInfoW, which checks cbSize: it must
// match MONITORINFO.
func TestMonitorInfoLayout(t *testing.T) {
	var mi monitorInfo
	if s, m, w, f := unsafe.Sizeof(mi), unsafe.Offsetof(mi.monitor), unsafe.Offsetof(mi.work), unsafe.Offsetof(mi.flags); s != 40 || m != 4 || w != 20 || f != 36 {
		t.Fatalf("MONITORINFO size %d, rcMonitor %d, rcWork %d, dwFlags %d; want 40, 4, 20, 36", s, m, w, f)
	}
}

// A renamed copy of a program still says what it was called in its file
// details, and Snapshot reports it.
func TestSnapshotReadsOriginalName(t *testing.T) {
	src := filepath.Join(windowsFolder(), "System32", "PING.EXE")
	if got := originalName(src); got != "ping.exe" {
		t.Fatalf("originalName(%s) = %q", src, got)
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	renamed := filepath.Join(t.TempDir(), "renamed.exe")
	if err := os.WriteFile(renamed, b, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(renamed, "-n", "30", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	procs, err := Windows{}.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range procs {
		if p.PID == uint32(cmd.Process.Pid) {
			if p.Exe != "renamed.exe" || p.Original != "ping.exe" {
				t.Fatalf("renamed copy: %+v", p)
			}
			return
		}
	}
	t.Fatal("not in the snapshot")
}

// Without a controller or a full-screen window the calls must not fail.
func TestActivityCalls(t *testing.T) {
	w := Windows{}
	w.GamepadInput()
	w.GamepadInput()
	w.FullScreen()
}

// The installed apps are read from this computer's Start Menu and App
// Paths: programs only, each once, with a name.
func TestInstalledAppsOnWindows(t *testing.T) {
	apps, err := InstalledApps()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, a := range apps {
		if a.Name == "" || filepath.Ext(a.Exe) != ".exe" || seen[a.Exe] {
			t.Errorf("%+v", a)
		}
		seen[a.Exe] = true
	}
	t.Logf("%d apps", len(apps))
}
