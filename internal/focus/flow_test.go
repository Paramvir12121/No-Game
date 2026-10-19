package focus

import (
	"encoding/json"
	"testing"
	"time"

	"nogame/internal/model"
)

var flowCfg = Config{Focus: 25 * time.Minute, Short: 5 * time.Minute, Long: 15 * time.Minute, LongEvery: 4,
	AutoStartBreaks: true, Mode: ModeFlow, Flow: FlowConfig{
		MaxFocus: 120 * time.Minute, MaxBreak: 20 * time.Minute, EarnEvery: 5 * time.Minute, MinFocus: 10 * time.Minute,
		Long: 15 * time.Minute, LongAfter: 90 * time.Minute, Keep: 12 * time.Hour,
	}}

// Sleep in the middle of a phase pauses it as it was when the computer
// went to sleep: the time asleep is neither focus nor counted down.
func TestSleepInsideAPhasePausesIt(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	tm.Start(0)
	cl.add(5 * time.Minute)
	tm.Tick()
	slept := cl.t
	cl.jump(16 * time.Minute) // lid closed at 9:05, opened at 9:21
	tm.Tick()
	st := tm.State()
	if !st.Paused || !st.PausedAt.Equal(slept) || st.Remaining(cl.t) != 20*time.Minute {
		t.Fatalf("state %+v", st)
	}
	if len(m.entries) != 1 || m.entries[0].Seconds != 300 || !m.entries[0].End.Equal(slept) {
		t.Fatalf("entries %+v", m.entries)
	}
	// Woken 1 minute after the end (asleep 9:05–9:26): not completed.
	tm, m, cl, _ = setup(cfg)
	tm.Start(0)
	cl.add(5 * time.Minute)
	tm.Tick()
	cl.jump(21 * time.Minute)
	tm.Tick()
	if s := m.sessions[1]; s.Completed || s.ActualSec != 300 || s.InterruptReason != "asleep" {
		t.Fatalf("session %+v", s)
	}
	if st := tm.State(); st.Active() {
		t.Fatalf("the break must not start on waking: %+v", st)
	}
}

// Restarted long after it was closed, a phase that isn't over is paused as
// from when the app was last seen running.
func TestRestoreAfterALongCloseIsPaused(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	m.sessions[1], m.nextID = model.FocusSession{ID: 1}, 1
	start := cl.t.Add(-23 * time.Minute) // quit 3 minutes in, 20 minutes ago
	st := State{Phase: model.PhaseFocus, StartedAt: start, EndsAt: start.Add(25 * time.Minute), Planned: 25 * time.Minute,
		RunStart: start, SessionID: 1}
	tm.Restore(st, start.Add(3*time.Minute))
	got := tm.State()
	if !got.Paused || !got.PausedAt.Equal(start.Add(3*time.Minute)) || got.Remaining(cl.t) != 22*time.Minute {
		t.Fatalf("state %+v", got)
	}
	if len(m.entries) != 1 || m.entries[0].Seconds != 180 {
		t.Fatalf("entries %+v", m.entries)
	}
}

// Changing the task during a session leaves the time so far with the task
// it was for.
func TestSetTaskSplitsTheStretch(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	tm.Start(1)
	cl.add(20 * time.Minute)
	tm.SetTask(2)
	cl.add(5 * time.Minute)
	tm.Tick()
	if len(m.entries) != 2 || m.entries[0].TaskID != 1 || m.entries[0].Seconds != 1200 ||
		m.entries[1].TaskID != 2 || m.entries[1].Seconds != 300 || !m.entries[1].Start.Equal(m.entries[0].End) {
		t.Fatalf("entries %+v", m.entries)
	}
	if s := m.sessions[1]; !s.Completed || s.ActualSec != 1500 {
		t.Fatalf("session %+v", s)
	}
}

func TestFlowEarnsBreakTime(t *testing.T) {
	tm, m, cl, trs := setup(flowCfg)
	tm.Start(4)
	if st := tm.State(); st.Mode != ModeFlow || st.Phase != model.PhaseFocus || st.Planned != 120*time.Minute {
		t.Fatalf("state %+v", st)
	}
	cl.add(7*time.Minute + 30*time.Second)
	v := tm.Flow()
	if v.Focused != 450*time.Second || v.Break != 90*time.Second || v.CanBreak || v.BreakIn != 150*time.Second {
		t.Fatalf("7:30 in: %+v", v)
	}
	if tm.TakeBreak(false) {
		t.Fatal("a break before 10 minutes of focus")
	}
	cl.add(22*time.Minute + 30*time.Second) // 30 minutes: 6 minutes of break
	if v := tm.Flow(); !v.CanBreak || v.Break != 6*time.Minute || v.CanLong || v.LongIn != time.Hour {
		t.Fatalf("30 min in: %+v", v)
	}
	if !tm.TakeBreak(false) {
		t.Fatal("no break")
	}
	st := tm.State()
	if st.Phase != model.PhaseShortBreak || st.Planned != 6*time.Minute {
		t.Fatalf("break %+v", st)
	}
	if s := m.sessions[1]; s.Mode != "flow" || !s.Completed || s.ActualSec != 1800 {
		t.Fatalf("session %+v", s)
	}
	if len(m.entries) != 1 || m.entries[0].Seconds != 1800 || m.entries[0].TaskID != 4 {
		t.Fatalf("entries %+v", m.entries)
	}
	// Back to focus 2 minutes in: 4 minutes are kept.
	cl.add(2 * time.Minute)
	tm.EndBreak()
	if st := tm.State(); st.Phase != model.PhaseFocus || st.Mode != ModeFlow {
		t.Fatalf("after the break %+v", st)
	}
	if v := tm.Flow(); v.Break != 4*time.Minute || v.CanBreak || v.LongIn != time.Hour {
		t.Fatalf("kept %+v", v)
	}
	// A break again only after 10 more minutes; then it has the 4 kept
	// plus the 2 these earned.
	cl.add(10 * time.Minute)
	if !tm.TakeBreak(false) || tm.State().Planned != 6*time.Minute {
		t.Fatalf("second break %+v", tm.State())
	}
	// It runs out: the break time is used, and focus waits (no auto-start).
	cl.add(6 * time.Minute)
	tm.Tick()
	if st := tm.State(); st.Phase != model.PhaseIdle || st.Next != model.PhaseFocus || st.Mode != ModeFlow {
		t.Fatalf("after it ran out %+v", st)
	}
	if v := tm.Flow(); v.Break != 0 || v.LongIn != 50*time.Minute {
		t.Fatalf("bank %+v", v)
	}
	if tr := (*trs)[len(*trs)-1]; tr.From != model.PhaseShortBreak || !tr.Completed {
		t.Fatalf("transition %+v", tr)
	}
}

// Break time can't be saved up beyond the most a break can last, and what
// isn't taken goes 12 hours after the session that earned it, oldest
// first.
func TestFlowBreakTimeIsCappedAndExpires(t *testing.T) {
	tm, _, cl, _ := setup(flowCfg)
	tm.Start(0)
	cl.add(60 * time.Minute) // 12 minutes
	tm.Stop("")
	if v := tm.Flow(); v.Break != 12*time.Minute || !v.ExpiresAt.Equal(cl.t.Add(12*time.Hour)) || v.Expiring != 12*time.Minute {
		t.Fatalf("banked %+v", v)
	}
	cl.jump(6 * time.Hour)
	tm.Start(0)
	cl.add(50 * time.Minute) // 10 more: 22, capped at 20, the oldest trimmed
	tm.Stop("")
	if v := tm.Flow(); v.Break != 20*time.Minute || v.Expiring != 10*time.Minute {
		t.Fatalf("capped %+v", v)
	}
	cl.jump(6*time.Hour + time.Minute) // the first session's 10 minutes are gone
	if v := tm.Flow(); v.Break != 10*time.Minute || v.LongIn != 40*time.Minute {
		t.Fatalf("expired %+v", v)
	}
	cl.jump(6 * time.Hour)
	if v := tm.Flow(); v.Break != 0 || v.LongIn != 90*time.Minute {
		t.Fatalf("all expired %+v", v)
	}
}

// The long break unlocks after 90 minutes of focus, across sessions; what
// is left of one ended early is added to the next.
func TestFlowLongBreak(t *testing.T) {
	tm, _, cl, _ := setup(flowCfg)
	tm.Start(0)
	cl.add(50 * time.Minute)
	tm.TakeBreak(false)
	cl.add(10 * time.Minute) // the whole 10-minute break
	tm.Tick()
	tm.Start(0)
	cl.add(39 * time.Minute)
	if v := tm.Flow(); v.CanLong || v.LongIn != time.Minute {
		t.Fatalf("89 min %+v", v)
	}
	cl.add(time.Minute)
	if v := tm.Flow(); !v.CanLong || v.Long != 15*time.Minute {
		t.Fatalf("90 min %+v", v)
	}
	if !tm.TakeBreak(true) {
		t.Fatal("no long break")
	}
	if st := tm.State(); st.Phase != model.PhaseLongBreak || st.Planned != 15*time.Minute {
		t.Fatalf("long break %+v", st)
	}
	cl.add(5 * time.Minute)
	tm.EndBreak() // 10 minutes left for the next one
	v := tm.Flow()
	if v.Long != 25*time.Minute || v.LongIn != 90*time.Minute || v.Break != 8*time.Minute {
		t.Fatalf("after the long break %+v", v)
	}
}

// At the most a session may last it ends, and the break it earned starts:
// the long one if it is unlocked.
func TestFlowMaxFocus(t *testing.T) {
	tm, m, cl, trs := setup(flowCfg)
	tm.Start(0)
	cl.add(120 * time.Minute)
	tm.Tick()
	st := tm.State()
	if st.Phase != model.PhaseLongBreak || st.Planned != 15*time.Minute {
		t.Fatalf("state %+v", st)
	}
	if s := m.sessions[1]; !s.Completed || s.ActualSec != 7200 {
		t.Fatalf("session %+v", s)
	}
	if tr := (*trs)[len(*trs)-1]; tr.From != model.PhaseFocus || !tr.Completed {
		t.Fatalf("transition %+v", tr)
	}
	if v := tm.Flow(); v.Break != 20*time.Minute { // 24 earned, capped
		t.Fatalf("bank %+v", v)
	}
	// Breaks not started by themselves: it waits with the break next.
	c := flowCfg
	c.AutoStartBreaks = false
	c.Flow.LongAfter = 300 * time.Minute
	tm, _, cl, _ = setup(c)
	tm.Start(0)
	cl.add(120 * time.Minute)
	tm.Tick()
	if st := tm.State(); st.Phase != model.PhaseIdle || st.Next != model.PhaseShortBreak {
		t.Fatalf("waiting %+v", st)
	}
	tm.Start(-1)
	if st := tm.State(); st.Phase != model.PhaseShortBreak || st.Planned != 20*time.Minute {
		t.Fatalf("break %+v", st)
	}
}

// Pausing (and +5) works on Flow focus as on Pomodoro; a pause earns
// nothing.
func TestFlowPauseEarnsNothing(t *testing.T) {
	tm, _, cl, _ := setup(flowCfg)
	tm.Start(0)
	cl.add(20 * time.Minute)
	tm.Pause()
	cl.add(time.Hour)
	tm.Extend(5 * time.Minute) // nothing to extend: lengths are earned
	tm.Resume()
	cl.add(5 * time.Minute)
	if v := tm.Flow(); v.Focused != 25*time.Minute || v.Break != 5*time.Minute {
		t.Fatalf("view %+v", v)
	}
	if st := tm.State(); st.Planned != 120*time.Minute || st.Remaining(cl.t) != 95*time.Minute {
		t.Fatalf("state %+v", st)
	}
}

// Away from the computer, a session is paused as from when input stopped;
// counting the time after all carries the stretch on from there.
func TestPauseAtAndResumeCounting(t *testing.T) {
	tm, m, cl, _ := setup(flowCfg)
	tm.Start(0)
	cl.add(30 * time.Minute)
	away := cl.t
	cl.add(15 * time.Minute)
	tm.PauseAt(away)
	if st := tm.State(); !st.Paused || !st.PausedAt.Equal(away) {
		t.Fatalf("state %+v", st)
	}
	if v := tm.Flow(); v.Focused != 30*time.Minute {
		t.Fatalf("view %+v", v)
	}
	cl.add(5 * time.Minute)
	tm.ResumeCounting()
	if v := tm.Flow(); v.Focused != 50*time.Minute {
		t.Fatalf("counted %+v", v)
	}
	cl.add(10 * time.Minute)
	tm.Stop("")
	if len(m.entries) != 2 || m.entries[0].Seconds != 1800 || m.entries[1].Seconds != 1800 || !m.entries[1].Start.Equal(away) {
		t.Fatalf("entries %+v", m.entries)
	}
}

// The mode follows the settings when idle; the bank stays through a switch
// and a save.
func TestFlowModeSwitchAndSavedBank(t *testing.T) {
	tm, m, cl, _ := setup(flowCfg)
	tm.Start(0)
	cl.add(30 * time.Minute)
	tm.Stop("")
	c := flowCfg
	c.Mode = ModePomodoro
	tm.SetConfig(c)
	if st := tm.State(); st.Mode != ModePomodoro {
		t.Fatalf("mode %+v", st)
	}
	tm.Start(0)
	if st := tm.State(); st.Planned != 25*time.Minute || st.Mode != ModePomodoro {
		t.Fatalf("pomodoro %+v", st)
	}
	tm.Stop("")
	tm.SetConfig(flowCfg)
	if v := tm.Flow(); v.Break != 6*time.Minute {
		t.Fatalf("bank after a switch %+v", v)
	}
	b, err := json.Marshal(m.saved)
	if err != nil {
		t.Fatal(err)
	}
	var back State
	if err := json.Unmarshal(b, &back); err != nil || back != m.saved {
		t.Fatalf("saved state round trip: %v\n%s", err, b)
	}
	if back.Bank.Breaks.Len() != 1 || back.Mode != ModeFlow {
		t.Fatalf("restored %+v", back)
	}
	// A state saved before Flow reads as Pomodoro with an empty bank.
	var old State
	if err := json.Unmarshal([]byte(`{"phase":"idle","next":"focus","cycle":2}`), &old); err != nil || old.Mode != ModePomodoro || old.Bank != (Bank{}) {
		t.Fatalf("old state %+v %v", old, err)
	}
}

func TestLots(t *testing.T) {
	at := time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)
	var l Lots
	for i := 0; i < maxLots+3; i++ {
		l.add(time.Minute, at.Add(time.Duration(i)*time.Minute))
	}
	if l.Len() != maxLots || l.sum() != time.Duration(maxLots+3)*time.Minute || !l.l[0].At.Equal(at) {
		t.Fatalf("full %+v", l)
	}
	l.take(5 * time.Minute) // the merged oldest has 4, then one more
	if l.sum() != time.Duration(maxLots-2)*time.Minute || !l.l[0].At.Equal(at.Add(5*time.Minute)) {
		t.Fatalf("taken %+v", l)
	}
	l.expire(at.Add(10 * time.Minute))
	if !l.l[0].At.Equal(at.Add(10*time.Minute)) || l.sum() != time.Duration(maxLots+3-10)*time.Minute {
		t.Fatalf("expired %+v", l)
	}
	l.cap(3 * time.Minute)
	if l.sum() != 3*time.Minute || l.Len() != 3 {
		t.Fatalf("capped %+v", l)
	}
}

// Break time that expires during a break is used up before newer break
// time is: ending the break early keeps what the break didn't use.
func TestFlowExpiryDuringABreak(t *testing.T) {
	tm, _, cl, _ := setup(flowCfg)
	tm.Start(0)
	cl.add(50 * time.Minute) // 10 minutes, lost 12 h after this
	tm.Stop("")
	cl.jump(11*time.Hour + 25*time.Minute)
	tm.Start(0)
	cl.add(25 * time.Minute) // 5 more; the first 10 are lost in 10 minutes
	if !tm.TakeBreak(false) || tm.State().Planned != 15*time.Minute {
		t.Fatalf("break %+v", tm.State())
	}
	cl.add(12 * time.Minute) // past when the first 10 were lost
	tm.EndBreak()
	if v := tm.Flow(); v.Break != 3*time.Minute {
		t.Fatalf("kept %v, want the 3 minutes of the newer break time the break didn't use", v.Break)
	}
}

// A session of the other timer (started by a schedule block) runs on into
// its break like any other.
func TestFlowStartedByAScheduleRunsIntoItsBreak(t *testing.T) {
	c := flowCfg
	c.Mode = ModePomodoro
	tm, _, cl, _ := setup(c)
	tm.StartFocusIn(ModeFlow, 0)
	cl.add(60 * time.Minute)
	if !tm.TakeBreak(false) {
		t.Fatal("no break")
	}
	cl.add(12 * time.Minute)
	tm.Tick()
	if st := tm.State(); st.Phase != model.PhaseIdle || st.Mode != ModePomodoro {
		t.Fatalf("after its break, Home's timer again: %+v", st)
	}
	tm.StartFocusIn(ModeFlow, 0)
	cl.add(120 * time.Minute)
	tm.Tick()
	if st := tm.State(); st.Phase != model.PhaseLongBreak || st.Mode != ModeFlow {
		t.Fatalf("at the longest session: %+v", st)
	}
}

// A break waiting to be started (breaks not started by themselves) is
// what is earned when it is started: nothing, once that has expired.
func TestFlowWaitingBreakExpires(t *testing.T) {
	c := flowCfg
	c.AutoStartBreaks = false
	tm, _, cl, _ := setup(c)
	tm.Start(0)
	cl.add(120 * time.Minute)
	tm.Tick()
	if st := tm.State(); st.Next != model.PhaseLongBreak {
		t.Fatalf("next %+v", st)
	}
	cl.jump(13 * time.Hour)
	tm.Start(-1)
	if st := tm.State(); st.Phase != model.PhaseFocus {
		t.Fatalf("the focus that earned the long break is gone: %+v", st)
	}
}
