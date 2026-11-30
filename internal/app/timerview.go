package app

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
)

// The timer as the phone shows it, and the commands it takes: the same
// whether the phone runs its own timer or shows the desktop's (which
// then serves this view, and takes these commands, over sync).

// TimerView is the timer's state. Times are unix milliseconds (0: none);
// durations are milliseconds.
type TimerView struct {
	Phase       string `json:"phase"` // "idle", "focus", "short_break", "long_break"
	Next        string `json:"next"`  // what Start begins when idle
	Mode        string `json:"mode"`  // "pomodoro" or "flow"
	Running     bool   `json:"running"`
	Paused      bool   `json:"paused"`
	Cycle       int    `json:"cycle"`        // focus phases done since the last long break
	LongEvery   int    `json:"long_every"`   // focus phases before a long break
	StartedAt   int64  `json:"started_at"`   // the phase's start
	EndsAt      int64  `json:"ends_at"`      // the phase's end (Pomodoro, and breaks)
	RemainingMs int64  `json:"remaining_ms"` // left of the phase, at Now
	ElapsedMs   int64  `json:"elapsed_ms"`   // of the phase so far, pauses left out (Flow counts up)
	TaskID      int64  `json:"task_id"`
	TaskTitle   string `json:"task_title"`
	// NextMs is the next phase's length, while idle (Flow's focus counts
	// up from 0: 0).
	NextMs int64 `json:"next_ms"`
	// StartedBy names the device that started the session, if not this
	// one ("Pixel 8"); "" for this one.
	StartedBy string `json:"started_by,omitempty"`
	// Now is when the view was made (unix ms): another device works out
	// the time left from it as the seconds pass.
	Now int64 `json:"now"`
	// Remote: the view is another device's timer (the phone showing the
	// desktop's), set by whoever shows it.
	Remote bool `json:"remote,omitempty"`
}

// startedBy is the device that started the running session, when it was
// another one (its name).
type startedBy struct {
	mu   sync.Mutex
	name string
}

// TimerView is the timer's state at now.
func (s *Service) TimerView(now time.Time) TimerView {
	fs := s.Focus()
	st := s.Settings()
	mode := "pomodoro"
	if fs.Mode == focus.ModeFlow {
		mode = "flow"
	}
	t := TimerView{Phase: string(fs.Phase), Next: string(fs.Next), Mode: mode, Running: fs.Running(), Paused: fs.Paused,
		Cycle: fs.Cycle, LongEvery: st.LongBreakEvery, StartedAt: unixMs(fs.StartedAt), EndsAt: unixMs(fs.EndsAt),
		TaskID: fs.TaskID, Now: now.UnixMilli()}
	if t.Phase == "" {
		t.Phase = string(model.PhaseIdle)
	}
	if fs.Active() {
		t.RemainingMs = fs.Remaining(now).Milliseconds()
		t.ElapsedMs = fs.Elapsed(now).Milliseconds()
		s.started.mu.Lock()
		t.StartedBy = s.started.name
		s.started.mu.Unlock()
	} else {
		mins := 0
		switch {
		case fs.Next == model.PhaseShortBreak:
			mins = st.ShortBreakMin
		case fs.Next == model.PhaseLongBreak:
			mins = st.LongBreakMin
		case mode == "pomodoro":
			mins = st.FocusMin
		}
		t.NextMs = int64(mins) * 60_000
	}
	if fs.TaskID != 0 {
		t.TaskTitle = s.TaskTitle(fs.TaskID)
	}
	return t
}

func unixMs(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// The timer's commands (TimerCommand).
const (
	CmdStart     = "start"      // the next phase (arg: the task, 0 for none)
	CmdPause     = "pause"      //
	CmdResume    = "resume"     //
	CmdStop      = "stop"       // may need the unlock (protection)
	CmdSkip      = "skip"       // to the next phase; may need it likewise
	CmdTakeBreak = "take_break" // Flow: the short break earned (arg 1: the long one)
	CmdEndBreak  = "end_break"  // Flow: back to focus, keeping the break left
	CmdSetTask   = "set_task"   // the active task (arg: its id, 0 for none)
	CmdAddMin    = "add_min"    // more time on the phase (arg: minutes)
	CmdSetMode   = "set_mode"   // the timer, while idle (arg 0: Pomodoro, 1: Flow)
)

// ErrUnknownCommand is TimerCommand's error for a name it doesn't know.
var ErrUnknownCommand = errors.New("unknown timer command")

// TimerCommand runs a timer command with its argument, for the device
// named by (another device's name, "" for this one): a session it starts
// is shown as started there. Stopping or skipping goes through the
// protection as here, with no unlock: when one is needed, it's refused
// with the reason (the unlock is given on this device itself).
func (s *Service) TimerCommand(name string, arg int64, by string) error {
	switch name {
	case CmdStart:
		s.FocusStart(arg) // clears who started it…
		s.started.mu.Lock()
		s.started.name = by // …named here
		s.started.mu.Unlock()
	case CmdPause:
		s.FocusPause()
	case CmdResume:
		s.FocusResume()
	case CmdStop:
		return s.FocusStop("", "")
	case CmdSkip:
		return s.FocusSkip("")
	case CmdTakeBreak:
		if !s.FocusTakeBreak(arg == 1) {
			return errors.New("no break can be taken yet")
		}
	case CmdEndBreak:
		s.FocusEndBreak()
	case CmdSetTask:
		s.FocusSetTask(arg)
	case CmdAddMin:
		if arg <= 0 || arg > 60 {
			return errors.New("add 1 to 60 minutes")
		}
		s.FocusExtend(int(arg))
	case CmdSetMode:
		mode := model.TimerPomodoro
		if arg == 1 {
			mode = model.TimerFlow
		}
		return s.SetTimerMode(mode)
	default:
		return fmt.Errorf("%w %q", ErrUnknownCommand, name)
	}
	return nil
}

// StartedBy names the device that started the running session, if it was
// another (the phone); "" if this one did, or nothing runs.
func (s *Service) StartedBy() string {
	if !s.Focus().Active() {
		return ""
	}
	s.started.mu.Lock()
	defer s.started.mu.Unlock()
	return s.started.name
}
