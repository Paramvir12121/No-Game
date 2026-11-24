package ui

import (
	"image/color"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"

	"fyne.io/fyne/v2/test"

	"nogame/internal/focus"
	"nogame/internal/model"
)

// The mini timer shows the step and its time: what's left while a step
// runs (Flow's focus counted up), the time since a break ended, and when
// idle only the next step's length, with no words above it.
func TestMiniFace(t *testing.T) {
	test.NewTempApp(t)
	st := model.DefaultSettings()
	now := time.Date(2026, 11, 22, 10, 0, 0, 0, time.Local)
	for _, c := range []struct {
		name        string
		fs          focus.State
		phase, time string
	}{
		{"idle", focus.State{Phase: model.PhaseIdle, Next: model.PhaseFocus}, "", "25:00"},
		{"next short break", focus.State{Phase: model.PhaseIdle, Next: model.PhaseShortBreak}, "", "05:00"},
		{"focus", focus.State{Phase: model.PhaseFocus, Cycle: 1, StartedAt: now.Add(-5 * time.Minute), EndsAt: now.Add(20 * time.Minute)},
			"FOCUS · 2 OF 4", "20:00"},
		{"paused", focus.State{Phase: model.PhaseFocus, Paused: true, PausedAt: now.Add(-time.Minute), StartedAt: now.Add(-6 * time.Minute),
			EndsAt: now.Add(20 * time.Minute)}, "FOCUS · 1 OF 4 · PAUSED", "21:00"},
		{"break", focus.State{Phase: model.PhaseShortBreak, StartedAt: now.Add(-time.Minute), EndsAt: now.Add(4 * time.Minute)}, "SHORT BREAK", "04:00"},
		{"after a break", focus.State{Phase: model.PhaseIdle, Wait: focus.Wait{Break: model.PhaseShortBreak, EndedAt: now.Add(-90 * time.Second)}},
			"BREAK OVER", "01:30"},
		{"flow focus", focus.State{Phase: model.PhaseFocus, Mode: focus.ModeFlow, StartedAt: now.Add(-12 * time.Minute), RunStart: now.Add(-12 * time.Minute),
			EndsAt: now.Add(108 * time.Minute)}, "FOCUS", "12:00"},
	} {
		phase, tm, _ := miniFace(c.fs, st, now)
		if phase != c.phase || tm != c.time {
			t.Errorf("%s: %q %q, want %q %q", c.name, phase, tm, c.phase, c.time)
		}
	}
}

// Opening the mini timer hides the full window; its Start starts focus;
// its way back brings the full window again, and opening the full window
// any other way closes it.
func TestMiniTimerWindow(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.openMini()
	m := u.mini
	if !m.shown || u.visible {
		t.Fatal("the mini timer takes the full window's place")
	}
	if m.phase.Visible() {
		t.Fatalf("words above the time before a timer starts: %q", m.phase.Text)
	}
	if m.time.Text == "" || m.stop.Visible() || m.toggle.name != "Start" {
		t.Fatalf("idle: %q, stop shown %v, %q", m.time.Text, m.stop.Visible(), m.toggle.name)
	}
	test.Tap(m.toggle)
	if !u.svc.Focus().Running() || m.toggle.name != "Pause" || !m.stop.Visible() {
		t.Fatalf("Start: running %v, %q", u.svc.Focus().Running(), m.toggle.name)
	}
	if m.phase.Text != "FOCUS · 1 OF 4" || !m.phase.Visible() {
		t.Fatalf("phase %q", m.phase.Text)
	}
	u.fromMini()
	if m.shown || !u.visible {
		t.Fatal("back to the full window")
	}
	u.toggleMini()
	u.Show() // a tray action, say
	if m.shown {
		t.Fatal("the full window closes the mini timer")
	}
	// Settings → Appearance: open as the mini timer.
	p := u.settings
	p.miniStart.SetChecked(true)
	var on bool
	if !u.svc.LoadPref(miniStartPref, &on) || !on {
		t.Fatal("the option isn't saved")
	}
}

// The mini timer turns solid as the mouse comes over it, over its body
// or a button, stays solid as the pointer moves from one to the other, and
// turns see-through again a moment after it leaves. A button lights up
// under the pointer, brighter while pressed, and still takes the click.
func TestMiniSolidOnHover(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.openMini()
	m := u.mini
	var waiting []func()
	m.after = func(_ time.Duration, f func()) { waiting = append(waiting, f) }
	wait := func() {
		for len(waiting) > 0 {
			f := waiting[0]
			waiting = waiting[1:]
			f()
		}
	}
	m.solid = false
	c := m.w.Canvas()
	test.MoveMouse(c, fyne.NewPos(20, 20)) // the body
	if !m.solid {
		t.Fatal("not solid with the mouse over the body")
	}
	if m.toggle.hovered() {
		t.Fatal("a button lit with the pointer away from it")
	}
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(m.toggle).Add(fyne.NewPos(5, 5))
	test.MoveMouse(c, at) // from the body to Start
	wait()
	if !m.solid {
		t.Fatal("see-through as the pointer moved onto a button")
	}
	if !m.toggle.hovered() {
		t.Fatal("the button under the pointer isn't lit")
	}
	m.toggle.MouseDown(&desktop.MouseEvent{})
	pressed := m.toggle.glow.FillColor.(color.NRGBA).A
	m.toggle.MouseUp(&desktop.MouseEvent{})
	if pressed != miniGlowPressed || m.toggle.glow.FillColor.(color.NRGBA).A != miniGlowOver {
		t.Fatalf("pressed %#x, then %v", pressed, m.toggle.glow.FillColor)
	}
	test.TapCanvas(c, at)
	if !u.svc.Focus().Running() {
		t.Fatal("a click on Start didn't start the timer")
	}
	test.MoveMouse(c, fyne.NewPos(-10, -10)) // gone
	if !m.solid {
		t.Fatal("see-through at once: it waits a moment")
	}
	wait()
	if m.solid || m.toggle.hovered() {
		t.Fatalf("after leaving: solid %v, lit %v", m.solid, m.toggle.hovered())
	}
}

// With the keyboard, Space starts and pauses the timer, M plays and pauses
// the music, and Esc goes back to No-Game.
func TestMiniKeys(t *testing.T) {
	u, _ := musicUI(t)
	addSongs(t, u)
	u.openMini()
	c := u.mini.w.Canvas()
	key := func(k fyne.KeyName) { c.OnTypedKey()(&fyne.KeyEvent{Name: k}) }
	key(fyne.KeySpace)
	if !u.svc.Focus().Running() {
		t.Fatal("Space didn't start the timer")
	}
	key(fyne.KeySpace)
	if u.svc.Focus().Running() {
		t.Fatal("Space didn't pause it")
	}
	key(fyne.KeyM)
	if !u.music.playing {
		t.Fatal("M didn't play the music")
	}
	key(fyne.KeyEscape)
	if u.mini.shown || !u.visible {
		t.Fatal("Esc didn't go back to No-Game")
	}
}

// While it shows, the mini timer watches the pointer; closing stops the
// watch. The test driver has no window handle, so the watch is started
// here as openMini starts it on Windows, with a pointer check that counts
// its calls (and says the pointer is away: the test driver runs fyne.Do
// at once, off the UI thread, so a change would race with the test).
func TestMiniWatchesHoverWhileShown(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.openMini()
	m := u.mini
	var checks atomic.Int32
	m.over = func(uintptr) bool { checks.Add(1); return false }
	m.watchHover(1)
	if m.stopHover == nil {
		t.Fatal("no watch")
	}
	for deadline := time.Now().Add(2 * time.Second); checks.Load() < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the pointer isn't checked")
		}
	}
	u.fromMini()
	if m.stopHover != nil {
		t.Fatal("the watch goes on after it closes")
	}
	after := checks.Load()
	time.Sleep(3 * miniHoverEvery)
	if n := checks.Load(); n > after+1 {
		t.Fatalf("still checking after it closed: %d more", n-after)
	}
}

// The mini timer plays and pauses the music, apart from the timer, and
// hides its music button while there is no music.
func TestMiniPlaysMusic(t *testing.T) {
	u, _ := musicUI(t)
	u.openMini()
	m := u.mini
	if m.music.Visible() {
		t.Fatal("no music: no music button")
	}
	addSongs(t, u)
	if !m.music.Visible() || m.music.name != "Play music (Lazy Sunday)" {
		t.Fatalf("shown %v, %q", m.music.Visible(), m.music.name)
	}
	test.Tap(m.music)
	if !u.music.playing || m.music.name != "Pause music (Lazy Sunday)" {
		t.Fatalf("playing %v, %q", u.music.playing, m.music.name)
	}
	if u.svc.Focus().Active() {
		t.Fatal("the music leaves the timer alone")
	}
	u.music.next() // from the tray, say: the button follows
	if m.music.name != "Pause music (rain)" {
		t.Fatalf("%q", m.music.name)
	}
	test.Tap(m.music)
	if u.music.playing || m.music.name != "Play music (rain)" {
		t.Fatalf("paused: playing %v, %q", u.music.playing, m.music.name)
	}
}

// During Flow's focus the mini timer offers a break: off, saying how much
// more focus it needs, until one is earned; then it takes it. Pomodoro
// and Flow's break show no such button.
func TestMiniTakesFlowBreak(t *testing.T) {
	u, c := newFlowUI(t)
	u.openMini()
	m := u.mini
	if m.brk.Visible() {
		t.Fatal("a break button with no timer running")
	}
	u.svc.SetTimerMode(model.TimerFlow)
	u.svc.FocusStart(0)
	c.run(u, 4*time.Minute)
	m.update()
	if !m.brk.Visible() || !m.brk.Disabled() || !strings.Contains(m.brk.name, "more focus") {
		t.Fatalf("too soon: shown %v, off %v, %q", m.brk.Visible(), m.brk.Disabled(), m.brk.name)
	}
	test.Tap(m.brk)
	if u.svc.Focus().Phase != model.PhaseFocus {
		t.Fatal("an unearned break was taken")
	}
	c.run(u, 6*time.Minute) // 10 minutes: 2 of break
	m.update()
	if m.brk.Disabled() || m.brk.name != "Take a break (2 min)" {
		t.Fatalf("earned: off %v, %q", m.brk.Disabled(), m.brk.name)
	}
	// Past an hour the time shrinks to fit beside the four buttons (with
	// the music's).
	addSongs(t, u)
	c.run(u, 62*time.Minute)
	m.update()
	if room := float32(miniW - 16 - 8); m.time.MinSize().Width+m.buttons.MinSize().Width > room || m.time.TextSize >= miniTimeSize {
		t.Fatalf("%q at %v: %v + %v wider than %v", m.time.Text, m.time.TextSize, m.time.MinSize().Width, m.buttons.MinSize().Width, room)
	}
	test.Tap(m.brk)
	if fs := u.svc.Focus(); fs.Phase != model.PhaseShortBreak {
		t.Fatalf("break %+v", fs)
	}
	if m.brk.Visible() {
		t.Fatal("the break button stays during the break")
	}
}

// Its Minimize puts the mini timer away (hidden here; on Windows, to the
// taskbar) without going back to the full window; the tray's Mini timer
// brings it back.
func TestMiniMinimize(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.openMini()
	m := u.mini
	m.minimize()
	if !m.minimized {
		t.Fatal("not minimized")
	}
	if u.visible || !m.shown {
		t.Fatal("minimizing went back to the full window")
	}
	u.openMini() // the tray's Mini timer
	if m.minimized || !m.shown || u.visible {
		t.Fatalf("brought back: minimized %v, shown %v, full window %v", m.minimized, m.shown, u.visible)
	}
	m.minimize()
	u.fromMini()
	if m.minimized {
		t.Fatal("still minimized after closing")
	}
}
