package app

import (
	"database/sql"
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
	// TaskUID is the task as every device knows it (sync's uid): another
	// device numbers its tasks its own way, so it finds the task by this,
	// never by TaskID.
	TaskUID string `json:"task_uid,omitempty"`
	// Flow's breaks, during its focus: whether the short break and the
	// long one can be taken now, how long each would be, and the focus
	// still needed before each can (counted on by the reader's clock).
	CanBreak  bool  `json:"can_break,omitempty"`
	CanLong   bool  `json:"can_long,omitempty"`
	BreakMs   int64 `json:"break_ms,omitempty"`
	LongMs    int64 `json:"long_ms,omitempty"`
	BreakInMs int64 `json:"break_in_ms,omitempty"`
	LongInMs  int64 `json:"long_in_ms,omitempty"`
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
	// Villager is what Voxel Study's villager does while focusing there
	// ("woodcutting", "fishing", …; "" if never said), and VillagerRests
	// that it can't be done this season: the phone's villager does the
	// same (villager.go).
	Villager      string `json:"villager,omitempty"`
	VillagerRests bool   `json:"villager_rests,omitempty"`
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
	if fs.Mode == focus.ModeFlow && fs.Phase == model.PhaseFocus && fs.Active() {
		f := s.FocusFlow()
		t.CanBreak, t.CanLong = f.CanBreak, f.CanLong
		t.BreakMs, t.LongMs = f.Break.Milliseconds(), f.Long.Milliseconds()
		t.BreakInMs, t.LongInMs = f.BreakIn.Milliseconds(), f.LongIn.Milliseconds()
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
		t.TaskUID = s.TaskUID(fs.TaskID)
	}
	v := s.villager()
	t.Villager, t.VillagerRests = v.Activity, v.Rests
	return t
}

// TaskUID is the task id's uid, the same on every device ("" if none).
func (s *Service) TaskUID(id int64) string {
	var uid sql.NullString
	s.st.DB().QueryRow(`SELECT uid FROM tasks WHERE id = ?`, id).Scan(&uid)
	return uid.String
}

// TaskByUID is this device's id of the task with the uid, if it has it.
func (s *Service) TaskByUID(uid string) (int64, bool) {
	if uid == "" {
		return 0, false
	}
	var id int64
	if err := s.st.DB().QueryRow(`SELECT id FROM tasks WHERE uid = ?`, uid).Scan(&id); err != nil {
		return 0, false
	}
	return id, true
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
	// The timer's lengths (arg: the new value), as Home's arrows set
	// them: TimerLengths names each. Loosening the timer (a shorter
	// session, a longer break…) needs its unlock, as there.
	CmdSetFocusMin         = "set_focus_min"
	CmdSetShortBreakMin    = "set_short_break_min"
	CmdSetLongBreakMin     = "set_long_break_min"
	CmdSetLongBreakEvery   = "set_long_break_every"
	CmdSetFlowLongBreakMin = "set_flow_long_break_min"
	CmdSetFlowLongAfterMin = "set_flow_long_after_min"
	CmdSetFlowEarnEverySec = "set_flow_earn_every_sec"
	CmdSetFlowMinFocusMin  = "set_flow_min_focus_min"
)

// ErrUnknownCommand is TimerCommand's error for a name it doesn't know.
var ErrUnknownCommand = errors.New("unknown timer command")

// TimerCommand runs a timer command with its argument, for the device
// named by (another device's name, "" for this one): a session it starts
// is shown as started there. Stopping or skipping goes through the
// protection as here, with no unlock: when one is needed, it's refused
// with the reason (TimerCommandUnlocked carries one).
func (s *Service) TimerCommand(name string, arg int64, by string) error {
	return s.TimerCommandUnlocked(name, arg, by, "")
}

// TimerCommandUnlocked is TimerCommand with an unlock's token (from
// UnlockCommand) for a stop or a skip the protection asks one for.
func (s *Service) TimerCommandUnlocked(name string, arg int64, by, token string) error {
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
		return s.FocusStop("", token)
	case CmdSkip:
		return s.FocusSkip(token)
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
		if l, ok := lengthNamed(name); ok {
			return s.setLength(l, arg)
		}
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

// TimerLength is one of the timer's lengths, as Home's arrows change it:
// its command, its range and step (the desktop's), and the setting.
type TimerLength struct {
	Cmd          string
	Lo, Hi, Step int
	Get          func(model.Settings) int
	Set          func(*model.Settings, int)
}

// TimerLengths are the lengths Home's arrows change, Pomodoro's then
// Flow's, with the desktop's ranges (internal/ui's steppers).
var TimerLengths = []TimerLength{
	{CmdSetFocusMin, 5, 240, 5, func(s model.Settings) int { return s.FocusMin }, func(s *model.Settings, v int) { s.FocusMin = v }},
	{CmdSetShortBreakMin, 1, 60, 1, func(s model.Settings) int { return s.ShortBreakMin }, func(s *model.Settings, v int) { s.ShortBreakMin = v }},
	{CmdSetLongBreakMin, 5, 120, 5, func(s model.Settings) int { return s.LongBreakMin }, func(s *model.Settings, v int) { s.LongBreakMin = v }},
	{CmdSetLongBreakEvery, 1, 12, 1, func(s model.Settings) int { return s.LongBreakEvery }, func(s *model.Settings, v int) { s.LongBreakEvery = v }},
	{CmdSetFlowLongBreakMin, 5, 120, 5, func(s model.Settings) int { return s.FlowLongBreakMin }, func(s *model.Settings, v int) { s.FlowLongBreakMin = v }},
	{CmdSetFlowLongAfterMin, 10, 600, 10, func(s model.Settings) int { return s.FlowLongAfterMin }, func(s *model.Settings, v int) { s.FlowLongAfterMin = v }},
	{CmdSetFlowEarnEverySec, model.FlowEarnMinSec, model.FlowEarnMaxSec, model.FlowEarnStepSec,
		func(s model.Settings) int { return s.FlowEarnEverySec }, func(s *model.Settings, v int) { s.FlowEarnEverySec = v }},
	{CmdSetFlowMinFocusMin, 0, 120, 5, func(s model.Settings) int { return s.FlowMinFocusMin }, func(s *model.Settings, v int) { s.FlowMinFocusMin = v }},
}

// LengthCommand is the length a command sets, if it sets one.
func LengthCommand(cmd string) (TimerLength, bool) { return lengthNamed(cmd) }

func lengthNamed(cmd string) (TimerLength, bool) {
	for _, l := range TimerLengths {
		if l.Cmd == cmd {
			return l, true
		}
	}
	return TimerLength{}, false
}

// ErrLoosenElsewhere: a length that loosens the timer, asked for without
// its unlock (from the phone, which can't give it).
var ErrLoosenElsewhere = errors.New("a shorter session or a longer break needs the timer's unlock: change it on the computer")

// setLength sets one of the timer's lengths. A value loosening the timer
// needs its unlock, which a command can't carry: it's refused, saying so.
func (s *Service) setLength(l TimerLength, arg int64) error {
	if arg < int64(l.Lo) || arg > int64(l.Hi) {
		return fmt.Errorf("%d is out of range: %d to %d", arg, l.Lo, l.Hi)
	}
	st := s.Settings()
	if l.Get(st) == int(arg) {
		return nil
	}
	l.Set(&st, int(arg))
	err := s.SaveSettings(st, "")
	if errors.Is(err, ErrUnlock) {
		return ErrLoosenElsewhere
	}
	return err
}

// UnlockAsk is what stopping or skipping the session needs before it can
// be done, as another device (the phone) shows it: nothing, or the
// timer's (or blocking's) unlock: a countdown, characters to type, the
// password, a reason. Times are left, not clock times: the devices'
// clocks needn't agree.
type UnlockAsk struct {
	Needed   bool   `json:"needed"`
	Text     string `json:"text,omitempty"` // to type exactly (spaces aside)
	Password bool   `json:"password,omitempty"`
	Reason   bool   `json:"reason,omitempty"`
	MinWords int    `json:"min_words,omitempty"`
	WaitMs   int64  `json:"wait_ms,omitempty"`   // the countdown left
	LockedMs int64  `json:"locked_ms,omitempty"` // wrong passwords: no unlocking for this long
	Timer    bool   `json:"timer,omitempty"`     // the timer's restriction (else blocking's)
}

// unlockAction is the protected action a timer command is, if any.
func unlockAction(cmd string) (Action, bool) {
	switch cmd {
	case CmdStop, CmdSkip:
		return ActStopSession, true
	}
	return "", false
}

// AskUnlock says what the command cmd (stop, skip) needs now. again keeps
// the countdown under way (after a mistyped set: a new set, the same
// countdown); otherwise the countdown starts now.
func (s *Service) AskUnlock(cmd string, again bool) UnlockAsk {
	a, ok := unlockAction(cmd)
	if !ok {
		return UnlockAsk{}
	}
	needed := s.inFocus() || s.focusBlocking()
	if cmd == CmdStop {
		needed = needed || s.flowBreakOfBlocking() || s.breakBeforeBlocking()
	}
	if !needed || !s.restrictionFor(a).on() {
		return UnlockAsk{}
	}
	c := s.NewChallenge(a)
	if again {
		c = s.NewSet(a)
	}
	now := s.now()
	ask := UnlockAsk{Needed: true, Text: c.Text, Password: c.Password, Reason: c.Reason, MinWords: c.MinWords, Timer: c.Timer}
	if c.Wait > 0 && c.Ready.After(now) {
		ask.WaitMs = c.Ready.Sub(now).Milliseconds()
	}
	if c.LockedUntil.After(now) {
		ask.LockedMs = c.LockedUntil.Sub(now).Milliseconds()
	}
	return ask
}

// UnlockCommand unlocks the command cmd (stop, skip) with what was typed,
// the password and the reason, as Unlock does; recorded as done from the
// device named by. It returns the token for TimerCommandUnlocked.
func (s *Service) UnlockCommand(cmd, typed, password, reason, by string) (string, error) {
	a, ok := unlockAction(cmd)
	if !ok {
		return "", fmt.Errorf("%w %q", ErrUnknownCommand, cmd)
	}
	label := "Stop the session"
	if cmd == CmdSkip {
		label = "Skip the session"
	}
	if by != "" {
		label += " (from " + by + ")"
	}
	return s.Unlock(a, label, typed, password, reason)
}
