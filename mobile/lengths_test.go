package mobile

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"nogame/internal/app"
	"nogame/internal/model"
)

func lengthsOf(t *testing.T, c *Core) Lengths {
	t.Helper()
	var l Lengths
	if err := json.Unmarshal([]byte(c.LengthsJSON()), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

// On its own, the phone changes its own timer's lengths, within the
// desktop's ranges.
func TestLengthsOnItsOwn(t *testing.T) {
	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	l := lengthsOf(t, c)
	if l.Values[app.CmdSetFocusMin] != 25 || l.Ranges[app.CmdSetFocusMin] != [3]int{5, 240, 5} {
		t.Fatalf("the lengths at first: %+v", l)
	}
	for cmd, v := range map[string]int64{app.CmdSetFocusMin: 30, app.CmdSetShortBreakMin: 4, app.CmdSetFlowEarnEverySec: 210} {
		if err := c.Command(cmd, v); err != nil {
			t.Fatalf("%s %d: %v", cmd, v, err)
		}
	}
	l = lengthsOf(t, c)
	if l.Values[app.CmdSetFocusMin] != 30 || l.Values[app.CmdSetShortBreakMin] != 4 || l.Values[app.CmdSetFlowEarnEverySec] != 210 {
		t.Fatalf("after the changes: %+v", l.Values)
	}
	if err := c.Command(app.CmdSetFocusMin, 500); err == nil {
		t.Fatal("a focus of 500 min was taken")
	}
}

// Paired, the lengths are the desktop's: a change from the phone is made
// there (linked or not) and comes back at once. One loosening the timer
// needs its unlock, which the phone can't give: refused, saying so.
func TestLengthsFromThePhone(t *testing.T) {
	desk, c := desktopService(t)
	st := desk.Settings()
	st.TimerLevel = model.LevelWait // a timer that asks before it's loosened
	if err := desk.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}

	// Tighter: a longer session, a shorter break. Not linked: sent all the same.
	if err := c.Command(app.CmdSetFocusMin, 40); err != nil {
		t.Fatal(err)
	}
	if err := c.Command(app.CmdSetShortBreakMin, 3); err != nil {
		t.Fatal(err)
	}
	if got := desk.Settings(); got.FocusMin != 40 || got.ShortBreakMin != 3 {
		t.Fatalf("on the desktop: focus %d, short %d", got.FocusMin, got.ShortBreakMin)
	}
	if l := lengthsOf(t, c); l.Values[app.CmdSetFocusMin] != 40 || l.Values[app.CmdSetShortBreakMin] != 3 {
		t.Fatalf("not back on the phone: %+v", l.Values)
	}

	// Looser: refused, the desktop's left as it was.
	err := c.Command(app.CmdSetFocusMin, 20)
	if err == nil || !strings.Contains(err.Error(), "unlock") {
		t.Fatalf("a shorter session from the phone: %v", err)
	}
	if desk.Settings().FocusMin != 40 {
		t.Fatal("the desktop's session was shortened")
	}

	// Linked, the same.
	c.StartLink()
	waitFor(t, "the link", c.Linked)
	if err := c.Command(app.CmdSetLongBreakEvery, 5); err != nil {
		t.Fatal(err)
	}
	if desk.Settings().LongBreakEvery != 5 {
		t.Fatal("linked, the change didn't reach the desktop")
	}
}

// On the desktop itself, loosening without the unlock says it's for the
// computer; a timer that asks nothing takes it.
func TestSetLengthLoosening(t *testing.T) {
	desk, _ := desktopService(t)
	st := desk.Settings()
	st.TimerLevel = model.LevelNone
	if err := desk.SaveSettings(st, ""); err != nil && !errors.Is(err, app.ErrUnlock) {
		t.Fatal(err)
	}
	if desk.Settings().TimerLevel != model.LevelNone {
		t.Skip("the timer can't be set to ask nothing here without an unlock")
	}
	if err := desk.TimerCommand(app.CmdSetFocusMin, 10, "Pixel 8"); err != nil {
		t.Fatalf("a timer asking nothing: %v", err)
	}
	if desk.Settings().FocusMin != 10 {
		t.Fatal("not made")
	}
}
