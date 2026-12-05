// Package model holds the plain data types shared by the store, the engine
// packages and the UI. It has no dependencies on Windows or on Fyne.
package model

import (
	"strings"
	"time"
)

// Action is what the enforcer does to a blocked process.
type Action string

const (
	ActionTerminate Action = "terminate"
	ActionMinimize  Action = "minimize"
	ActionNotify    Action = "notify"
)

// Actions lists the valid actions, strongest first.
var Actions = []Action{ActionTerminate, ActionMinimize, ActionNotify}

// Strength orders actions so that the strongest one wins when several
// sources block the same app: terminate > minimize > notify.
func (a Action) Strength() int {
	switch a {
	case ActionTerminate:
		return 3
	case ActionMinimize:
		return 2
	case ActionNotify:
		return 1
	}
	return 0
}

// Valid reports whether a is a known action.
func (a Action) Valid() bool { return a.Strength() > 0 }

// RuleKind says how a block rule matches a process (or, for websites, a
// web address).
type RuleKind string

const (
	RuleExeName RuleKind = "exe_name" // exact, case-insensitive image name, e.g. steam.exe
	RuleExePath RuleKind = "exe_path" // exact, case-insensitive full path
	RuleGlob    RuleKind = "glob"     // glob on the image name, or on the path if it contains a separator
	RuleWebsite RuleKind = "website"  // a website and its subdomains, e.g. youtube.com
)

// BlockRule is one entry of a block list.
type BlockRule struct {
	ID     int64
	ListID int64
	Kind   RuleKind
	Value  string
}

// BlockList is a reusable named group of rules ("Games", "Social").
type BlockList struct {
	ID    int64
	Name  string
	Color string
	Rules []BlockRule
}

// Weekday bits for Schedule.DaysMask (bit0 = Sunday … bit6 = Saturday).
const AllDays uint8 = 0x7f

// Schedule is a recurring weekly window. It can block apps, start a focus
// session on a task, or both. EndMin < StartMin means the window runs past
// midnight into the next day; EndMin == StartMin means a full 24 hours.
type Schedule struct {
	ID             int64
	Title          string
	Color          string
	DaysMask       uint8
	StartMin       int    // minutes from local midnight
	EndMin         int    // minutes from local midnight
	ValidFrom      string // YYYY-MM-DD, empty = no limit
	ValidUntil     string // YYYY-MM-DD, empty = no limit
	BlockListID    int64  // 0 = no blocking
	Action         Action
	TaskID         int64 // 0 = none
	AutoStartFocus bool
	Strict         bool
	Enabled        bool
	Priority       int
	Exceptions     []string // YYYY-MM-DD dates on which the schedule is skipped
	// SkippedAt is when "Skip today" was used for a date of Exceptions; a
	// date typed in (not in the map) skips the whole day. The calendar ends
	// that day's block there.
	SkippedAt map[string]time.Time

	// History, for the calendar's past days. A schedule that is deleted or
	// changed isn't lost: its old version ends at EndedAt (then it is no
	// longer enforced or listed, only drawn before then), and the version
	// replacing it is drawn from ShownFrom on. Zero means no limit.
	ShownFrom time.Time
	EndedAt   time.Time
}

// HasDay reports whether the schedule runs on weekday d.
func (s Schedule) HasDay(d time.Weekday) bool { return s.DaysMask&(1<<uint(d)) != 0 }

// SourceKind identifies what caused a block.
type SourceKind string

const (
	SourceSchedule SourceKind = "schedule"
	SourceFocus    SourceKind = "focus"
	SourceManual   SourceKind = "manual"
)

// Override suspends one blocking source until Until.
type Override struct {
	ID        int64
	Source    SourceKind
	SourceID  int64
	CreatedAt time.Time
	Until     time.Time
	Reason    string
}

// PendingChange is a change that weakens blocking, waiting to take effect
// (a cooling-off period): it can be cancelled until then.
type PendingChange struct {
	ID        int64
	Kind      PendingKind
	Target    int64  // the schedule or list; 0 for a setting
	Key       string // the setting's JSON key
	Label     string // what it does, said for people
	Payload   string // JSON: the schedule, the list or the setting's value
	CreatedAt time.Time
	DueAt     time.Time
}

// PendingKind is what a pending change does.
type PendingKind string

const (
	PendingSetting        PendingKind = "setting"
	PendingScheduleSave   PendingKind = "schedule.save"
	PendingScheduleDelete PendingKind = "schedule.delete"
	PendingListSave       PendingKind = "list.save"
	PendingListDelete     PendingKind = "list.delete"
)

// Unlock is a time blocking was loosened, and why.
type Unlock struct {
	ID     int64
	At     time.Time
	Action string
	Label  string
	Reason string
}

// TaskStatus is the lifecycle state of a task.
type TaskStatus string

const (
	TaskTodo     TaskStatus = "todo"
	TaskDoing    TaskStatus = "doing"
	TaskDone     TaskStatus = "done"
	TaskArchived TaskStatus = "archived"
)

// Task is a to-do item. Zero times mean "not set".
type Task struct {
	ID            int64
	Title         string
	Notes         string
	Priority      int // 0 none, 1 low, 2 medium, 3 high
	EstimatePomos int
	DueAt         time.Time
	Status        TaskStatus
	SortOrder     float64
	Recurrence    string
	CreatedAt     time.Time
	CompletedAt   time.Time
	RemindedAt    time.Time
}

// Daily reports whether the task is a daily task: one with a repeat rule,
// ticked off once on each day it is scheduled. Otherwise it is a to-do.
func (t Task) Daily() bool { return t.Recurrence != "" }

// Task log statuses.
const (
	LogDone   = "done"
	LogMissed = "missed" // a daily task not ticked that day, or a to-do not done by its due date
)

// TaskLogEntry records what happened to a task on a day.
type TaskLogEntry struct {
	ID     int64
	TaskID int64 // 0 once the task is deleted
	// SubtaskID: the entry is about one of the task's sub-tasks, counted
	// as a task of its own (0: the task itself, or the sub-task deleted).
	SubtaskID int64
	Title     string // a sub-task's is "Task › Sub-task"
	Daily     bool
	Day       string // YYYY-MM-DD, local time
	Status    string // LogDone or LogMissed
	At        time.Time
}

// Subtask is one step in a task's checklist.
type Subtask struct {
	ID        int64
	TaskID    int64
	Title     string
	Done      bool
	SortOrder float64
}

// Phase is a Pomodoro phase.
type Phase string

const (
	PhaseIdle       Phase = "idle"
	PhaseFocus      Phase = "focus"
	PhaseShortBreak Phase = "short_break"
	PhaseLongBreak  Phase = "long_break"
)

// Label is a human-readable phase name.
func (p Phase) Label() string {
	switch p {
	case PhaseFocus:
		return "Focus"
	case PhaseShortBreak:
		return "Short break"
	case PhaseLongBreak:
		return "Long break"
	}
	return "Idle"
}

// IsBreak reports whether p is a break phase.
func (p Phase) IsBreak() bool { return p == PhaseShortBreak || p == PhaseLongBreak }

// FocusSession is one Pomodoro phase as recorded in the database.
type FocusSession struct {
	ID              int64
	TaskID          int64
	Kind            Phase
	Mode            string // "" for Pomodoro, TimerFlow for Flow
	PlannedSec      int
	StartedAt       time.Time
	EndedAt         time.Time
	ActualSec       int
	PausedSec       int
	Completed       bool
	InterruptReason string
	HeartbeatAt     time.Time
}

// BreakReturn is the wait after a break: from the break's end until focus
// began again (by the user, or on its own), or until the wait ended
// without it (Done for now, or too long: see focus.WaitMax).
type BreakReturn struct {
	ID       int64
	Break    Phase  // the break that ended: PhaseShortBreak or PhaseLongBreak
	Mode     string // "" for Pomodoro, TimerFlow for Flow
	EndedAt  time.Time
	ClosedAt time.Time // when the wait ended: focus began, Done for now, or it lapsed
	Outcome  ReturnOutcome
}

// ReturnOutcome is how a wait after a break ended.
type ReturnOutcome string

const (
	ReturnStarted ReturnOutcome = "started" // focus started by the user
	ReturnAuto    ReturnOutcome = "auto"    // focus started on its own (Settings: AutoStartFocus)
	ReturnDone    ReturnOutcome = "done"    // Done for now: no focus
	ReturnLapsed  ReturnOutcome = "lapsed"  // no focus before the wait ran out
)

// Returned reports whether focus began again after the break.
func (r BreakReturn) Returned() bool { return r.Outcome == ReturnStarted || r.Outcome == ReturnAuto }

// Waited is how long the wait lasted.
func (r BreakReturn) Waited() time.Duration { return max(r.ClosedAt.Sub(r.EndedAt), 0) }

// EntrySource says where a time entry came from.
type EntrySource string

const (
	EntryPomodoro EntrySource = "pomodoro"
	EntryManual   EntrySource = "manual"
	EntrySchedule EntrySource = "schedule"
)

// TimeEntry is a recorded span of work. Seconds is the time actually worked,
// which can be less than End-Start when a Pomodoro was paused.
type TimeEntry struct {
	ID          int64
	TaskID      int64
	Source      EntrySource
	SourceID    int64
	Start       time.Time
	End         time.Time // zero while still running
	Seconds     int
	HeartbeatAt time.Time
}

// BlockEvent is one enforcement action against one process.
type BlockEvent struct {
	ID            int64
	At            time.Time
	Exe           string
	PID           uint32
	ProcCreatedAt time.Time
	Action        Action
	Source        SourceKind
	SourceID      int64
	OK            bool
}

// Category classifies an app for activity stats.
type Category string

const (
	CategoryProductive  Category = "productive"
	CategoryNeutral     Category = "neutral"
	CategoryDistracting Category = "distracting"
)

// App is a known executable with an activity category.
type App struct {
	ID          int64
	DisplayName string
	ExeName     string
	Category    Category
}

// MusicTrack is a song in the music player's library. Its file is a copy
// kept in the data folder's music folder, so it keeps playing when the
// original is moved or deleted.
type MusicTrack struct {
	ID        int64
	Title     string
	Artist    string
	Album     string
	File      string // file name in the music folder
	Hash      string // SHA-256 of the file, to skip one added twice
	Duration  time.Duration
	Gain      float64 // evens out loudness between songs
	Cover     string  // file name of the cover thumbnail in the music folder, "" for none
	Favourite bool
	AddedAt   time.Time
}

// MusicPlaylist is a named list of songs from the library, in its own
// order. A song can be in several playlists; deleting one keeps its songs.
type MusicPlaylist struct {
	ID     int64
	Name   string
	Tracks []int64   // the songs, in the playlist's order
	UsedAt time.Time // made or last played: the most recent come first
}

// Note is a note: a title (may be empty) and plain text. A note in the
// trash has DeletedAt set; it is deleted for good after a while.
type Note struct {
	ID        int64
	Title     string
	Body      string
	Pinned    bool
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt time.Time
}

// Empty reports whether the note has neither a title nor any text.
func (n Note) Empty() bool {
	return strings.TrimSpace(n.Title) == "" && strings.TrimSpace(n.Body) == ""
}

// noteTitleMax is how much of the first line stands in for a missing title.
const noteTitleMax = 60

// Name is what the note is called: its title, or else its first line of
// text, or "Untitled".
func (n Note) Name() string {
	if t := strings.TrimSpace(n.Title); t != "" {
		return t
	}
	for _, line := range strings.Split(n.Body, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if r := []rune(line); len(r) > noteTitleMax {
				return string(r[:noteTitleMax]) + "…"
			}
			return line
		}
	}
	return "Untitled"
}
