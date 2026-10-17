// Package focus is the Pomodoro timer. It runs in Go, not in the UI, so it
// keeps time while the window is hidden. It is wall-clock based: it stores
// when a phase ends instead of counting down, so sleep/hibernate and app
// restarts are handled by comparing against the clock.
package focus

import (
	"log/slog"
	"sync"
	"time"

	"nogame/internal/model"
)

// Config holds the timer lengths and behaviour.
type Config struct {
	Focus, Short, Long time.Duration
	LongEvery          int
	AutoStartBreaks    bool
	AutoStartFocus     bool
}

// ConfigFrom builds a Config from settings.
func ConfigFrom(s model.Settings) Config {
	return Config{
		Focus:           time.Duration(s.FocusMin) * time.Minute,
		Short:           time.Duration(s.ShortBreakMin) * time.Minute,
		Long:            time.Duration(s.LongBreakMin) * time.Minute,
		LongEvery:       s.LongBreakEvery,
		AutoStartBreaks: s.AutoStartBreaks,
		AutoStartFocus:  s.AutoStartFocus,
	}
}

// State is the persisted timer state.
type State struct {
	Phase       model.Phase   `json:"phase"`
	Next        model.Phase   `json:"next"` // what Start begins when idle
	Paused      bool          `json:"paused"`
	StartedAt   time.Time     `json:"started_at"`
	EndsAt      time.Time     `json:"ends_at"` // shifted forward by pauses
	PausedAt    time.Time     `json:"paused_at"`
	PausedTotal time.Duration `json:"paused_total"`
	// A focus phase is recorded as the stretches it ran, so a pause shows
	// as a gap (on the calendar) rather than as time worked: RunStart is
	// when the current stretch began, and Recorded is the time of the
	// stretches recorded so far (each when the phase was paused). A zero
	// RunStart (a state saved before this) means the whole phase is one.
	RunStart time.Time     `json:"run_start"`
	Recorded time.Duration `json:"recorded"`
	Planned  time.Duration `json:"planned"`
	Cycle    int           `json:"cycle"` // focus phases completed since the last long break
	TaskID   int64         `json:"task_id"`
	// DetachTask: TaskID was ticked off during this phase. It stays
	// attached until the phase ends, so the phase's time goes to it.
	DetachTask bool  `json:"detach_task,omitempty"`
	SessionID  int64 `json:"session_id"`
}

// Running reports whether a phase is counting down.
func (s State) Running() bool { return s.Phase != model.PhaseIdle && s.Phase != "" && !s.Paused }

// Active reports whether a phase is in progress (running or paused).
func (s State) Active() bool { return s.Phase != model.PhaseIdle && s.Phase != "" }

// Remaining returns the time left in the phase at now.
func (s State) Remaining(now time.Time) time.Duration {
	if !s.Active() {
		return 0
	}
	ref := now
	if s.Paused {
		ref = s.PausedAt
	}
	if d := s.EndsAt.Sub(ref); d > 0 {
		return d
	}
	return 0
}

// Transition describes a phase change for notifications and sound.
type Transition struct {
	From, To  model.Phase
	Completed bool // the From phase ran to its end
	// Late: the From phase ended while the computer slept or the app was
	// closed, and is only closed now. The next phase is not started.
	Late bool
}

// Store is the persistence the timer needs.
type Store interface {
	StartFocusSession(model.FocusSession) (model.FocusSession, error)
	FinishFocusSession(model.FocusSession) error
	HeartbeatFocusSession(id int64, at time.Time, taskID int64) error
	StartTimeEntry(model.TimeEntry) (model.TimeEntry, error)
	SaveFocusState(State) error
}

// HeartbeatEvery is how often a running phase is marked alive.
const HeartbeatEvery = time.Minute

// sleepGap: a tick this late means the machine slept through the phase end.
const sleepGap = 2 * time.Minute

// aliveSlack: a phase last seen running this close to its end counts as
// completed (heartbeats are a minute apart).
const aliveSlack = HeartbeatEvery + 30*time.Second

// Timer is the Pomodoro state machine. All methods are safe for concurrent use.
type Timer struct {
	mu       sync.Mutex
	st       State
	cfg      Config
	store    Store
	now      func() time.Time
	onChange func(State, *Transition)
	lastBeat time.Time
	lastTick time.Time // last time Tick saw the phase running
	log      *slog.Logger
}

// New creates an idle timer.
func New(cfg Config, store Store, now func() time.Time, onChange func(State, *Transition)) *Timer {
	if now == nil {
		now = time.Now
	}
	if onChange == nil {
		onChange = func(State, *Transition) {}
	}
	return &Timer{cfg: cfg, store: store, now: now, onChange: onChange,
		st: State{Phase: model.PhaseIdle, Next: model.PhaseFocus}, log: slog.Default()}
}

// SetConfig changes lengths for future phases.
func (t *Timer) SetConfig(cfg Config) {
	t.mu.Lock()
	t.cfg = cfg
	t.mu.Unlock()
}

// State returns a copy of the current state.
func (t *Timer) State() State {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.st
}

// emit runs after the lock is released.
type emit struct {
	st State
	tr *Transition
}

func (t *Timer) do(fn func(now time.Time) *Transition) {
	t.mu.Lock()
	now := t.now().Round(0) // wall clock only: survives sleep correctly
	before := t.st
	tr := fn(now)
	changed := tr != nil || t.st != before
	if changed {
		if err := t.store.SaveFocusState(t.st); err != nil {
			t.log.Error("save focus state", "err", err)
		}
	}
	e := emit{t.st, tr}
	t.mu.Unlock()
	if changed {
		t.onChange(e.st, e.tr)
	}
}

func (t *Timer) length(p model.Phase) time.Duration {
	switch p {
	case model.PhaseShortBreak:
		return t.cfg.Short
	case model.PhaseLongBreak:
		return t.cfg.Long
	}
	return t.cfg.Focus
}

// begin starts phase p at now. Caller holds the lock.
func (t *Timer) begin(p model.Phase, now time.Time) {
	d := t.length(p)
	t.st.Phase, t.st.Paused = p, false
	t.st.StartedAt, t.st.EndsAt, t.st.Planned = now, now.Add(d), d
	t.st.PausedAt, t.st.PausedTotal = time.Time{}, 0
	t.st.RunStart, t.st.Recorded = now, 0
	f, err := t.store.StartFocusSession(model.FocusSession{TaskID: t.st.TaskID, Kind: p, PlannedSec: int(d.Seconds()), StartedAt: now})
	if err != nil {
		t.log.Error("start focus session", "err", err)
	}
	t.st.SessionID = f.ID
	t.lastBeat, t.lastTick = now, now
}

// finish closes the current phase at end. Caller holds the lock.
func (t *Timer) finish(end time.Time, completed bool, reason string) {
	st := t.st
	// The clock stops while paused.
	workEnd, paused := end, st.PausedTotal
	if st.Paused {
		workEnd = st.PausedAt
		paused += end.Sub(st.PausedAt)
	}
	worked := workEnd.Sub(st.StartedAt) - st.PausedTotal
	// Never credit more than the phase length (planned + extensions), e.g.
	// when the machine slept past the end.
	if max := st.EndsAt.Sub(st.StartedAt) - st.PausedTotal; worked > max {
		worked = max
	}
	if worked < 0 {
		worked = 0
	}
	f := model.FocusSession{ID: st.SessionID, TaskID: st.TaskID, Kind: st.Phase, EndedAt: end,
		ActualSec: int(worked.Seconds()), PausedSec: int(paused.Seconds()), Completed: completed, InterruptReason: reason}
	if st.SessionID != 0 {
		if err := t.store.FinishFocusSession(f); err != nil {
			t.log.Error("finish focus session", "err", err)
		}
	}
	if st.Phase == model.PhaseFocus {
		// The last stretch: what was worked and isn't recorded yet (nothing
		// when the phase ends paused, the stretch having been recorded at
		// the pause).
		t.recordStretch(st, workEnd, worked-st.Recorded)
	}
	if st.DetachTask {
		t.st.TaskID, t.st.DetachTask = 0, false
	}
	// A long break ends the cycle however it ends (run out, skipped,
	// stopped or replaced by focus); otherwise every later session would be
	// followed by another long break.
	if st.Phase == model.PhaseLongBreak {
		t.st.Cycle = 0
	}
}

// nextAfter returns the phase that follows p. Caller holds the lock.
func (t *Timer) nextAfter(p model.Phase, completed bool) model.Phase {
	if p != model.PhaseFocus {
		return model.PhaseFocus
	}
	if !completed {
		return model.PhaseShortBreak
	}
	every := t.cfg.LongEvery
	if every < 1 {
		every = 4
	}
	if t.st.Cycle >= every {
		return model.PhaseLongBreak
	}
	return model.PhaseShortBreak
}

// advance completes the current phase at end and moves on, starting the
// next phase if the settings say so and autoStart allows it. Caller holds
// the lock.
func (t *Timer) advance(end, now time.Time, completed bool, reason string, autoStart bool) *Transition {
	from := t.st.Phase
	t.finish(end, completed, reason)
	if from == model.PhaseFocus && completed {
		t.st.Cycle++
	}
	next := t.nextAfter(from, completed)
	auto := (next.IsBreak() && t.cfg.AutoStartBreaks) || (next == model.PhaseFocus && t.cfg.AutoStartFocus)
	if auto && autoStart {
		t.begin(next, now)
	} else {
		t.st = State{Phase: model.PhaseIdle, Next: next, Cycle: t.st.Cycle, TaskID: t.st.TaskID}
	}
	return &Transition{From: from, To: t.st.Phase, Completed: completed}
}

// Start begins the next phase (focus by default). taskID < 0 keeps the current task.
func (t *Timer) Start(taskID int64) {
	t.do(func(now time.Time) *Transition {
		if taskID >= 0 {
			t.st.TaskID, t.st.DetachTask = taskID, false
		}
		if t.st.Active() {
			if t.st.Paused {
				t.resume(now)
			}
			return nil
		}
		next := t.st.Next
		if next == "" || next == model.PhaseIdle {
			next = model.PhaseFocus
		}
		t.begin(next, now)
		return &Transition{From: model.PhaseIdle, To: next}
	})
}

// StartFocus begins a focus phase now, ending any current phase.
func (t *Timer) StartFocus(taskID int64) {
	t.do(func(now time.Time) *Transition {
		from := t.st.Phase
		if t.st.Active() {
			t.finish(now, false, "restarted")
		}
		if taskID >= 0 {
			t.st.TaskID = taskID
		}
		t.begin(model.PhaseFocus, now)
		return &Transition{From: from, To: model.PhaseFocus}
	})
}

func (t *Timer) resume(now time.Time) {
	gap := now.Sub(t.st.PausedAt)
	t.st.PausedTotal += gap
	t.st.EndsAt = t.st.EndsAt.Add(gap)
	t.st.Paused, t.st.PausedAt = false, time.Time{}
	t.st.RunStart = now // a new stretch
	t.lastTick = now
}

// recordStretch records a stretch of focus time that ran from the current
// stretch's start until at, worked long, as a time entry. Caller holds the
// lock.
func (t *Timer) recordStretch(st State, at time.Time, worked time.Duration) time.Duration {
	if worked < time.Second {
		return 0
	}
	start := st.RunStart
	if start.IsZero() { // saved before stretches: the phase is one
		start = st.StartedAt
	}
	end := at
	if e := start.Add(worked); e.Before(end) {
		end = e // credited time was capped (e.g. slept past the end)
	}
	if _, err := t.store.StartTimeEntry(model.TimeEntry{TaskID: st.TaskID, Source: model.EntryPomodoro, SourceID: st.SessionID,
		Start: start, End: end, Seconds: int(worked.Seconds())}); err != nil {
		t.log.Error("time entry", "err", err)
	}
	return worked
}

// Pause pauses a running phase.
func (t *Timer) Pause() {
	t.do(func(now time.Time) *Transition {
		if t.st.Running() {
			// The stretch run so far is recorded now: the pause is not
			// focus time, and shows as a gap.
			if t.st.Phase == model.PhaseFocus {
				ran := now.Sub(t.st.RunStart)
				if t.st.RunStart.IsZero() { // saved before stretches: all of it so far
					ran = now.Sub(t.st.StartedAt) - t.st.PausedTotal
				}
				if left := t.st.EndsAt.Sub(t.st.StartedAt) - t.st.PausedTotal - t.st.Recorded; ran > left {
					ran = left
				}
				t.st.Recorded += t.recordStretch(t.st, now, ran)
			}
			t.st.Paused, t.st.PausedAt = true, now
		}
		return nil
	})
}

// Resume resumes a paused phase.
func (t *Timer) Resume() {
	t.do(func(now time.Time) *Transition {
		if t.st.Active() && t.st.Paused {
			t.resume(now)
		}
		return nil
	})
}

// Skip ends the current phase early and moves to the next one. When idle it
// skips the suggested next phase (e.g. skip the break, go to focus).
func (t *Timer) Skip() {
	t.do(func(now time.Time) *Transition {
		if !t.st.Active() {
			if t.st.Next.IsBreak() {
				if t.st.Next == model.PhaseLongBreak {
					t.st.Cycle = 0
				}
				t.st.Next = model.PhaseFocus
			}
			return nil
		}
		return t.advance(now, now, false, "skipped", true)
	})
}

// Stop ends the current phase and returns to idle. reason is recorded for
// interrupted focus phases ("phone", "meeting", …).
func (t *Timer) Stop(reason string) {
	t.do(func(now time.Time) *Transition {
		if !t.st.Active() {
			return nil
		}
		from := t.st.Phase
		if reason == "" {
			reason = "stopped"
		}
		t.finish(now, false, reason)
		next := model.PhaseFocus
		t.st = State{Phase: model.PhaseIdle, Next: next, Cycle: t.st.Cycle, TaskID: t.st.TaskID}
		return &Transition{From: from, To: model.PhaseIdle}
	})
}

// Extend adds d to the current phase.
func (t *Timer) Extend(d time.Duration) {
	t.do(func(time.Time) *Transition {
		if t.st.Active() {
			t.st.EndsAt = t.st.EndsAt.Add(d)
		}
		return nil
	})
}

// SetTask attaches a task (0 detaches) to the current and future phases.
func (t *Timer) SetTask(id int64) {
	t.do(func(time.Time) *Transition {
		t.st.TaskID, t.st.DetachTask = id, false
		return nil
	})
}

// ReleaseTask detaches task id, which is done, and reports whether it was
// the current task. During a phase it stays attached until the phase ends:
// the time worked on it in this phase is its time.
func (t *Timer) ReleaseTask(id int64) bool {
	was := false
	t.do(func(time.Time) *Transition {
		if id == 0 || t.st.TaskID != id {
			return nil
		}
		was = true
		if t.st.Active() {
			t.st.DetachTask = true
		} else {
			t.st.TaskID = 0
		}
		return nil
	})
	return was
}

// Tick must be called about once a second. It ends phases whose time is up
// and writes heartbeats.
func (t *Timer) Tick() {
	t.do(func(now time.Time) *Transition {
		if !t.st.Running() {
			return nil
		}
		if now.Before(t.st.EndsAt) {
			t.lastTick = now
			if now.Sub(t.lastBeat) >= HeartbeatEvery {
				t.lastBeat = now
				if err := t.store.HeartbeatFocusSession(t.st.SessionID, now, t.st.TaskID); err != nil {
					t.log.Error("heartbeat", "err", err)
				}
			}
			return nil
		}
		// Time is up. If we are very late the machine slept through the
		// end: close the phase as it was when the machine went to sleep,
		// and don't start the next one on waking.
		if now.Sub(t.st.EndsAt) > sleepGap {
			return t.closeLate(t.lastTick, now, "asleep")
		}
		return t.advance(t.st.EndsAt, now, true, "", true)
	})
}

// closeLate closes a running phase whose end passed while the computer
// slept or the app was closed; lastSeen is when it was last known to be
// running. It counts as completed if that was close to its end, otherwise as
// interrupted then. Either way the timer goes idle: starting a break or a
// blocking focus session on waking up, maybe hours later, would surprise.
// Caller holds the lock.
func (t *Timer) closeLate(lastSeen, now time.Time, reason string) *Transition {
	if !lastSeen.Before(t.st.EndsAt.Add(-aliveSlack)) {
		tr := t.advance(t.st.EndsAt, now, true, "", false)
		tr.Late = true
		return tr
	}
	from := t.st.Phase
	end := lastSeen
	if end.Before(t.st.StartedAt) {
		end = t.st.StartedAt
	}
	t.finish(end, false, reason)
	t.st = State{Phase: model.PhaseIdle, Next: t.nextAfter(from, false), Cycle: t.st.Cycle, TaskID: t.st.TaskID}
	return &Transition{From: from, To: model.PhaseIdle, Late: true}
}

// Restore resumes a persisted state after an app restart. lastBeat is the
// session's last heartbeat. A phase whose end passed while the app was not
// running is closed: as completed if the app was alive close to its end,
// otherwise as interrupted at the last heartbeat. The next phase only
// starts on its own if the end passed moments ago (a quick restart).
func (t *Timer) Restore(st State, lastBeat time.Time) {
	t.mu.Lock()
	now := t.now().Round(0)
	t.st = st
	if t.st.Phase == "" {
		t.st.Phase = model.PhaseIdle
	}
	if t.st.Next == "" {
		t.st.Next = model.PhaseFocus
	}
	if lastBeat.IsZero() {
		lastBeat = st.StartedAt
	}
	t.lastBeat, t.lastTick = lastBeat, now
	var tr *Transition
	if t.st.Running() && !now.Before(t.st.EndsAt) {
		if !lastBeat.Before(t.st.EndsAt.Add(-aliveSlack)) && now.Sub(t.st.EndsAt) <= sleepGap {
			tr = t.advance(t.st.EndsAt, now, true, "", true)
		} else {
			tr = t.closeLate(lastBeat, now, "app closed")
		}
		if err := t.store.SaveFocusState(t.st); err != nil {
			t.log.Error("save focus state", "err", err)
		}
	}
	e := emit{t.st, tr}
	t.mu.Unlock()
	t.onChange(e.st, e.tr)
}
