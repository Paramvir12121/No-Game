package mobile

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"nogame/internal/stats"
)

// TaskItem is one task on Home's list, as TasksJSON gives it.
type TaskItem struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Done  bool   `json:"done"`  // ticked off (a daily task: today)
	Daily bool   `json:"daily"` // comes back each day it's set for
	DueAt int64  `json:"due_at"`
	// Due says when it's due in words, as the desktop does: "today",
	// "Tue", "2 days late" ("" without a date).
	Due  string `json:"due"`
	Late bool   `json:"late"`
}

// TasksJSON is Home's task list (the desktop's: today's daily tasks, then
// the to-dos open or ticked off today), as TaskItems in JSON.
func (c *Core) TasksJSON() (string, error) {
	items, err := c.svc.Checklist()
	if err != nil {
		return "", err
	}
	now := time.Now()
	out := []TaskItem{}
	for _, it := range items {
		t := it.Task
		ti := TaskItem{ID: t.ID, Title: t.Title, Done: it.Done, Daily: t.Daily(), DueAt: ms(t.DueAt)}
		if !t.DueAt.IsZero() && !it.Done {
			ti.Due, ti.Late = dueText(t.DueAt, now)
		}
		out = append(out, ti)
	}
	return mustJSON(out), nil
}

// dueText is when a task is due, in words: "today", "tomorrow", its
// weekday within the week, its date after; "1 day late", "3 days late".
func dueText(due, now time.Time) (string, bool) {
	// Whole days between the two dates (rounded: a day with a clock
	// change is 23 or 25 hours).
	days := int(math.Round(stats.StartOfDay(due).Sub(stats.StartOfDay(now)).Hours() / 24))
	switch {
	case days < -1:
		return strconv.Itoa(-days) + " days late", true
	case days == -1:
		return "1 day late", true
	case days == 0:
		return "today", false
	case days == 1:
		return "tomorrow", false
	case days < 7:
		return due.Format("Mon"), false
	}
	return due.Format("Jan 2"), false
}

// AddTask adds a task from what was typed (quick add: "Essay tomorrow").
func (c *Core) AddTask(text string) error {
	_, err := c.svc.QuickAdd(text)
	return err
}

// AddDailyTask adds a daily task from what was typed: every day, unless
// it says otherwise ("Stretch weekdays").
func (c *Core) AddDailyTask(text string) error {
	_, err := c.svc.QuickAddDaily(text)
	return err
}

// SetTaskDone ticks a task off (a daily task for today) or unticks it.
func (c *Core) SetTaskDone(id int64, done bool) error {
	if done {
		return c.svc.CompleteTask(id)
	}
	return c.svc.ReopenTask(id)
}

// MoveTask moves the task id to place to among the tasks shown with it
// (visible: their ids in the order shown, comma-separated: gomobile
// takes no lists), as dragging it does; the tasks not shown keep their
// places.
func (c *Core) MoveTask(visible string, id, to int64) error {
	var ids []int64
	for _, f := range strings.Split(visible, ",") {
		if f = strings.TrimSpace(f); f == "" {
			continue
		}
		n, err := strconv.ParseInt(f, 10, 64)
		if err != nil {
			return fmt.Errorf("a task id %q: %w", f, err)
		}
		ids = append(ids, n)
	}
	return c.svc.MoveTaskTo(ids, id, int(to))
}
