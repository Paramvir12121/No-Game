package app

import (
	"fmt"
	"strings"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/stats"
)

// The timer's notifications are written for the person: in the tone they
// chose (Settings: NotifyTone), by their name if they gave one, naming the
// task worked on, in words that vary from one session to the next. A
// focus session that marks something in the day says so: the first one,
// the daily goal reached, the streak kept for another day, or a new best
// streak.

// milestone is what a focus session marks in the day (the most notable
// one, if several).
type milestone int

const (
	noMilestone milestone = iota
	firstToday
	streakKept
	goalReached
	streakRecord
)

// focusNote is what a notification at the end of a focus session says.
type focusNote struct {
	Name, Task string
	FocusMin   int
	BreakMin   int  // the break's length
	Long       bool // the break is the long one
	Started    bool // the break started on its own
	Milestone  milestone
	Streak     int // days, for the streak's milestones
	GoalMin    int // for the goal's
	Variant    int // which wording: any number
}

func who(name string) string {
	if name == "" {
		return ""
	}
	return ", " + name
}

func quoted(task string) string { return "“" + task + "”" }

// minutesText is a length for people: "25 minutes", "1 minute", "1 h 30 min".
func minutesText(m int) string {
	switch {
	case m == 1:
		return "1 minute"
	case m < 60:
		return fmt.Sprintf("%d minutes", m)
	case m%60 == 0:
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

func pick(v int, s ...string) string {
	if v < 0 {
		v = -v
	}
	return s[v%len(s)]
}

// focusDone is the notification at the end of a focus session.
func focusDone(tone string, n focusNote) (title, body string) {
	brk := "break"
	if n.Long {
		brk = "long break"
	}
	var done, next string
	dur, task := minutesText(n.FocusMin), n.Task != ""
	switch tone {
	case model.ToneMinimal:
		title = "Focus session done"
		done = fmt.Sprintf("%d min.", n.FocusMin)
		if task {
			done = fmt.Sprintf("%d min on %s.", n.FocusMin, quoted(n.Task))
		}
		next = fmt.Sprintf("Next: %s.", brk)
		if n.Started {
			next = fmt.Sprintf("%s: %d min.", capital(brk), n.BreakMin)
		}
	case model.ToneEncouraging:
		title = pick(n.Variant, "Nice work"+who(n.Name)+"!", "Session done!", "Great focus"+who(n.Name)+"!")
		on := ""
		if task {
			on = " on " + quoted(n.Task)
		}
		done = pick(n.Variant,
			dur+on+", done!",
			"That's "+dur+on+".",
			"That's "+dur+on+" of real focus.")
		next = fmt.Sprintf("Take a %s, you've earned it.", brk)
		if n.Started {
			next = pick(n.Variant,
				fmt.Sprintf("%s of %s earned.", capital(minutesText(n.BreakMin)), brk),
				fmt.Sprintf("Enjoy the %d-minute %s%s.", n.BreakMin, brk, who(n.Name)),
				fmt.Sprintf("Stretch, breathe: %d-minute %s.", n.BreakMin, brk))
		}
	default: // calm
		title = pick(n.Variant, "Focus session done", "Well done"+who(n.Name), "Time to rest"+who(n.Name))
		if task {
			done = pick(n.Variant,
				dur+" on "+quoted(n.Task)+".",
				quoted(n.Task)+" had your attention for "+dur+".",
				dur+" closer to finishing "+quoted(n.Task)+".")
		} else {
			done = pick(n.Variant, dur+" of focus.", dur+" of steady focus.", dur+" in.")
		}
		next = fmt.Sprintf("A %s is next, when you're ready.", brk)
		if n.Started {
			next = pick(n.Variant,
				fmt.Sprintf("Take your %d-minute %s.", n.BreakMin, brk),
				fmt.Sprintf("Rest for %d minutes.", n.BreakMin),
				fmt.Sprintf("Step away for %d minutes.", n.BreakMin))
		}
	}
	mt, mb := milestoneText(tone, n)
	if mt != "" {
		title = mt
	}
	return title, strings.Join(nonEmpty(mb, done, next), " ")
}

// milestoneText is the title and first sentence of a focus session that
// marks something ("" for none).
func milestoneText(tone string, n focusNote) (title, line string) {
	name := who(n.Name)
	switch n.Milestone {
	case firstToday:
		switch tone {
		case model.ToneMinimal:
			return "First session today", ""
		case model.ToneEncouraging:
			return "First one done" + name + "!", "The day is off to a start."
		}
		return "First session of the day" + name, ""
	case goalReached:
		goal := minutesText(n.GoalMin)
		switch tone {
		case model.ToneMinimal:
			return "Daily goal reached", goal + " today."
		case model.ToneEncouraging:
			return "Goal reached" + name + "!", goal + " of focus today, just as you planned."
		}
		return "Daily goal reached" + name, goal + " of focus today."
	case streakKept:
		switch tone {
		case model.ToneMinimal:
			return fmt.Sprintf("Streak: %d days", n.Streak), ""
		case model.ToneEncouraging:
			return fmt.Sprintf("%d days in a row%s!", n.Streak, name), "Keep it going tomorrow."
		}
		return fmt.Sprintf("%d days in a row%s", n.Streak, name), "Today counts toward your streak."
	case streakRecord:
		switch tone {
		case model.ToneMinimal:
			return fmt.Sprintf("Streak record: %d days", n.Streak), ""
		case model.ToneEncouraging:
			return fmt.Sprintf("New record%s: %d days in a row!", name, n.Streak), "Your longest streak yet."
		}
		return fmt.Sprintf("A new best: %d days in a row", n.Streak), "Your longest streak so far."
	}
	return "", ""
}

// breakOverTitle is the title of the notification at the end of a break.
func breakOverTitle(tone, name string, v int) string {
	switch tone {
	case model.ToneMinimal:
		return "Break over"
	case model.ToneEncouraging:
		return pick(v, "Break's over"+who(name)+"!", "Ready to go"+who(name)+"?", "Back to it"+who(name)+"!")
	}
	return pick(v, "Break over", "Back to it"+who(name)+"?", "Ready when you are"+who(name))
}

// nextTaskLine names the task the next session works on.
func nextTaskLine(tone, task string) string {
	if task == "" {
		return ""
	}
	if tone == model.ToneEncouraging {
		return "Next up: " + quoted(task) + "!"
	}
	return "Next: " + quoted(task) + "."
}

// NotifyExample is what a focus session's notification looks like in tone
// for name, for Settings.
func NotifyExample(tone, name string) (title, body string) {
	return focusDone(tone, focusNote{Name: strings.TrimSpace(name), Task: "Essay draft", FocusMin: 25, BreakMin: 5, Started: true, Variant: 1})
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ---------------------------------------------------------------- the day

// dayMarks is what the notifications have marked today, so each milestone
// is marked once (kept as a preference).
type dayMarks struct {
	Day        string `json:"day"`
	First      bool   `json:"first"`
	Goal       bool   `json:"goal"`
	Streak     bool   `json:"streak"`
	BestStreak int    `json:"best_streak"` // the longest streak marked, on any day
}

const dayMarksKey = "notify.marks"

// focusMilestone finds what the focus session just ended marks in the
// day, and remembers it is marked. It is called once the session is
// recorded.
func (s *Service) focusMilestone() (milestone, Today) {
	t, err := s.Today()
	if err != nil {
		s.log.Error("today", "err", err)
		return noMilestone, t
	}
	var m dayMarks
	s.LoadPref(dayMarksKey, &m)
	day := stats.StartOfDay(s.now()).Format(time.DateOnly)
	if m.Day != day {
		m = dayMarks{Day: day, BestStreak: m.BestStreak}
	}
	if m.BestStreak == 0 { // the first time: the streaks so far count as marked
		m.BestStreak = t.LongestStreak
	}
	found := noMilestone
	if !m.First && t.FocusSec > 0 {
		m.First, found = true, firstToday
	}
	st := s.Settings()
	if !m.Streak && t.FocusSec >= st.StreakMinMin*60 && t.Streak >= 2 {
		m.Streak, found = true, streakKept
		if t.Streak > m.BestStreak && t.Streak >= 3 {
			found = streakRecord
		}
	}
	if !m.Goal && t.GoalSec > 0 && t.FocusSec >= t.GoalSec {
		m.Goal = true
		if found != streakRecord {
			found = goalReached
		}
	}
	m.BestStreak = max(m.BestStreak, t.Streak)
	if err := s.SavePref(dayMarksKey, m); err != nil {
		s.log.Error("notify marks", "err", err)
	}
	return found, t
}

// notifyFocusDone tells that the focus session ended, the timer now at st
// (the break, if it started on its own).
func (s *Service) notifyFocusDone(st focus.State, started bool) {
	set := s.Settings()
	n := focusNote{Name: set.UserName, Started: started, Variant: int(st.SessionID)}
	if started {
		n.BreakMin = int(st.EndsAt.Sub(st.StartedAt).Round(time.Minute) / time.Minute)
		n.Long = st.Phase == model.PhaseLongBreak
	} else {
		n.Long = st.Next == model.PhaseLongBreak
	}
	if fs, ok := s.lastFocus(); ok {
		n.FocusMin = max(int((time.Duration(fs.ActualSec)*time.Second).Round(time.Minute)/time.Minute), 1)
		if fs.TaskID != 0 {
			if t, err := s.Task(fs.TaskID); err == nil {
				n.Task = t.Title
			}
		}
	} else {
		n.FocusMin = set.FocusMin
	}
	m, t := s.focusMilestone()
	n.Milestone, n.Streak, n.GoalMin = m, t.Streak, t.GoalSec/60
	title, body := focusDone(set.NotifyTone, n)
	s.notifier.Notify(title, body)
}

// notifyBreakOver tells that the break ended, the timer now at st.
func (s *Service) notifyBreakOver(st focus.State) {
	set := s.Settings()
	body := s.breakOverText(st)
	task := ""
	if id := st.TaskID; id != 0 {
		if t, err := s.Task(id); err == nil {
			task = t.Title
		}
	} else if id := s.TopTask(); id != 0 && set.FocusTakesTopTask {
		if t, err := s.Task(id); err == nil {
			task = t.Title
		}
	}
	if line := nextTaskLine(set.NotifyTone, task); line != "" {
		body += "\n" + line
	}
	s.notifier.Notify(breakOverTitle(set.NotifyTone, set.UserName, int(st.SessionID)), body)
}

// lastFocus is the focus session that ended last today.
func (s *Service) lastFocus() (model.FocusSession, bool) {
	now := s.now()
	ss, err := s.st.FocusSessionsBetween(stats.StartOfDay(now), now.Add(time.Minute))
	var last model.FocusSession
	found := false
	for _, f := range ss {
		if f.Kind == model.PhaseFocus && !f.EndedAt.IsZero() && (!found || f.EndedAt.After(last.EndedAt)) {
			last, found = f, true
		}
	}
	if err != nil {
		s.log.Error("focus sessions", "err", err)
	}
	return last, found
}
