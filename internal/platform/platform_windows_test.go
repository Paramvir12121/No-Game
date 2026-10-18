//go:build windows

package platform

import (
	"os"
	"os/exec"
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

// Without a controller or a full-screen window the calls must not fail.
func TestActivityCalls(t *testing.T) {
	w := Windows{}
	w.GamepadInput()
	w.GamepadInput()
	w.FullScreen()
}
