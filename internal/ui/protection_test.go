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

// A change to Flow's timer with its arrows on Home that loosens it (a
// longer break) asks the timer's unlock: its countdown, not blocking's
// password. Cancel puts the values back; a tighter change, or one at No
// restriction, is made at once.
func TestFlowChangeAsksTheTimer(t *testing.T) {
	u, c := newFlowUI(t)
	st := u.svc.Settings()
	st.ChallengeLen, st.Password, st.RequirePassword = 10, "1234", true // blocking asks a lot
	st.TimerLevel, st.TimerWaitSec = model.LevelWait, 5
	st.TimerMode = model.TimerFlow
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	var ticks []func()
	confirmTick = func(f func()) { ticks = append(ticks, f) }
	run := func(n int) {
		for i := 0; i < n && len(ticks) > 0; i++ {
			f := ticks[len(ticks)-1]
			ticks = ticks[:len(ticks)-1]
			f()
		}
	}
	was := u.svc.Settings().FlowLongBreakMin
	test.Tap(u.dash.flow.steppers[0].up) // Long break: longer
	top := u.w.Canvas().Overlays().Top()
	if top == nil || len(deepFind[*noPasteEntry](top)) > 0 || !strings.Contains(labelsText(top), "Timer restriction · Wait") {
		t.Fatalf("the timer's countdown, no characters or password: %q", labelsText(top))
	}
	ok := dialogButton(t, u, "Confirm")
	if !ok.Disabled() {
		t.Fatal("counting down")
	}
	c.run(u, 5*time.Second)
	run(5)
	test.Tap(ok)
	if got := u.svc.Settings().FlowLongBreakMin; got != was+5 {
		t.Fatalf("made: %d", got)
	}
	// Cancel: no change, the arrows' value put back.
	test.Tap(u.dash.flow.steppers[0].up)
	test.Tap(dialogButton(t, u, "Cancel"))
	if u.svc.Settings().FlowLongBreakMin != was+5 || u.dash.flow.steppers[0].pending != nil {
		t.Fatal("Cancel makes no change")
	}
	// Tighter: at once.
	test.Tap(u.dash.flow.steppers[0].down)
	if dialogShown(u) != nil || u.svc.Settings().FlowLongBreakMin != was {
		t.Fatal("a shorter break is made at once")
	}
	// No restriction: at once.
	st = u.svc.Settings()
	st.TimerLevel = model.LevelNone
	if err := u.svc.SaveSettings(st, unlockTimer(t, u, c)); err != nil {
		t.Fatal(err)
	}
	test.Tap(u.dash.flow.steppers[0].up)
	if dialogShown(u) != nil || u.svc.Settings().FlowLongBreakMin != was+5 {
		t.Fatal("with no restriction, the change is made at once")
	}
}

// unlockTimer is a token for loosening the timer, its countdown waited.
func unlockTimer(t *testing.T, u *UI, c *flowClock) string {
	t.Helper()
	ch := u.svc.NewChallenge(app.ActLoosenTimer)
	c.run(u, ch.Wait)
	tok, err := u.svc.Unlock(app.ActLoosenTimer, "", ch.Text, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// labelsText is the text of the labels in o, joined.
func labelsText(o fyne.CanvasObject) string {
	var parts []string
	for _, l := range deepFind[*widget.Label](o) {
		parts = append(parts, l.Text)
	}
	for _, r := range deepFind[*widget.RichText](o) {
		parts = append(parts, r.String())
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
// they rest, one question (the timer's unlock, as they loosen it) covers
// every change made, saying what they are. Cancel puts the numbers back.
func TestFlowArrowsAskOnceTheyRest(t *testing.T) {
	u, c := newFlowUI(t)
	st := u.svc.Settings()
	st.TimerMode = model.TimerFlow
	st.TimerLevel, st.TimerWaitSec = model.LevelWait, 5 // loosening the timer asks: one question
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	var ticks []func()
	confirmTick = func(f func()) { ticks = append(ticks, f) }
	var rests []func()
	u.dash.flow.after = func(_ time.Duration, f func()) { rests = append(rests, f) }
	f := &u.dash.flow
	long, earn := f.steppers[0], f.steppers[2]
	was := u.svc.Settings()
	for i := 0; i < 3; i++ {
		test.Tap(long.up) // 15 → 30 min
	}
	test.Tap(earn.down) // 5 → 4½ min
	if u.w.Canvas().Overlays().Top() != nil {
		t.Fatal("no question while the arrows are used")
	}
	if long.value.Text != fmt.Sprint(was.FlowLongBreakMin+15) || earn.value.Text != "4½" {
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
		!strings.Contains(labelsText(top), "1 min break per: 5 → 4½ min focus") {
		t.Fatalf("one question for both: %q", labelsText(top))
	}
	c.run(u, 5*time.Second)
	for len(ticks) > 0 {
		f := ticks[len(ticks)-1]
		ticks = ticks[:len(ticks)-1]
		f()
	}
	test.Tap(dialogButton(t, u, "Confirm"))
	if got := u.svc.Settings(); got.FlowLongBreakMin != was.FlowLongBreakMin+15 || got.FlowEarnEverySec != was.FlowEarnEverySec-30 {
		t.Fatalf("made: %d %d", got.FlowLongBreakMin, got.FlowEarnEverySec)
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
	if !p.unsaved() {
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
	if p.unsaved() {
		t.Fatal("saved: not dirty")
	}
}

// The Pomodoro arrows work as Flow's: each click only chooses a value;
// once they rest, one question covers every change made (here the
// timer's unlock, as a longer break loosens it), and Cancel puts the
// numbers back.
func TestPomodoroArrowsAskOnceTheyRest(t *testing.T) {
	u, c := newFlowUI(t)
	st := u.svc.Settings()
	st.TimerMode = model.TimerPomodoro
	st.TimerLevel, st.TimerWaitSec = model.LevelWait, 5
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	var ticks []func()
	confirmTick = func(f func()) { ticks = append(ticks, f) }
	var rests []func()
	u.dash.flow.after = func(_ time.Duration, f func()) { rests = append(rests, f) }
	focus, short := u.dash.steppers[0], u.dash.steppers[1]
	was := u.svc.Settings()
	test.Tap(focus.down) // 25 → 20 min
	test.Tap(focus.down) // → 15
	test.Tap(short.up)   // 5 → 6 min
	if u.w.Canvas().Overlays().Top() != nil || u.svc.Settings().FocusMin != was.FocusMin {
		t.Fatal("asked, or made, while the arrows are used")
	}
	if focus.value.Text != fmt.Sprint(was.FocusMin-10) || short.value.Text != fmt.Sprint(was.ShortBreakMin+1) {
		t.Fatalf("shown: %q %q", focus.value.Text, short.value.Text)
	}
	for _, r := range rests[:len(rests)-1] {
		r()
	}
	if u.w.Canvas().Overlays().Top() != nil {
		t.Fatal("asked before the arrows rested")
	}
	rests[len(rests)-1]()
	top := u.w.Canvas().Overlays().Top()
	want := []string{fmt.Sprintf("Focus: %d → %d min", was.FocusMin, was.FocusMin-10),
		fmt.Sprintf("Short break: %d → %d min", was.ShortBreakMin, was.ShortBreakMin+1)}
	if top == nil || !strings.Contains(labelsText(top), want[0]) || !strings.Contains(labelsText(top), want[1]) {
		t.Fatalf("one question for both: %q", labelsText(top))
	}
	c.run(u, 5*time.Second)
	for len(ticks) > 0 {
		f := ticks[len(ticks)-1]
		ticks = ticks[:len(ticks)-1]
		f()
	}
	test.Tap(dialogButton(t, u, "Confirm"))
	if got := u.svc.Settings(); got.FocusMin != was.FocusMin-10 || got.ShortBreakMin != was.ShortBreakMin+1 {
		t.Fatalf("made: %d %d", got.FocusMin, got.ShortBreakMin)
	}
	// Cancel: the number goes back.
	test.Tap(short.up)
	rests[len(rests)-1]()
	test.Tap(dialogButton(t, u, "Cancel"))
	if short.pending != nil || short.value.Text != fmt.Sprint(was.ShortBreakMin+1) {
		t.Fatalf("after Cancel: %q", short.value.Text)
	}
}
