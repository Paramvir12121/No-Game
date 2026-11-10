package focus

import (
	"testing"
	"time"

	"nogame/internal/model"
)

type memStore struct {
	sessions map[int64]model.FocusSession
	entries  []model.TimeEntry
	saved    State
	nextID   int64
	beats    int
	returns  []model.BreakReturn
}

func newMem() *memStore { return &memStore{sessions: map[int64]model.FocusSession{}} }

func (m *memStore) StartFocusSession(f model.FocusSession) (model.FocusSession, error) {
	m.nextID++
	f.ID = m.nextID
	m.sessions[f.ID] = f
	return f, nil
}
func (m *memStore) FinishFocusSession(f model.FocusSession) error {
	cur := m.sessions[f.ID]
	cur.EndedAt, cur.ActualSec, cur.PausedSec, cur.Completed, cur.InterruptReason = f.EndedAt, f.ActualSec, f.PausedSec, f.Completed, f.InterruptReason
	m.sessions[f.ID] = cur
	return nil
}
func (m *memStore) HeartbeatFocusSession(int64, time.Time, int64) error { m.beats++; return nil }
func (m *memStore) StartTimeEntry(e model.TimeEntry) (model.TimeEntry, error) {
	m.entries = append(m.entries, e)
	return e, nil
}
func (m *memStore) SaveFocusState(s State) error { m.saved = s; return nil }
func (m *memStore) RecordBreakReturn(r model.BreakReturn) error {
	m.returns = append(m.returns, r)
	return nil
}

// clock is the test's clock. add moves it on as the service does, ticking
// the timer (if set) every 30 s on the way; jump moves it on at once, as
// when the computer sleeps or the app isn't running.
type clock struct {
	t    time.Time
	tick func()
}

func (c *clock) now() time.Time       { return c.t }
func (c *clock) jump(d time.Duration) { c.t = c.t.Add(d) }
func (c *clock) add(d time.Duration) {
	for d > 0 {
		step := min(d, 30*time.Second)
		c.t, d = c.t.Add(step), d-step
		if c.tick != nil && d > 0 {
			c.tick()
		}
	}
}

var cfg = Config{Focus: 25 * time.Minute, Short: 5 * time.Minute, Long: 15 * time.Minute, LongEvery: 2, AutoStartBreaks: true}

func setup(c Config) (*Timer, *memStore, *clock, *[]Transition) {
	m := newMem()
	cl := &clock{t: time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC)}
	var trs []Transition
	tm := New(c, m, cl.now, func(_ State, tr *Transition) {
		if tr != nil {
			trs = append(trs, *tr)
		}
	})
	cl.tick = tm.Tick
	return tm, m, cl, &trs
}

func TestFullCycleWithLongBreak(t *testing.T) {
	tm, m, cl, trs := setup(cfg)
	finish := func() {
		cl.add(tm.State().Remaining(cl.t))
		tm.Tick()
	}
	expect := func(step string, phase, next model.Phase, cycle int) {
		t.Helper()
		st := tm.State()
		if st.Phase != phase || (phase == model.PhaseIdle && st.Next != next) || st.Cycle != cycle {
			t.Fatalf("%s: got %s/%s cycle %d, want %s/%s cycle %d", step, st.Phase, st.Next, st.Cycle, phase, next, cycle)
		}
	}
	tm.Start(42)
	expect("start", model.PhaseFocus, "", 0)
	finish()
	expect("focus 1 done", model.PhaseShortBreak, "", 1) // breaks auto-start
	finish()
	expect("break done", model.PhaseIdle, model.PhaseFocus, 1) // focus does not
	tm.Start(-1)
	finish()
	expect("focus 2 done", model.PhaseLongBreak, "", 2) // long break every 2
	finish()
	expect("long break done", model.PhaseIdle, model.PhaseFocus, 0)

	if len(m.entries) != 2 || m.entries[0].Seconds != 1500 || m.entries[0].TaskID != 42 || m.entries[0].Source != model.EntryPomodoro {
		t.Fatalf("time entries %+v", m.entries)
	}
	if len(*trs) != 6 {
		t.Fatalf("transitions %+v", *trs)
	}
}

func TestPauseShiftsEndAndIsNotCredited(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	tm.Start(0)
	cl.add(10 * time.Minute)
	tm.Pause()
	cl.add(7 * time.Minute)
	if r := tm.State().Remaining(cl.t); r != 15*time.Minute {
		t.Fatalf("remaining while paused = %v", r)
	}
	tm.Tick() // paused: nothing happens
	tm.Resume()
	st := tm.State()
	if !st.EndsAt.Equal(cl.t.Add(15 * time.Minute)) {
		t.Fatalf("end not shifted: %v", st.EndsAt)
	}
	cl.add(15 * time.Minute)
	tm.Tick()
	s := m.sessions[1]
	if !s.Completed || s.ActualSec != 1500 || s.PausedSec != 420 {
		t.Fatalf("session %+v", s)
	}
}

func TestStopRecordsPartialWithReason(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	tm.Start(7)
	cl.add(12 * time.Minute)
	tm.Stop("phone")
	s := m.sessions[1]
	if s.Completed || s.ActualSec != 720 || s.InterruptReason != "phone" {
		t.Fatalf("session %+v", s)
	}
	if st := tm.State(); st.Phase != model.PhaseIdle || st.Cycle != 0 {
		t.Fatalf("state %+v", st)
	}
	if len(m.entries) != 1 || m.entries[0].Seconds != 720 {
		t.Fatal("partial focus still counts as work time")
	}
}

// A phase the machine slept through is closed as it was when the machine
// went to sleep, and the next phase does not start on waking (it could be
// the next morning).
func TestSleepThroughEnd(t *testing.T) {
	c := Config{Focus: 25 * time.Minute, Short: 5 * time.Minute, Long: 15 * time.Minute, LongEvery: 4, AutoStartBreaks: true, AutoStartFocus: true}

	// Asleep 30 s before the end: the session counts as completed.
	tm, m, cl, trs := setup(c)
	tm.Start(3)
	for i := 0; i < 49; i++ { // ticks every 30 s up to 24:30
		cl.add(30 * time.Second)
		tm.Tick()
	}
	cl.jump(3 * time.Hour) // laptop lid closed
	tm.Tick()
	if s := m.sessions[1]; !s.Completed || s.ActualSec != 1500 {
		t.Fatalf("session %+v", s)
	}
	if len(m.entries) != 1 || m.entries[0].Seconds != 1500 || m.entries[0].TaskID != 3 {
		t.Fatalf("entries %+v", m.entries)
	}
	st := tm.State()
	if st.Phase != model.PhaseIdle || st.Next != model.PhaseShortBreak || st.Cycle != 1 {
		t.Fatalf("the break should not start on waking, got %+v", st)
	}
	if tr := (*trs)[len(*trs)-1]; !tr.Completed || !tr.Late {
		t.Fatalf("transition %+v", tr)
	}

	// Asleep 1 minute in: 1 minute of work, interrupted.
	tm, m, cl, _ = setup(c)
	tm.Start(0)
	cl.add(time.Minute)
	tm.Tick()
	cl.jump(3 * time.Hour)
	tm.Tick()
	if s := m.sessions[1]; s.Completed || s.ActualSec != 60 || s.InterruptReason != "asleep" {
		t.Fatalf("session %+v", s)
	}
	if len(m.entries) != 1 || m.entries[0].Seconds != 60 {
		t.Fatalf("entries %+v", m.entries)
	}
	if st := tm.State(); st.Phase != model.PhaseIdle || st.Cycle != 0 {
		t.Fatalf("state %+v", st)
	}

	// A tick just a little late is not sleep: the next phase starts.
	tm, m, cl, _ = setup(c)
	tm.Start(0)
	cl.add(24*time.Minute + 30*time.Second)
	tm.Tick()
	cl.jump(90 * time.Second)
	tm.Tick()
	if s := m.sessions[1]; !s.Completed || s.ActualSec != 1500 {
		t.Fatalf("session %+v", s)
	}
	if st := tm.State(); st.Phase != model.PhaseShortBreak || !st.StartedAt.Equal(cl.t) {
		t.Fatalf("break should start now, got %+v", st)
	}
}

// A phase that ended while the app was closed overnight does not start
// the next phase when the app starts the next morning.
func TestRestoreLateDoesNotAutoStart(t *testing.T) {
	c := cfg
	c.AutoStartFocus = true
	tm, m, cl, _ := setup(c)
	m.sessions[1], m.nextID = model.FocusSession{ID: 1}, 1
	start := cl.t.Add(-10 * time.Hour) // quit 24 minutes into a session last night
	st := State{Phase: model.PhaseFocus, StartedAt: start, EndsAt: start.Add(25 * time.Minute), Planned: 25 * time.Minute, SessionID: 1}
	tm.Restore(st, start.Add(24*time.Minute))
	if s := m.sessions[1]; !s.Completed || s.ActualSec != 1500 {
		t.Fatalf("session %+v", s)
	}
	if got := tm.State(); got.Phase != model.PhaseIdle || got.Next != model.PhaseShortBreak {
		t.Fatalf("nothing should start at boot, got %+v", got)
	}

	// Restarted moments after the end (an update): carry on as usual.
	tm, m, cl, _ = setup(c)
	m.sessions[1], m.nextID = model.FocusSession{ID: 1}, 1
	start = cl.t.Add(-26 * time.Minute)
	st = State{Phase: model.PhaseFocus, StartedAt: start, EndsAt: start.Add(25 * time.Minute), Planned: 25 * time.Minute, SessionID: 1}
	tm.Restore(st, start.Add(24*time.Minute+30*time.Second))
	if got := tm.State(); got.Phase != model.PhaseShortBreak || !got.Running() {
		t.Fatalf("break should start, got %+v", got)
	}
}

func TestExtendAndSkip(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	tm.Start(0)
	tm.Extend(5 * time.Minute)
	cl.add(30 * time.Minute)
	tm.Tick()
	if s := m.sessions[1]; s.ActualSec != 1800 {
		t.Fatalf("extension should be credited: %+v", s)
	}
	if tm.State().Phase != model.PhaseShortBreak {
		t.Fatal("expected break")
	}
	tm.Skip()
	if st := tm.State(); st.Phase != model.PhaseIdle || st.Next != model.PhaseFocus {
		t.Fatalf("skip break → idle/focus, got %+v", st)
	}
}

func TestHeartbeat(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	tm.Start(0)
	for i := 0; i < 125; i++ {
		cl.add(time.Second)
		tm.Tick()
	}
	if m.beats != 2 {
		t.Fatalf("beats = %d", m.beats)
	}
}

func TestRestore(t *testing.T) {
	// Still running: continue.
	tm, _, cl, _ := setup(cfg)
	st := State{Phase: model.PhaseFocus, StartedAt: cl.t.Add(-5 * time.Minute), EndsAt: cl.t.Add(20 * time.Minute), Planned: 25 * time.Minute, SessionID: 1, Next: model.PhaseShortBreak}
	tm.Restore(st, cl.t.Add(-time.Minute))
	if tm.State().Phase != model.PhaseFocus {
		t.Fatal("running phase should resume")
	}

	// Ended while closed, app died 10 minutes in: interrupted at heartbeat.
	tm, m, cl, _ := setup(cfg)
	m.sessions[1] = model.FocusSession{ID: 1}
	start := cl.t.Add(-time.Hour)
	st = State{Phase: model.PhaseFocus, StartedAt: start, EndsAt: start.Add(25 * time.Minute), Planned: 25 * time.Minute, SessionID: 1}
	tm.Restore(st, start.Add(10*time.Minute))
	if s := m.sessions[1]; s.Completed || s.ActualSec != 600 || s.InterruptReason != "app closed" {
		t.Fatalf("session %+v", s)
	}
	if got := tm.State(); got.Phase != model.PhaseIdle {
		t.Fatalf("state %+v", got)
	}

	// Ended while closed, but app was alive until the end: completed.
	tm, m, cl, _ = setup(Config{Focus: 25 * time.Minute, Short: 5 * time.Minute, LongEvery: 4})
	m.sessions[1] = model.FocusSession{ID: 1}
	tm.Restore(st, start.Add(24*time.Minute+30*time.Second))
	if s := m.sessions[1]; !s.Completed || s.ActualSec != 1500 {
		t.Fatalf("session %+v", s)
	}
	if got := tm.State(); got.Phase != model.PhaseIdle || got.Next != model.PhaseShortBreak || got.Cycle != 1 {
		t.Fatalf("state %+v", got)
	}
}

// Ending a long break early, by Stop or by starting focus, still ends the
// cycle: the next long break comes after LongEvery more sessions, not after
// every one.
func TestEndingLongBreakEarlyResetsCycle(t *testing.T) {
	for _, end := range []string{"stop", "start focus"} {
		tm, _, cl, _ := setup(cfg) // LongEvery 2, breaks auto-start
		for i := 0; i < 2; i++ {
			tm.StartFocus(0)
			cl.add(25 * time.Minute)
			tm.Tick()
		}
		if tm.State().Phase != model.PhaseLongBreak {
			t.Fatalf("setup: %+v", tm.State())
		}
		cl.add(time.Minute)
		if end == "stop" {
			tm.Stop("")
			tm.Start(0)
		} else {
			tm.StartFocus(0)
		}
		cl.add(25 * time.Minute)
		tm.Tick()
		if st := tm.State(); st.Phase != model.PhaseShortBreak || st.Cycle != 1 {
			t.Fatalf("%s: after the long break, a session should be followed by a short break, got %s cycle %d", end, st.Phase, st.Cycle)
		}
	}
}

// Only the time a focus phase ran is recorded: each pause ends a stretch,
// so the pause shows as a gap between two entries rather than as focus.
func TestPauseSplitsTimeEntries(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	start := cl.t
	tm.Start(3)
	cl.add(10 * time.Minute)
	tm.Pause()
	if len(m.entries) != 1 {
		t.Fatalf("the stretch before the pause is recorded at once: %+v", m.entries)
	}
	cl.add(7 * time.Minute)
	tm.Pause() // already paused: nothing more
	tm.Resume()
	resumed := cl.t
	cl.add(15 * time.Minute)
	tm.Tick()
	if len(m.entries) != 2 {
		t.Fatalf("entries %+v", m.entries)
	}
	a, b := m.entries[0], m.entries[1]
	if !a.Start.Equal(start) || !a.End.Equal(start.Add(10*time.Minute)) || a.Seconds != 600 {
		t.Fatalf("first stretch %+v", a)
	}
	if !b.Start.Equal(resumed) || !b.End.Equal(resumed.Add(15*time.Minute)) || b.Seconds != 900 {
		t.Fatalf("second stretch %+v", b)
	}
	for _, e := range m.entries {
		if e.TaskID != 3 || e.SourceID != 1 || e.Source != model.EntryPomodoro {
			t.Fatalf("entry %+v", e)
		}
	}
	if s := m.sessions[1]; s.ActualSec != 1500 || s.PausedSec != 420 {
		t.Fatalf("session %+v", s)
	}
}

// Stopped while paused, a phase adds nothing: its stretches are recorded.
func TestStopWhilePausedAddsNoEntry(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	tm.Start(0)
	cl.add(4 * time.Minute)
	tm.Pause()
	cl.add(time.Hour)
	tm.Stop("")
	if len(m.entries) != 1 || m.entries[0].Seconds != 240 || !m.entries[0].End.Equal(m.entries[0].Start.Add(4*time.Minute)) {
		t.Fatalf("entries %+v", m.entries)
	}
	if s := m.sessions[1]; s.ActualSec != 240 || s.PausedSec != 3600 {
		t.Fatalf("session %+v", s)
	}
}

// A state saved before stretches were recorded (no RunStart) is still
// recorded in full, once.
func TestPauseOfOlderState(t *testing.T) {
	tm, m, cl, _ := setup(cfg)
	m.sessions[1], m.nextID = model.FocusSession{ID: 1}, 1
	start := cl.t.Add(-12 * time.Minute) // 12 minutes ago, 2 of them paused
	tm.Restore(State{Phase: model.PhaseFocus, StartedAt: start, EndsAt: start.Add(27 * time.Minute), PausedTotal: 2 * time.Minute,
		Planned: 25 * time.Minute, SessionID: 1}, cl.t)
	tm.Pause()
	cl.add(5 * time.Minute)
	tm.Resume()
	cl.add(15 * time.Minute)
	tm.Tick()
	if len(m.entries) != 2 || m.entries[0].Seconds != 600 || !m.entries[0].Start.Equal(start) ||
		m.entries[1].Seconds != 900 || m.sessions[1].ActualSec != 1500 {
		t.Fatalf("entries %+v, session %+v", m.entries, m.sessions[1])
	}
}
