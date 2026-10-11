//go:build linux || windows

package enforcer

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/policy"
)

// TestRealProcessIsKilled starts a real process and checks the enforcer
// kills it through the OS backend within two seconds.
func TestRealProcessIsKilled(t *testing.T) {
	name, args := "sleep", []string{"30"}
	exe := "sleep"
	if runtime.GOOS == "windows" {
		name, args, exe = "ping", []string{"-n", "30", "127.0.0.1"}, "ping.exe"
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start %s: %v", name, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer cmd.Process.Kill()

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
