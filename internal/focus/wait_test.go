package focus

import (
	"testing"
	"time"

	"nogame/internal/model"
)

// toBreakEnd runs a focus session and the break after it to their ends.
func toBreakEnd(tm *Timer, cl *clock) time.Time {
	tm.Start(1)
	cl.add(tm.State().Remaining(cl.t))
	tm.Tick() // focus done, the break starts
	end := tm.State().EndsAt
	cl.add(tm.State().Remaining(cl.t))
	tm.Tick() // the break done
	return end
}

// A break that runs out leaves the timer waiting for focus; starting it
// ends the wait, recorded with how long it took.
func TestWaitAfterABreakEndsWhenFocusStarts(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	end := toBreakEnd(tm, cl)
	st := tm.State()
	if st.Active() || !st.Wait.On() || st.Wait.Break != model.PhaseShortBreak || !st.Wait.EndedAt.Equal(end) || !st.Wait.RestartAt.IsZero() {
		t.Fatalf("after the break: %+v", st)
	}
	cl.add(4 * time.Minute)
	tm.Tick() // nothing yet
	if !tm.State().Wait.On() || len(m.returns) != 0 {
		t.Fatal("still waiting")
	}
	tm.Start(-1)
	st = tm.State()
	if st.Phase != model.PhaseFocus || st.Wait.On() || len(m.returns) != 1 {
		t.Fatalf("focus started: %+v, %d returns", st, len(m.returns))
	}
	r := m.returns[0]
	if r.Outcome != model.ReturnStarted || r.Break != model.PhaseShortBreak || !r.EndedAt.Equal(end) || r.Waited() != 4*time.Minute || !r.Returned() {
		t.Fatalf("recorded %+v (waited %v)", r, r.Waited())
	}
}

// With focus starting on its own, it starts RestartAfter the break's end,
// recorded as such; StartFocus (Home's task button) ends a wait too.
func TestWaitStartsFocusOnItsOwn(t *testing.T) {
	c := cfg
	c.AutoStartFocus = true
	tm, m, cl, _ := setup(c)
	end := toBreakEnd(tm, cl)
	if w := tm.State().Wait; !w.RestartAt.Equal(end.Add(RestartAfter)) || tm.State().Active() {
		t.Fatalf("waits until %v, active %v", w.RestartAt, tm.State().Active())
	}
	cl.add(RestartAfter)
	tm.Tick()
	if st := tm.State(); st.Phase != model.PhaseFocus || st.Wait.On() || len(m.returns) != 1 || m.returns[0].Outcome != model.ReturnAuto ||
		m.returns[0].Waited() != RestartAfter {
		t.Fatalf("on its own: %+v, returns %+v", st, m.returns)
	}
	// Turned off while waiting: it doesn't.
	cl.add(tm.State().Remaining(cl.t))
	tm.Tick() // focus 2 done: the long break (every 2)
	cl.add(tm.State().Remaining(cl.t))
	tm.Tick()
	if w := tm.State().Wait; w.Break != model.PhaseLongBreak || w.RestartAt.IsZero() {
		t.Fatalf("after the long break: %+v", w)
	}
	c.AutoStartFocus = false
	tm.SetConfig(c)
	cl.add(2 * RestartAfter)
	tm.Tick()
	if st := tm.State(); st.Active() || !st.Wait.On() {
		t.Fatalf("turned off: %+v", st)
	}
	tm.StartFocus(-1)
	if len(m.returns) != 2 || m.returns[1].Outcome != model.ReturnStarted {
		t.Fatalf("returns %+v", m.returns)
	}
}

// Done for now ends the wait with no focus; a wait no one answers ends
// after WaitMax.
func TestWaitDoneForNowAndLapse(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	toBreakEnd(tm, cl)
	cl.add(3 * time.Minute)
	tm.DoneForNow()
	if st := tm.State(); st.Wait.On() || st.Active() || len(m.returns) != 1 || m.returns[0].Outcome != model.ReturnDone ||
		m.returns[0].Waited() != 3*time.Minute || m.returns[0].Returned() {
		t.Fatalf("done for now: %+v, %+v", st, m.returns)
	}
	if m.saved.Wait.On() {
		t.Fatal("the saved state still waits")
	}
	tm.Start(-1)
	if len(m.returns) != 1 {
		t.Fatal("a start after Done for now is no return")
	}
	end := toBreakEndFromFocus(tm, cl)
	cl.jump(WaitMax + time.Hour) // away: the computer asleep, say
	tm.Tick()
	if st := tm.State(); st.Wait.On() || len(m.returns) != 2 || m.returns[1].Outcome != model.ReturnLapsed ||
		!m.returns[1].ClosedAt.Equal(end.Add(WaitMax)) {
		t.Fatalf("lapsed: %+v, %+v", st, m.returns)
	}
}

// toBreakEndFromFocus runs the focus session going on and its break to
// their ends.
func toBreakEndFromFocus(tm *Timer, cl *clock) time.Time {
	cl.add(tm.State().Remaining(cl.t))
	tm.Tick()
	end := tm.State().EndsAt
	cl.add(tm.State().Remaining(cl.t))
	tm.Tick()
	return end
}

// A break skipped waits from then; a break that ended unseen (the computer
// asleep through its end) doesn't wait: nobody is there to come back. A
// start missed while asleep doesn't happen on waking.
func TestWaitSkippedAndUnseenBreaks(t *testing.T) {
	tm, _, cl, _ := setup(cfg)
	tm.Start(1)
	cl.add(tm.State().Remaining(cl.t))
	tm.Tick() // the break runs
	cl.add(time.Minute)
	tm.Skip()
	if w := tm.State().Wait; !w.On() || !w.EndedAt.Equal(cl.t) {
		t.Fatalf("skipped: %+v", w)
	}
	tm.Start(-1)
	cl.add(tm.State().Remaining(cl.t))
	tm.Tick() // the next break runs
	cl.jump(tm.State().Remaining(cl.t) + time.Hour)
	tm.Tick()
	if st := tm.State(); st.Active() || st.Wait.On() {
		t.Fatalf("break ended unseen: %+v", st)
	}

	c := cfg
	c.AutoStartFocus = true
	tm, _, cl, _ = setup(c)
	toBreakEnd(tm, cl)
	cl.jump(RestartAfter + time.Hour)
	tm.Tick()
	if st := tm.State(); st.Active() || !st.Wait.On() || !st.Wait.RestartAt.IsZero() {
		t.Fatalf("a start missed asleep: %+v", st)
	}
}

// A wait goes on across a restart of the app.
func TestWaitSurvivesARestart(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	toBreakEnd(tm, cl)
	saved := m.saved
	tm2 := New(cfg, m, cl.now, nil)
	tm2.Restore(saved, time.Time{})
	if w := tm2.State().Wait; !w.On() || !w.EndedAt.Equal(saved.Wait.EndedAt) {
		t.Fatalf("restored %+v", w)
	}
	cl.add(10 * time.Minute)
	tm2.Start(-1)
	if len(m.returns) != 1 || m.returns[0].Waited() != 10*time.Minute {
		t.Fatalf("returns %+v", m.returns)
	}
}

// In Flow, a break that runs out waits for focus too, recorded as Flow's;
// ending a break early goes straight back to focus, with no wait.
func TestWaitAfterAFlowBreak(t *testing.T) {
	tm, m, cl, _ := setup(flowCfg)
	tm.Start(4)
	cl.add(30 * time.Minute)
	tm.TakeBreak(false)
	cl.add(2 * time.Minute)
	tm.EndBreak()
	if st := tm.State(); st.Phase != model.PhaseFocus || st.Wait.On() {
		t.Fatalf("ended early: %+v", st)
	}
	cl.add(10 * time.Minute)
	tm.TakeBreak(false)
	cl.add(tm.State().Remaining(cl.t))
	tm.Tick()
	if w := tm.State().Wait; !w.On() || w.Break != model.PhaseShortBreak {
		t.Fatalf("ran out: %+v", w)
	}
	cl.add(time.Minute)
	tm.Start(-1)
	if len(m.returns) != 1 || m.returns[0].Mode != string(ModeFlow) || m.returns[0].Waited() != time.Minute {
		t.Fatalf("returns %+v", m.returns)
	}
}
