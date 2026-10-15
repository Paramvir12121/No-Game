package ui

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // daylight-saving cases below need real time zones

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// deepFind collects the objects of type T anywhere under o, inside
// widgets as well as containers (dialogs keep their content in renderers).
func deepFind[T any](o fyne.CanvasObject) []T {
	var out []T
	var walk func(fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		if v, ok := o.(T); ok {
			out = append(out, v)
		}
		switch x := o.(type) {
		case *fyne.Container:
			for _, k := range x.Objects {
				walk(k)
			}
		case fyne.Widget:
			for _, k := range test.WidgetRenderer(x).Objects() {
				walk(k)
			}
		}
	}
	walk(o)
	return out
}

func TestRelDayCountsCalendarDays(t *testing.T) {
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	at := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 10, 0, 0, 0, loc) }
	cases := []struct {
		t, now time.Time
		want   string
	}{
		// Clocks go forward on 8 March: the 7th to the 9th is 47 hours.
		{at(time.March, 9), at(time.March, 7), "Mon 9 Mar"},
		{at(time.March, 8), at(time.March, 7), "Tomorrow"},
		{at(time.March, 7), at(time.March, 9), "Sat 7 Mar"},
		// Clocks go back on 1 November: the 31st to the 2nd is 49 hours.
		{at(time.November, 2), at(time.October, 31), "Mon 2 Nov"},
		{at(time.November, 1), at(time.October, 31), "Tomorrow"},
		{at(time.October, 31), at(time.November, 1), "Yesterday"},
		{time.Date(2026, 3, 8, 23, 59, 0, 0, loc), time.Date(2026, 3, 8, 0, 1, 0, 0, loc), "Today"},
	}
	for _, c := range cases {
		if got := relDay(c.t, c.now); got != c.want {
			t.Errorf("relDay(%v, %v) = %q, want %q", c.t, c.now, got, c.want)
		}
	}
}

func TestTaskRowsRedrawWhenTheDayOrDueTimePasses(t *testing.T) {
	u := newTestUI(t)
	p := u.tasks
	due := time.Date(2026, 10, 16, 17, 0, 0, 0, time.Local)
	task := model.Task{ID: 1, Title: "Essay", DueAt: due}
	sig := func(now time.Time) string { return p.rowSig(task, now) }
	evening := time.Date(2026, 10, 15, 20, 0, 0, 0, time.Local)
	if sig(evening) == sig(evening.Add(5*time.Hour)) {
		t.Fatal("after midnight the row must be redrawn (Tomorrow → Today)")
	}
	if sig(due.Add(-time.Minute)) == sig(due.Add(time.Minute)) {
		t.Fatal("the row must be redrawn when the task becomes overdue")
	}
	if sig(due.Add(time.Minute)) != sig(due.Add(2*time.Minute)) {
		t.Fatal("nothing changed between these minutes; the row should be reused")
	}
}

func TestTasksPageAddsWhereYouAreLooking(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	p := u.tasks
	u.showPage(pageTasks)
	find := func(title string) model.Task {
		all, _ := u.svc.Tasks()
		for _, x := range all {
			if x.Title == title {
				return x
			}
		}
		t.Fatalf("no task %q", title)
		return model.Task{}
	}
	shown := func(id int64) bool {
		for _, x := range p.shown {
			if x.ID == id {
				return true
			}
		}
		return false
	}
	day := func(d time.Time) string { return d.Format("2006-01-02 15:04") }
	now := u.svc.Now()

	// Today view, filtered to a project: the task goes into the project
	// and is due today, so it stays in view.
	p.project.SetSelected("french")
	p.view.SetSelected(viewToday)
	p.addTask("Buy dictionary")
	got := find("Buy dictionary")
	if got.ProjectID != p.projIDs["french"] {
		t.Fatalf("project %d, want french (%d)", got.ProjectID, p.projIDs["french"])
	}
	want := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 0, 0, time.Local)
	if !got.DueAt.Equal(want) {
		t.Fatalf("due %s, want today %s", day(got.DueAt), day(want))
	}
	if !shown(got.ID) || p.quick.Text != "" {
		t.Fatal("the new task should be in view and the field cleared")
	}
	// A date in the text wins over the view's default; so does a #project.
	p.addTask("Grammar drill tomorrow #spanish")
	g := find("Grammar drill")
	if g.DueAt.YearDay() == now.YearDay() || g.ProjectID == p.projIDs["french"] {
		t.Fatalf("text date/project should win: %s, project %d", day(g.DueAt), g.ProjectID)
	}

	// Upcoming: due tomorrow.
	p.project.SetSelected(allProjects)
	p.view.SetSelected(viewUpcoming)
	p.addTask("Plan week")
	if d := find("Plan week").DueAt; d.YearDay() != now.AddDate(0, 0, 1).YearDay() {
		t.Fatalf("Upcoming should default to tomorrow, got %s", day(d))
	}
	// All open: no date.
	p.view.SetSelected(viewOpen)
	p.addTask("Someday idea")
	if d := find("Someday idea").DueAt; !d.IsZero() {
		t.Fatalf("All open adds without a date, got %s", day(d))
	}
	// Completed: switches to All open so the task can be seen.
	p.view.SetSelected(viewDone)
	p.addTask("Another idea")
	if p.view.Selected != viewOpen || !shown(find("Another idea").ID) {
		t.Fatal("adding from Completed should show All open")
	}
	if !strings.HasSuffix(p.empty.Text, " tasks") {
		t.Fatalf("count %q", p.empty.Text)
	}
	p.project.SetSelected("spanish")
	if p.empty.Text != "1 task" {
		t.Fatalf("one task: %q", p.empty.Text)
	}
}

func TestEditDialogEveryNDays(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	p := u.tasks
	u.showPage(pageTasks)
	task, err := u.svc.QuickAdd("Water plants *every3")
	if err != nil {
		t.Fatal(err)
	}
	var top fyne.CanvasObject
	// shown: the day count's row (the field with "every … days") is visible.
	shown := func(e *widget.Entry) bool {
		for _, c := range deepFind[*fyne.Container](top) {
			for _, o := range c.Objects {
				if o == fyne.CanvasObject(e) {
					return c.Visible()
				}
			}
		}
		return false
	}
	open := func() (*widget.Select, *widget.Entry, *widget.Button) {
		p.editDialog(task)
		top = u.w.Canvas().Overlays().Top()
		var repeat *widget.Select
		for _, s := range deepFind[*widget.Select](top) {
			if len(s.Options) == len(repeatOptions) && s.Options[0] == repeatOptions[0] {
				repeat = s
			}
		}
		var every *widget.Entry
		for _, e := range deepFind[*widget.Entry](top) {
			if e.PlaceHolder == "2" {
				every = e
			}
		}
		var save *widget.Button
		for _, b := range deepFind[*widget.Button](top) {
			if b.Text == "Save" {
				save = b
			}
		}
		if repeat == nil || every == nil || save == nil {
			t.Fatal("dialog parts not found")
		}
		return repeat, every, save
	}
	repeat, every, save := open()
	if every.Text != "3" || !shown(every) {
		t.Fatalf("every %q shown=%v, want 3 shown", every.Text, shown(every))
	}
	repeat.SetSelectedIndex(0) // Never: no day count
	if shown(every) {
		t.Fatal("the day count is only for Every N days")
	}
	repeat.SetSelectedIndex(4)
	every.SetText("")
	repeat.SetSelectedIndex(0)
	repeat.SetSelectedIndex(4)
	if every.Text != "2" || !shown(every) {
		t.Fatalf("an empty day count starts at 2, got %q", every.Text)
	}
	every.SetText("x5d")
	if every.Text != "5" {
		t.Fatalf("only digits are kept, got %q", every.Text)
	}
	test.Tap(save)
	saved, _ := u.svc.Task(task.ID)
	if saved.Recurrence != "every:5" {
		t.Fatalf("recurrence %q", saved.Recurrence)
	}

	// An empty or zero count still saves a valid rule.
	task = saved
	_, every, save = open()
	every.SetText("0")
	test.Tap(save)
	if saved, _ = u.svc.Task(task.ID); saved.Recurrence != "every:1" {
		t.Fatalf("zero days: recurrence %q", saved.Recurrence)
	}
}
