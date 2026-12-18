// Package focus is the focus timer: Pomodoro, and Flow (flow.go). It runs
// in Go, not in the UI, so it keeps time while the window is hidden. It is wall-clock based: it stores
// when a phase ends instead of counting down, so sleep/hibernate and app
// restarts are handled by comparing against the clock.
package focus

import (
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"nogame/internal/model"
)

// Config holds the timer lengths and behaviour.
type Config struct {
	Focus, Short, Long time.Duration
	LongEvery          int
	AutoStartBreaks    bool
	AutoStartFocus     bool
	Mode               Mode // the timer a phase started from idle belongs to
	Flow               FlowConfig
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
		Mode:            ModeFrom(s.TimerMode),
		Flow: FlowConfig{
			MaxFocus:  time.Duration(s.FlowMaxFocusMin) * time.Minute,
			MaxBreak:  time.Duration(s.FlowMaxBreakMin) * time.Minute,
			EarnEvery: time.Duration(s.FlowEarnEverySec) * time.Second,
			MinFocus:  time.Duration(s.FlowMinFocusMin) * time.Minute,
			Long:      time.Duration(s.FlowLongBreakMin) * time.Minute,
			LongAfter: time.Duration(s.FlowLongAfterMin) * time.Minute,
			Keep:      time.Duration(s.FlowKeepHours) * time.Hour,
		},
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
	// DetachTask: TaskID was ticked off during this phase. The phase stays
	// its (a Pomodoro of it), but its time stopped then: the stretches
	// after go to no task (see WorkTask). It is detached when the phase ends.
	DetachTask bool  `json:"detach_task,omitempty"`
	SessionID  int64 `json:"session_id"`
	// Mode is the timer of the phase, or when idle of the next one.
	Mode Mode `json:"mode,omitempty"`
	// Bank is Flow's saved-up break time. It is kept whatever the mode.
	Bank Bank `json:"bank,omitzero"`
	// Wait is the wait after a break, while idle (wait.go).
	Wait Wait `json:"wait,omitzero"`
}

// Running reports whether a phase is counting down.
func (s State) Running() bool { return s.Phase != model.PhaseIdle && s.Phase != "" && !s.Paused }

// WorkTask is the task the time worked now goes to: the timer's task, or
// none once that is ticked off.
func (s State) WorkTask() int64 {
	if s.DetachTask {
		return 0
	}
	return s.TaskID
}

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
	// Followed: the change was made by the other app, which runs the timer
	// (see Follow); nothing here is to be done about it but showing it.
	Followed bool
}

// Store is the persistence the timer needs.
type Store interface {
	StartFocusSession(model.FocusSession) (model.FocusSession, error)
	FinishFocusSession(model.FocusSession) error
	HeartbeatFocusSession(id int64, at time.Time, taskID int64) error
	StartTimeEntry(model.TimeEntry) (model.TimeEntry, error)
	SaveFocusState(State) error
	RecordBreakReturn(model.BreakReturn) error
}

// HeartbeatEvery is how often a running phase is marked alive.
const HeartbeatEvery = time.Minute

// sleepGap: a tick this late means the machine slept through the phase end.
const sleepGap = 2 * time.Minute

// aliveSlack: a phase last seen running this close to its end counts as
// completed (heartbeats are a minute apart).
const aliveSlack = HeartbeatEvery + 30*time.Second

// Timer is the Pomodoro state machine. All methods are safe for concurrent use.
//
// The database writes a change needs are queued under mu, in the order of
// the changes, and made after mu is released, under wmu, by whichever caller
// gets there first. State never waits on the database, and the writes (the
// saved state last) land in the order the changes were made, so the saved
// state is never older than the one in memory. A method returns once the
// writes it queued are made.
type Timer struct {
	mu       sync.Mutex
	st       State
	sess     *session // the current phase's row
	queue    []func() // writes not made yet, oldest first
	wmu      sync.Mutex
	cfg      Config
	store    Store
	now      func() time.Time
	onChange func(State, *Transition)
	lastBeat time.Time
	lastTick time.Time // last time Tick saw the phase running
	log      *slog.Logger
	// following: the other app runs the timer (Voxel Study, while it is
	// open): this one only shows its state (Follow) and changes nothing.
	following bool
}

// New creates an idle timer.
func New(cfg Config, store Store, now func() time.Time, onChange func(State, *Transition)) *Timer {
	if now == nil {
		now = time.Now
	}
	if onChange == nil {
		onChange = func(State, *Transition) {}
	}
	return &Timer{cfg: cfg, store: store, now: now, onChange: onChange, sess: &session{},
		st: State{Phase: model.PhaseIdle, Next: model.PhaseFocus, Mode: cfg.Mode}, log: slog.Default()}
}

// session is a phase's focus session row. Its ID is only known once the
// row is written, after the change that began the phase, so the writes
// queued for the phase read it when they are made.
type session struct{ id atomic.Int64 }

func sessionOf(id int64) *session {
	s := &session{}
	s.id.Store(id)
	return s
}

// withID fills in st's session ID if st was taken before the row of its
// phase, ref, was written.
func withID(st State, ref *session) State {
	if st.Active() && st.SessionID == 0 {
		st.SessionID = ref.id.Load()
	}
	return st
}

// write queues a database write. Caller holds the lock.
func (t *Timer) write(w func()) { t.queue = append(t.queue, w) }

// saveState queues saving the state as it is now. Caller holds the lock.
func (t *Timer) saveState() {
	st, ref := t.st, t.sess
	t.write(func() {
		if err := t.store.SaveFocusState(withID(st, ref)); err != nil {
			t.log.Error("save focus state", "err", err)
		}
	})
}

// flush makes the queued writes, in order. Caller doesn't hold the lock.
// Whoever holds wmu makes every write queued so far, so once flush has had
// wmu, the writes queued before it are made.
func (t *Timer) flush() {
	t.wmu.Lock()
	defer t.wmu.Unlock()
	for {
		t.mu.Lock()
		q := t.queue
		t.queue = nil
		t.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, w := range q {
			w()
		}
	}
}

// SetConfig changes lengths for future phases. A change of mode applies
// now when idle, otherwise once the running phase ends.
func (t *Timer) SetConfig(cfg Config) {
	t.mu.Lock()
	if t.following { // the leader's timer has its own; kept for when this one leads again
		t.cfg = cfg
		t.mu.Unlock()
		return
	}
	t.mu.Unlock()
	t.do(func(time.Time) *Transition {
		t.cfg = cfg
		if !t.st.Active() {
			t.followMode()
		}
		if !cfg.AutoStartFocus { // turned off while waiting: focus doesn't start on its own
			t.st.Wait.RestartAt = time.Time{}
		}
		return nil
	})
}

// followMode switches an idle timer to the configured mode; what was next
// in the other mode is forgotten. Caller holds the lock.
func (t *Timer) followMode() {
	if t.st.Mode != t.cfg.Mode {
		t.st.Mode, t.st.Next = t.cfg.Mode, model.PhaseFocus
	}
}

// toIdle ends up idle with next to begin. Caller holds the lock.
func (t *Timer) toIdle(next model.Phase) {
	t.st = State{Phase: model.PhaseIdle, Next: next, Cycle: t.st.Cycle, TaskID: t.st.TaskID, Mode: t.st.Mode, Bank: t.st.Bank, Wait: t.st.Wait}
	t.followMode()
}

// State returns a copy of the current state. It never waits on the
// database; a phase's SessionID is 0 until its row is written.
func (t *Timer) State() State {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.st
}

// emit runs after the lock is released and the writes are made.
type emit struct {
	st  State
	tr  *Transition
	ref *session
}

func (t *Timer) do(fn func(now time.Time) *Transition) {
	t.mu.Lock()
	if t.following { // the other app runs the timer: nothing is changed or written here
		t.mu.Unlock()
		return
	}
	now := t.now().Round(0) // wall clock only: survives sleep correctly
	before := t.st
	tr := fn(now)
	changed := tr != nil || t.st != before
	if changed {
		t.saveState()
	}
	e := emit{t.st, tr, t.sess}
	queued := len(t.queue) > 0
	t.mu.Unlock()
	if queued {
		t.flush()
	}
	if changed {
		t.onChange(withID(e.st, e.ref), e.tr)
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
	if t.st.Mode == ModeFlow {
		d = t.flowLength(p, now)
		if p == model.PhaseLongBreak { // it uses up the focus toward it, and what was left of the last
			t.st.Bank.Focus, t.st.Bank.Long = Lots{}, Lot{}
		}
	}
	t.st.Phase, t.st.Paused = p, false
	t.st.StartedAt, t.st.EndsAt, t.st.Planned = now, now.Add(d), d
	t.st.PausedAt, t.st.PausedTotal = time.Time{}, 0
	t.st.RunStart, t.st.Recorded = now, 0
	// The ID comes when the row is written; the writes queued after this
	// one read it from ref, and the state gets it if still in this phase.
	ref := &session{}
	t.sess, t.st.SessionID = ref, 0
	f := model.FocusSession{TaskID: t.st.TaskID, Kind: p, Mode: string(t.st.Mode), PlannedSec: int(d.Seconds()), StartedAt: now}
	t.write(func() {
		row, err := t.store.StartFocusSession(f)
		if err != nil {
			t.log.Error("start focus session", "err", err)
		}
		ref.id.Store(row.ID)
		t.mu.Lock()
		if t.sess == ref && t.st.Active() {
			t.st.SessionID = row.ID
		}
		t.mu.Unlock()
	})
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
	if st.Mode == ModeFlow {
		t.flowFinish(st, end, worked)
	}
	f := model.FocusSession{TaskID: st.TaskID, Kind: st.Phase, EndedAt: end,
		ActualSec: int(worked.Seconds()), PausedSec: int(paused.Seconds()), Completed: completed, InterruptReason: reason}
	ref := t.sess
	t.write(func() {
		if f.ID = ref.id.Load(); f.ID == 0 {
			return
		}
		if err := t.store.FinishFocusSession(f); err != nil {
			t.log.Error("finish focus session", "err", err)
		}
	})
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
func (t *Timer) nextAfter(p model.Phase, completed bool, now time.Time) model.Phase {
	if p != model.PhaseFocus {
		return model.PhaseFocus
	}
	if t.st.Mode == ModeFlow {
		if !completed { // stopped, or cut short by sleep: no break offered
			return model.PhaseFocus
		}
		return t.flowNext(now)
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
	if from == model.PhaseFocus && completed && t.st.Mode != ModeFlow {
		t.st.Cycle++
	}
	next := t.nextAfter(from, completed, now)
	if from.IsBreak() && next == model.PhaseFocus && autoStart {
		// A break is over: the timer waits for the next focus session,
		// which starts on its own a little later if the settings say so
		// (wait.go). Not after a break that ended unseen (the computer
		// asleep): nobody is there to come back.
		t.toIdle(next)
		t.waitAfter(from, end)
		return &Transition{From: from, To: t.st.Phase, Completed: completed}
	}
	auto := next.IsBreak() && t.cfg.AutoStartBreaks
	if auto && autoStart {
		t.begin(next, now)
	} else {
		t.toIdle(next)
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
		if t.st.Mode == ModeFlow && next.IsBreak() {
			next = t.flowNext(now) // what was earned may have expired meanwhile
		}
		if next == model.PhaseFocus {
			t.endWait(now, model.ReturnStarted)
		}
		t.begin(next, now)
		return &Transition{From: model.PhaseIdle, To: next}
	})
}

// StartFocus begins a focus phase of the configured mode now, ending any
// current phase.
func (t *Timer) StartFocus(taskID int64) {
	t.mu.Lock()
	m := t.cfg.Mode
	t.mu.Unlock()
	t.StartFocusIn(m, taskID)
}

// StartFocusIn begins a focus phase of mode m now, ending any current
// phase.
func (t *Timer) StartFocusIn(m Mode, taskID int64) {
	t.do(func(now time.Time) *Transition {
		from := t.st.Phase
		if t.st.Active() {
			t.finish(now, false, "restarted")
		}
		if taskID >= 0 {
			t.st.TaskID, t.st.DetachTask = taskID, false
		}
		t.endWait(now, model.ReturnStarted)
		t.st.Mode = m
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
	t.beat(now) // so that a restart knows it ran from here
}

// beat writes a heartbeat at now. Caller holds the lock.
func (t *Timer) beat(now time.Time) {
	t.lastBeat = now
	// The task time goes to now: should the state be lost, the phase's
	// time from the last stretch goes to it (none once it is ticked off).
	ref, task := t.sess, t.st.WorkTask()
	t.write(func() {
		if err := t.store.HeartbeatFocusSession(ref.id.Load(), now, task); err != nil {
			t.log.Error("heartbeat", "err", err)
		}
	})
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
	e, ref := model.TimeEntry{TaskID: st.WorkTask(), Source: model.EntryPomodoro, Start: start, End: end, Seconds: int(worked.Seconds())}, t.sess
	t.write(func() {
		e.SourceID = ref.id.Load()
		if _, err := t.store.StartTimeEntry(e); err != nil {
			t.log.Error("time entry", "err", err)
		}
	})
	return worked
}

// Pause pauses a running phase.
func (t *Timer) Pause() {
	t.do(func(now time.Time) *Transition {
		if t.st.Running() {
			t.pauseAt(now)
		}
		return nil
	})
}

// PauseAt pauses a running phase as from at, a moment already past (when
// the user went away): the time since isn't counted.
func (t *Timer) PauseAt(at time.Time) {
	t.do(func(now time.Time) *Transition {
		if t.st.Running() {
			t.pauseAt(earlier(at, now))
		}
		return nil
	})
}

// pauseAt pauses the running phase at at, which is no later than now and
// no earlier than its current stretch. Caller holds the lock.
func (t *Timer) pauseAt(at time.Time) {
	if t.st.Phase == model.PhaseFocus {
		// The stretch run so far is recorded now: the pause is not focus
		// time, and shows as a gap.
		at = later(at, t.st.RunStart)
		t.endStretch(at)
	} else {
		at = later(at, t.st.StartedAt)
	}
	t.st.Paused, t.st.PausedAt = true, at
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// endStretch records the focus stretch running until at. Caller holds the
// lock.
func (t *Timer) endStretch(at time.Time) {
	ran := at.Sub(t.st.RunStart)
	if t.st.RunStart.IsZero() { // saved before stretches: all of it so far
		ran = at.Sub(t.st.StartedAt) - t.st.PausedTotal
	}
	if left := t.st.EndsAt.Sub(t.st.StartedAt) - t.st.PausedTotal - t.st.Recorded; ran > left {
		ran = left
	}
	t.st.Recorded += t.recordStretch(t.st, at, ran)
	t.st.RunStart = at
}

// ResumeCounting resumes a paused phase as if it had never paused: the
// time it was paused counts (the user was there after all).
func (t *Timer) ResumeCounting() {
	t.do(func(now time.Time) *Transition {
		if t.st.Active() && t.st.Paused {
			t.st.RunStart = t.st.PausedAt // the stretch carries on from the pause
			t.st.Paused, t.st.PausedAt = false, time.Time{}
			t.lastTick = now
			t.beat(now)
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
	t.mu.Lock()
	flow := t.st.Mode == ModeFlow && t.st.Active()
	t.mu.Unlock()
	if flow { // a break ends early; focus has nothing to skip to
		t.EndBreak()
		return
	}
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
		t.toIdle(model.PhaseFocus)
		return &Transition{From: from, To: model.PhaseIdle}
	})
}

// Extend adds d to the current phase (Pomodoro only: Flow's lengths are
// earned).
func (t *Timer) Extend(d time.Duration) {
	t.do(func(time.Time) *Transition {
		if t.st.Active() && t.st.Mode != ModeFlow {
			t.st.EndsAt = t.st.EndsAt.Add(d)
		}
		return nil
	})
}

// SetTask attaches a task (0 detaches) to the current and future phases.
// During a running focus phase the time so far stays with the task it was
// for: the stretch is recorded and a new one begins.
func (t *Timer) SetTask(id int64) {
	t.do(func(now time.Time) *Transition {
		if t.st.TaskID != id && t.st.Running() && t.st.Phase == model.PhaseFocus {
			t.endStretch(now)
		}
		t.st.TaskID, t.st.DetachTask = id, false
		return nil
	})
}

// ReleaseTask detaches task id, which is done, and reports whether it was
// the current task. Its time stops now: the stretch worked on it so far is
// recorded, and the rest of the phase goes to no task. The phase stays its
// (a Pomodoro of it) until the phase ends.
func (t *Timer) ReleaseTask(id int64) bool {
	was := false
	t.do(func(now time.Time) *Transition {
		if id == 0 || t.st.TaskID != id || t.st.DetachTask {
			return nil
		}
		was = true
		if t.st.Active() {
			if t.st.Running() && t.st.Phase == model.PhaseFocus {
				t.endStretch(now)
			}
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
		if !t.st.Active() && t.st.Wait.On() {
			return t.tickWait(now)
		}
		if !t.st.Running() {
			return nil
		}
		// Ticks stopped for a while: the machine slept (or the app was
		// stopped). That time isn't the phase's.
		asleep := !t.lastTick.IsZero() && now.Sub(t.lastTick) > sleepGap
		if now.Before(t.st.EndsAt) {
			if asleep { // paused as it was when the machine went to sleep
				t.pauseAt(t.lastTick)
				return nil
			}
			t.lastTick = now
			if now.Sub(t.lastBeat) >= HeartbeatEvery {
				t.beat(now)
			}
			return nil
		}
		// Time is up. If we are very late the machine slept through the
		// end: close the phase as it was when the machine went to sleep,
		// and don't start the next one on waking.
		if asleep || now.Sub(t.st.EndsAt) > sleepGap {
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
	t.toIdle(t.nextAfter(from, false, now))
	return &Transition{From: from, To: model.PhaseIdle, Late: true}
}

// Restore resumes a persisted state after an app restart. lastBeat is the
// session's last heartbeat. A phase whose end passed while the app was not
// running is closed: as completed if the app was alive close to its end,
// otherwise as interrupted at the last heartbeat. The next phase only
// starts on its own if the end passed moments ago (a quick restart).
func (t *Timer) Restore(st State, lastBeat time.Time) {
	t.mu.Lock()
	t.following = false
	now := t.now().Round(0)
	t.st, t.sess = st, sessionOf(st.SessionID)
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
	switch {
	case t.st.Running() && !now.Before(t.st.EndsAt):
		if !lastBeat.Before(t.st.EndsAt.Add(-aliveSlack)) && now.Sub(t.st.EndsAt) <= sleepGap {
			tr = t.advance(t.st.EndsAt, now, true, "", true)
		} else {
			tr = t.closeLate(lastBeat, now, "app closed")
		}
		t.saveState()
	case t.st.Running() && now.Sub(lastBeat) > aliveSlack+sleepGap:
		// Not over, but the app was closed for a while: paused as from
		// when it was last seen running, since that time isn't the phase's.
		t.pauseAt(lastBeat)
		t.saveState()
	case !t.st.Active():
		if t.st.Mode != t.cfg.Mode {
			t.followMode()
			t.saveState()
		}
	}
	e := emit{t.st, tr, t.sess}
	t.mu.Unlock()
	t.flush()
	t.onChange(withID(e.st, e.ref), e.tr)
}

// SetFollowing makes the timer follow the other app's (true) or run itself
// again (false; Restore does that too). Following, every change is ignored
// and nothing is written: the state is only what Follow shows. It returns
// once the writes queued before are made, so none lands after the other
// app has taken the timer up.
func (t *Timer) SetFollowing(on bool) {
	t.mu.Lock()
	t.following = on
	t.mu.Unlock()
	t.flush()
}

// Following reports whether the timer follows the other app's.
func (t *Timer) Following() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.following
}

// Follow shows st, the timer as the other app runs it, writing nothing. A
// change of phase is told as a Followed transition.
func (t *Timer) Follow(st State) {
	t.mu.Lock()
	if !t.following {
		t.mu.Unlock()
		return
	}
	if st.Phase == "" {
		st.Phase = model.PhaseIdle
	}
	if st.Next == "" {
		st.Next = model.PhaseFocus
	}
	before := t.st
	t.st, t.sess = st, sessionOf(st.SessionID)
	t.mu.Unlock()
	if st == before {
		return
	}
	var tr *Transition
	if st.Phase != before.Phase || !st.StartedAt.Equal(before.StartedAt) {
		tr = &Transition{From: before.Phase, To: st.Phase, Followed: true}
	}
	t.onChange(st, tr)
}
