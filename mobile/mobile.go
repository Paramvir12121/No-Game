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
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"nogame/internal/app"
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

	link link // to the desktop's timer (link.go)
	auto autoSync
	name string // this phone's, as the desktop knows it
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
	c := &Core{st: st, svc: svc, name: deviceName}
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
	c.stopAutoSync()
	c.StopLink()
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
	if what != "settings" {
		c.syncSoon(afterChange) // to the desktop (not if a sync brought it)
	}
	c.notify(what)
}

// notify tells the listener what changed.
func (c *Core) notify(what string) {
	c.mu.Lock()
	l := c.listener
	c.mu.Unlock()
	if l != nil {
		l.Changed(what)
	}
}

func (c *Core) log(what string, err error) {
	slog.Info("mobile: "+what, "err", err)
}

// DeviceID is this install's id, the same on every device it syncs with.
func (c *Core) DeviceID() (string, error) {
	d, err := c.st.Self()
	return d.ID, err
}

// TimerJSON is the timer's state now, as an app.TimerView in JSON (see
// internal/app/timerview.go for its fields): the desktop's, while linked
// to it (link.go), else this phone's own.
func (c *Core) TimerJSON() string {
	return mustJSON(c.timer(time.Now()))
}

// The timer's commands (Command): the service's.
const (
	CmdStart     = app.CmdStart     // the next phase (arg: the task, 0 for none)
	CmdPause     = app.CmdPause     //
	CmdResume    = app.CmdResume    //
	CmdStop      = app.CmdStop      // may be refused by the desktop's protection
	CmdSkip      = app.CmdSkip      // to the next phase; may be refused likewise
	CmdTakeBreak = app.CmdTakeBreak // Flow: the short break earned (arg 1: the long one)
	CmdEndBreak  = app.CmdEndBreak  // Flow: back to focus, keeping the break left
	CmdSetTask   = app.CmdSetTask   // the active task (arg: its id, 0 for none)
	CmdAddMin    = app.CmdAddMin    // more time on the phase (arg: minutes)
	CmdSetMode   = app.CmdSetMode   // the timer, while idle (arg 0: Pomodoro, 1: Flow)
)

// Command runs a timer command (CmdStart, ...) with its argument: on the
// desktop's timer while linked to it, else on this phone's. Stopping or
// skipping needs the desktop's unlock when its protection asks for one;
// the phone has none in version 1, so then they're refused with the
// reason.
func (c *Core) Command(name string, arg int64) error {
	if _, isLength := app.LengthCommand(name); isLength {
		return c.setLength(name, arg)
	}
	if c.linked(time.Now()) {
		return c.remoteCommand(name, arg)
	}
	return c.svc.TimerCommand(name, arg, "")
}

// setLength changes one of the timer's lengths. Paired, the desktop's are
// the ones that count (its settings are its own, the phone keeps a copy):
// the change goes to it, linked or not, and is pulled back at once. On
// its own, the phone changes its own.
func (c *Core) setLength(name string, arg int64) error {
	if _, paired, err := c.desktop(); err != nil || !paired {
		if err != nil {
			return err
		}
		return c.svc.TimerCommand(name, arg, "")
	}
	if err := c.remoteCommand(name, arg); err != nil {
		return err
	}
	c.SyncNow() // the new value here at once; a failure leaves it for the next sync
	return nil
}

// Lengths are the timer's lengths as Home shows them (the desktop's,
// as last synced, while paired): Pomodoro's and Flow's, each with the
// range and step its arrows keep to.
type Lengths struct {
	Values map[string]int    `json:"values"` // by command (set_focus_min: 25)
	Ranges map[string][3]int `json:"ranges"` // by command: low, high, step
}

// LengthsJSON is the timer's lengths, as Lengths in JSON.
func (c *Core) LengthsJSON() string {
	st := c.svc.Settings()
	out := Lengths{Values: map[string]int{}, Ranges: map[string][3]int{}}
	for _, l := range app.TimerLengths {
		out.Values[l.Cmd] = l.Get(st)
		out.Ranges[l.Cmd] = [3]int{l.Lo, l.Hi, l.Step}
	}
	return mustJSON(out)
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
	// Pickups: the times the phone was picked up during focus today.
	Pickups int `json:"pickups"`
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
		TasksDone: done, TasksTotal: total, PhoneSec: u.TotalSec, Pickups: c.pickupsToday(time.Now())}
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
