package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/stats"
)

// between reports whether focus blocking carries on between sessions now.
func (e *env) between() bool {
	for _, src := range e.s.Policy().Active {
		if src.Kind == model.SourceFocus && src.Title == policy.BetweenSessions {
			return true
		}
	}
	return false
}

func (e *env) returns(t *testing.T) []model.BreakReturn {
	t.Helper()
	day := stats.StartOfDay(e.now)
	rs, err := e.s.BreakReturns(day, stats.AddDays(day, 1))
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

// After a short break, focus blocking carries on until the next session
// starts, and how long coming back took is recorded; after the long break,
// which ends a set, it doesn't.
func TestBlockingBetweenSessions(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.LongBreakEvery = 2 })
	if e.s.Settings().FocusBlockListID == 0 || !e.s.Settings().BlockBetweenSessions {
		t.Fatal("blocking between sessions is on by default, with the focus list")
	}
	e.s.FocusStart(0)
	e.run(25 * time.Minute) // the short break runs
	if !e.s.Focus().Phase.IsBreak() || e.between() {
		t.Fatalf("on the break: %+v, between %v", e.s.Focus(), e.between())
	}
	e.run(5*time.Minute + 30*time.Second)
	if fs := e.s.Focus(); fs.Active() || !fs.Wait.On() || !e.between() {
		t.Fatalf("after the break: %+v, between %v", fs, e.between())
	}
	e.run(3 * time.Minute)
	e.s.FocusStart(0)
	if e.between() || e.s.Focus().Phase != model.PhaseFocus {
		t.Fatal("focus again: its own blocking, not the wait's")
	}
	rs := e.returns(t)
	if len(rs) != 1 || rs[0].Outcome != model.ReturnStarted || rs[0].Waited() != 3*time.Minute+30*time.Second {
		t.Fatalf("returns %+v", rs)
	}
	e.run(25*time.Minute + 15*time.Minute + 30*time.Second) // the second session, then the long break
	if fs := e.s.Focus(); !fs.Wait.On() || fs.Wait.Break != model.PhaseLongBreak || e.between() {
		t.Fatalf("after the long break: %+v, between %v", fs.Wait, e.between())
	}
}

// Ending the wait with Done for now, while blocking carries on, ends a
// blocking session: it needs the unlock stopping one does. So does
// stopping a short break, after which blocking would carry on.
func TestDoneForNowNeedsTheStopUnlock(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.ChallengeLen = 10 })
	e.s.FocusStart(0)
	e.run(25 * time.Minute)
	if err := e.s.FocusStop("", ""); !errors.Is(err, ErrUnlock) || !e.s.Focus().Active() {
		t.Fatalf("stopping the short break: %v", err)
	}
	e.run(5*time.Minute + 30*time.Second)
	if err := e.s.FocusDoneForNow(""); !errors.Is(err, ErrUnlock) || !e.s.Focus().Wait.On() {
		t.Fatalf("Done for now without an unlock: %v", err)
	}
	if err := e.s.FocusDoneForNow(e.unlockFor(t, ActStopSession)); err != nil {
		t.Fatal(err)
	}
	if e.s.Focus().Wait.On() || e.between() {
		t.Fatal("Done for now: no more waiting, nor blocking")
	}
	if rs := e.returns(t); len(rs) != 1 || rs[0].Outcome != model.ReturnDone || rs[0].Returned() {
		t.Fatalf("returns %+v", rs)
	}
}

// With the setting off nothing blocks after a break, and Done for now asks
// nothing; turning it off while it blocks is a loosening.
func TestBlockingBetweenSessionsOff(t *testing.T) {
	e := newEnv(t)
	e.s.FocusStart(0)
	e.run(30*time.Minute + 30*time.Second)
	if !e.between() {
		t.Fatal("blocking between sessions")
	}
	tune(t, e, func(st *model.Settings) { st.ChallengeLen = 10 })
	st := e.s.Settings()
	st.BlockBetweenSessions = false
	if err := e.s.SaveSettings(st, ""); !errors.Is(err, ErrUnlock) || !e.s.Settings().BlockBetweenSessions {
		t.Fatalf("turning it off while it blocks: %v", err)
	}
	if err := e.s.SaveSettings(st, e.unlockFor(t, ActChange)); err != nil {
		t.Fatal(err)
	}
	if e.between() || !e.s.Focus().Wait.On() {
		t.Fatal("off: the wait goes on, blocking doesn't")
	}
	if err := e.s.FocusDoneForNow(""); err != nil {
		t.Fatalf("Done for now with nothing blocking: %v", err)
	}
}

// When a break ends, the notification says what coming back earns: the
// goal, the streak, and the next session with its task.
func TestBreakOverSaysWhatComingBackEarns(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.DailyGoalMin, st.StreakMinMin, st.LongBreakEvery = 120, 60, 4 })
	task, err := e.s.QuickAdd("Essay draft")
	if err != nil {
		t.Fatal(err)
	}
	e.s.FocusStart(task.ID)
	e.run(25*time.Minute + 5*time.Minute + 30*time.Second)
	want := []string{"25m of your 2h goal: 1h 35m to go", "35m more today starts a streak", "Next: Essay draft · session 2 of 4"}
	if got := e.s.ReturnPitch(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("pitch %q", got)
	}
	e.n.mu.Lock()
	last := e.n.got[len(e.n.got)-1]
	e.n.mu.Unlock()
	if last != "Break over: "+want[0]+"\n"+want[1]+"\nNext: “Essay draft”." {
		t.Fatalf("notification %q", last)
	}
}

// Stats: the average wait of the breaks come back from, day by day, and
// every break.
func TestReturnReport(t *testing.T) {
	e := newEnv(t)
	day := stats.StartOfDay(e.now)
	at := func(h, m int) time.Time { return day.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute) }
	for _, r := range []model.BreakReturn{
		{Break: model.PhaseShortBreak, EndedAt: at(9, 0), ClosedAt: at(9, 2), Outcome: model.ReturnStarted},
		{Break: model.PhaseShortBreak, EndedAt: at(10, 0), ClosedAt: at(10, 6), Outcome: model.ReturnAuto},
		{Break: model.PhaseLongBreak, EndedAt: at(11, 0), ClosedAt: at(11, 30), Outcome: model.ReturnDone},
		{Break: model.PhaseShortBreak, EndedAt: at(24+9, 0), ClosedAt: at(24+9, 10), Outcome: model.ReturnStarted},
	} {
		if err := e.st.RecordBreakReturn(r); err != nil {
			t.Fatal(err)
		}
	}
	r, err := e.s.ReturnReport(day, stats.AddDays(day, 2))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Breaks) != 4 || r.Returned != 3 || r.AvgSec != 6*60 || r.LongSec != 10*60 {
		t.Fatalf("report %+v", r)
	}
	if len(r.Days) != 2 || r.DayAvgSec[0] != 4*60 || r.DayCount[0] != 2 || r.DayAvgSec[1] != 10*60 || r.DayCount[1] != 1 {
		t.Fatalf("days %v %v", r.DayAvgSec, r.DayCount)
	}
}
