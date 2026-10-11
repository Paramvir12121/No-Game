package system

import (
	"os"
	"testing"
	"time"
)

func TestSingleInstance(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	inst, ok, err := Acquire()
	if err != nil || !ok {
		t.Fatalf("first acquire: ok=%v err=%v", ok, err)
	}
	shown := make(chan struct{}, 1)
	inst.OnShowRequest(func() { shown <- struct{}{} })
	_, ok, err = Acquire()
	if err != nil || ok {
		t.Fatalf("second acquire must fail: ok=%v err=%v", ok, err)
	}
	if err := SignalShow(); err != nil {
		t.Fatal(err)
	}
	if AutostartSupported() { // Windows: the show event must reach the first instance
		select {
		case <-shown:
		case <-time.After(2 * time.Second):
			t.Fatal("show request not delivered")
		}
	}
	inst.Release()
	inst, ok, err = Acquire()
	if err != nil || !ok {
		t.Fatalf("acquire after release: ok=%v err=%v", ok, err)
	}
	inst.Release()
}

func TestPIDAliveAndRestartBudget(t *testing.T) {
	if !PIDAlive(os.Getpid()) {
		t.Fatal("own PID should be alive")
	}
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	os.MkdirAll(dir+"/"+AppName, 0o755)
	now := time.Now()
	for i := 0; i < maxRestarts; i++ {
		if !allowRestart(now) {
			t.Fatalf("restart %d should be allowed", i)
		}
	}
	if allowRestart(now) {
		t.Fatal("restart budget should be exhausted")
	}
	if !allowRestart(now.Add(restartWindow + time.Second)) {
		t.Fatal("budget should recover after the window")
	}
	MarkCleanExit()
	if !cleanExitMarked() {
		t.Fatal("marker not written")
	}
	ClearCleanExit()
	if cleanExitMarked() {
		t.Fatal("marker not cleared")
	}
}
