package ui

import (
	"errors"
	"testing"
	"time"

	"fyne.io/fyne/v2"
)

// Ticks a second apart are the clock running; far apart, the computer slept
// in between (by the clock, whatever Go's timers counted).
func TestSleptBetween(t *testing.T) {
	prev := time.Now()
	if _, woke := sleptBetween(prev, prev.Add(time.Second)); woke {
		t.Fatal("a second: not asleep")
	}
	if d, woke := sleptBetween(prev, prev.Add(40*time.Minute)); !woke || d != 40*time.Minute {
		t.Fatalf("40 minutes: %v %v", d, woke)
	}
}

// After the computer wakes the window is drawn again, as a change of theme
// does, with what it showed kept.
func TestWokeRedraws(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	page := u.current
	u.woke(time.Hour)
	if _, ok := u.a.Settings().Theme().(appTheme); !ok || u.current != page || !u.w.Content().Visible() {
		t.Fatalf("after waking: theme %T, page %d", u.a.Settings().Theme(), u.current)
	}
}

// Restart No-Game in the tray starts a new instance and quits, asking
// nothing; if the new one can't be started this one stays. Where the app
// can't start itself again (off Windows) the item isn't there.
func TestRestartFromTray(t *testing.T) {
	u := newTestUI(t)
	item := func() *fyne.MenuItem {
		u.buildTrayMenu() // tests have no system tray to build it
		for _, it := range u.trayMenu.Items {
			if it.Label == "Restart No-Game" {
				return it
			}
		}
		return nil
	}
	if item() != nil {
		t.Fatal("no way to start again, yet Restart is offered")
	}
	quits, starts := 0, 0
	u.onQuit = func() { quits++ }
	fail := errors.New("no")
	var err error
	u.SetRelaunch(func() error { starts++; return err })
	restart := item()
	if restart == nil {
		t.Fatal("no Restart in the tray")
	}
	err = fail
	restart.Action()
	if starts != 1 || quits != 0 {
		t.Fatalf("couldn't start a new one: started %d, quit %d", starts, quits)
	}
	err = nil
	restart.Action()
	if starts != 2 || quits != 1 {
		t.Fatalf("restart: started %d, quit %d", starts, quits)
	}
}
