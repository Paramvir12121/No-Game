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
			EndsAt: now.Add(108 * time.Minute)}, "FLOW · FOCUS", "12:00"},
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

// The mini timer plays and pauses the music, apart from the timer: its
// button shows during focus while there is music, and not when idle.
func TestMiniPlaysMusic(t *testing.T) {
	u, _ := musicUI(t)
	u.openMini()
	m := u.mini
	addSongs(t, u)
	if m.music.Visible() {
		t.Fatal("a music button with no focus running")
	}
	test.Tap(m.toggle)
	if !m.music.Visible() || m.music.name != "Play music (Lazy Sunday)" {
		t.Fatalf("shown %v, %q", m.music.Visible(), m.music.name)
	}
	test.Tap(m.music)
	if !u.music.playing || m.music.name != "Pause music (Lazy Sunday)" {
		t.Fatalf("playing %v, %q", u.music.playing, m.music.name)
	}
	u.music.next() // from the tray, say: the button follows
	if m.music.name != "Pause music (rain)" {
		t.Fatalf("%q", m.music.name)
	}
	test.Tap(m.music)
	if u.music.playing || m.music.name != "Play music (rain)" {
		t.Fatalf("paused: playing %v, %q", u.music.playing, m.music.name)
	}
	if !u.svc.Focus().Running() {
		t.Fatal("the music leaves the timer alone")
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
	if m.brk.Disabled() || m.brk.name != "Take a break (2 min)" || m.brk.Text != "2 min" {
		t.Fatalf("earned: off %v, %q %q", m.brk.Disabled(), m.brk.name, m.brk.Text)
	}
	// Past an hour the time shrinks to fit beside the four buttons (with
	// the music's).
	addSongs(t, u)
	c.run(u, 62*time.Minute)
	m.update()
	if room := float32(miniW - 14 - 12); m.time.MinSize().Width+m.buttons.MinSize().Width > room || m.time.TextSize >= miniTimeSize {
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

// Idle, the mini timer offers Pomodoro and Flow, with what each brings;
// a tap or F switches them. Once a timer runs, the step shows instead and
// F leaves the mode alone.
func TestMiniSwitchesMode(t *testing.T) {
	u := newTestUI(t)
	u.openMini()
	m := u.mini
	if !m.modes.Visible() || !m.pomo.on || m.hint.Text != "then 5 min break" {
		t.Fatalf("idle: modes %v, Pomodoro on %v, hint %q", m.modes.Visible(), m.pomo.on, m.hint.Text)
	}
	test.Tap(m.flow)
	if u.svc.Focus().Mode != focus.ModeFlow || !m.flow.on || !strings.HasPrefix(m.hint.Text, "1 min break per ") {
		t.Fatalf("Flow: mode %q, on %v, hint %q", u.svc.Focus().Mode, m.flow.on, m.hint.Text)
	}
	if m.time.Text != "00:00" {
		t.Fatalf("Flow counts up from %q", m.time.Text)
	}
	key := func(k fyne.KeyName) { m.w.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: k}) }
	key(fyne.KeyF)
	if u.svc.Focus().Mode == focus.ModeFlow || m.time.Text != "25:00" {
		t.Fatalf("F: mode %q, %q", u.svc.Focus().Mode, m.time.Text)
	}
	key(fyne.KeySpace)
	if m.modes.Visible() || !m.phase.Visible() {
		t.Fatal("the modes show while a timer runs")
	}
	key(fyne.KeyF)
	if u.svc.Focus().Mode == focus.ModeFlow {
		t.Fatal("F switched the mode of a running timer")
	}
	if m.toggle.fill.FillColor != focusInk || m.prog.fill.FillColor != focusInk {
		t.Fatal("the main button and the bar aren't in the step's colour")
	}
}

// The window keeps one size: the panel grows inside it (Windows draws a
// window resized after it shows squeezed into its old size).
func TestMiniWindowKeepsItsSize(t *testing.T) {
	u := newTestUI(t)
	u.openMini()
	m := u.mini
	size := m.w.Canvas().Size()
	m.openList()
	m.closeList()
	if m.w.Canvas().Size() != size || size != fyne.NewSize(miniWinW, miniWinH) {
		t.Fatalf("window %v, then %v", size, m.w.Canvas().Size())
	}
}

// The task line names the current task with its sub-tasks done; a click
// on it (or T) drops down today's tasks: Daily and To-dos, ticked off
// there, a target making one current (its sub-tasks then listed to tick),
// a field adding one, and Esc putting the list away.
func TestMiniTaskList(t *testing.T) {
	u := newTestUI(t)
	report, _ := u.svc.QuickAdd("Write the report")
	u.svc.QuickAdd("Call the bank")
	u.svc.QuickAddDaily("Stretch")
	u.svc.AddSubtask(report.ID, "Outline")
	u.svc.AddSubtask(report.ID, "Draft")
	u.openMini()
	m := u.mini
	if m.task.title.Text != "Pick a task" {
		t.Fatalf("no task: %q", m.task.title.Text)
	}
	test.Tap(m.task)
	l := m.list
	if !m.listOpen || m.panel.Size().Height != miniH+miniListH || !l.daily || len(l.checks) != 1 {
		t.Fatalf("open %v, height %v, daily %v, rows %d", m.listOpen, m.panel.Size().Height, l.daily, len(l.checks))
	}
	test.Tap(l.todoT)
	// The test data has one to-do of its own, first.
	if l.daily || len(l.checks) != 3 || l.count.Text != "0 of 5 done" {
		t.Fatalf("To-dos (2 sub-tasks counted): rows %d, %q", len(l.checks), l.count.Text)
	}
	test.Tap(l.targets[1]) // Write the report
	if u.svc.Focus().TaskID != report.ID {
		t.Fatal("the target didn't make the task current")
	}
	if m.task.title.Text != "Write the report" || m.task.note.Text != "0/2" || len(l.subs) != 2 {
		t.Fatalf("task line %q %q, sub-tasks listed %d", m.task.title.Text, m.task.note.Text, len(l.subs))
	}
	test.Tap(l.subs[0])
	if m.task.note.Text != "1/2" {
		t.Fatalf("a sub-task ticked: %q", m.task.note.Text)
	}
	test.Tap(l.checks[2])              // Call the bank
	if l.count.Text != "2 of 5 done" { // a sub-task and a task
		t.Fatalf("ticked: %q", l.count.Text)
	}
	l.add.SetText("Buy stamps")
	l.add.OnSubmitted(l.add.Text)
	if len(l.checks) != 4 || l.add.Text != "" {
		t.Fatalf("added: rows %d, field %q", len(l.checks), l.add.Text)
	}
	// Any task's sub-tasks show with its arrow, the current one's at once.
	other, _ := u.svc.QuickAdd("Plan the trip")
	u.svc.AddSubtask(other.ID, "Book the train")
	l.refresh()
	if len(l.subs) != 2 || l.toggles[other.ID] == nil {
		t.Fatalf("before: %d sub-tasks shown", len(l.subs))
	}
	test.Tap(l.toggles[other.ID])
	if len(l.subs) != 3 {
		t.Fatalf("shown: %d sub-tasks", len(l.subs))
	}
	test.Tap(l.toggles[report.ID]) // the current task's, hidden
	if len(l.subs) != 1 {
		t.Fatalf("hidden: %d sub-tasks", len(l.subs))
	}
	m.w.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if m.listOpen || m.panel.Size().Height != miniH || !m.shown {
		t.Fatalf("Esc: open %v, height %v", m.listOpen, m.panel.Size().Height)
	}
	m.w.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyT})
	if !m.listOpen {
		t.Fatal("T didn't open the list")
	}
}

// In Flow's break the mini timer offers Skip, back to focus; the task
// line then says what comes next.
func TestMiniSkipsFlowBreak(t *testing.T) {
	u, c := newFlowUI(t)
	task, _ := u.svc.QuickAdd("Essay")
	u.svc.SetTimerMode(model.TimerFlow)
	u.svc.FocusStart(task.ID)
	u.openMini()
	m := u.mini
	c.run(u, 10*time.Minute)
	m.update()
	if m.skip.Visible() {
		t.Fatal("Skip during focus")
	}
	test.Tap(m.brk)
	m.update()
	if !m.skip.Visible() || m.task.lead.Text != "Next" || m.task.title.Text != "Essay" {
		t.Fatalf("break: skip %v, %q %q", m.skip.Visible(), m.task.lead.Text, m.task.title.Text)
	}
	test.Tap(m.skip)
	if fs := u.svc.Focus(); fs.Phase != model.PhaseFocus {
		t.Fatalf("after Skip: %+v", fs)
	}
}

// The wheel over the idle Pomodoro time changes the focus length a
// minute a notch, shown at once and saved once it rests.
func TestMiniWheelSetsFocusLength(t *testing.T) {
	u, db := newTestUIStore(t)
	relaxProtection(t, db)
	u.openMini()
	m := u.mini
	var waiting []func()
	m.after = func(_ time.Duration, f func()) { waiting = append(waiting, f) }
	over := m.time.Position().Add(fyne.NewPos(5, 5))
	d := findAll[*miniDrag](m.w.Content())[0]
	d.Scrolled(&fyne.ScrollEvent{PointEvent: fyne.PointEvent{Position: over}, Scrolled: fyne.Delta{DY: 10}})
	d.Scrolled(&fyne.ScrollEvent{PointEvent: fyne.PointEvent{Position: over}, Scrolled: fyne.Delta{DY: 10}})
	d.Scrolled(&fyne.ScrollEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(300, 90)}, Scrolled: fyne.Delta{DY: 10}}) // off the time
	if m.time.Text != "27:00" || m.time.Color != accent() {
		t.Fatalf("shown %q", m.time.Text)
	}
	if u.svc.Settings().FocusMin != 25 {
		t.Fatal("saved before the wheel rests")
	}
	for len(waiting) > 0 {
		f := waiting[0]
		waiting = waiting[1:]
		f()
	}
	if got := u.svc.Settings().FocusMin; got != 27 || m.time.Text != "27:00" || m.time.Color == accent() {
		t.Fatalf("saved %d, shown %q", got, m.time.Text)
	}
}

// Stopping a Pomodoro focus asks why in the mini timer itself, enlarged
// meanwhile; Keep going leaves the timer on and shrinks it back.
func TestMiniStopAsksInPlace(t *testing.T) {
	u := newTestUI(t)
	u.openMini()
	m := u.mini
	m.after = func(_ time.Duration, f func()) { f() }
	test.Tap(m.toggle)
	test.Tap(m.stop)
	if u.visible || !m.asking || m.panel.Size().Width != miniAskW {
		t.Fatalf("full window %v, asking %v, width %v", u.visible, m.asking, m.panel.Size().Width)
	}
	top := m.w.Canvas().Overlays().Top()
	if top == nil {
		t.Fatal("nothing asked in the mini timer")
	}
	test.Tap(findButton(t, top, "Keep going"))
	if m.asking || m.panel.Size().Width != miniW || !u.svc.Focus().Running() {
		t.Fatalf("after: asking %v, width %v, running %v", m.asking, m.panel.Size().Width, u.svc.Focus().Running())
	}
}

// Its right-click menu switches the mode, opens the tasks, and keeps the
// mini timer on top and see-through, or not.
func TestMiniMenu(t *testing.T) {
	u := newTestUI(t)
	u.openMini()
	m := u.mini
	pick := func(label string) {
		for _, c := range m.menuChoices() {
			if c.item.Label == label {
				c.do()
				return
			}
		}
		t.Fatalf("no %q in the menu", label)
	}
	pick("Flow")
	if u.svc.Focus().Mode != focus.ModeFlow {
		t.Fatal("Flow from the menu")
	}
	pick("Tasks")
	if !m.listOpen {
		t.Fatal("Tasks from the menu")
	}
	pick("Keep on top")
	pick("See-through (80%)")
	if m.pref(miniTopPref) || m.pref(miniSeePref) {
		t.Fatal("the menu's options aren't saved")
	}
	m.showMenu(fyne.NewPos(10, 10)) // Fyne's menu, off Windows
	if m.w.Canvas().Overlays().Top() == nil {
		t.Fatal("no menu shown")
	}
}

// While it asks something, its keys are the dialog's (Space doesn't pause,
// Esc doesn't close it mid-question); closed meanwhile (from the tray, say)
// it drops the question and opens again as it was.
func TestMiniWhileAsking(t *testing.T) {
	u := newTestUI(t)
	u.openMini()
	m := u.mini
	m.after = func(time.Duration, func()) {} // the question stays
	test.Tap(m.toggle)
	test.Tap(m.stop)
	if !m.asking {
		t.Fatal("not asking")
	}
	key := func(k fyne.KeyName) { m.w.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: k}) }
	key(fyne.KeySpace)
	key(fyne.KeyEscape)
	if !u.svc.Focus().Running() || !m.shown {
		t.Fatalf("keys acted while asking: running %v, shown %v", u.svc.Focus().Running(), m.shown)
	}
	u.Show() // the tray's Open No-Game
	u.openMini()
	if m.asking || m.w.Canvas().Overlays().Top() != nil || m.panel.Size().Width != miniW {
		t.Fatalf("opened again: asking %v, width %v", m.asking, m.panel.Size().Width)
	}
}

// Spaces alone add no task.
func TestMiniAddsNoBlankTask(t *testing.T) {
	u := newTestUI(t)
	u.openMini()
	m := u.mini
	m.openList()
	before, _ := u.svc.Checklist()
	m.list.addTask("   ")
	if after, _ := u.svc.Checklist(); len(after) != len(before) {
		t.Fatal("a blank task was added")
	}
}

// Over a task's tick the mini timer stays solid: Fyne says the pointer has
// left the body for it, but it is still over the window.
func TestMiniSolidOverTaskTick(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.svc.QuickAddDaily("Stretch")
	u.openMini()
	m := u.mini
	m.toggleList()
	var waiting []func()
	m.after = func(_ time.Duration, f func()) { waiting = append(waiting, f) }
	wait := func() {
		for len(waiting) > 0 {
			f := waiting[0]
			waiting = waiting[1:]
			f()
		}
	}
	inWindow := true
	m.overNow = func() bool { return inWindow }
	m.solid = false
	c := m.w.Canvas()
	test.MoveMouse(c, fyne.NewPos(20, 20)) // the body
	if !m.solid || len(m.list.checks) == 0 {
		t.Fatalf("solid %v, ticks %d", m.solid, len(m.list.checks))
	}
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(m.list.checks[0]).Add(fyne.NewPos(8, 8))
	test.MoveMouse(c, at) // onto the tick
	wait()
	if !m.solid {
		t.Fatal("see-through with the pointer over a task's tick")
	}
	inWindow = false
	test.MoveMouse(c, fyne.NewPos(-10, -10)) // gone
	m.pointerOut()                           // as the watch would see it go
	wait()
	if m.solid {
		t.Fatal("still solid after the pointer left")
	}
}

// Each opening of the mini timer is a new window, showing the present: one
// kept hidden between openings came back showing "Break over" over a
// focus started meanwhile in the full window.
func TestMiniOpensAnew(t *testing.T) {
	u := newTestUI(t)
	u.openMini()
	first := u.mini.w
	u.Show() // the full window takes its place
	if u.mini.shown {
		t.Fatal("the mini timer still shown with the full window")
	}
	u.svc.FocusStartNow(0)
	u.openMini()
	if u.mini.w == first {
		t.Fatal("the mini timer opened in the window it had before")
	}
	if !u.mini.shown || u.mini.time.Text == "" {
		t.Fatal("the new mini timer isn't showing")
	}
	if got := u.mini.phase.Text; !strings.Contains(strings.ToUpper(got), "FOCUS") {
		t.Fatalf("the mini timer says %q, want the focus started", got)
	}
}
