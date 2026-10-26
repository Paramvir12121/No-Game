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

// The slider over the Settings tabs: raising the level is made as it is
// let go; Strict with no password asks for one first; the line under it
// says what moving costs before it is let go; lowering asks for the
// level's unlock, then waits, a faint handle on its stop with Cancel
// beneath.
func TestRestrictionSlider(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1280, 820))
	setLevel(t, u, model.LevelNone, nil)
	u.showPage(pageSettings)
	r := u.settings.restrict
	if r.slider.stop != 0 || r.tag.Visible() || !strings.HasPrefix(r.say.Text, "Nothing is asked") {
		t.Fatalf("None: stop %d, %q", r.slider.stop, r.say.Text)
	}

	r.slider.pick(2) // Strict, with no password yet
	if !r.pwRow.Visible() || u.svc.Settings().ProtectionLevel != model.LevelNone || !strings.Contains(r.say.Text, "set one") {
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
	if !strings.HasPrefix(r.say.Text, "Lowering it to Wait needs the characters and the password now, then takes effect on ") {
		t.Fatalf("dragged to Wait: %q", r.say.Text)
	}
	r.slider.DragEnd()
	answerUnlock(t, u, "1234")
	if u.svc.Settings().ProtectionLevel != model.LevelStrict || r.slider.stop != 2 || r.slider.ghost != 1 {
		t.Fatalf("lowered: level %q, stop %d, ghost %d", u.svc.Settings().ProtectionLevel, r.slider.stop, r.slider.ghost)
	}
	if got := labelsText(r.waiting); !strings.HasPrefix(got, "Wait from ") {
		t.Fatalf("waiting: %q", got)
	}
	if top := u.w.Canvas().Overlays().Top(); top != u.sheet.obj {
		t.Fatal("no dialog says it waits: the strip does")
	}
	for _, b := range deepFind[*widget.Button](r.waiting) {
		if b.Text == "Cancel" {
			test.Tap(b)
		}
	}
	if len(u.svc.PendingChanges()) != 0 || r.slider.ghost != -1 || len(r.waiting.Objects) != 0 {
		t.Fatal("cancelled")
	}

	// Dismissing the unlock leaves the level as it is.
	r.slider.pick(0)
	test.Tap(dialogButton(t, u, "Cancel"))
	if r.slider.stop != 2 || len(u.svc.PendingChanges()) != 0 {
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
