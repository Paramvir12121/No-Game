package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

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

// The Flow arrows change the numbers shown at once, with no question; once
// they rest, one question covers every change made. Cancel puts the
// numbers back.
func TestFlowArrowsAskOnceTheyRest(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	st := u.svc.Settings()
	st.TimerMode = model.TimerFlow
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	var rests []func()
	u.dash.flow.after = func(_ time.Duration, f func()) { rests = append(rests, f) }
	f := &u.dash.flow
	long, earn := f.steppers[0], f.steppers[2]
	was := u.svc.Settings()
	for i := 0; i < 3; i++ {
		test.Tap(long.up) // 15 → 30 min
	}
	test.Tap(earn.down) // 5 → 4 min
	if u.w.Canvas().Overlays().Top() != nil {
		t.Fatal("no question while the arrows are used")
	}
	if long.value.Text != fmt.Sprint(was.FlowLongBreakMin+15) || earn.value.Text != fmt.Sprint(was.FlowEarnEveryMin-1) {
		t.Fatalf("shown: %q %q", long.value.Text, earn.value.Text)
	}
	if u.svc.Settings().FlowLongBreakMin != was.FlowLongBreakMin {
		t.Fatal("made before it was asked about")
	}
	for _, r := range rests[:len(rests)-1] {
		r() // the rests between clicks: cut short by the next click
	}
	if u.w.Canvas().Overlays().Top() != nil {
		t.Fatal("asked before the arrows rested")
	}
	rests[len(rests)-1]()
	top := u.w.Canvas().Overlays().Top()
	if top == nil || !strings.Contains(labelsText(top), "Long break: 15 → 30 min") ||
		!strings.Contains(labelsText(top), "1 min break per: 5 → 4 min focus") {
		t.Fatalf("one question for both: %q", labelsText(top))
	}
	test.Tap(dialogButton(t, u, "Make the change"))
	if got := u.svc.Settings(); got.FlowLongBreakMin != was.FlowLongBreakMin+15 || got.FlowEarnEveryMin != was.FlowEarnEveryMin-1 {
		t.Fatalf("made: %d %d", got.FlowLongBreakMin, got.FlowEarnEveryMin)
	}
	// Cancel: the numbers go back.
	test.Tap(long.up)
	rests[len(rests)-1]()
	test.Tap(dialogButton(t, u, "Cancel"))
	if long.value.Text != fmt.Sprint(was.FlowLongBreakMin+15) || long.pending != nil {
		t.Fatalf("after Cancel: %q", long.value.Text)
	}
}

// Saving the settings form keeps a change made meanwhile (a waited change
// coming due) to a setting the form didn't change.
func TestSettingsSaveKeepsAChangeMadeMeanwhile(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.showPage(pageSettings)
	p := u.settings
	p.reload()
	p.goal.SetText("150") // an edit of its own
	if !p.saveBtn.dirty {
		t.Fatal("dirty")
	}
	st := u.svc.Settings() // meanwhile, elsewhere
	st.MaxOverrideMin = 29
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if p.maxOv.Text == "29" {
		t.Skip("the form took the change: nothing to test")
	}
	p.save()
	got := u.svc.Settings()
	if got.DailyGoalMin != 150 || got.MaxOverrideMin != 29 {
		t.Fatalf("goal %d (want 150), longest pause %d (want 29, kept)", got.DailyGoalMin, got.MaxOverrideMin)
	}
	if p.saveBtn.dirty {
		t.Fatal("saved: not dirty")
	}
}
