package ui

import (
	"testing"

	"fyne.io/fyne/v2/test"

	"nogame/internal/model"
)

// The timer panel's arrows that make Flow breaks easier ask for an unlock
// (not an error), and the change then waits for the next day.
func TestFlowStepperAsksForAnUnlock(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	st := u.svc.Settings()
	st.ChallengeLen, st.LimitsNextDay = 10, true
	st.TimerMode = model.TimerFlow
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	was := u.svc.Settings().FlowLongBreakMin
	test.Tap(u.dash.flow.steppers[0].up) // Long break: longer
	if dialogError(u) != "" || len(deepFind[*noPasteEntry](u.w.Canvas().Overlays().Top())) == 0 {
		t.Fatalf("an unlock should be asked for, not an error: %q", dialogError(u))
	}
	answerUnlock(t, u, "")
	if got := u.svc.Settings().FlowLongBreakMin; got != was || len(u.svc.PendingChanges()) != 1 {
		t.Fatalf("a longer long break waits for tomorrow: %d, pending %v", got, u.svc.PendingChanges())
	}
}

// A list change that waits leaves the editor saved, showing the list as it
// still is.
func TestListChangeThatWaits(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	st := u.svc.Settings()
	st.CoolOffMin = 15
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if len(u.svc.Policy().Active) == 0 {
		t.Skip("the test UI's block isn't on")
	}
	u.showPage(pageLists)
	p := u.lists
	id := u.svc.Settings().FocusBlockListID
	p.selected = id
	p.refresh()
	l, _ := u.svc.BlockList(id)
	before := len(l.Rules)
	if before == 0 {
		t.Skip("the list has no rules")
	}
	p.rules = p.rules[1:]
	p.save()
	if p.saveBtn.dirty || len(p.rules) != before || len(u.svc.PendingChanges()) != 1 {
		t.Fatalf("dirty %v, rules shown %d (want %d), pending %d", p.saveBtn.dirty, len(p.rules), before, len(u.svc.PendingChanges()))
	}
}
