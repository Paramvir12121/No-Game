package app

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/stats"
	"nogame/internal/store"
	"nogame/internal/tasks"
)

// ------------------------------------------------------------------ focus

// Focus returns the timer state.
func (s *Service) Focus() focus.State { return s.timer.State() }

// Beep plays the system's short notification sound: the UI's fallback
// when the timer's sound cues can't be played (no audio device).
func (s *Service) Beep() { s.ctl.Beep() }

// FocusStart starts the next phase (or resumes). taskID < 0 keeps the current task.
func (s *Service) FocusStart(taskID int64) {
	s.clearStartedBy()
	s.lead(func() { s.timer.Start(taskID) }, ReqStart, max(taskID, 0))
}

// FocusStartNow starts a focus phase immediately.
func (s *Service) FocusStartNow(taskID int64) {
	s.clearStartedBy()
	s.lead(func() { s.timer.StartFocus(taskID) }, ReqStartFocus, max(taskID, 0))
}

// clearStartedBy: a session started here (TimerCommand names another
// device's after).
func (s *Service) clearStartedBy() {
	s.started.mu.Lock()
	s.started.name = ""
	s.started.mu.Unlock()
}

// FocusPause pauses the timer's clock. A focus phase keeps blocking while
// paused, so pausing needs no password.
func (s *Service) FocusPause() { s.lead(s.timer.Pause, ReqPause, 0) }

// FocusResume resumes.
func (s *Service) FocusResume() { s.lead(s.timer.Resume, ReqResume, 0) }

// FocusSkip skips the current/next phase. Ending a focus session asks the
// timer's restriction, and a phase that blocks blocking's (see
// guardFocus).
func (s *Service) FocusSkip(token string) error {
	if err := s.guardFocus(token); err != nil {
		return err
	}
	s.lead(s.timer.Skip, ReqSkip, 0)
	return nil
}

// FocusStop stops with an interruption reason, with the unlock guardFocus
// says; stopping a Flow break when Flow's focus blocks asks blocking's
// too: it ends the session, and taking the break needed nothing.
func (s *Service) FocusStop(reason, token string) error {
	if err := s.guardFocus(token); err != nil {
		return err
	}
	if s.flowBreakOfBlocking() || s.breakBeforeBlocking() {
		if err := s.proof(token, ActStopSession); err != nil {
			return err
		}
	}
	s.lead(func() { s.timer.Stop(reason) }, ReqStop, 0)
	return nil
}

// breakBeforeBlocking reports whether the timer is on a break after which
// blocking carries on until the next session (BlockBetweenSessions):
// stopping now would end that, as Done for now does.
func (s *Service) breakBeforeBlocking() bool {
	fs, st := s.timer.State(), s.Settings()
	return fs.Active() && fs.Phase == model.PhaseShortBreak && st.BlockBetweenSessions && st.FocusBlockListID != 0
}

// FocusDoneForNow ends the wait after a break with no more focus for now.
// While blocking carries on between sessions, ending that is ending a
// blocking session: it needs the same unlock as stopping one.
func (s *Service) FocusDoneForNow(token string) error {
	if s.focusBlocking() {
		if err := s.proof(token, ActStopSession); err != nil {
			return err
		}
	}
	s.lead(s.timer.DoneForNow, ReqDoneForNow, 0)
	if s.enf != nil {
		s.enf.Wake()
	}
	return nil
}

// flowBreakOfBlocking reports whether the timer is on a Flow break of a
// session whose focus blocks: going back to focus blocks again, stopping
// doesn't.
func (s *Service) flowBreakOfBlocking() bool {
	fs := s.timer.State()
	return fs.Mode == focus.ModeFlow && fs.Active() && fs.Phase.IsBreak() && s.Settings().FocusBlockListID != 0
}

// guardFocus asks for the unlock ending the timer's phase needs: a focus
// session the timer's restriction (blocking's when the session blocks and
// that one is stronger), a break that blocks blocking's (restrictionFor).
func (s *Service) guardFocus(token string) error {
	if s.inFocus() || s.focusBlocking() {
		return s.proof(token, ActStopSession)
	}
	return nil
}

// inFocus reports whether the timer runs a focus session (Pomodoro's or
// Flow's), paused or not.
func (s *Service) inFocus() bool { return s.timer.State().Phase == model.PhaseFocus }

// FocusFlow reports what Flow offers now: the break time saved up, and
// whether a break can be taken.
func (s *Service) FocusFlow() focus.FlowView { return s.timer.Flow() }

// FocusTakeBreak ends a Flow focus session and starts a break (the long
// one if long) with the break time saved up. It needs no password: break
// time is only what focus earned. It reports whether a break started.
func (s *Service) FocusTakeBreak(long bool) bool {
	if s.timer.Following() { // Voxel Study takes it; whether it can be is as shown here
		v := s.timer.Flow()
		if long && !v.CanLong || !long && !v.CanBreak {
			return false
		}
		arg := int64(0)
		if long {
			arg = 1
		}
		s.askVoxel(ReqTakeBreak, arg)
		return true
	}
	return s.timer.TakeBreak(long)
}

// FocusEndBreak ends a Flow break early and goes back to focus; the break
// time left is kept.
func (s *Service) FocusEndBreak() { s.lead(s.timer.EndBreak, ReqEndBreak, 0) }

// FocusResumeCounting resumes a session paused while you were away,
// counting the time away as focus after all.
func (s *Service) FocusResumeCounting() { s.lead(s.timer.ResumeCounting, ReqResumeCounting, 0) }

// ErrTimerRunning: the timer can't be switched while a phase is on.
var ErrTimerRunning = errors.New("stop the timer first")

// SetTimerMode chooses the timer on Home: model.TimerPomodoro or
// model.TimerFlow.
func (s *Service) SetTimerMode(mode string) error {
	if s.timer.State().Active() {
		return ErrTimerRunning
	}
	st := s.Settings()
	if st.TimerMode == mode {
		return nil
	}
	st.TimerMode = mode
	return s.SaveSettings(st, "")
}

// watchAway pauses a running Flow session once no input (keyboard, mouse
// or game controller) came for FlowAwayMin, as from when it stopped, unless
// a full-screen window is up (a film, a game); and when input comes again
// says so (EvAway), so the UI can offer to count the time after all.
func (s *Service) watchAway(now time.Time) {
	limit := time.Duration(s.Settings().FlowAwayMin) * time.Minute
	fs := s.timer.State()
	if limit <= 0 || fs.Mode != focus.ModeFlow || fs.Phase != model.PhaseFocus {
		s.away.paused = false
		return
	}
	if fs.Running() {
		s.away.paused = false
		if s.ctl.GamepadInput() {
			s.away.pad = now
		}
		last := now.Add(-s.ctl.IdleTime())
		if s.away.pad.After(last) {
			last = s.away.pad
		}
		if now.Sub(last) >= limit && !s.ctl.FullScreen() {
			if s.timer.Following() { // Voxel Study's timer is paused, once (it shows here when done)
				if now.Sub(s.away.asked) >= 10*time.Second {
					s.away.asked = now
					s.askVoxel(ReqPauseAt, last.Unix())
				}
				s.away.paused, s.away.at = true, time.Unix(last.Unix(), 0)
				return
			}
			s.timer.PauseAt(last)
			if st := s.timer.State(); st.Paused {
				s.away.paused, s.away.at = true, st.PausedAt
			}
		}
		return
	}
	if !s.away.paused || !fs.PausedAt.Equal(s.away.at) {
		s.away.paused = false // paused or resumed by hand meanwhile
		return
	}
	if s.ctl.IdleTime() < 5*time.Second || s.ctl.GamepadInput() {
		s.away.paused = false
		s.emit(Event{Kind: EvAway, Away: now.Sub(s.away.at)})
	}
}

// FocusExtend adds minutes.
func (s *Service) FocusExtend(min int) {
	s.lead(func() { s.timer.Extend(time.Duration(min) * time.Minute) }, ReqExtend, int64(min))
}

// FocusSetTask attaches a task.
func (s *Service) FocusSetTask(id int64) { s.lead(func() { s.timer.SetTask(id) }, ReqSetTask, id) }

// TodaySessions returns today's Pomodoro phases.
func (s *Service) TodaySessions() ([]model.FocusSession, error) {
	day := stats.StartOfDay(s.now())
	return s.st.FocusSessionsBetween(day, stats.AddDays(day, 1))
}

// ------------------------------------------------------------------ tasks

// Tasks returns all tasks but the hidden ones.
func (s *Service) Tasks() ([]model.Task, error) {
	all, err := s.st.Tasks()
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.hidden) == 0 {
		return all, nil
	}
	shown := all[:0]
	for _, t := range all {
		if !s.hidden[t.ID] {
			shown = append(shown, t)
		}
	}
	return shown, nil
}

// HideTask hides a task from every list, the calendar, the stats and the
// lookup by title, or shows it again. The UI hides a task it is about to
// delete while it offers Undo, so the task is already gone everywhere but
// Undo still has it, with its steps, history and recorded time.
func (s *Service) HideTask(id int64, hide bool) {
	s.mu.Lock()
	if hide {
		if s.hidden == nil {
			s.hidden = map[int64]bool{}
		}
		s.hidden[id] = true
	} else {
		delete(s.hidden, id)
	}
	s.mu.Unlock()
	s.emit(Event{Kind: EvTasks})
}

// shownStore is the store as the stats see it: without hidden tasks.
type shownStore struct {
	*store.Store
	s *Service
}

func (v shownStore) Tasks() ([]model.Task, error) { return v.s.Tasks() }

// Task returns one task.
func (s *Service) Task(id int64) (model.Task, error) { return s.st.Task(id) }

// SaveTask validates and stores a task.
func (s *Service) SaveTask(t model.Task) (model.Task, error) {
	t.Title = strings.TrimSpace(t.Title)
	if t.Title == "" {
		return t, fmt.Errorf("a task needs a title")
	}
	if !tasks.ValidRecurrence(t.Recurrence) {
		return t, fmt.Errorf("invalid repeat rule %q", t.Recurrence)
	}
	if t.Daily() {
		t.DueAt = time.Time{} // due every day it is on
	}
	if t.ID == 0 && t.CreatedAt.IsZero() {
		t.CreatedAt = s.now()
	}
	if t.ID != 0 {
		if old, err := s.st.Task(t.ID); err == nil && !old.DueAt.Equal(t.DueAt) {
			t.RemindedAt = time.Time{} // new due time → remind again
		}
	}
	t, err := s.st.SaveTask(t)
	if err == nil {
		s.emit(Event{Kind: EvTasks})
	}
	return t, err
}

// RenameTask changes a task's title only (the history keeps what it was called then).
func (s *Service) RenameTask(id int64, title string) error {
	t, err := s.st.Task(id)
	if err != nil {
		return err
	}
	t.Title = title
	_, err = s.SaveTask(t)
	return err
}

// QuickAdd parses text like "Read ch.4 !2 ~3 tomorrow 9am" into a to-do,
// or with a repeat like "*daily" or "*mon *thu" into a daily task.
func (s *Service) QuickAdd(text string) (model.Task, error) {
	p, err := tasks.ParseQuickAdd(text, s.now())
	if err != nil {
		return model.Task{}, err
	}
	return s.SaveTask(model.Task{Title: p.Title, Priority: p.Priority, EstimatePomos: p.EstimatePomos, DueAt: p.Due, Recurrence: p.Recurrence})
}

// QuickAddDaily is QuickAdd for a daily task: without a repeat in the text
// it is on every day.
func (s *Service) QuickAddDaily(text string) (model.Task, error) {
	p, err := tasks.ParseQuickAdd(text, s.now())
	if err != nil {
		return model.Task{}, err
	}
	if p.Recurrence == "" {
		p.Recurrence = tasks.RecurDaily
	}
	return s.SaveTask(model.Task{Title: p.Title, Priority: p.Priority, EstimatePomos: p.EstimatePomos, Recurrence: p.Recurrence})
}

// CompleteTask ticks a task off: a daily task for today, a to-do for good.
func (s *Service) CompleteTask(id int64) error {
	_, err := s.CompleteTaskUndoable(id)
	return err
}

// Completion records what CompleteTaskUndoable did, so it can be undone.
type Completion struct {
	TaskID     int64
	Daily      bool
	Day        string // the day it was ticked off on
	WasCurrent bool   // the task was the timer's current task
	Next       int64  // the task that took over from it, if one did
}

// CompleteTaskUndoable ticks a task off and records it in the history. A
// daily task is done for today and comes back tomorrow (or on its next
// day); a to-do is done for good.
func (s *Service) CompleteTaskUndoable(id int64) (Completion, error) {
	t, err := s.st.Task(id)
	if err != nil {
		return Completion{TaskID: id}, err
	}
	now := s.now()
	c := Completion{TaskID: id, Daily: t.Daily(), Day: dayOf(now)}
	if !t.Daily() {
		t.Status, t.CompletedAt = model.TaskDone, now
		if _, err := s.st.SaveTask(t); err != nil {
			return c, err
		}
	}
	if err := s.st.AddTaskLog(model.TaskLogEntry{TaskID: t.ID, Title: t.Title, Daily: t.Daily(), Day: c.Day,
		Status: model.LogDone, At: now}); err != nil {
		return c, err
	}
	// The timer's task: its time stops now, and the next task still to do
	// takes over (Settings: NextTaskOnDone). Without one, the phase stays
	// the done task's until it ends, a Pomodoro of it.
	if s.timer.Following() { // Voxel Study's timer lets it go, as this one would
		fs := s.timer.State()
		c.WasCurrent = id != 0 && fs.TaskID == id && !fs.DetachTask
		if c.WasCurrent {
			s.askVoxel(ReqReleaseTask, id)
		}
	} else {
		c.WasCurrent = s.timer.ReleaseTask(id)
	}
	if c.WasCurrent && s.Settings().NextTaskOnDone {
		if next := s.TopTask(); next != 0 {
			s.FocusSetTask(next)
			c.Next = next
		}
	}
	s.emit(Event{Kind: EvTasks})
	return c, nil
}

// UndoComplete reverts CompleteTaskUndoable, including its history entry;
// the task is current again if it was.
func (s *Service) UndoComplete(c Completion) error {
	if err := s.uncheck(c.TaskID, c.Day); err != nil {
		return err
	}
	// Still attached (the phase hasn't ended), the next task took over, or
	// nothing chosen since.
	if cur := s.timer.State().TaskID; c.WasCurrent && (cur == 0 || cur == c.TaskID || (c.Next != 0 && cur == c.Next)) {
		s.timer.SetTask(c.TaskID)
		// The event carries the timer's state like every timer event: the UI
		// plans the session's sound cues from it.
		s.emit(Event{Kind: EvFocus, Focus: s.timer.State()})
	}
	return nil
}

// ReopenTask unticks a task: a daily task is no longer done today, a done
// to-do is open again. Its "done" history entry goes too.
func (s *Service) ReopenTask(id int64) error {
	t, err := s.st.Task(id)
	if err != nil {
		return err
	}
	day := dayOf(s.now())
	if !t.Daily() && !t.CompletedAt.IsZero() {
		day = dayOf(t.CompletedAt)
	}
	return s.uncheck(id, day)
}

func (s *Service) uncheck(id int64, day string) error {
	t, err := s.st.Task(id)
	if err != nil {
		return err
	}
	if err := s.st.RemoveTaskLog(id, day, model.LogDone); err != nil {
		return err
	}
	if !t.Daily() {
		t.Status, t.CompletedAt = model.TaskTodo, time.Time{}
		if _, err := s.st.SaveTask(t); err != nil {
			return err
		}
	}
	s.emit(Event{Kind: EvTasks})
	return nil
}

// DeleteTask removes a task.
func (s *Service) DeleteTask(id int64) error {
	if err := s.st.DeleteTask(id); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.hidden, id) // gone for good
	s.mu.Unlock()
	if s.timer.State().TaskID == id {
		s.timer.SetTask(0)
	}
	s.emit(Event{Kind: EvTasks})
	return nil
}

// MoveTask moves a task up (delta < 0) or down among the given visible IDs.
func (s *Service) MoveTask(visible []int64, id int64, delta int) error {
	for i, v := range visible {
		if v == id {
			if j := i + delta; j >= 0 && j < len(visible) {
				return s.MoveTaskTo(visible, id, j)
			}
		}
	}
	return nil
}

// MoveTaskTo moves a task to position to among the given visible IDs (as
// when dragging it in a filtered list). Only the visible tasks swap places:
// tasks not in view keep their positions, so reordering "Today" or one
// project doesn't shuffle the rest.
func (s *Service) MoveTaskTo(visible []int64, id int64, to int) error {
	moved := make([]int64, 0, len(visible))
	found := false
	for _, v := range visible {
		if v == id {
			found = true
			continue
		}
		moved = append(moved, v)
	}
	if !found {
		return nil
	}
	to = min(max(to, 0), len(moved))
	moved = append(moved[:to], append([]int64{id}, moved[to:]...)...)
	all, err := s.st.Tasks()
	if err != nil {
		return err
	}
	inView := map[int64]bool{}
	for _, v := range moved {
		inView[v] = true
	}
	// Visible tasks fill the slots visible tasks held, in their new order.
	order := make([]int64, 0, len(all))
	next := 0
	for _, t := range all {
		if inView[t.ID] {
			order = append(order, moved[next])
			next++
		} else {
			order = append(order, t.ID)
		}
	}
	order = append(order, moved[next:]...) // visible IDs the store didn't know (none in practice)
	if err := s.st.SetTaskOrder(order); err != nil {
		return err
	}
	s.emit(Event{Kind: EvTasks})
	return nil
}

// ------------------------------------------------------------------- time

// Stopwatch returns the running manual timer, if any.
func (s *Service) Stopwatch() (model.TimeEntry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.stopwatch == nil {
		return model.TimeEntry{}, false
	}
	return *s.stopwatch, true
}

// StartStopwatch starts timing work on a task (stopping any running one).
func (s *Service) StartStopwatch(taskID int64) error {
	s.logged("stopping the manual timer", s.StopStopwatch())
	e, err := s.st.StartTimeEntry(model.TimeEntry{TaskID: taskID, Source: model.EntryManual, Start: s.now()})
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.stopwatch, s.swBeat = &e, e.Start
	s.mu.Unlock()
	s.emit(Event{Kind: EvTime})
	return nil
}

// StopStopwatch stops the manual timer. If the computer slept since its
// last heartbeat, it ends there: the sleep isn't work. (Heartbeats split a
// timer that runs on after a sleep, see store.HeartbeatTimeEntries.)
func (s *Service) StopStopwatch() error {
	s.mu.Lock()
	e := s.stopwatch
	s.stopwatch = nil
	s.mu.Unlock()
	if e == nil {
		return nil
	}
	err := s.st.StopTimeEntry(e.ID, s.now())
	s.emit(Event{Kind: EvTime})
	return err
}

// AddManualEntry records time worked after the fact.
func (s *Service) AddManualEntry(taskID int64, start time.Time, d time.Duration) error {
	if d <= 0 || d > 24*time.Hour {
		return fmt.Errorf("duration must be between 1 minute and 24 hours")
	}
	if start.Add(d).After(s.now().Add(time.Minute)) {
		return fmt.Errorf("that time is in the future")
	}
	// Time already recorded would count twice (Stats counts it once, but
	// the entry would then show more than it adds).
	end := start.Add(d)
	recorded, err := s.st.TimeEntriesOverlapping(start, end)
	if err != nil {
		return err
	}
	for _, e := range append(recorded, s.liveEntries()...) {
		if e.Source == model.EntrySchedule {
			continue
		}
		eEnd := e.End
		if eEnd.IsZero() { // the manual timer, running
			eEnd = s.now()
		}
		if e.Start.Before(end) && eEnd.After(start) {
			return fmt.Errorf("%s–%s is already recorded; add time that doesn't overlap it",
				e.Start.Format("15:04"), eEnd.Format("15:04"))
		}
	}
	_, err = s.st.StartTimeEntry(model.TimeEntry{TaskID: taskID, Source: model.EntryManual, Start: start,
		End: start.Add(d), Seconds: int(d.Seconds())})
	if err == nil {
		s.emit(Event{Kind: EvTime})
	}
	return err
}

// DeleteTimeEntry removes a recorded entry.
func (s *Service) DeleteTimeEntry(id int64) error {
	err := s.st.DeleteTimeEntry(id)
	if err == nil {
		s.emit(Event{Kind: EvTime})
	}
	return err
}

// EntriesOn returns pomodoro and manual entries overlapping the local day of t.
func (s *Service) EntriesOn(t time.Time) ([]model.TimeEntry, error) {
	day := stats.StartOfDay(t)
	all, err := s.st.TimeEntriesOverlapping(day, stats.AddDays(day, 1))
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, e := range all {
		if e.Source != model.EntrySchedule {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	return out, nil
}

// ------------------------------------------------------------------ stats

// liveEntries returns the stretch of the Pomodoro focus phase running now
// as an entry, since it is only written to the database when the phase is
// paused or ends. While paused there is none: the stretches before the
// pause are recorded, and the pause isn't focus time.
func (s *Service) liveEntries() []model.TimeEntry {
	fs := s.timer.State()
	if fs.Phase != model.PhaseFocus || fs.Paused {
		return nil
	}
	now := s.now()
	start, worked := fs.RunStart, now.Sub(fs.RunStart)
	if start.IsZero() { // a phase from before stretches: one
		start, worked = fs.StartedAt, now.Sub(fs.StartedAt)-fs.PausedTotal
	}
	if worked <= 0 {
		return nil
	}
	return []model.TimeEntry{{TaskID: fs.WorkTask(), Source: model.EntryPomodoro, Start: start, End: now, Seconds: int(worked.Seconds())}}
}

// Report computes stats for local days [from, to). Its daily averages
// count the days since the user started using No-Game.
func (s *Service) Report(from, to time.Time) (*stats.Report, error) {
	r, err := stats.Compute(shownStore{s.st, s}, from, to, s.now(), s.liveEntries())
	if err == nil {
		r.AverageSince(s.FirstUse())
	}
	return r, err
}

// FirstUse returns when the user started using No-Game: saved when the
// app is first set up or, in a database from before that was saved, the
// earliest thing recorded (saved then, so it is worked out once).
func (s *Service) FirstUse() time.Time {
	if v, ok, err := s.st.GetKV(kvFirstUse); err == nil && ok {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return time.Unix(n, 0)
		}
	}
	first := s.now()
	if t, ok, err := s.st.EarliestRecord(); err != nil {
		return time.Time{} // not known: averages over the whole range
	} else if ok && t.Before(first) {
		first = t
	}
	if err := s.st.SetKV(kvFirstUse, strconv.FormatInt(first.Unix(), 10)); err != nil {
		s.log.Warn("save first use", "err", err)
	}
	return first
}

// Today summarises the current day for the dashboard.
type Today struct {
	FocusSec, GoalSec, Pomodoros, TasksDone, Blocks int
	Streak, LongestStreak                           int
	ScheduledSec                                    int
}

// Today returns today's numbers.
func (s *Service) Today() (Today, error) {
	now := s.now()
	day := stats.StartOfDay(now)
	r, err := s.Report(day, stats.AddDays(day, 1))
	if err != nil {
		return Today{}, err
	}
	st := s.Settings()
	cur, longest, err := stats.Streak(s.st, now, st.StreakMinMin*60, s.liveEntries())
	if err != nil {
		return Today{}, err
	}
	return Today{FocusSec: r.TotalFocusSec, GoalSec: st.DailyGoalMin * 60, Pomodoros: r.TotalPomodoros,
		TasksDone: r.TotalTasksDone, Blocks: r.TotalBlocks, Streak: cur, LongestStreak: longest, ScheduledSec: r.ScheduledSec[0]}, nil
}

// ExportCSV writes time entries (sessions=false) or Pomodoro phases.
func (s *Service) ExportCSV(w io.Writer, from, to time.Time, sessions bool) error {
	if sessions {
		return stats.ExportFocusSessionsCSV(w, s.st, from, to)
	}
	return stats.ExportTimeEntriesCSV(w, s.st, from, to, s.now())
}
