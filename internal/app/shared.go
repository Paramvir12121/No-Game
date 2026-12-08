package app

import (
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

// publishTimerSettings writes the timer's settings to the shared settings.
// They are changed only in No-Game, where its protection applies.
func (s *Service) publishTimerSettings(st model.Settings) {
	if err := s.st.SetSharedSetting("timer", timerSettingsOf(st), store.AppNoGame, s.now()); err != nil {
		s.log.Error("publish timer settings", "err", err)
	}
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
	s.runRequests(now)
	if rev, by, err := s.st.SharedTimerRev(); err == nil && by != "" && by != store.AppNoGame && rev != s.timerRev.Load() {
		var fs focus.State
		if _, _, ok, err := s.st.SharedTimer(&fs); err == nil && ok {
			s.log.Warn("the timer was changed by another app while No-Game ran; taking it up", "by", by, "rev", rev)
			s.timerRev.Store(rev)
			s.timer.Restore(fs, now)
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
