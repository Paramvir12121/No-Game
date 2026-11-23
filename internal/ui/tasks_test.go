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
// unwrapped is the Fyne button or tick box one of the app's is (they pass
// the window's keys on, see kbButton); nil if o is none.
func unwrapped(o fyne.CanvasObject) fyne.CanvasObject {
	switch x := o.(type) {
	case *kbButton:
		return &x.Button
	case *namedButton:
		return &x.Button
	case *kbCheck:
		return &x.Check
	}
	return nil
}

func deepFind[T any](o fyne.CanvasObject) []T {
	var out []T
	var walk func(fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		if v, ok := o.(T); ok {
			out = append(out, v)
		} else if v, ok := any(unwrapped(o)).(T); ok && unwrapped(o) != nil {
			out = append(out, v) // the app's buttons and tick boxes are Fyne's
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

func TestTasksPageDailyTodosAndHistory(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	p := u.tasks
	u.showPage(pageTasks)
	shownTitles := func() string {
		var out []string
		for _, x := range p.shown {
			out = append(out, x.Title)
		}
		return strings.Join(out, ",")
	}

	// To-dos is the first view; a task written there is a to-do…
	if p.view.Selected != viewTodos {
		t.Fatalf("view %q", p.view.Selected)
	}
	p.addTask("Essay fri")
	if !strings.Contains(shownTitles(), "Essay") {
		t.Fatalf("to-dos %s", shownTitles())
	}
	// …unless it has a repeat: then it is a daily task, and the view follows.
	p.addTask("Gym *mon *thu")
	if p.view.Selected != viewDaily || shownTitles() != "Gym" {
		t.Fatalf("view %q shows %s", p.view.Selected, shownTitles())
	}
	// In Daily tasks, a task without days is on every day.
	p.addTask("Stretch")
	var stretch model.Task
	for _, x := range p.shown {
		if x.Title == "Stretch" {
			stretch = x
		}
	}
	if stretch.Recurrence != "daily" {
		t.Fatalf("stretch %+v", stretch)
	}
	if !strings.Contains(p.footer.Text, "2 daily tasks") {
		t.Fatalf("footer %q", p.footer.Text)
	}

	// Ticking a daily task records it; History shows it under Today.
	row := -1
	for i, x := range p.shown {
		if x.ID == stretch.ID {
			row = i
		}
	}
	u.toast.after = func(time.Duration, func()) {}
	findAll[*hoverCheck](p.sort.rows.Objects[row])[0].SetChecked(true)
	if !p.doneToday[stretch.ID] {
		t.Fatal("ticked today")
	}
	p.view.SetSelected(viewHistory)
	if p.sort.scroll.Visible() || !p.histView.Visible() {
		t.Fatal("History replaces the list")
	}
	var labels []string
	for _, l := range deepFind[*widget.Label](p.history) {
		labels = append(labels, l.Text)
	}
	got := strings.Join(labels, "|")
	for _, want := range []string{"Today", "1 done · 0 missed", "Stretch", "Daily · done "} {
		if !strings.Contains(got, want) {
			t.Errorf("history %q lacks %q", got, want)
		}
	}

	// Completed to-dos show only when asked.
	p.view.SetSelected(viewTodos)
	var essay model.Task
	for _, x := range p.shown {
		if x.Title == "Essay" {
			essay = x
		}
	}
	u.svc.CompleteTask(essay.ID)
	if strings.Contains(shownTitles(), "Essay") {
		t.Fatal("done to-dos are hidden by default")
	}
	p.showDone.SetChecked(true)
	if !strings.HasSuffix(shownTitles(), "Essay") {
		t.Fatalf("Show completed lists it last: %s", shownTitles())
	}
}

func TestEditDailyTaskDays(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	p := u.tasks
	u.showPage(pageTasks)
	task, err := u.svc.QuickAdd("Gym *mon *thu")
	if err != nil {
		t.Fatal(err)
	}
	open := func() (map[string]*widget.Check, *widget.Button, fyne.CanvasObject) {
		p.editDialog(task)
		top := u.w.Canvas().Overlays().Top()
		days := map[string]*widget.Check{}
		for _, c := range deepFind[*widget.Check](top) {
			days[c.Text] = c
		}
		var save *widget.Button
		for _, b := range deepFind[*widget.Button](top) {
			if b.Text == "Save" {
				save = b
			}
		}
		if len(days) != 7 || save == nil {
			t.Fatalf("dialog has %d day toggles", len(days))
		}
		return days, save, top
	}
	days, save, top := open()
	if !days["Mon"].Checked || !days["Thu"].Checked || days["Tue"].Checked {
		t.Fatal("the task's days are ticked")
	}
	// A daily task has no due date or priority to set.
	for _, l := range deepFind[*widget.Label](top) {
		if l.Text == "Due date" || l.Text == "Priority" {
			t.Fatalf("daily task dialog shows %q", l.Text)
		}
	}
	days["Thu"].SetChecked(false)
	days["Sat"].SetChecked(true)
	test.Tap(save)
	saved, _ := u.svc.Task(task.ID)
	if saved.Recurrence != "weekly:1,6" {
		t.Fatalf("recurrence %q", saved.Recurrence)
	}
	// With no day ticked nothing is saved.
	task = saved
	days, save, _ = open()
	for _, c := range days {
		c.SetChecked(false)
	}
	test.Tap(save)
	if again, _ := u.svc.Task(task.ID); again.Recurrence != "weekly:1,6" {
		t.Fatalf("a daily task needs a day: %q", again.Recurrence)
	}
}

// The edit dialog saves only what it edits, onto the task as it is when
// Save is pressed: a reorder made meanwhile (rows are reused, so the row's
// copy is old) and a reminder already shown are kept.
func TestEditDialogKeepsOrderAndReminder(t *testing.T) {
	u, st := newTestUIStore(t)
	u.Show()
	p := u.tasks
	u.showPage(pageTasks)
	var ids []int64
	for _, s := range []string{"Alpha", "Bravo today 08:00"} {
		task, err := u.svc.QuickAdd(s)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, task.ID)
	}
	alpha, _ := u.svc.Task(ids[0])
	bravo, _ := u.svc.Task(ids[1])
	if err := u.svc.MoveTaskTo(ids, ids[0], 1); err != nil { // Alpha after Bravo
		t.Fatal(err)
	}
	if err := st.MarkReminded(bravo.ID, time.Now()); err != nil { // its reminder was shown
		t.Fatal(err)
	}
	reminded, _ := u.svc.Task(bravo.ID)
	save := func(task model.Task, edit func(fyne.CanvasObject)) {
		t.Helper()
		p.editDialog(task)
		top := u.w.Canvas().Overlays().Top()
		if edit != nil {
			edit(top)
		}
		for _, b := range deepFind[*widget.Button](top) {
			if b.Text == "Save" {
				test.Tap(b)
				return
			}
		}
		t.Fatal("no Save button")
	}
	save(alpha, nil) // the copy from before the move
	save(bravo, func(top fyne.CanvasObject) {
		for _, e := range deepFind[*keyEntry](top) {
			if e.Text == "Bravo" {
				e.SetText("Bravo 2")
			}
		}
	})
	order, _ := u.svc.Tasks()
	var got []string
	for _, x := range order {
		if x.ID == ids[0] || x.ID == ids[1] {
			got = append(got, x.Title)
		}
	}
	if strings.Join(got, ",") != "Bravo 2,Alpha" {
		t.Fatalf("order after saving the dialogs: %v", got)
	}
	after, _ := u.svc.Task(bravo.ID)
	if !after.RemindedAt.Equal(reminded.RemindedAt) {
		t.Fatalf("saving without changing the due date re-armed the reminder: %v, was %v", after.RemindedAt, reminded.RemindedAt)
	}
}

// A mistake in the edit dialog (a due time that isn't a time) keeps it open
// with what was typed and says what is wrong; fixing it saves.
func TestEditDialogKeepsInputOnError(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.showPage(pageTasks)
	task, err := u.svc.QuickAdd("Essay today 08:00")
	if err != nil {
		t.Fatal(err)
	}
	u.tasks.editDialog(task)
	top := u.w.Canvas().Overlays().Top()
	var title, tm *keyEntry
	for _, e := range deepFind[*keyEntry](top) {
		switch e.Text {
		case "Essay":
			title = e
		case "08:00":
			tm = e
		}
	}
	if title == nil || tm == nil {
		t.Fatal("no title or due time field")
	}
	title.SetText("Essay draft")
	tm.SetText("8 o'clock")
	test.Tap(dialogButton(t, u, "Save"))
	if u.w.Canvas().Overlays().Top() == nil || !strings.Contains(dialogError(u), "14:30") || title.Text != "Essay draft" {
		t.Fatalf("a bad time should keep the dialog open: error %q", dialogError(u))
	}
	if got, _ := u.svc.Task(task.ID); got.Title != "Essay" {
		t.Fatalf("nothing is saved yet: %q", got.Title)
	}
	tm.SetText("09:30")
	test.Tap(dialogButton(t, u, "Save"))
	if got, _ := u.svc.Task(task.ID); got.Title != "Essay draft" || got.DueAt.Format("15:04") != "09:30" || u.w.Canvas().Overlays().Top() != nil {
		t.Fatalf("after fixing it: %+v", got)
	}
}
