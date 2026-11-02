package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
)

// The session's colours: in focus the scene warms, the phase reads in
// amber and blocking in ember; on a break the scene cools and the phase
// reads in sage; paused or idle the scene is as chosen.
func TestSessionColours(t *testing.T) {
	u, c := newFlowUI(t)
	d := u.dash
	light := func() color.NRGBA { return color.NRGBAModel.Convert(u.bg.mood.FillColor).(color.NRGBA) }
	d.tick(c.now())
	if u.bg.moodNow != moodIdle || light().A != 0 {
		t.Fatalf("idle: mood %v, light %v", u.bg.moodNow, light())
	}
	u.svc.SetTimerMode(model.TimerFlow)
	u.svc.FocusStart(0)
	c.run(u, 12*time.Minute)
	d.tick(c.now())
	if u.bg.moodNow != moodFocus || d.phase.Color != focusInk {
		t.Fatalf("focus: mood %v, phase in %v", u.bg.moodNow, d.phase.Color)
	}
	u.bg.setMood(moodIdle, true)
	u.bg.setMood(moodFocus, true) // at once, as with animations off
	if light() != moodFocus.light() {
		t.Fatalf("focus light %v", light())
	}
	u.svc.FocusTakeBreak(false)
	d.tick(c.now())
	if u.bg.moodNow != moodBreak || d.phase.Color != breakInk {
		t.Fatalf("break: mood %v, phase in %v", u.bg.moodNow, d.phase.Color)
	}
	u.svc.FocusPause()
	d.tick(c.now())
	if u.bg.moodNow != moodIdle || d.phase.Color != cMuted() {
		t.Fatalf("paused: mood %v, phase in %v", u.bg.moodNow, d.phase.Color)
	}
	// The session's colours are its own, not the accent's.
	if cFocus() == accent() || cBlocks() == accent() || cBreak() == accent() {
		t.Fatal("a session colour is the accent")
	}
}

// The clock is always the time of day. While a session runs one line
// under it says what the session is doing, in its colour, naming the list
// it blocks; the session's time and task are the timer panel's, so they
// show once. Idle, the task chosen for the next session sits under it.
func TestClockStaysTheTimeOfDay(t *testing.T) {
	u, c := newFlowUI(t)
	d := u.dash
	if _, err := u.svc.QuickAdd("Essay draft"); err != nil {
		t.Fatal(err)
	}
	all, _ := u.svc.Tasks()
	u.svc.FocusSetTask(all[0].ID)
	d.tick(c.now())
	if d.stateLine.Visible() || d.timeFg.Text != c.now().Format("15:04") || !d.taskLine.Visible() {
		t.Fatalf("idle: the clock shows %q, state line %v, task line %v", d.timeFg.Text, d.stateLine.Visible(), d.taskLine.Visible())
	}
	u.svc.SetTimerMode(model.TimerFlow)
	u.svc.FocusStart(all[0].ID)
	c.run(u, 12*time.Minute)
	d.tick(c.now())
	if d.timeFg.Text != c.now().Format("15:04") || d.dateFg.Text != c.now().Format(clockDate) {
		t.Fatalf("focus: the clock shows %q / %q, not the time of day", d.dateFg.Text, d.timeFg.Text)
	}
	if !d.stateLine.Visible() || d.stateFg.Color != focusInk || !strings.HasPrefix(d.stateFg.Text, "Focus") {
		t.Fatalf("focus line %q in %v", d.stateFg.Text, d.stateFg.Color)
	}
	if d.taskLine.Visible() || d.countdown.Text != "12:00" || !strings.Contains(d.workingOn.Text, all[0].Title) {
		t.Fatalf("the timer panel has the time (%q) and task (%q), the clock not the task", d.countdown.Text, d.workingOn.Text)
	}
	if pol := u.svc.Policy(); len(pol.Active) > 0 {
		l, _ := u.svc.BlockList(pol.Active[0].ListID)
		if !strings.Contains(d.stateFg.Text, l.Name+" blocked until") {
			t.Fatalf("focus line %q doesn't name the list %q", d.stateFg.Text, l.Name)
		}
	}
	u.svc.FocusTakeBreak(false)
	d.tick(c.now())
	if !strings.HasPrefix(d.stateFg.Text, "Break · back to focus at") || d.stateFg.Color != breakInk {
		t.Fatalf("break: %q", d.stateFg.Text)
	}
	u.svc.FocusPause()
	d.tick(c.now())
	if !strings.HasPrefix(d.stateFg.Text, "Paused") || d.stateFg.Color != cMuted() {
		t.Fatalf("paused: %q", d.stateFg.Text)
	}
	u.svc.FocusStop("", "")
	d.tick(c.now())
	if d.stateLine.Visible() || d.faceLine != "" {
		t.Fatal("stopped: just the clock again")
	}
}
