//go:build linux || windows

package enforcer

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/policy"
)

// TestMain lets the test binary stand in for a game: run with
// NOGAME_SLEEPER=1 it just waits.
func TestMain(m *testing.M) {
	if os.Getenv("NOGAME_SLEEPER") == "1" {
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// TestRealProcessIsKilled starts a real process and checks the enforcer
// kills it through the OS backend within two seconds. The process is a
// copy of this test binary in a folder of its own: Windows' own programs
// (ping.exe, in System32) are protected and never killed.
func TestRealProcessIsKilled(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Skipf("no test binary: %v", err)
	}
	exe := "ng-sleeper"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	path := filepath.Join(t.TempDir(), exe)
	if err := copyFile(self, path); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path)
	cmd.Env = append(os.Environ(), "NOGAME_SLEEPER=1")
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start %s: %v", path, err)
	}
	done := make(chan struct{}) // closed when it exits
	go func() { cmd.Wait(); close(done) }()
	defer func() {
		// Gone before the temporary folder is removed (Windows can't
		// delete a running program).
		cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}()

	now := time.Now()
	in := policy.Input{
		Lists:  map[int64]model.BlockList{1: {ID: 1, Rules: []model.BlockRule{{Value: exe}}}},
		Manual: &policy.ManualInput{ListID: 1, Action: model.ActionTerminate, Until: now.Add(time.Hour)},
	}
	var events []Event
	e := New(Options{
		Controller: platform.New(),
		Resolve:    func(t time.Time) policy.Policy { in.Now = t; return policy.Resolve(in) },
		OnEvent:    func(ev Event) { events = append(events, ev) },
		SelfPID:    uint32(os.Getpid()),
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		e.Tick()
		select {
		case <-done:
			found := false
			for _, ev := range events {
				if ev.PID == uint32(cmd.Process.Pid) && ev.OK {
					found = true
				}
			}
			if !found {
				t.Fatalf("process died but no OK event for it: %+v", events)
			}
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	t.Fatal("process was not killed within 2s")
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
