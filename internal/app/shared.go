package app

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/store"
)

// No-Game shares its database with Voxel Study (docs/shared-database.md in
// Voxel Study): one timer for both. While No-Game runs, it alone changes the
// timer: Voxel Study sends requests (timer_requests), which No-Game carries
// out with its own timer and its own unlock rules, and No-Game saves the
// timer to the shared row (focusStore.SaveFocusState). The timer's settings
// are published for Voxel Study to show. A heartbeat tells Voxel Study that
// No-Game is open.

// TimerSettings is the timer's part of the settings, as shared.
type TimerSettings struct {
	Mode            string `json:"mode"` // "" Pomodoro, "flow"
	FocusMin        int    `json:"focus_min"`
	ShortBreakMin   int    `json:"short_break_min"`
	LongBreakMin    int    `json:"long_break_min"`
	LongBreakEvery  int    `json:"long_break_every"`
	AutoStartBreaks bool   `json:"auto_start_breaks"`
	AutoStartFocus  bool   `json:"auto_start_focus"`
	FlowMaxFocusMin int    `json:"flow_max_focus_min"`
	FlowMaxBreakMin int    `json:"flow_max_break_min"`
	FlowEarnEvery   int    `json:"flow_earn_every_sec"`
	FlowMinFocusMin int    `json:"flow_min_focus_min"`
	FlowLongBreak   int    `json:"flow_long_break_min"`
	FlowLongAfter   int    `json:"flow_long_after_min"`
	FlowKeepHours   int    `json:"flow_keep_hours"`
}

func timerSettingsOf(st model.Settings) TimerSettings {
	return TimerSettings{
		Mode: st.TimerMode, FocusMin: st.FocusMin, ShortBreakMin: st.ShortBreakMin, LongBreakMin: st.LongBreakMin,
		LongBreakEvery: st.LongBreakEvery, AutoStartBreaks: st.AutoStartBreaks, AutoStartFocus: st.AutoStartFocus,
		FlowMaxFocusMin: st.FlowMaxFocusMin, FlowMaxBreakMin: st.FlowMaxBreakMin, FlowEarnEvery: st.FlowEarnEverySec,
		FlowMinFocusMin: st.FlowMinFocusMin, FlowLongBreak: st.FlowLongBreakMin, FlowLongAfter: st.FlowLongAfterMin,
		FlowKeepHours: st.FlowKeepHours,
	}
}

// publishTimerSettings writes the timer's settings to the shared settings,
// and the task list's: whether ticking a task's last sub-task ticks the task
// off (Voxel Study does the same while No-Game is closed). They are changed
// only in No-Game, where its protection applies.
func (s *Service) publishTimerSettings(st model.Settings) {
	if err := s.st.SetSharedSetting("timer", timerSettingsOf(st), store.AppNoGame, s.now()); err != nil {
		s.log.Error("publish timer settings", "err", err)
	}
	if err := s.st.SetSharedSetting("tasks", TaskSettings{SubtasksCompleteTask: st.SubtasksCompleteTask}, store.AppNoGame, s.now()); err != nil {
		s.log.Error("publish task settings", "err", err)
	}
}

// TaskSettings is the task list's part of the settings, as shared.
type TaskSettings struct {
	SubtasksCompleteTask bool `json:"subtasks_complete_task"`
}

// loadFocusState reads the saved timer: the shared row, or the setting
// No-Game kept it in before (the first start of a version that shares).
func (s *Service) loadFocusState(fs *focus.State) bool {
	rev, _, ok, err := s.st.SharedTimer(fs)
	if err != nil {
		s.log.Warn("reading the shared timer", "err", err)
		ok = false
	}
	s.timerRev.Store(rev)
	if ok {
		return true
	}
	*fs = focus.State{}
	has, _ := s.st.GetJSON(kvFocusState, fs)
	return has
}

// Timer requests the other app may send.
const (
	ReqStart      = "start"        // the next phase; arg a task id (0 keeps the task)
	ReqStartFocus = "start_focus"  // focus now; arg a task id
	ReqPause      = "pause"        //
	ReqResume     = "resume"       //
	ReqStop       = "stop"         // needs no unlock only when nothing protects the session
	ReqSkip       = "skip"         // likewise
	ReqTakeBreak  = "take_break"   // Flow; arg 1 for the long break
	ReqEndBreak   = "end_break"    // Flow
	ReqExtend     = "extend"       // arg minutes, 1 to 60
	ReqSetTask    = "set_task"     // arg a task id
	ReqDoneForNow = "done_for_now" //
)

// requestMaxAge: a request older than this is not carried out (No-Game was
// closed when it was sent: starting focus long after would surprise).
const requestMaxAge = 2 * time.Minute

// beatEvery is how often No-Game writes that it is open.
const beatEvery = 5 * time.Second

// shareTimer runs each second: carry out the other app's requests, take up
// a timer the other app changed (it shouldn't while No-Game runs; if it
// did, its change is kept rather than overwritten), and say No-Game is open.
func (s *Service) shareTimer(now time.Time) {
	s.follow(now)
	s.watchTogether()
	if !s.timer.Following() {
		s.runRequests(now)
	}
	s.runTaskRequests(now)
	if s.timer.Following() {
		// Voxel Study runs the timer (follow.go).
	} else if rev, by, err := s.st.SharedTimerRev(); err == nil && by != "" && by != store.AppNoGame && rev != s.timerRev.Load() {
		var fs focus.State
		if _, _, ok, err := s.st.SharedTimer(&fs); err == nil && ok {
			s.log.Warn("the timer was changed by another app while No-Game ran; taking it up", "by", by, "rev", rev)
			s.timerRev.Store(rev)
			s.timer.Restore(fs, now)
		}
	}
	// Only while Voxel Study is open to read them (a year of days is no small write).
	voxel, _ := s.st.AppOpen(store.AppVoxel, 15*time.Second, now)
	// A Voxel Study that works the stats or the blocking out itself (steps 5a and 5b,
	// voxel_reads) isn't sent them.
	readsStats, readsBlocking := s.voxelReads(now)
	if voxel && !readsStats && now.Sub(s.lastStats) >= statsEvery {
		s.lastStats = now
		if err := s.publishStats(now); err != nil {
			s.log.Warn("publishing the stats", "err", err)
		}
	}
	// What is blocked, for Voxel Study's Blocking panel: worked out every couple of seconds, written when it changed.
	if voxel && !readsBlocking && (now.Sub(s.lastBlockPub) >= blockingEvery || now.Before(s.lastBlockPub)) {
		s.lastBlockPub = now
		if err := s.publishBlocking(now); err != nil {
			s.log.Warn("publishing the blocking", "err", err)
		}
	}
	if now.Sub(s.lastShare) >= beatEvery {
		s.lastShare = now
		if s.startedAt.IsZero() {
			s.startedAt = now
		}
		if err := s.st.AppBeat(store.AppNoGame, os.Getpid(), s.startedAt, now); err != nil {
			s.log.Warn("app heartbeat", "err", err)
		}
	}
}

// runRequests carries out the requests waiting, oldest first, and records
// each one's result.
func (s *Service) runRequests(now time.Time) {
	reqs, err := s.st.OpenTimerRequests()
	if err != nil {
		s.log.Warn("timer requests", "err", err)
		return
	}
	for _, r := range reqs {
		if r.SentBy == store.AppNoGame {
			continue // No-Game's own, to Voxel Study while it ran the timer: Voxel Study's to answer
		}
		// Claimed first, as task requests are: the sender takes back one No-Game is slow
		// to answer, so a request is never carried out late (No-Game closed and opened again).
		if mine, err := s.st.ClaimTimerRequest(r.ID, now); err != nil || !mine {
			continue
		}
		result := "ok"
		if age := now.Sub(r.SentAt); age > requestMaxAge || age < -requestMaxAge {
			result = "too old: No-Game wasn't running when it was sent"
		} else if err := s.carryOut(r); err != nil {
			result = err.Error()
		}
		s.log.Info("timer request", "kind", r.Kind, "arg", r.Arg, "by", r.SentBy, "result", result)
		if err := s.st.FinishTimerRequest(r.ID, result, now); err != nil {
			s.log.Warn("timer request", "err", err)
		}
	}
}

// carryOut does one request as if it were asked in No-Game, with no unlock:
// what needs one (stopping a protected session, say) is refused with why.
func (s *Service) carryOut(r store.TimerRequest) error {
	task := r.Arg
	if task <= 0 {
		task = -1
	}
	switch r.Kind {
	case ReqStart:
		s.FocusStart(task)
	case ReqStartFocus:
		s.FocusStartNow(task)
	case ReqPause:
		s.FocusPause()
	case ReqResume:
		s.FocusResume()
	case ReqStop:
		return s.FocusStop("stopped in Voxel Study", "")
	case ReqSkip:
		return s.FocusSkip("")
	case ReqTakeBreak:
		if !s.FocusTakeBreak(r.Arg == 1) {
			return fmt.Errorf("no break can be taken yet")
		}
	case ReqEndBreak:
		s.FocusEndBreak()
	case ReqPauseAt:
		s.timer.PauseAt(time.Unix(r.Arg, 0))
	case ReqResumeCounting:
		s.FocusResumeCounting()
	case ReqReleaseTask:
		s.timer.ReleaseTask(r.Arg)
	case ReqStartFocusFlow, ReqStartFocusPomo:
		m := focus.ModeFlow
		if r.Kind == ReqStartFocusPomo {
			m = focus.ModePomodoro
		}
		s.clearStartedBy()
		s.timer.StartFocusIn(m, task)
	case ReqExtend:
		if r.Arg < 1 || r.Arg > 60 {
			return fmt.Errorf("extend by 1 to 60 minutes, not %d", r.Arg)
		}
		s.FocusExtend(int(r.Arg))
	case ReqSetTask:
		s.FocusSetTask(r.Arg)
	case ReqDoneForNow:
		return s.FocusDoneForNow("")
	default:
		return fmt.Errorf("unknown request %q", r.Kind)
	}
	return nil
}

// Task requests the other app may send (docs/shared-database.md in Voxel Study). The
// payload is JSON: a task's fields to add one, its id to tick, untick or delete it, the
// ids in their new order to reorder.
const (
	TaskReqAdd    = "add"
	TaskReqTick   = "tick"
	TaskReqUntick = "untick"
	TaskReqDelete = "delete"
	TaskReqOrder  = "order"
	TaskReqRename = "rename" // payload id, title
	// A task's fields from Voxel Study's editor: id, title, recurrence, due (0 for none),
	// priority and estimate (its activity, notes and history stay as they are).
	TaskReqEdit = "edit"
	// Sub-tasks: tick or untick one (payload id), add one to a task (id, title), delete one (id).
	TaskReqSubtaskTick   = "subtask_tick"
	TaskReqSubtaskUntick = "subtask_untick"
	TaskReqSubtaskAdd    = "subtask_add"
	TaskReqSubtaskDelete = "subtask_delete"
	TaskReqSubtaskRename = "subtask_rename" // payload id, title
)

// TaskPayload is a task request's payload.
type TaskPayload struct {
	ID         int64   `json:"id,omitempty"`
	IDs        []int64 `json:"ids,omitempty"`
	Title      string  `json:"title,omitempty"`
	Recurrence string  `json:"recurrence,omitempty"`
	Due        int64   `json:"due,omitempty"` // unix seconds; 0 for none
	Priority   int     `json:"priority,omitempty"`
	Estimate   int     `json:"estimate,omitempty"`
	Activity   string  `json:"activity,omitempty"`
}

// runTaskRequests carries out the task requests waiting, oldest first, each
// as if it were done in No-Game, and records each one's result. A request is
// claimed first: the sender may take back one No-Game is slow to answer, and
// then makes the change itself, so only one of the two ever does.
func (s *Service) runTaskRequests(now time.Time) {
	reqs, err := s.st.OpenTaskRequests()
	if err != nil {
		s.log.Warn("task requests", "err", err)
		return
	}
	for _, r := range reqs {
		mine, err := s.st.ClaimTaskRequest(r.ID, now)
		if err != nil || !mine {
			continue
		}
		result, id := "ok", int64(0)
		if age := now.Sub(r.SentAt); age > requestMaxAge || age < -requestMaxAge {
			result = "too old: No-Game wasn't running when it was sent"
		} else if isBlockRequest(r.Kind) {
			if id, err = s.carryOutBlock(r); err != nil {
				result = err.Error()
			}
			s.lastBlockPub = time.Time{} // published again at once
		} else if id, err = s.carryOutTask(r); err != nil {
			result = err.Error()
		}
		s.log.Info("task request", "kind", r.Kind, "by", r.SentBy, "result", result)
		if err := s.st.FinishTaskRequest(r.ID, result, id, now); err != nil {
			s.log.Warn("task request", "err", err)
		}
	}
}

// carryOutTask does one task request with No-Game's own task code, and
// returns the id of a task it added.
func (s *Service) carryOutTask(r store.TaskRequest) (int64, error) {
	var p TaskPayload
	if err := json.Unmarshal([]byte(r.Payload), &p); err != nil {
		return 0, fmt.Errorf("a request No-Game can't read")
	}
	switch r.Kind {
	case TaskReqAdd:
		t := model.Task{Title: p.Title, Recurrence: p.Recurrence, Priority: min(max(p.Priority, 0), 3), EstimatePomos: min(max(p.Estimate, 0), 99)}
		if p.Due > 0 {
			t.DueAt = time.Unix(p.Due, 0)
		}
		t, err := s.SaveTask(t)
		if err != nil {
			return 0, err
		}
		if p.Activity != "" {
			if err := s.st.SetTaskActivity(t.ID, p.Activity); err != nil {
				return t.ID, err
			}
		}
		return t.ID, nil
	case TaskReqTick:
		return p.ID, s.CompleteTask(p.ID)
	case TaskReqUntick:
		return p.ID, s.ReopenTask(p.ID)
	case TaskReqDelete:
		return p.ID, s.DeleteTask(p.ID)
	case TaskReqOrder:
		return 0, s.ReorderTasks(p.IDs)
	case TaskReqSubtaskTick, TaskReqSubtaskUntick:
		// As ticked in No-Game: the history, and the task ticked off with its last sub-task (Settings).
		return p.ID, s.SetSubtaskDone(p.ID, r.Kind == TaskReqSubtaskTick)
	case TaskReqSubtaskAdd:
		st, err := s.AddSubtask(p.ID, p.Title)
		return st.ID, err
	case TaskReqSubtaskDelete:
		return p.ID, s.DeleteSubtask(p.ID)
	case TaskReqRename:
		return p.ID, s.RenameTask(p.ID, p.Title)
	case TaskReqEdit:
		t, err := s.st.Task(p.ID)
		if err != nil {
			return p.ID, err
		}
		t.Title, t.Recurrence = p.Title, p.Recurrence
		t.Priority, t.EstimatePomos = min(max(p.Priority, 0), 3), min(max(p.Estimate, 0), 99)
		t.DueAt = time.Time{}
		if p.Due > 0 {
			t.DueAt = time.Unix(p.Due, 0)
		}
		_, err = s.SaveTask(t)
		return p.ID, err
	case TaskReqSubtaskRename:
		return p.ID, s.RenameSubtask(p.ID, p.Title)
	}
	return 0, fmt.Errorf("unknown request %q", r.Kind)
}

// ReorderTasks puts the given tasks first, in this order (the other app's list).
func (s *Service) ReorderTasks(ids []int64) error {
	if err := s.st.SetTaskOrder(ids); err != nil {
		return err
	}
	s.emit(Event{Kind: EvTasks})
	return nil
}
