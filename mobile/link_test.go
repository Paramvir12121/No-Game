package mobile

import (
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"nogame/internal/app"
	"nogame/internal/platform"
	"nogame/internal/store"
	"nogame/internal/syncer"
)

// desktopService is a desktop's service (blocking seeded, protection on,
// as a new desktop has), paired with a new phone core.
func desktopService(t *testing.T) (*app.Service, *Core) {
	t.Helper()
	desk, _, c := desktopAndStore(t)
	return desk, c
}

// desktopAndStore is desktopService with the desktop's store.
func desktopAndStore(t *testing.T) (*app.Service, *store.Store, *Core) {
	t.Helper()
	oldPort, oldAddrs := app.SyncPort, app.SyncAddrs
	app.SyncPort = 0
	app.SyncAddrs = func(port int) []string { return []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(port))} }
	t.Cleanup(func() { app.SyncPort, app.SyncAddrs = oldPort, oldAddrs })
	st, err := store.Open(t.TempDir() + "/desk.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	desk, err := app.New(app.Options{Store: st, Controller: platform.NewFake(), DeviceName: "Home PC"})
	if err != nil {
		t.Fatal(err)
	}
	invite, err := desk.PairPhone(func(string, string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(desk.Shutdown)
	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	if _, err := c.Pair(invite); err != nil {
		t.Fatal(err)
	}
	return desk, st, c
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited for %s", what)
		}
	}
}

// Linked, the phone's timer is the desktop's: a session started on the
// desktop shows at once, the phone's pause pauses it there, and a stop
// the desktop's protection needs its unlock for is refused with the
// reason. Unlinked, the phone runs its own timer.
func TestLinkedTimer(t *testing.T) {
	desk, c := desktopService(t)
	c.StartLink()
	waitFor(t, "the link", c.Linked)
	if tm := timerOf(t, c); !tm.Remote || tm.Phase != "idle" {
		t.Fatalf("linked, idle: %+v", tm)
	}

	// Started on the desktop: on the phone at once.
	if err := desk.TimerCommand(app.CmdStart, 0, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the desktop's session on the phone", func() bool { return timerOf(t, c).Phase == "focus" })
	tm := timerOf(t, c)
	if !tm.Running || tm.RemainingMs <= 0 || tm.StartedBy != "" {
		t.Fatalf("the desktop's session: %+v", tm)
	}

	// Paused from the phone: paused on the desktop.
	if err := c.Command(CmdPause, 0); err != nil {
		t.Fatal(err)
	}
	if !desk.Focus().Paused {
		t.Fatal("the phone's pause didn't reach the desktop")
	}
	if !timerOf(t, c).Paused {
		t.Fatal("the phone doesn't show it paused")
	}

	// The desktop blocks during focus and its protection asks for an
	// unlock to stop: the phone can't.
	err := c.Command(CmdStop, 0)
	if err == nil || !strings.Contains(err.Error(), "unlock") {
		t.Fatalf("a protected stop from the phone: %v", err)
	}
	if desk.Focus().Phase != "focus" {
		t.Fatal("the desktop's session ended")
	}

	// Unlinked: the phone's own timer.
	c.StopLink()
	if c.Linked() {
		t.Fatal("still linked")
	}
	var own map[string]any
	json.Unmarshal([]byte(c.TimerJSON()), &own)
	if own["remote"] == true {
		t.Fatalf("unlinked, it still shows the desktop's: %v", own)
	}
}

// A session started from the phone runs on the desktop, which says the
// phone started it (and the phone shows the same).
func TestStartedFromThePhone(t *testing.T) {
	desk, c := desktopService(t)
	c.StartLink()
	waitFor(t, "the link", c.Linked)
	if err := c.Command(CmdStart, 0); err != nil {
		t.Fatal(err)
	}
	if v := desk.TimerView(time.Now()); v.Phase != "focus" || v.StartedBy != "Pixel 8" {
		t.Fatalf("on the desktop: %+v", v)
	}
	// The phone shows it as its own doing: no "started on" itself.
	if tm := timerOf(t, c); tm.Phase != "focus" || tm.StartedBy != "" || !tm.Remote {
		t.Fatalf("on the phone: %+v", tm)
	}
	if c.svc.Focus().Active() {
		t.Fatal("the phone ran a session of its own too")
	}
}

// The phone switches the timer between Pomodoro and Flow: its own when
// unlinked, the desktop's when linked; not while a session runs.
func TestSetMode(t *testing.T) {
	desk, c := desktopService(t)
	if err := c.Command(CmdSetMode, 1); err != nil {
		t.Fatal(err)
	}
	if tm := timerOf(t, c); tm.Mode != "flow" {
		t.Fatalf("unlinked: %s", tm.Mode)
	}
	c.StartLink()
	waitFor(t, "the link", c.Linked)
	if err := c.Command(CmdSetMode, 1); err != nil {
		t.Fatal(err)
	}
	if desk.TimerView(time.Now()).Mode != "flow" {
		t.Fatal("the desktop's timer wasn't switched")
	}
	waitFor(t, "flow on the phone", func() bool { return timerOf(t, c).Mode == "flow" })
	desk.FocusStart(0)
	if err := c.Command(CmdSetMode, 0); err == nil {
		t.Fatal("switched while a session runs")
	}
}

// A long Flow focus on the desktop changes nothing for minutes at a time:
// the line only says it's still there. The phone must keep showing the
// desktop's running timer all the same, not fall back to its own (idle)
// one as if the link had gone.
func TestQuietLinkStaysLinked(t *testing.T) {
	oldKeep, oldStale := syncer.KeepAlive, staleAfter
	syncer.KeepAlive, staleAfter = 100*time.Millisecond, 400*time.Millisecond
	t.Cleanup(func() { syncer.KeepAlive, staleAfter = oldKeep, oldStale })

	desk, c := desktopService(t)
	if err := desk.TimerCommand(app.CmdSetMode, 1, ""); err != nil { // Flow
		t.Fatal(err)
	}
	if err := desk.TimerCommand(app.CmdStart, 0, ""); err != nil {
		t.Fatal(err)
	}
	c.StartLink()
	waitFor(t, "the link", c.Linked)
	waitFor(t, "the desktop's session on the phone", func() bool { return timerOf(t, c).Phase == "focus" })

	// Nothing changes on the desktop for well past staleAfter.
	time.Sleep(3 * staleAfter)
	if !c.Linked() {
		t.Fatal("a quiet link was taken as gone")
	}
	if tm := timerOf(t, c); !tm.Remote || tm.Phase != "focus" || !tm.Running || tm.Mode != "flow" {
		t.Fatalf("after a quiet while the phone shows: %+v", tm)
	}
}

// What Voxel Study's villager does on the computer reaches the phone with
// the timer, linked, and again when it changes.
func TestVillagerReachesThePhone(t *testing.T) {
	desk, st, c := desktopAndStore(t)
	say := func(v string) {
		t.Helper()
		if err := st.SetSharedSetting("voxel_villager", json.RawMessage(v), store.AppVoxel, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	say(`{"activity":"mining","rests":false}`)
	desk.Start()
	c.StartLink()
	waitFor(t, "mining on the phone", func() bool { return timerOf(t, c).Villager == "mining" })
	say(`{"activity":"beekeeping","rests":true}`)
	waitFor(t, "beekeeping, resting", func() bool { v := timerOf(t, c); return v.Villager == "beekeeping" && v.VillagerRests })
}
