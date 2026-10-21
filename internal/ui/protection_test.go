package ui

import (
	"testing"

	"fyne.io/fyne/v2/test"

	"nogame/internal/app"
	"nogame/internal/model"
)

// The timer panel's arrows that make Flow breaks easier ask nothing; the
// change waits for the next day when looser limits do.
func TestFlowStepperAsksNothing(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	st := u.svc.Settings()
	st.ChallengeLen, st.LimitsNextDay = 10, true
	st.Password, st.RequirePassword = "1234", true
	st.TimerMode = model.TimerFlow
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	was := u.svc.Settings().FlowLongBreakMin
	test.Tap(u.dash.flow.steppers[0].up) // Long break: longer
	if top := u.w.Canvas().Overlays().Top(); top != nil && len(deepFind[*noPasteEntry](top)) > 0 {
		t.Fatal("no unlock is asked for a Flow change")
	}
	if got := u.svc.Settings().FlowLongBreakMin; got != was || len(u.svc.PendingChanges()) != 1 {
		t.Fatalf("a longer long break waits for tomorrow: %d, pending %v", got, u.svc.PendingChanges())
	}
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
