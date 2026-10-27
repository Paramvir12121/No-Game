package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
)

// setLevel sets the restriction level as a test's starting point (from
// the tests' all-off Custom, any level is a tightening).
func setLevel(t *testing.T, u *UI, l string, f func(*model.Settings)) {
	t.Helper()
	st := u.svc.Settings()
	st.ProtectionLevel = l
	if f != nil {
		f(&st)
	}
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
}

// The blocking restriction's slider, at the top of Blocking: raising the
// level is made as it is let go; Strict with no password asks for one
// first; the line under it says what moving costs before it is let go;
// lowering asks for the level's unlock, then is made at once.
func TestRestrictionSlider(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1280, 820))
	setLevel(t, u, model.LevelWait, nil)
	u.showPage(pageSettings)
	u.settings.tabs.SelectIndex(tabBlocking)
	r := u.settings.restrict
	if r.slider.stop != 1 || r.tag.Visible() || !strings.Contains(r.say.Text, "confirm after 30 s") {
		t.Fatalf("Wait: stop %d, %q", r.slider.stop, r.say.Text)
	}

	r.slider.pick(2) // Strict, with no password yet
	if !r.pwRow.Visible() || u.svc.Settings().ProtectionLevel != model.LevelWait || !strings.Contains(r.say.Text, "set one") {
		t.Fatalf("Strict with no password: %q", r.say.Text)
	}
	test.Type(r.pw, "1234")
	r.setPassword()
	st := u.svc.Settings()
	if st.ProtectionLevel != model.LevelStrict || st.Password != "1234" || r.pwRow.Visible() || r.slider.stop != 2 {
		t.Fatalf("Strict: %q, password %q", st.ProtectionLevel, st.Password)
	}

	// Dragged to Wait: what it would cost.
	w := r.slider.Size().Width
	r.slider.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(w/2, 15)}})
	if !strings.HasPrefix(r.say.Text, "Lowering it to Wait needs the characters and the password, then is made at once.") {
		t.Fatalf("dragged to Wait: %q", r.say.Text)
	}
	r.slider.DragEnd()
	answerUnlock(t, u, "1234")
	if u.svc.Settings().ProtectionLevel != model.LevelWait || r.slider.stop != 1 || len(u.svc.PendingChanges()) != 0 {
		t.Fatalf("lowered: level %q, stop %d, waiting %v", u.svc.Settings().ProtectionLevel, r.slider.stop, u.svc.PendingChanges())
	}
	if top := u.w.Canvas().Overlays().Top(); top != u.sheet.obj {
		t.Fatal("nothing more is asked once it is unlocked")
	}
	setLevel(t, u, model.LevelStrict, nil)

	// Dismissing the unlock leaves the level as it is.
	r.slider.pick(0) // Password only
	if top := dialogShown(u); top == nil || !strings.Contains(labelsText(top), "Blocking restriction · Strict") {
		t.Fatal("lowering to Password only asks Strict's unlock")
	}
	test.Tap(dialogButton(t, u, "Cancel"))
	if r.slider.stop != 2 || u.svc.Settings().ProtectionLevel != model.LevelStrict {
		t.Fatalf("not unlocked: stop %d", r.slider.stop)
	}

	// Custom: a hollow handle on the stop nearest, and the tag.
	st = u.svc.Settings()
	st.ProtectionLevel, st.ChallengeLen = model.LevelCustom, 40
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if !r.slider.custom || r.slider.stop != 2 || !r.tag.Visible() || !strings.HasPrefix(r.say.Text, "Custom") {
		t.Fatalf("Custom: %+v %q", r.slider, r.say.Text)
	}
}

// The timer restriction's slider, at the top of Timers: No restriction,
// Wait (its countdown, no password tick), Strict (characters, at most 50,
// no password, so none needs setting); lowering asks the timer's unlock,
// its dialog saying so.
func TestTimerRestrictionStrip(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1280, 820))
	u.showPage(pageSettings)
	u.settings.tabs.SelectIndex(tabTimers)
	r := u.settings.timerStrip
	if r.slider.stop != 0 || r.tag.Visible() || r.waitRow.Visible() || !strings.HasPrefix(r.say.Text, "Nothing is asked") {
		t.Fatalf("No restriction: stop %d, %q", r.slider.stop, r.say.Text)
	}
	r.slider.pick(1)
	if u.svc.Settings().TimerLevel != model.LevelWait || !r.waitRow.Visible() || len(deepFind[*widget.Check](r.waitRow)) != 0 {
		t.Fatal("Wait: its countdown, and no password tick")
	}
	r.slider.pick(2)
	if st := u.svc.Settings(); st.TimerLevel != model.LevelStrict || st.Password != "" || r.pwRow.Visible() ||
		!strings.Contains(r.say.Text, "type 20 or more characters (at most 50)") {
		t.Fatalf("Strict, with no password: %q, %q", st.TimerLevel, r.say.Text)
	}
	r.slider.pick(0)
	top := dialogShown(u)
	if top == nil || !strings.Contains(labelsText(top), "Timer restriction · Strict") {
		t.Fatal("lowering asks the timer's unlock")
	}
	fields := deepFind[*noPasteEntry](top)
	if len(fields) != 1 || fields[0].Password {
		t.Fatalf("the characters and no password: %d fields", len(fields))
	}
	test.Tap(dialogButton(t, u, "Cancel"))
	if u.svc.Settings().TimerLevel != model.LevelStrict || r.slider.stop != 2 {
		t.Fatal("not unlocked: as it was")
	}
}

// At Wait the unlock counts down, Confirm off until it is over; the
// count can't be got round: Confirm pressed before the service's clock
// says so is refused, and the count goes on from it.
func TestWaitUnlock(t *testing.T) {
	u, c := newFlowUI(t)
	setLevel(t, u, model.LevelWait, func(st *model.Settings) { st.WaitSec = 20 })
	var ticks []func()
	confirmTick = func(f func()) { ticks = append(ticks, f) }
	run := func(n int) {
		for i := 0; i < n && len(ticks) > 0; i++ {
			f := ticks[len(ticks)-1]
			ticks = ticks[:len(ticks)-1]
			f()
		}
	}
	unlocked := false
	showUnlock(u.w, u.svc, app.ActPause, "Pause blocking", func(string) { unlocked = true })
	top := u.w.Canvas().Overlays().Top()
	ok := dialogButton(t, u, "Confirm")
	if !ok.Disabled() || !strings.Contains(labelsText(top), "You can confirm in 0:20") || len(deepFind[*noPasteEntry](top)) != 0 {
		t.Fatalf("counting down: %q", labelsText(top))
	}
	run(20) // the dialog's count, with the service's clock not moved
	if ok.Disabled() {
		t.Fatal("counted down")
	}
	test.Tap(ok)
	if unlocked || !ok.Disabled() || !strings.Contains(labelsText(top), "0:20") {
		t.Fatalf("early: unlocked %v, %q", unlocked, labelsText(top))
	}
	c.run(u, 20*time.Second)
	run(20)
	test.Tap(ok)
	if !unlocked {
		t.Fatalf("after the countdown: %q", labelsText(top))
	}
}

// Changing a setting under Advanced makes the level Custom, keeping
// Wait's countdown.
func TestAdvancedMakesCustom(t *testing.T) {
	u := newTestUI(t)
	setLevel(t, u, model.LevelWait, func(st *model.Settings) { st.WaitSec = 45 })
	u.showPage(pageSettings)
	p := u.settings
	if p.waitSec.Text != "45" || p.challengeLen.Text != "0" {
		t.Fatalf("Advanced shows %q s, %q characters", p.waitSec.Text, p.challengeLen.Text)
	}
	p.challengeLen.SetText("12")
	if got := p.collect(); got.ProtectionLevel != model.LevelCustom || got.WaitSec != 45 {
		t.Fatalf("collected %q, %d s", got.ProtectionLevel, got.WaitSec)
	}
	p.save()
	st := u.svc.Settings()
	if st.ProtectionLevel != model.LevelCustom || st.ChallengeLen != 12 || st.UnlockWait() != 45*time.Second {
		t.Fatalf("saved: %q, %d characters, %v", st.ProtectionLevel, st.ChallengeLen, st.UnlockWait())
	}
	if !p.restrict.tag.Visible() || p.restrict.slider.stop != 2 {
		t.Fatal("the strip shows Custom")
	}
}

// The field the characters are typed in grows a row each time what is
// typed wraps (as many rows as Fyne wraps it onto: never a scroll bar),
// starting one row tall, and Enter in it unlocks.
func TestUnlockFieldGrowsAsTyped(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1280, 820))
	setLevel(t, u, model.LevelCustom, func(st *model.Settings) { st.ChallengeLen, st.ChallengeMaxLen = 100, 100 })
	unlocked := false
	d := showUnlock(u.w, u.svc, app.ActQuit, "Quit No-Game", func(string) { unlocked = true })
	one := d.typed.MinSize().Height
	if n := len(d.ch.Text); n != 100 {
		t.Fatalf("%d characters", n)
	}
	grew := 0
	for i, c := range d.ch.Text {
		test.Type(d.typed, string(c))
		if d.rows != d.typed.CursorRow+1 {
			t.Fatalf("after %d characters: %d rows, Fyne wraps them onto %d", i+1, d.rows, d.typed.CursorRow+1)
		}
		if d.rows > 1 && d.typed.MinSize().Height <= one {
			t.Fatalf("%d rows, the field still one row tall", d.rows)
		}
		grew = d.rows
	}
	if grew < 3 {
		t.Fatalf("100 characters on %d rows", grew)
	}
	d.typed.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if !unlocked || strings.Contains(d.typed.Text, "\n") {
		t.Fatalf("Enter: unlocked %v, %q", unlocked, d.typed.Text)
	}
}

// Tab in the characters field goes on to the password, as in a one-line
// field: it doesn't type a tab.
func TestUnlockFieldTabMovesOn(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	setLevel(t, u, model.LevelCustom, func(st *model.Settings) { st.ChallengeLen, st.Password, st.RequirePassword = 10, "1234", true })
	d := showUnlock(u.w, u.svc, app.ActPause, "Pause blocking", func(string) {})
	if tab, ok := any(d.typed).(fyne.Tabbable); ok && tab.AcceptsTab() {
		t.Fatal("the characters field keeps Tab for itself")
	}
}

// The line under the slider for going down from a level that asks
// nothing says lowering; a drag after the level changed elsewhere says
// the stop it is at.
func TestRestrictionLineSaysWhereTheHandleIs(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1280, 820))
	st := u.svc.Settings()
	st.ProtectLeadMin, st.Password = 60, "1234" // Custom, the password asked
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	ch := u.svc.NewChallenge(app.ActProtection)
	tok, err := u.svc.Unlock(app.ActProtection, "", ch.Text, "1234", "")
	if err != nil {
		t.Fatal(err)
	}
	st = u.svc.Settings()
	st.RequirePassword = false // now nothing asked
	if err := u.svc.SaveSettings(st, tok); err != nil {
		t.Fatal(err)
	}
	u.showPage(pageSettings)
	u.settings.tabs.SelectIndex(tabBlocking)
	r := u.settings.restrict
	r.moved(0)
	if !strings.HasPrefix(r.say.Text, "Lowering it to Password only is made at once.") {
		t.Fatalf("to Password only: %q", r.say.Text)
	}
	setLevel(t, u, model.LevelWait, nil)
	r.slider.pick(1)                                                                     // let go on Wait, where it is
	setLevel(t, u, model.LevelStrict, func(st *model.Settings) { st.Password = "1234" }) // elsewhere
	w := r.slider.Size().Width
	r.slider.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(w/2, 15)}})
	if !strings.HasPrefix(r.say.Text, "Lowering it to Wait") {
		t.Fatalf("dragged to Wait: %q", r.say.Text)
	}
}

// Let go where it shows the countdown already, the Wait slider changes
// nothing (a countdown set under Advanced may be between its steps).
func TestWaitSliderLetGoInPlace(t *testing.T) {
	u := newTestUI(t)
	setLevel(t, u, model.LevelWait, func(st *model.Settings) { st.WaitSec = 37 })
	u.showPage(pageSettings)
	u.settings.tabs.SelectIndex(tabBlocking)
	r := u.settings.restrict
	r.wait.OnChangeEnded(r.wait.Value)
	if got := u.svc.Settings().WaitSec; got != 37 || dialogShown(u) != nil {
		t.Fatalf("countdown %d s, a dialog %v", got, dialogShown(u) != nil)
	}
}

// A strip whose tab isn't shown doesn't lay the tab out as it changes
// height: the tab is laid out as it is shown, the strip clear of the card
// under it.
func TestStripLaidOutWhenItsTabIsShown(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1280, 820))
	u.showPage(pageSettings)
	u.settings.tabs.SelectIndex(tabTimers) // laid out at No restriction
	u.settings.tabs.SelectIndex(tabBlocking)
	r := u.settings.timerStrip
	st := u.svc.Settings()
	st.TimerLevel = model.LevelWait // the countdown's row shows: the strip grows
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	u.settings.reload()
	if !r.waitRow.Visible() {
		t.Fatal("the strip at Wait")
	}
	u.settings.tabs.SelectIndex(tabTimers)
	var tab *fyne.Container
	for _, c := range deepFind[*fyne.Container](u.settings.root) {
		if len(c.Objects) > 1 && c.Objects[0] == r.obj {
			tab = c
		}
	}
	if tab == nil {
		t.Fatal("no Timers tab")
	}
	if h := r.obj.MinSize().Height; r.obj.Size().Height != h || tab.Objects[1].Position().Y < r.obj.Position().Y+h {
		t.Fatalf("strip %v high (wants %v), the card under it at %v", r.obj.Size().Height, h, tab.Objects[1].Position().Y)
	}
}
