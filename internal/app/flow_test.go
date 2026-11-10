package app

import (
	"errors"
	"testing"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/stats"
)

// Flow focus blocks like Pomodoro focus and counts as focus time, but not
// as Pomodoros; a break taken with the time it earned unblocks.
func TestFlowBlocksAndRecords(t *testing.T) {
	e := newEnv(t)
	if err := e.s.SetTimerMode(model.TimerFlow); err != nil {
		t.Fatal(err)
	}
	task, _ := e.s.QuickAdd("Thesis")
	e.s.FocusStart(task.ID)
	if fs := e.s.Focus(); fs.Mode != focus.ModeFlow || fs.Phase != model.PhaseFocus {
		t.Fatalf("state %+v", fs)
	}
	if pol := e.s.Policy(); pol.Empty() || pol.Active[0].Kind != model.SourceFocus {
		t.Fatal("Flow focus should block the focus list")
	}
	if err := e.s.SetTimerMode(model.TimerPomodoro); !errors.Is(err, ErrTimerRunning) {
		t.Fatalf("switching while running: %v", err)
	}
	e.run(40 * time.Minute)
	if v := e.s.FocusFlow(); !v.CanBreak || v.Break != 8*time.Minute {
		t.Fatalf("view %+v", v)
	}
	if !e.s.FocusTakeBreak(false) {
		t.Fatal("no break")
	}
	if fs := e.s.Focus(); fs.Phase != model.PhaseShortBreak || !e.s.Policy().Empty() {
		t.Fatalf("the break should not block: %+v", fs)
	}
	e.run(3 * time.Minute)
	e.s.FocusEndBreak()
	e.run(20 * time.Minute)
	if err := e.s.FocusStop("", ""); err != nil {
		t.Fatal(err)
	}
	today, err := e.s.Today()
	if err != nil || today.FocusSec != 3600 || today.Pomodoros != 0 {
		t.Fatalf("today %+v %v", today, err)
	}
	day := stats.StartOfDay(e.now)
	r, _ := e.s.Report(day, stats.AddDays(day, 1))
	if r.FocusPhases != 0 || r.CompletionRate != 0 || len(r.ByTask) != 1 || r.ByTask[0].Pomodoros != 0 || r.ByTask[0].Seconds != 3600 {
		t.Fatalf("report %+v", r)
	}
	// The break time left survives a restart.
	s2, err := New(Options{Store: e.st, Controller: e.fake, Now: func() time.Time { return e.now }})
	if err != nil {
		t.Fatal(err)
	}
	if v := s2.FocusFlow(); v.Break != 9*time.Minute { // 8 − 3 + 4
		t.Fatalf("after a restart %+v", v)
	}
}

// Flow's timer changes at once, with no unlock, even making breaks easier
// while a Flow session blocks, and even when looser limits wait for the
// next day: its only check is the countdown in the UI.
func TestFlowSettingsChangeAtOnce(t *testing.T) {
	e := newEnv(t)
	e.s.SetTimerMode(model.TimerFlow)
	tune(t, e, func(st *model.Settings) {
		st.Password, st.RequirePassword, st.ChallengeLen, st.LimitsNextDay = "1234", true, 10, true
	})
	e.s.FocusStart(0)
	looser := e.s.Settings()
	looser.FlowEarnEverySec, looser.FlowMaxBreakMin = 60, looser.FlowMaxBreakMin+10
	if err := e.s.SaveSettings(looser, ""); err != nil {
		t.Fatalf("easier breaks mid-session: %v", err)
	}
	if got := e.s.Settings(); got.FlowEarnEverySec != 60 || got.FlowMaxBreakMin != looser.FlowMaxBreakMin || len(e.s.PendingChanges()) != 0 {
		t.Fatalf("not at once: %+v", e.s.PendingChanges())
	}
	// Made with a change that needs an unlock: that one asks for it.
	both := e.s.Settings()
	both.FlowMaxBreakMin++
	both.Password = "5678"
	if err := e.s.SaveSettings(both, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("with a password change: %v", err)
	}
}

// A schedule block that starts a focus session starts the timer chosen for
// schedules, whatever Home shows.
func TestScheduleStartsTheChosenTimer(t *testing.T) {
	e := newEnv(t) // Tuesday 09:59
	st := e.s.Settings()
	st.TimerMode, st.ScheduleTimer = model.TimerPomodoro, model.TimerFlow
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SaveSchedule(model.Schedule{Title: "Study", Color: "#2a78d6", DaysMask: model.AllDays, StartMin: 10 * 60, EndMin: 11 * 60,
		BlockListID: e.games(t).ID, Action: model.ActionTerminate, AutoStartFocus: true, Enabled: true}, ""); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Minute)
	e.s.syncSchedules(e.now)
	if fs := e.s.Focus(); fs.Phase != model.PhaseFocus || fs.Mode != focus.ModeFlow {
		t.Fatalf("state %+v", fs)
	}
	// Once it ends, Home's timer is back.
	e.s.FocusStop("", "")
	if fs := e.s.Focus(); fs.Mode != focus.ModePomodoro {
		t.Fatalf("after %+v", fs)
	}
}

// Away from the computer, a Flow session pauses as from the last input,
// and coming back says how long it was paused for.
func TestFlowPausesWhileAway(t *testing.T) {
	e := newEnv(t)
	e.s.SetTimerMode(model.TimerFlow) // away after 15 minutes by default
	var away []time.Duration
	e.s.Subscribe(func(ev Event) {
		if ev.Kind == EvAway {
			away = append(away, ev.Away)
		}
	})
	e.s.FocusStart(0)
	step := func(d time.Duration, idle time.Duration) {
		for ; d > 0; d -= 30 * time.Second {
			e.now = e.now.Add(30 * time.Second)
			e.fake.Idle = idle
			if idle > 0 {
				idle += 30 * time.Second
			}
			e.s.timer.Tick()
			e.s.watchAway(e.now)
		}
	}
	step(20*time.Minute, 0)
	left := e.now
	step(14*time.Minute, 30*time.Second)
	if e.s.Focus().Paused {
		t.Fatal("paused before 15 minutes")
	}
	step(2*time.Minute, 14*time.Minute+30*time.Second)
	fs := e.s.Focus()
	if !fs.Paused || !fs.PausedAt.Equal(left) {
		t.Fatalf("away: %+v (left at %v)", fs, left)
	}
	step(10*time.Minute, 26*time.Minute)
	if len(away) != 0 {
		t.Fatal("still away")
	}
	e.now = e.now.Add(time.Second)
	e.fake.Idle = 0
	e.s.watchAway(e.now)
	if len(away) != 1 || away[0] != e.now.Sub(left) {
		t.Fatalf("back: %v", away)
	}
	if v := e.s.FocusFlow(); v.Focused != 20*time.Minute {
		t.Fatalf("view %+v", v)
	}
	e.s.FocusResumeCounting()
	if v := e.s.FocusFlow(); v.Focused != 20*time.Minute+e.now.Sub(left) {
		t.Fatalf("counted %+v", v)
	}

	// Playing with a controller, or a full-screen film, isn't away.
	e.fake.SetActivity(true, false)
	step(20*time.Minute, 20*time.Minute)
	if e.s.Focus().Paused {
		t.Fatal("paused while using a controller")
	}
	e.fake.SetActivity(false, true)
	step(20*time.Minute, 40*time.Minute)
	if e.s.Focus().Paused {
		t.Fatal("paused during a full-screen film")
	}
}

// A break taken from a blocking Flow session needs nothing, but stopping
// that break ends the session's blocking: it needs an unlock, as stopping
// the focus would. Going back to focus doesn't.
func TestStoppingAFlowBreakNeedsAnUnlock(t *testing.T) {
	e := newEnv(t)
	e.s.SetTimerMode(model.TimerFlow)
	tune(t, e, func(st *model.Settings) { st.ChallengeLen, st.FlowMinFocusMin = 10, 1 })
	if e.s.Settings().FocusBlockListID == 0 {
		t.Skip("no focus list")
	}
	e.s.FocusStart(0)
	e.run(20 * time.Minute)
	if !e.s.FocusTakeBreak(false) || !e.s.Focus().Phase.IsBreak() {
		t.Fatal("a break should start")
	}
	if err := e.s.FocusStop("", ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("stopping the break: %v", err)
	}
	if !e.s.Focus().Active() {
		t.Fatal("stopped without an unlock")
	}
	e.s.FocusEndBreak() // back to focus: free
	if e.s.Focus().Phase != model.PhaseFocus {
		t.Fatal("back to focus")
	}
	if err := e.s.FocusStop("", e.unlockFor(t, ActStopSession)); err != nil || e.s.Focus().Active() {
		t.Fatalf("with an unlock: %v", err)
	}
}
