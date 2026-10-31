package ui

import (
	"image/color"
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
