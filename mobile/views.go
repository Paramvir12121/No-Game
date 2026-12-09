package mobile

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"nogame/internal/model"
	"nogame/internal/stats"
)

// The Tasks, Calendar and Notes tabs' data (docs/android/DESIGN.md,
// section 4): the desktop's, synced.

// FullTask is one task on the Tasks tab, with its subtasks.
type FullTask struct {
	TaskItem
	Priority int       `json:"priority"` // 0 none, 1 low, 2 medium, 3 high
	Subtasks []Subtask `json:"subtasks"`
}

// Subtask is one step of a task.
type Subtask struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

// AllTasksJSON is every task not done (and those done today), with their
// subtasks, as FullTasks in JSON: today's daily tasks first, then the
// to-dos in the saved order.
func (c *Core) AllTasksJSON() (string, error) {
	items, err := c.svc.Checklist()
	if err != nil {
		return "", err
	}
	now := time.Now()
	out := []FullTask{}
	for _, it := range items {
		t := it.Task
		ft := FullTask{TaskItem: TaskItem{ID: t.ID, Title: t.Title, Done: it.Done, Daily: t.Daily(), DueAt: ms(t.DueAt)},
			Priority: t.Priority, Subtasks: []Subtask{}}
		if !t.DueAt.IsZero() && !it.Done {
			ft.Due, ft.Late = dueText(t.DueAt, now)
		}
		subs, err := c.svc.Subtasks(t.ID)
		if err != nil {
			return "", err
		}
		for _, s := range subs {
			ft.Subtasks = append(ft.Subtasks, Subtask{ID: s.ID, Title: s.Title, Done: s.Done})
		}
		out = append(out, ft)
	}
	return mustJSON(out), nil
}

// SetSubtaskDone ticks a sub-task off or unticks it. With completeTask
// (the phone's setting), ticking a task's last open sub-task ticks the
// task off too, and completed says so.
func (c *Core) SetSubtaskDone(id int64, done, completeTask bool) (completed bool, err error) {
	return c.svc.TickSubtask(id, done, completeTask)
}

// NoteItem is one note in the Notes tab's list.
type NoteItem struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Preview string `json:"preview"` // the start of its text
	Pinned  bool   `json:"pinned"`
	Updated int64  `json:"updated"` // unix ms
}

// Note is one note, to read.
type Note struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Updated int64  `json:"updated"`
}

// NotesJSON is the desktop's notes (read-only here), pinned first, then
// the latest, as NoteItems in JSON.
func (c *Core) NotesJSON() (string, error) {
	ns, err := c.svc.Notes("")
	if err != nil {
		return "", err
	}
	out := []NoteItem{}
	for _, n := range ns {
		out = append(out, NoteItem{ID: n.ID, Title: noteTitle(n), Preview: preview(noteText(n), 120), Pinned: n.Pinned, Updated: ms(n.UpdatedAt)})
	}
	slices.SortStableFunc(out, func(a, b NoteItem) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		return int(b.Updated/1000 - a.Updated/1000)
	})
	return mustJSON(out), nil
}

// NoteJSON is one note, as a Note in JSON.
func (c *Core) NoteJSON(id int64) (string, error) {
	n, err := c.svc.Note(id)
	if err != nil {
		return "", err
	}
	return mustJSON(Note{ID: n.ID, Title: noteTitle(n), Body: noteText(n), Updated: ms(n.UpdatedAt)}), nil
}

// noteTitle is a note's name, as the desktop shows it: its title, else its
// first line ("" when it has no words at all: the phone says Untitled).
func noteTitle(n model.Note) string {
	if strings.TrimSpace(n.Title) == "" && strings.TrimSpace(n.Body) == "" {
		return ""
	}
	return n.Name()
}

// noteText is a note's text under its name: with no title, the text after
// the first line (which is the name).
func noteText(n model.Note) string {
	if strings.TrimSpace(n.Title) != "" {
		return n.Body
	}
	lines := strings.Split(n.Body, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			return strings.TrimLeft(strings.Join(lines[i+1:], "\n"), "\n")
		}
	}
	return ""
}

// preview is the start of a text, on one line, at most n characters.
func preview(text string, n int) string {
	s := strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n])) + "…"
}

// CalSession is a focus session or break on the Calendar tab.
type CalSession struct {
	Start  int64  `json:"start"` // unix ms
	End    int64  `json:"end"`   // unix ms (now, if it runs)
	Kind   string `json:"kind"`  // "focus", "short_break", "long_break"
	Task   string `json:"task"`
	Device string `json:"device"` // the desktop's name; "" for this phone
}

// CalBlock is one of the desktop's blocking schedules on that day.
type CalBlock struct {
	Title    string `json:"title"`
	StartMin int    `json:"start_min"` // minutes from midnight
	EndMin   int    `json:"end_min"`   // past 1440: it ends the next day
}

// CalDue is a to-do due that day.
type CalDue struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	At    int64  `json:"at"` // unix ms
}

// CalDay is one day on the Calendar tab, as CalendarJSON gives it.
type CalDay struct {
	Day      string       `json:"day"`
	Sessions []CalSession `json:"sessions"`
	Blocks   []CalBlock   `json:"blocks"`
	Due      []CalDue     `json:"due"`
}

// CalendarJSON is one day (YYYY-MM-DD) as a CalDay in JSON: the sessions
// on both devices, and the desktop's blocking schedules.
func (c *Core) CalendarJSON(day string) (string, error) {
	d, err := time.ParseInLocation(stats.DayLayout, day, time.Local)
	if err != nil {
		return "", err
	}
	cd, err := c.calendar(d, time.Now())
	if err != nil {
		return "", err
	}
	return mustJSON(cd), nil
}

func (c *Core) calendar(day, now time.Time) (CalDay, error) {
	from := stats.StartOfDay(day)
	to := stats.AddDays(from, 1)
	out := CalDay{Day: from.Format(stats.DayLayout), Sessions: []CalSession{}, Blocks: []CalBlock{}, Due: []CalDue{}}
	self, err := c.st.Self()
	if err != nil {
		return out, err
	}
	rows, err := c.st.DB().Query(`SELECT f.kind, f.started_at, coalesce(f.ended_at, 0), coalesce(t.title, ''),
			coalesce(f.device_id, ''), coalesce(d.name, '')
		FROM focus_sessions f LEFT JOIN tasks t ON t.id = f.task_id LEFT JOIN devices d ON d.id = f.device_id
		WHERE f.started_at < ? AND coalesce(f.ended_at, ?) > ? ORDER BY f.started_at`, to.Unix(), now.Unix(), from.Unix())
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, task, dev, devName string
		var start, end int64
		if err := rows.Scan(&kind, &start, &end, &task, &dev, &devName); err != nil {
			return out, err
		}
		if end == 0 {
			end = now.Unix()
		}
		who := devName
		if dev == "" || dev == self.ID {
			who = "" // this phone (named in the phone's language)
		}
		out.Sessions = append(out.Sessions, CalSession{Start: start * 1000, End: end * 1000, Kind: kind, Task: task, Device: who})
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	scheds, err := c.st.Schedules()
	if err != nil {
		return out, err
	}
	dayStr := out.Day
	for _, s := range scheds {
		if !s.Enabled || !s.HasDay(from.Weekday()) || (s.ValidFrom != "" && dayStr < s.ValidFrom) || (s.ValidUntil != "" && dayStr > s.ValidUntil) {
			continue
		}
		end := s.EndMin
		if end <= s.StartMin {
			end += 24 * 60 // overnight
		}
		out.Blocks = append(out.Blocks, CalBlock{Title: s.Title, StartMin: s.StartMin, EndMin: end})
	}
	slices.SortFunc(out.Blocks, func(a, b CalBlock) int { return a.StartMin - b.StartMin })
	all, err := c.svc.Tasks()
	if err != nil {
		return out, err
	}
	for _, t := range all {
		if t.Status != model.TaskDone && !t.DueAt.IsZero() && !t.DueAt.Before(from) && t.DueAt.Before(to) {
			out.Due = append(out.Due, CalDue{ID: t.ID, Title: t.Title, At: t.DueAt.UnixMilli()})
		}
	}
	slices.SortFunc(out.Due, func(a, b CalDue) int { return int(a.At - b.At) })
	return out, nil
}
