package system

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// tempHome points the data and log folders at a new folder, and returns
// it. It stops the test if they still lead elsewhere: the tests write
// there, and must never touch real data.
func tempHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, v := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "HOME"} {
		t.Setenv(v, dir)
	}
	for _, f := range []func() (string, error){DataDir, LogDir} {
		p, err := f()
		if err != nil {
			t.Fatal(err)
		}
		if rel, err := filepath.Rel(dir, p); err != nil || !filepath.IsLocal(rel) {
			t.Fatalf("the test's data would be in %s, outside its folder %s", p, dir)
		}
	}
	return dir
}

func TestSingleInstance(t *testing.T) {
	tempHome(t)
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
	dir := tempHome(t)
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
	// Times in the future, written into the file to stop restarts, don't
	// count.
	later := now.Add(10 * restartWindow)
	b, _ := json.Marshal([]time.Time{later.Add(2 * time.Minute), later.Add(time.Hour), later.Add(1000 * time.Hour)})
	if err := os.WriteFile(filepath.Join(dir, AppName, restartsFile), b, 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxRestarts; i++ {
		if !allowRestart(later) {
			t.Fatalf("restart %d: times in the future must not use up the budget", i)
		}
	}
	if allowRestart(later) {
		t.Fatal("restart budget should be exhausted")
	}
	MarkCleanExit()
	if !cleanExitMarked(os.Getpid()) {
		t.Fatal("marker not written")
	}
	ClearCleanExit()
	if cleanExitMarked(os.Getpid()) {
		t.Fatal("marker not cleared")
	}
}

// Quitting and starting again at once: the new instance clears its own
// marker, not the one the old instance's watchdog is about to read.
func TestCleanExitMarkerIsPerProcess(t *testing.T) {
	dir := tempHome(t)
	os.MkdirAll(dir+"/"+AppName, 0o755)
	markCleanExit(111)              // the old instance quits
	clearCleanExit(222, time.Now()) // a new one starts at once
	if !cleanExitMarked(111) {
		t.Fatal("the old instance's watchdog must still see its clean exit")
	}
	if cleanExitMarked(222) || cleanExitMarked(333) {
		t.Fatal("other instances didn't quit cleanly")
	}
	clearCleanExit(222, time.Now().Add(2*time.Minute)) // much later
	if cleanExitMarked(111) {
		t.Fatal("old markers are cleaned up")
	}
	MarkCleanExitAll() // the installer is stopping whatever runs
	if !cleanExitMarked(444) {
		t.Fatal("the installer's marker counts for any instance")
	}
	clearCleanExit(555, time.Now())
	if cleanExitMarked(444) {
		t.Fatal("cleared at the next start")
	}
}

// A watchdog that dies as soon as it starts isn't replaced in a tight loop.
func TestGuardBacksOff(t *testing.T) {
	var mu sync.Mutex
	spawns := 0
	g := newGuard(func() (int, error) {
		mu.Lock()
		defer mu.Unlock()
		spawns++
		return 1000 + spawns, nil
	}, func(int) {}, 20*time.Millisecond)
	go g.loop()
	time.Sleep(300 * time.Millisecond)
	g.Stop()
	mu.Lock()
	defer mu.Unlock()
	// 20 + 40 + 80 + 160 ms: about 5 in 300 ms.
	if spawns < 2 || spawns > 6 {
		t.Fatalf("%d watchdogs started in 300 ms", spawns)
	}
}

func TestWaitForExit(t *testing.T) {
	if WaitForExit(os.Getpid(), 150*time.Millisecond) {
		t.Fatal("this process hasn't exited")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if !WaitForExit(cmd.Process.Pid, time.Second) {
		t.Fatal("the child has exited")
	}
}
