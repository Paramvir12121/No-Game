package ui

import (
	"image/color"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// flowClock is the service's clock in these tests.
type flowClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *flowClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }

// run moves the clock on (the service's loop doesn't run in these tests).
func (c *flowClock) run(_ *UI, d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newFlowUI(t *testing.T) (*UI, *flowClock) {
	t.Helper()
	a := test.NewTempApp(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	c := &flowClock{t: time.Now().Round(0)}
	relaxProtection(t, st)
	svc, err := app.New(app.Options{Store: st, Controller: platform.NewFake(), DataDir: t.TempDir(), Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	testLook(t, svc)
	u := New(a, svc, assets.Icon, "test", nil)
	u.sound = &fakeSound{vol: map[string]float64{}}
	u.music.setPlayer(newSilentPlayer())
	testTimers(t, u)
	u.Show()
	u.w.Resize(fyne.NewSize(1200, 800))
	return u, c
}

// The Flow tab switches the timer panel to Flow: its steppers, and START
// FLOW; while it runs the time counts up, a break opens once the session
// has run long enough, and the tabs can't be switched.
func TestFlowOnHome(t *testing.T) {
	u, c := newFlowUI(t)
	d := u.dash
	f := &d.flow
	test.Tap(f.tabs) // the first half: Pomodoro, already chosen
	if u.svc.Settings().TimerMode != model.TimerPomodoro {
		t.Fatal("tapping the chosen tab changed the timer")
	}
	f.tabs.SetSelected("Flow")
	d.tick(c.now())
	if u.svc.Settings().TimerMode != model.TimerFlow || u.svc.Focus().Mode != focus.ModeFlow {
		t.Fatalf("mode %q", u.svc.Settings().TimerMode)
	}
	if !f.idle.Visible() || f.pomoIdle.Visible() || d.startBtn.Text != "START FLOW" {
		t.Fatalf("idle Flow: steppers %v, Pomodoro's %v, %q", f.idle.Visible(), f.pomoIdle.Visible(), d.startBtn.Text)
	}
	// A stepper changes the setting (at No restriction for the timer: at
	// once).
	// The earn rate goes in half minutes.
	test.Tap(f.steppers[2].up)
	if u.svc.Settings().FlowEarnEverySec != 330 || f.steppers[2].value.Text != "5½" {
		t.Fatalf("earn every %ds, shown %q", u.svc.Settings().FlowEarnEverySec, f.steppers[2].value.Text)
	}
	test.Tap(f.steppers[2].down)

	test.Tap(d.startBtn)
	c.run(u, 4*time.Minute)
	d.tick(c.now())
	if !f.focusCtl.Visible() || d.controls.Visible() || !f.brk.Disabled() || !f.long.Disabled() {
		t.Fatalf("running: flow buttons %v, Pomodoro's %v, break off %v", f.focusCtl.Visible(), d.controls.Visible(), f.brk.Disabled())
	}
	if d.countdown.Text != "04:00" || !strings.Contains(d.phase.Text, "FLOW") {
		t.Fatalf("shows %q · %q", d.phase.Text, d.countdown.Text)
	}
	if parts := strings.Split(f.barKey, "|"); parts[0] != "-1000" || parts[1] != "Break earned 0:48" { // no bar, only the break earned
		t.Fatalf("bar %q", f.barKey)
	}
	f.tabs.SetSelected("Pomodoro")
	if u.svc.Settings().TimerMode != model.TimerFlow {
		t.Fatal("the timer was switched mid-session")
	}
	closeDialogs(u)
	d.tick(c.now())
	if f.tabs.Selected != "Flow" || !f.tabs.Disabled() {
		t.Fatalf("tabs %q disabled %v", f.tabs.Selected, f.tabs.Disabled())
	}
	c.run(u, 6*time.Minute) // 10 minutes: 2 of break
	d.tick(c.now())
	if f.brk.Disabled() || !f.long.Disabled() {
		t.Fatal("the break should be open, the long one not")
	}
	test.Tap(f.brk)
	d.tick(c.now())
	if fs := u.svc.Focus(); fs.Phase != model.PhaseShortBreak || fs.Planned != 2*time.Minute || !f.breakCtl.Visible() {
		t.Fatalf("break %+v", fs)
	}
	if d.countdown.Text != "02:00" {
		t.Fatalf("the break counts down: %q", d.countdown.Text)
	}
	// Back to focus at once: the 2 minutes are kept.
	test.Tap(deepFind[*widget.Button](f.breakCtl)[1])
	if fs := u.svc.Focus(); fs.Phase != model.PhaseFocus {
		t.Fatalf("back %+v", fs)
	}
	if v := u.svc.FocusFlow(); v.Break != 2*time.Minute {
		t.Fatalf("kept %+v", v)
	}

	// The tray can take a break during a Flow session.
	u.buildTrayMenu() // tests have no system tray to build it
	u.updateTray()
	if !trayHas(u, u.trayBreak) || !u.trayBreak.Disabled {
		t.Fatalf("tray: %v %+v", trayHas(u, u.trayBreak), u.trayBreak)
	}
	u.svc.FocusStop("", "")
	u.updateTray()
	if trayHas(u, u.trayBreak) {
		t.Fatal("no break item when no Flow session runs")
	}
}

// LONG fills up toward the long break: a darker inactive look covers the
// part still to go, shrinking as focus adds up; until it is full, taps do
// nothing and its tooltip says how much focus is left; then it starts the
// long break.
func TestFlowLongFills(t *testing.T) {
	u, c := newFlowUI(t)
	d, l := u.dash, u.dash.flow.long
	st := u.svc.Settings()
	st.FlowLongAfterMin = 20
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	u.svc.SetTimerMode(model.TimerFlow)
	u.svc.FocusStart(0)
	shows := func(p float32, left string) {
		t.Helper()
		d.tick(c.now())
		w := l.Size().Width
		x := l.cut.Position().X
		if !l.Disabled() || l.progress != p || !l.cut.Visible() || !l.block.Visible() || w == 0 ||
			math.Abs(float64(x-w*p)) > 1 || l.cut.Size().Width != w-x || l.cut.content.Position().X != -x || l.cut.content.Size() != l.Size() {
			t.Fatalf("at %v: ready %v, %v filled, the inactive look from %v of %v (%v wide, its copy at %v)",
				p, !l.Disabled(), l.progress, x, w, l.cut.Size().Width, l.cut.content.Position().X)
		}
		if want := "after " + left + " more focus"; !strings.Contains(l.block.tip, want) {
			t.Fatalf("tip %q, want %q", l.block.tip, want)
		}
	}
	bg := color.NRGBAModel.Convert(theme.Color(theme.ColorNameDisabledButton)).(color.NRGBA)
	if dk := color.NRGBAModel.Convert(l.dark.FillColor).(color.NRGBA); dk.A != 0xff || int(dk.R)+int(dk.G)+int(dk.B) >= int(bg.R)+int(bg.G)+int(bg.B) {
		t.Fatalf("the part to go %v, an inactive button %v: darker, and solid", dk, bg)
	}
	// 5 of the session's 10 minutes before any break, 5 of the 20 toward
	// the long one: a quarter, the further off.
	c.run(u, 5*time.Minute)
	shows(0.25, "15 min")
	test.Tap(l.block)
	if fs := u.svc.Focus(); fs.Phase != model.PhaseFocus {
		t.Fatalf("a tap before it's full: %+v", fs)
	}
	c.run(u, 10*time.Minute)
	shows(0.75, "5 min")
	c.run(u, 5*time.Minute)
	d.tick(c.now())
	if l.Disabled() || l.progress != 1 || l.cut.Visible() || l.block.Visible() {
		t.Fatalf("full: ready %v, %v, inactive look %v", !l.Disabled(), l.progress, l.cut.Visible())
	}
	test.Tap(l.btn)
	if fs := u.svc.Focus(); fs.Phase != model.PhaseLongBreak {
		t.Fatalf("LONG when full: %+v", fs)
	}
}

func trayHas(u *UI, it *fyne.MenuItem) bool {
	for _, x := range u.trayMenu.Items {
		if x == it {
			return true
		}
	}
	return false
}

func closeDialogs(u *UI) {
	for u.w.Canvas().Overlays().Top() != nil {
		u.w.Canvas().Overlays().Remove(u.w.Canvas().Overlays().Top())
	}
}

// Coming back after a Flow session paused itself asks whether the time
// away was focus.
func TestWelcomeBack(t *testing.T) {
	for _, count := range []bool{true, false} {
		u, c := newFlowUI(t)
		u.svc.SetTimerMode(model.TimerFlow)
		u.svc.FocusStart(0)
		c.run(u, 20*time.Minute)
		u.svc.FocusPause() // as watchAway does, from when input stopped
		c.run(u, 15*time.Minute)
		u.welcomeBack(15 * time.Minute)
		label := "Leave it out"
		if count {
			label = "Count it"
		}
		test.Tap(dialogButton(t, u, label))
		fs := u.svc.Focus()
		want := 20 * time.Minute
		if count {
			want = 35 * time.Minute
		}
		if fs.Paused || fs.Elapsed(c.now()) != want {
			t.Fatalf("count=%v: %+v, %v focused", count, fs, fs.Elapsed(c.now()))
		}
	}
}

// The Flow settings are on the Settings page, with their ranges.
func TestFlowSettings(t *testing.T) {
	u, _ := newFlowUI(t)
	p := u.settings
	p.reload()
	if p.flowMaxFocus.Text != "120" || p.flowMaxBreak.Text != "20" || p.flowEarn.Text != "5" || p.flowMinFocus.Text != "10" ||
		p.flowKeep.Text != "12" || p.flowAway.Text != "15" || p.schedTimer.Selected != "Pomodoro" {
		t.Fatalf("defaults %q %q %q %q %q %q %q", p.flowMaxFocus.Text, p.flowMaxBreak.Text, p.flowEarn.Text, p.flowMinFocus.Text,
			p.flowKeep.Text, p.flowAway.Text, p.schedTimer.Selected)
	}
	p.flowMaxFocus.SetText("90")
	p.flowEarn.SetText("4")
	p.schedTimer.SetSelected("Flow")
	if !p.unsaved() {
		t.Fatal("not dirty")
	}
	p.save() // a looser Flow (shorter sessions), at No restriction for the timer: at once
	st := u.svc.Settings()
	if st.FlowMaxFocusMin != 90 || st.FlowEarnEverySec != 240 || st.ScheduleTimer != model.TimerFlow {
		t.Fatalf("saved %+v", st)
	}
}

// The earn rate takes half minutes: typed 3.5, 3,5 or 3½, shown 3.5 and
// on the timer 3½; anything else between whole minutes can't be saved.
func TestFlowEarnInHalfMinutes(t *testing.T) {
	for in, want := range map[string]int{"3.5": 210, "3,5": 210, "3½": 210, " 4 ": 240, "4.0": 240, "½": 30, ".5": 30} {
		if got, ok := halfMinSec(in); !ok || got != want {
			t.Errorf("%q: %d %v, want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"3.25", "3.7", "abc", "", "-2", "3.5.5"} {
		if _, ok := halfMinSec(in); ok {
			t.Errorf("%q read", in)
		}
	}
	if halfMinField(210) != "3.5" || halfMinField(300) != "5" || halfMin(210) != "3½" || halfMin(3600) != "60" {
		t.Fatal("shown as")
	}

	u, _ := newFlowUI(t)
	p := u.settings
	p.reload()
	p.flowEarn.SetText("2.5")
	p.save()
	if got := u.svc.Settings().FlowEarnEverySec; got != 150 {
		t.Fatalf("saved %ds", got)
	}
	p.reload()
	if p.flowEarn.Text != "2.5" {
		t.Fatalf("shown %q", p.flowEarn.Text)
	}
	p.flowEarn.SetText("2.7")
	if err := p.validate(); err == nil || !strings.Contains(err.Error(), "half minutes") {
		t.Fatalf("2.7: %v", err)
	}
	p.flowEarn.SetText("0.5")
	if p.validate() == nil {
		t.Fatal("under a minute saved")
	}
}

// With the window closed, coming back doesn't pop it up: the question
// waits for the window to be opened.
func TestWelcomeBackWaitsForTheWindow(t *testing.T) {
	u, c := newFlowUI(t)
	u.svc.SetTimerMode(model.TimerFlow)
	u.svc.FocusStart(0)
	c.run(u, 20*time.Minute)
	u.svc.FocusPause()
	u.hide()
	u.welcomeBack(15 * time.Minute)
	if u.visible || u.w.Canvas().Overlays().Top() != nil {
		t.Fatal("the window was opened")
	}
	u.Show()
	test.Tap(dialogButton(t, u, "Count it"))
	if u.svc.Focus().Paused {
		t.Fatal("not resumed")
	}
	// Resumed by hand meanwhile: nothing to ask.
	u.svc.FocusPause()
	u.hide()
	u.welcomeBack(time.Minute)
	u.svc.FocusResume()
	u.Show()
	if u.w.Canvas().Overlays().Top() != nil {
		t.Fatal("asked about a session already running")
	}
}

// The Flow bar's times follow the clock's 12- or 24-hour choice, and are
// the computer's times even when the app's time is not (the clock was
// changed, and the app took that out).
func TestFlowBarTimesFollowTheClock(t *testing.T) {
	now := time.Date(2026, 10, 6, 14, 50, 0, 0, time.Local)
	for _, at := range []time.Time{now, now.Add(-3 * time.Hour)} {
		fs := focus.State{Phase: model.PhaseShortBreak, Mode: focus.ModeFlow, StartedAt: at, EndsAt: at.Add(10 * time.Minute)}
		st := model.DefaultSettings()
		v := focus.FlowView{Break: 5 * time.Minute, Expiring: 5 * time.Minute, ExpiresAt: at.Add(2 * time.Hour)}
		if _, text, _ := flowBar(fs, v, st, now, at); text != "Back to focus at 15:00" {
			t.Fatalf("24-hour, the app at %v: %q", at, text)
		}
		st.Clock12h = true
		if _, text, _ := flowBar(fs, v, st, now, at); text != "Back to focus at 3:00 PM" {
			t.Fatalf("12-hour, the app at %v: %q", at, text)
		}
		if _, _, tip := flowBar(focus.State{Mode: focus.ModeFlow}, v, st, now, at); !strings.Contains(tip, "4:50 PM") {
			t.Fatalf("break time lost at, the app at %v: %q", at, tip)
		}
	}
}

// The timer counts in the app's time, as the service does, not the
// computer's: after the clock was changed (the app took the change out),
// a Flow session shows the focus it has run, not the time since it began
// by the clock.
func TestTimerCountsInTheAppsTime(t *testing.T) {
	u, c := newFlowUI(t)
	d := u.dash
	u.svc.SetTimerMode(model.TimerFlow)
	u.svc.FocusStart(0)
	c.run(u, 5*time.Minute)
	d.tick(c.now().Add(3 * time.Hour)) // the computer's clock, 3 hours on
	if d.countdown.Text != "05:00" || d.flow.long.progress == 0 {
		t.Fatalf("5 minutes in: shows %q, LONG at %v", d.countdown.Text, d.flow.long.progress)
	}
	u.buildTrayMenu() // tests have no system tray to build it
	u.updateTray()
	if !strings.Contains(u.trayFocus.Label, "5 min in") {
		t.Fatalf("tray %q", u.trayFocus.Label)
	}
}
