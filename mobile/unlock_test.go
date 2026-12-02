package mobile

import (
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nogame/internal/app"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// clockedDesktop is desktopService with a clock the test moves on: the
// countdown before an unlock is waited out without waiting.
func clockedDesktop(t *testing.T) (*app.Service, *Core, func(time.Duration)) {
	t.Helper()
	var mu sync.Mutex
	at := time.Now()
	now := func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	move := func(d time.Duration) { mu.Lock(); at = at.Add(d); mu.Unlock() }
	oldPort, oldAddrs := app.SyncPort, app.SyncAddrs
	app.SyncPort = 0
	app.SyncAddrs = func(port int) []string { return []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(port))} }
	t.Cleanup(func() { app.SyncPort, app.SyncAddrs = oldPort, oldAddrs })
	st, err := store.Open(t.TempDir() + "/desk.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	desk, err := app.New(app.Options{Store: st, Controller: platform.NewFake(), DeviceName: "Home PC", Now: now})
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
	return desk, c, move
}

func askOf(t *testing.T, c *Core, cmd string, again bool) app.UnlockAsk {
	t.Helper()
	j, err := c.AskUnlockJSON(cmd, again)
	if err != nil {
		t.Fatal(err)
	}
	var a app.UnlockAsk
	if err := json.Unmarshal([]byte(j), &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// Linked, the phone ends the desktop's session with the desktop's own
// unlock, asked on the phone: what it asks (here a 30 s countdown), a
// refusal before the countdown is over, then the stop, recorded on the
// desktop as done from the phone.
func TestStopWithUnlockFromPhone(t *testing.T) {
	desk, c, move := clockedDesktop(t)
	c.StartLink()
	waitFor(t, "the link", c.Linked)
	if err := desk.TimerCommand(app.CmdStart, 0, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the desktop's session on the phone", func() bool { return timerOf(t, c).Phase == "focus" })

	if err := c.Command(CmdStop, 0); err == nil || !strings.Contains(err.Error(), "unlock") {
		t.Fatalf("a plain stop of a protected session: %v", err)
	}
	ask := askOf(t, c, CmdStop, false)
	if !ask.Needed || ask.WaitMs < 25_000 || ask.WaitMs > 30_000 {
		t.Fatalf("what stopping asks: %+v", ask)
	}
	err := c.CommandUnlocked(CmdStop, "", "", "")
	if err == nil || !strings.HasPrefix(err.Error(), "wait:") {
		t.Fatalf("unlocked before the countdown is over: %v", err)
	}
	if desk.Focus().Phase != "focus" {
		t.Fatal("stopped before the countdown was over")
	}

	move(31 * time.Second)
	if err := c.CommandUnlocked(CmdStop, "", "", ""); err != nil {
		t.Fatalf("after the countdown: %v", err)
	}
	if desk.Focus().Active() {
		t.Fatal("the desktop's session still runs")
	}
	waitFor(t, "the phone showing it stopped", func() bool { return timerOf(t, c).Phase == "idle" })
	us, err := desk.Unlocks(time.Now().Add(-time.Hour))
	if err != nil || len(us) != 1 || !strings.Contains(us[0].Label, "Pixel 8") {
		t.Fatalf("the unlock recorded on the desktop: %+v %v", us, err)
	}
}

// Nothing protected (a phone of its own, no desktop): stopping asks
// nothing, and the unlocked stop works all the same.
func TestStopNeedsNothingUnprotected(t *testing.T) {
	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Command(CmdStart, 0); err != nil {
		t.Fatal(err)
	}
	if ask := askOf(t, c, CmdStop, false); ask.Needed {
		t.Fatalf("an unprotected stop asks: %+v", ask)
	}
	if err := c.CommandUnlocked(CmdStop, "", "", ""); err != nil {
		t.Fatal(err)
	}
	if c.svc.Focus().Active() {
		t.Fatal("not stopped")
	}
}
