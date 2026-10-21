package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
)

// A change to Flow's timer asks nothing (no unlock, even with a password
// set): it counts down the wait set in Settings in a dialog, then applies
// at once. Cancel makes no change; with no wait there is no dialog.
func TestFlowChangeCountsDown(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	st := u.svc.Settings()
	st.ChallengeLen, st.LimitsNextDay, st.FlowChangeWaitSec = 10, true, 3
	st.Password, st.RequirePassword = "1234", true
	st.TimerMode = model.TimerFlow
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	var ticks []func()
	confirmTick = func(f func()) { ticks = append(ticks, f) }
	was := u.svc.Settings().FlowLongBreakMin
	test.Tap(u.dash.flow.steppers[0].up) // Long break: longer
	top := u.w.Canvas().Overlays().Top()
	if top == nil || len(deepFind[*noPasteEntry](top)) > 0 {
		t.Fatal("a countdown, and no unlock")
	}
	makeBtn := dialogButton(t, u, "Make the change")
	if !makeBtn.Disabled() || !strings.Contains(labelsText(top), "in 3 s") {
		t.Fatalf("counting down: %q", labelsText(top))
	}
	for i := 0; i < 3; i++ {
		ticks[len(ticks)-1]()
	}
	if makeBtn.Disabled() {
		t.Fatal("the wait is over")
	}
	test.Tap(makeBtn)
	if got := u.svc.Settings().FlowLongBreakMin; got != was+5 || len(u.svc.PendingChanges()) != 0 {
		t.Fatalf("made at once: %d, pending %v", got, u.svc.PendingChanges())
	}
	// Cancel: no change.
	test.Tap(u.dash.flow.steppers[0].up)
	test.Tap(dialogButton(t, u, "Cancel"))
	if u.svc.Settings().FlowLongBreakMin != was+5 {
		t.Fatal("Cancel makes no change")
	}
	// No wait: no dialog.
	st = u.svc.Settings()
	st.FlowChangeWaitSec = 0
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	test.Tap(u.dash.flow.steppers[0].up)
	if u.w.Canvas().Overlays().Top() != nil || u.svc.Settings().FlowLongBreakMin != was+10 {
		t.Fatal("with no wait, the change is made at once")
	}
}

// labelsText is the text of the labels in o, joined.
func labelsText(o fyne.CanvasObject) string {
	var parts []string
	for _, l := range deepFind[*widget.Label](o) {
		parts = append(parts, l.Text)
	}
	return strings.Join(parts, " | ")
}

// With the password given, the change is asked about again once 10 s have
// passed: Yes only then, No does nothing.
func TestPasswordThenConfirm(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	st := u.svc.Settings()
	st.Password, st.RequirePassword = "1234", true
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	var ticks []func()
	confirmTick = func(f func()) { ticks = append(ticks, f) }
	done := 0
	ask := func() {
		withUnlock(u.w, u.svc, "Quit No-Game", func(tok string) error {
			if tok == "" {
				return &app.NeedUnlock{Action: app.ActQuit}
			}
			done++
			return nil
		})
		top := u.w.Canvas().Overlays().Top()
		for _, e := range deepFind[*noPasteEntry](top) {
			if e.Password {
				test.Type(e, "1234")
			}
		}
		test.Tap(dialogButton(t, u, "Unlock"))
	}
	ask()
	yes := dialogButton(t, u, "Yes, go ahead")
	if !yes.Disabled() || done != 0 {
		t.Fatal("Yes waits")
	}
	for i := 0; i < 9; i++ { // 9 of the 10 seconds
		ticks[len(ticks)-1]()
	}
	if !yes.Disabled() {
		t.Fatal("Yes before the 10 s")
	}
	ticks[len(ticks)-1]()
	if yes.Disabled() {
		t.Fatal("Yes after the 10 s")
	}
	test.Tap(yes)
	if done != 1 {
		t.Fatal("Yes goes ahead")
	}
	ask()
	test.Tap(dialogButton(t, u, "No"))
	if done != 1 || u.w.Canvas().Overlays().Top() != nil {
		t.Fatal("No does nothing")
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
