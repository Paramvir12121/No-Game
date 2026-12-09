package mobile

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/store"
)

type heard struct {
	mu   sync.Mutex
	what []string
}

func (h *heard) Changed(what string) {
	h.mu.Lock()
	h.what = append(h.what, what)
	h.mu.Unlock()
}

func (h *heard) saw(what string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, w := range h.what {
		if w == what {
			return true
		}
	}
	return false
}

func timerOf(t *testing.T, c *Core) app.TimerView {
	t.Helper()
	var tm app.TimerView
	if err := json.Unmarshal([]byte(c.TimerJSON()), &tm); err != nil {
		t.Fatal(err)
	}
	return tm
}

// The phone's core: it opens as an Android device, runs the same timer as
// the desktop (start, pause, stop), tells the listener, gives today's
// numbers, and on reopening resumes a running session.
func TestCore(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir, "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	h := &heard{}
	c.SetListener(h)

	id, err := c.DeviceID()
	if err != nil || len(id) != 32 {
		t.Fatalf("device id %q %v", id, err)
	}
	if self, _ := c.st.Self(); self.Kind != store.DeviceAndroid || self.Name != "Pixel 8" {
		t.Fatalf("this device %+v", self)
	}

	if tm := timerOf(t, c); tm.Phase != "idle" || tm.Next != "focus" || tm.Running || tm.Mode != "pomodoro" || tm.NextMs != 25*60_000 {
		t.Fatalf("idle: %+v", tm)
	}
	if err := c.Command(CmdStart, 0); err != nil {
		t.Fatal(err)
	}
	tm := timerOf(t, c)
	if tm.Phase != "focus" || !tm.Running || tm.RemainingMs <= 0 || tm.StartedAt == 0 || tm.LongEvery != 4 {
		t.Fatalf("started: %+v", tm)
	}
	for deadline := time.Now().Add(2 * time.Second); !h.saw("timer"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the listener didn't hear the timer start")
		}
	}
	if err := c.Command(CmdPause, 0); err != nil {
		t.Fatal(err)
	}
	if tm := timerOf(t, c); !tm.Paused || tm.Running {
		t.Fatalf("paused: %+v", tm)
	}
	if err := c.Command("dance", 0); err == nil {
		t.Fatal("an unknown command was taken")
	}

	var today Today
	js, err := c.TodayJSON()
	if err != nil || json.Unmarshal([]byte(js), &today) != nil || today.GoalSec == 0 {
		t.Fatalf("today %q %v", js, err)
	}

	// Closed and opened again (the app killed and started): the session
	// is still there, paused.
	c.Close()
	c.Close() // twice is harmless
	c, err = Open(dir, "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if tm := timerOf(t, c); tm.Phase != "focus" || !tm.Paused {
		t.Fatalf("after reopening: %+v", tm)
	}
	if err := c.Command(CmdStop, 0); err != nil {
		t.Fatalf("stop: %v (nothing blocks on a phone that hasn't synced)", err)
	}
	if tm := timerOf(t, c); tm.Phase != "idle" {
		t.Fatalf("stopped: %+v", tm)
	}
}

// What the phone's core may never pull in, built for Android: the desktop
// UI and its toolkit (Fyne), the audio output (oto, which needs cgo
// there), Fyne's resources.
func TestCoreLeavesTheDesktopOut(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	cmd := exec.Command("go", "list", "-deps", ".")
	cmd.Env = append(os.Environ(), "GOOS=android", "GOARCH=arm64", "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, dep := range strings.Fields(string(out)) {
		for _, bad := range []string{"fyne.io/", "github.com/ebitengine/oto", "nogame/internal/ui"} {
			if strings.HasPrefix(dep, bad) {
				t.Errorf("the phone's core depends on %s", dep)
			}
		}
		if dep == "nogame/assets" {
			t.Error("the phone's core depends on nogame/assets (Fyne's resources)")
		}
	}
}

// Once focus blocks (the desktop's settings, by sync) and blocking's
// protection asks for an unlock, the phone can't stop a focus session:
// it would switch off the desktop's blocking with no unlock.
func TestStopRefusedWhenFocusBlocks(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir + "/nogame.db")
	if err != nil {
		t.Fatal(err)
	}
	l, err := st.SaveBlockList(model.BlockList{Name: "Games", Rules: []model.BlockRule{{Kind: model.RuleExeName, Value: "steam.exe"}}})
	if err != nil {
		t.Fatal(err)
	}
	set := model.DefaultSettings()
	set.FocusBlockListID = l.ID
	if set.ProtectionLevel == model.LevelNone {
		t.Fatal("the default protection asks for nothing; pick a level for this test")
	}
	if err := st.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	st.Close()

	c, err := Open(dir, "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Command(CmdStart, 0); err != nil {
		t.Fatal(err)
	}
	if err := c.Command(CmdStop, 0); err == nil {
		t.Fatal("the phone stopped a blocking session without the unlock")
	}
	if err := c.Command(CmdSkip, 0); err == nil {
		t.Fatal("the phone skipped a blocking session without the unlock")
	}
	if tm := timerOf(t, c); tm.Phase != "focus" {
		t.Fatalf("the session ended: %+v", tm)
	}
}
