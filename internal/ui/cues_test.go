package ui

import (
	"reflect"
	"sort"
	"testing"
	"time"

	"fyne.io/fyne/v2/test"

	"nogame/internal/app"
	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/sound"
)

// cueClock drives a cuePlayer with a fake clock and fake timers.
type cueClock struct {
	t      *testing.T
	now    time.Time
	timers []*fakeTimer
	played []sound.Cue
	on     bool
}

type fakeTimer struct {
	at      time.Time
	f       func()
	stopped bool
}

func newCueClock(t *testing.T) (*cueClock, *cuePlayer) {
	c := &cueClock{t: t, now: time.Date(2026, 10, 15, 9, 0, 0, 0, time.Local), on: true}
	p := newCuePlayer(func(q sound.Cue) { c.played = append(c.played, q) }, func() bool { return c.on })
	p.now = func() time.Time { return c.now }
	p.after = func(d time.Duration, f func()) func() {
		ft := &fakeTimer{at: c.now.Add(d), f: f}
		c.timers = append(c.timers, ft)
		return func() { ft.stopped = true }
	}
	return c, p
}

// run moves the clock to to, firing the timers due on the way.
func (c *cueClock) run(to time.Time) {
	sort.SliceStable(c.timers, func(i, j int) bool { return c.timers[i].at.Before(c.timers[j].at) })
	for _, ft := range c.timers {
		if ft.stopped || ft.at.After(to) {
			continue
		}
		c.now = ft.at
		ft.stopped = true
		ft.f()
	}
	c.now = to
}

func (c *cueClock) take() []sound.Cue {
	p := c.played
	c.played = nil
	return p
}

func running(p model.Phase, start time.Time, d time.Duration, cycle int) focus.State {
	return focus.State{Phase: p, StartedAt: start, EndsAt: start.Add(d), Planned: d, Cycle: cycle}
}

func TestCuesFocusSession(t *testing.T) {
	c, p := newCueClock(t)
	st := running(model.PhaseFocus, c.now, 25*time.Minute, 0)
	p.update(st, &focus.Transition{From: model.PhaseIdle, To: model.PhaseFocus})
	if got := c.take(); !reflect.DeepEqual(got, []sound.Cue{sound.CueStart}) {
		t.Fatalf("starting the first session: %v", got)
	}
	c.run(st.EndsAt.Add(-3500 * time.Millisecond))
	if got := c.take(); len(got) != 0 {
		t.Fatalf("nothing before the countdown: %v", got)
	}
	c.run(st.EndsAt)
	want := []sound.Cue{sound.CueFocusTick, sound.CueFocusTick, sound.CueFocusTick, sound.CueFocusEnd}
	if got := c.take(); !reflect.DeepEqual(got, want) {
		t.Fatalf("countdown and end: %v, want %v", got, want)
	}
	// The timer's tick then ends the phase: the end sound isn't repeated,
	// and the break that follows gets no start chime.
	c.now = st.EndsAt.Add(400 * time.Millisecond)
	brk := running(model.PhaseShortBreak, c.now, 5*time.Minute, 1)
	p.update(brk, &focus.Transition{From: model.PhaseFocus, To: model.PhaseShortBreak, Completed: true})
	if got := c.take(); len(got) != 0 {
		t.Fatalf("after the end: %v", got)
	}
	c.run(brk.EndsAt)
	if got := c.take(); !reflect.DeepEqual(got, []sound.Cue{sound.CueShortBreakEnd}) {
		t.Fatalf("short break: %v", got)
	}
	// The second session of the set starts without a chime.
	p.update(running(model.PhaseFocus, c.now, 25*time.Minute, 1), &focus.Transition{From: model.PhaseIdle, To: model.PhaseFocus})
	if got := c.take(); len(got) != 0 {
		t.Fatalf("only the first session of a set chimes: %v", got)
	}
}

func TestCuesEndStillPlaysWhenThePhaseEndsFirst(t *testing.T) {
	c, p := newCueClock(t)
	st := running(model.PhaseFocus, c.now, 25*time.Minute, 2)
	p.update(st, nil)
	c.run(st.EndsAt.Add(-time.Second))
	c.take()
	// The timer's tick ends the phase a moment before the end cue's timer.
	c.now = st.EndsAt.Add(-5 * time.Millisecond)
	p.update(focus.State{Phase: model.PhaseIdle, Next: model.PhaseShortBreak, Cycle: 3},
		&focus.Transition{From: model.PhaseFocus, To: model.PhaseIdle, Completed: true})
	c.run(st.EndsAt.Add(time.Second))
	if got := c.take(); !reflect.DeepEqual(got, []sound.Cue{sound.CueFocusEnd}) {
		t.Fatalf("the end sound plays once: %v", got)
	}
}

func TestCuesLongBreak(t *testing.T) {
	c, p := newCueClock(t)
	st := running(model.PhaseLongBreak, c.now, 15*time.Minute, 4)
	p.update(st, &focus.Transition{From: model.PhaseFocus, To: model.PhaseLongBreak, Completed: true})
	c.run(st.EndsAt.Add(-61 * time.Second))
	if got := c.take(); len(got) != 0 {
		t.Fatalf("early: %v", got)
	}
	c.run(st.EndsAt.Add(-59 * time.Second))
	if got := c.take(); !reflect.DeepEqual(got, []sound.Cue{sound.CueLongBreakSoon}) {
		t.Fatalf("a minute left: %v", got)
	}
	c.run(st.EndsAt)
	want := []sound.Cue{sound.CueBreakTick, sound.CueBreakTick, sound.CueBreakTick, sound.CueLongBreakEnd}
	if got := c.take(); !reflect.DeepEqual(got, want) {
		t.Fatalf("countdown and end: %v, want %v", got, want)
	}
	// A long break of a minute or so has no "a minute left" sound.
	if cues := phaseCues(model.PhaseLongBreak, 90*time.Second); cues[0].cue == sound.CueLongBreakSoon {
		t.Fatalf("short long break: %v", cues)
	}
}

func TestCuesFollowPauseAndExtend(t *testing.T) {
	c, p := newCueClock(t)
	st := running(model.PhaseFocus, c.now, 25*time.Minute, 1)
	p.update(st, nil)
	c.run(st.EndsAt.Add(-2500 * time.Millisecond)) // one tick, then pause
	c.take()
	paused := st
	paused.Paused, paused.PausedAt = true, c.now
	p.update(paused, nil)
	c.run(st.EndsAt.Add(time.Minute))
	if got := c.take(); len(got) != 0 {
		t.Fatalf("paused: %v", got)
	}
	// Resumed (the end moves by the pause) and extended by 5 minutes.
	resumed := st
	resumed.EndsAt = c.now.Add(2500*time.Millisecond + 5*time.Minute)
	p.update(resumed, nil)
	c.run(resumed.EndsAt.Add(-3500 * time.Millisecond))
	if got := c.take(); len(got) != 0 {
		t.Fatalf("before the new end: %v", got)
	}
	c.run(resumed.EndsAt)
	if got := c.take(); len(got) != 4 || got[3] != sound.CueFocusEnd {
		t.Fatalf("at the new end: %v", got)
	}
}

func TestCuesQuietWhenOffOrLate(t *testing.T) {
	c, p := newCueClock(t)
	c.on = false
	st := running(model.PhaseFocus, c.now, 25*time.Minute, 0)
	p.update(st, &focus.Transition{From: model.PhaseIdle, To: model.PhaseFocus})
	c.run(st.EndsAt)
	if got := c.take(); len(got) != 0 {
		t.Fatalf("sound cues off: %v", got)
	}

	// The computer slept through the end: the timers fire late and stay
	// quiet, and so does the phase ending when it wakes.
	c.on = true
	st = running(model.PhaseFocus, c.now, 25*time.Minute, 1)
	p.update(st, nil)
	for _, ft := range c.timers {
		ft.at = ft.at.Add(time.Hour)
	}
	c.run(st.EndsAt.Add(time.Hour))
	p.update(focus.State{Phase: model.PhaseIdle}, &focus.Transition{From: model.PhaseFocus, To: model.PhaseIdle, Completed: true})
	if got := c.take(); len(got) != 0 {
		t.Fatalf("after sleeping: %v", got)
	}
}

func TestStartingTheTimerChimes(t *testing.T) {
	u := newTestUI(t)
	snd := u.sound.(*fakeSound)
	test.Tap(u.dash.startBtn)
	deadline := time.Now().Add(2 * time.Second)
	for {
		snd.mu.Lock()
		got := append([]sound.Cue(nil), snd.cues...)
		snd.mu.Unlock()
		if len(got) > 0 {
			if !reflect.DeepEqual(got, []sound.Cue{sound.CueStart}) {
				t.Fatalf("cues %v", got)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("starting the first focus session should chime")
		}
		time.Sleep(10 * time.Millisecond)
	}
	u.svc.FocusStop("", "")
}

// A timer event without the timer's state (as undoing "Completed" for the
// current task used to send) must not cancel the running session's cues.
func TestCuesSurviveAnEventWithoutState(t *testing.T) {
	u := newTestUI(t)
	live := 0
	u.cues.after = func(time.Duration, func()) func() {
		live++
		stopped := false
		return func() {
			if !stopped {
				stopped = true
				live--
			}
		}
	}
	task, err := u.svc.QuickAdd("Essay")
	if err != nil {
		t.Fatal(err)
	}
	u.svc.FocusStart(task.ID)
	t.Cleanup(func() { u.svc.FocusStop("", "") })
	if !u.svc.Focus().Running() || live == 0 {
		t.Fatalf("running=%v live cues=%d", u.svc.Focus().Running(), live)
	}
	c, err := u.svc.CompleteTaskUndoable(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.svc.UndoComplete(c); err != nil {
		t.Fatal(err)
	}
	if live == 0 {
		t.Fatal("undoing a completion cancelled the running session's cues")
	}
	u.serviceEvent(app.Event{Kind: app.EvFocus})
	if live == 0 {
		t.Fatal("a timer event without a state cancelled the running session's cues")
	}
}

// A Flow session chimes softly as the long break is earned; pausing it
// cancels the chime (it is planned again on resuming).
func TestFlowLongBreakChime(t *testing.T) {
	c, p := newCueClock(t)
	longIn := 30 * time.Minute
	p.flow = func() focus.FlowView { return focus.FlowView{LongIn: longIn} }
	st := focus.State{Phase: model.PhaseFocus, Mode: focus.ModeFlow, StartedAt: c.now, EndsAt: c.now.Add(2 * time.Hour), Cycle: 1}
	p.update(st, &focus.Transition{From: model.PhaseIdle, To: model.PhaseFocus})
	c.take() // the start chime
	c.run(c.now.Add(29 * time.Minute))
	if got := c.take(); len(got) != 0 {
		t.Fatalf("early: %v", got)
	}
	c.run(c.now.Add(time.Minute))
	if got := c.take(); !reflect.DeepEqual(got, []sound.Cue{sound.CueLongBreakSoon}) {
		t.Fatalf("at 30 min: %v", got)
	}
	// Paused: nothing planned.
	paused := st
	paused.Paused, paused.PausedAt = true, c.now
	p.update(paused, nil)
	c.run(c.now.Add(3 * time.Hour))
	if got := c.take(); len(got) != 0 {
		t.Fatalf("paused: %v", got)
	}
}
