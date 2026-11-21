package ui

import (
	"testing"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
)

// The timer panel is outlined in what it is doing: focus amber, a break's
// green, the wait after a break (blocking's colour once it drags on), half
// strength while paused, the plain glass edge when idle.
func TestTimerFrameFollowsTheSession(t *testing.T) {
	u := newTestUI(t)
	d, now := u.dash, time.Now()
	for _, c := range []struct {
		name  string
		fs    focus.State
		color any
		width float32
	}{
		{"idle", focus.State{Phase: model.PhaseIdle}, panelStroke(), 1},
		{"focus", focus.State{Phase: model.PhaseFocus}, cFocus(), 2},
		{"paused", focus.State{Phase: model.PhaseFocus, Paused: true}, withAlpha(cFocus(), 0x80), 2},
		{"break", focus.State{Phase: model.PhaseShortBreak}, cBreak(), 2},
		{"just back", focus.State{Phase: model.PhaseIdle, Wait: focus.Wait{EndedAt: now.Add(-time.Minute)}}, focusInk, 2},
		{"drifting", focus.State{Phase: model.PhaseIdle, Wait: focus.Wait{EndedAt: now.Add(-10 * time.Minute)}}, cBlocks(), 2},
	} {
		d.showFrame(c.fs, now)
		if f := d.timerFrame; f.StrokeColor != c.color || f.StrokeWidth != c.width {
			t.Errorf("%s: %v at %v", c.name, f.StrokeColor, f.StrokeWidth)
		}
	}
}

// Numbers wear what they mean; a nought stays plain.
func TestStatNumbersWearTheirMeaning(t *testing.T) {
	newTestUI(t)
	s := newStatTile("Times blocked").colored(cBlocks)
	s.set("4", "")
	if s.value.Color != cBlocks() {
		t.Fatal("4 times blocked: blocking's colour")
	}
	s.set("0", "")
	if s.value.Color == cBlocks() {
		t.Fatal("none: plain")
	}
}
