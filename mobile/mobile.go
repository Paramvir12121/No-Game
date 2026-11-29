// Package mobile is No-Game's core as the Android app uses it: the same
// timer, tasks, notes and stats as the desktop (internal/app, in its
// companion mode), behind a small API that gomobile can bind for Kotlin
// (docs/android/DESIGN.md, section 7).
//
//	gomobile bind -target=android -androidapi 29 -o nogame-core.aar ./mobile
//
// The API uses only what gomobile binds: strings, numbers, bools, errors,
// and interfaces of those. Anything richer goes as JSON, which Kotlin
// turns into its own data classes; the shapes are the json-tagged types
// below.
//
// It lives outside internal/ because gomobile's generated code imports it
// from a package of its own.
package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"nogame/internal/app"
	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/stats"
	"nogame/internal/store"
)

// Listener hears that something changed, to show it again. what is
// "timer", "tasks", "notes", "settings" or "time" (focus and time
// entries). It is called on a core goroutine, never the UI thread.
type Listener interface {
	Changed(what string)
}

// Core is an open No-Game core: its database and service.
type Core struct {
	st  *store.Store
	svc *app.Service

	mu       sync.Mutex
	listener Listener
	closed   bool
}

// Open opens (or makes) the core's database in dataDir and starts it.
// deviceName names this phone to the desktop ("Pixel 8").
func Open(dataDir, deviceName string) (*Core, error) {
	st, err := store.Open(filepath.Join(dataDir, "nogame.db"))
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}
	svc, err := app.New(app.Options{
		Store: st,
		// The phone blocks nothing in version 1: the controller is the
		// stand-in, which knows no processes.
		Controller: platform.NewFake(),
		DataDir:    dataDir,
		Logger:     slog.Default(),
		Companion:  true,
		DeviceName: deviceName,
	})
	if err != nil {
		st.Close()
		return nil, err
	}
	c := &Core{st: st, svc: svc}
	svc.Subscribe(c.event)
	svc.Start()
	return c, nil
}

// Close stops the core and closes its database. The timer's state is
// saved, so Open resumes it.
func (c *Core) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	c.svc.Shutdown()
	c.st.Close()
}

// SetListener sets who hears of changes (nil: nobody).
func (c *Core) SetListener(l Listener) {
	c.mu.Lock()
	c.listener = l
	c.mu.Unlock()
}

func (c *Core) event(e app.Event) {
	what := ""
	switch e.Kind {
	case app.EvFocus, app.EvAway:
		what = "timer"
	case app.EvTasks:
		what = "tasks"
	case app.EvNotes:
		what = "notes"
	case app.EvSettings:
		what = "settings"
	case app.EvTime:
		what = "time"
	default:
		return // blocking: not the phone's in version 1
	}
	c.mu.Lock()
	l := c.listener
	c.mu.Unlock()
	if l != nil {
		l.Changed(what)
	}
}

// DeviceID is this install's id, the same on every device it syncs with.
func (c *Core) DeviceID() (string, error) {
	d, err := c.st.Self()
	return d.ID, err
}

// Timer is the timer's state, as TimerJSON gives it. Times are unix
// milliseconds (0: none); durations are milliseconds.
type Timer struct {
	Phase       string `json:"phase"` // "idle", "focus", "short_break", "long_break"
	Next        string `json:"next"`  // what Start begins when idle
	Mode        string `json:"mode"`  // "pomodoro" or "flow"
	Running     bool   `json:"running"`
	Paused      bool   `json:"paused"`
	Cycle       int    `json:"cycle"`        // focus phases done since the last long break
	LongEvery   int    `json:"long_every"`   // focus phases before a long break
	StartedAt   int64  `json:"started_at"`   // the phase's start
	EndsAt      int64  `json:"ends_at"`      // the phase's end (Pomodoro, and breaks)
	RemainingMs int64  `json:"remaining_ms"` // left of the phase, now
	ElapsedMs   int64  `json:"elapsed_ms"`   // of the phase so far, pauses left out (Flow counts up)
	TaskID      int64  `json:"task_id"`
	TaskTitle   string `json:"task_title"`
	// NextMs is the next phase's length, while idle (Flow's focus counts
	// up from 0: 0).
	NextMs int64 `json:"next_ms"`
}

// TimerJSON is the timer's state now, as a Timer in JSON.
func (c *Core) TimerJSON() string {
	return mustJSON(c.timer(time.Now()))
}

func (c *Core) timer(now time.Time) Timer {
	fs := c.svc.Focus()
	st := c.svc.Settings()
	mode := "pomodoro"
	if fs.Mode == focus.ModeFlow {
		mode = "flow"
	}
	t := Timer{Phase: string(fs.Phase), Next: string(fs.Next), Mode: mode, Running: fs.Running(), Paused: fs.Paused,
		Cycle: fs.Cycle, LongEvery: st.LongBreakEvery, StartedAt: ms(fs.StartedAt), EndsAt: ms(fs.EndsAt), TaskID: fs.TaskID}
	if t.Phase == "" {
		t.Phase = string(model.PhaseIdle)
	}
	if fs.Active() {
		t.RemainingMs = fs.Remaining(now).Milliseconds()
		t.ElapsedMs = fs.Elapsed(now).Milliseconds()
	}
	if fs.TaskID != 0 {
		t.TaskTitle = c.svc.TaskTitle(fs.TaskID)
	}
	if !fs.Active() {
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
	return t
}

// The timer's commands (Command).
const (
	CmdStart     = "start"      // the next phase (arg: the task, 0 for none)
	CmdPause     = "pause"      //
	CmdResume    = "resume"     //
	CmdStop      = "stop"       // may be refused by the desktop's protection
	CmdSkip      = "skip"       // to the next phase; may be refused likewise
	CmdTakeBreak = "take_break" // Flow: the short break earned (arg 1: the long one)
	CmdEndBreak  = "end_break"  // Flow: back to focus, keeping the break left
	CmdSetTask   = "set_task"   // the active task (arg: its id, 0 for none)
)

// ErrUnknownCommand is Command's error for a name it doesn't know.
var ErrUnknownCommand = errors.New("unknown timer command")

// Command runs a timer command (CmdStart, ...) with its argument.
// Stopping or skipping needs the desktop's unlock when its protection
// asks for one; the phone has none in version 1, so then they're refused
// with the reason.
func (c *Core) Command(name string, arg int64) error {
	switch name {
	case CmdStart:
		c.svc.FocusStart(arg)
	case CmdPause:
		c.svc.FocusPause()
	case CmdResume:
		c.svc.FocusResume()
	case CmdStop:
		return c.svc.FocusStop("", "")
	case CmdSkip:
		return c.svc.FocusSkip("")
	case CmdTakeBreak:
		if !c.svc.FocusTakeBreak(arg == 1) {
			return errors.New("no break can be taken yet")
		}
	case CmdEndBreak:
		c.svc.FocusEndBreak()
	case CmdSetTask:
		c.svc.FocusSetTask(arg)
	default:
		return fmt.Errorf("%w %q", ErrUnknownCommand, name)
	}
	return nil
}

// Today is today's numbers, as TodayJSON gives them.
type Today struct {
	FocusSec   int `json:"focus_sec"`
	GoalSec    int `json:"goal_sec"`
	Pomodoros  int `json:"pomodoros"`
	Streak     int `json:"streak"`
	TasksDone  int `json:"tasks_done"`
	TasksTotal int `json:"tasks_total"`
	// The phone's screen time today, and its most used app.
	PhoneSec  int    `json:"phone_sec"`
	TopApp    string `json:"top_app"` // its name ("" if none yet)
	TopAppSec int    `json:"top_app_sec"`
	// The paired desktop's screen time today (as last synced).
	DesktopSec int `json:"desktop_sec"`
}

// TodayJSON is today's numbers, as a Today in JSON.
func (c *Core) TodayJSON() (string, error) {
	t, err := c.svc.Today()
	if err != nil {
		return "", err
	}
	done, total, err := c.svc.TasksToday()
	if err != nil {
		return "", err
	}
	u, err := c.usage(time.Now(), 1)
	if err != nil {
		return "", err
	}
	out := Today{FocusSec: t.FocusSec, GoalSec: t.GoalSec, Pomodoros: t.Pomodoros, Streak: t.Streak,
		TasksDone: done, TasksTotal: total, PhoneSec: u.TotalSec}
	if len(u.Apps) > 0 {
		out.TopApp, out.TopAppSec = u.Apps[0].Label, u.Apps[0].Sec
	}
	if d, ok, err := c.desktop(); err == nil && ok {
		c.st.DB().QueryRow(`SELECT coalesce(sum(seconds), 0) FROM device_app_usage WHERE device_id = ? AND day = ?`,
			d.ID, time.Now().Format(stats.DayLayout)).Scan(&out.DesktopSec)
	}
	return mustJSON(out), nil
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // only plain types: it can't fail
	}
	return string(b)
}
