package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// findAll returns the objects of type T under o, in tree order.
func findAll[T any](o fyne.CanvasObject) []T {
	var out []T
	var walk func(fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		if v, ok := o.(T); ok {
			out = append(out, v)
		}
		if c, ok := o.(*fyne.Container); ok {
			for _, k := range c.Objects {
				walk(k)
			}
		}
	}
	walk(o)
	return out
}

// rowButtons returns a checklist row's [steps, current, delete] buttons.
func rowButtons(t *testing.T, d *dashPage, i int) (steps, current, del *widget.Button) {
	t.Helper()
	b := findAll[*widget.Button](d.rows.Objects[i])
	if len(b) < 3 {
		t.Fatalf("row %d has %d buttons", i, len(b))
	}
	return b[0], b[1], b[2]
}

func titles(d *dashPage) string {
	var s []string
	for _, t := range d.items {
		s = append(s, t.Title)
	}
	return strings.Join(s, ",")
}

func newChecklistUI(t *testing.T) (*UI, *dashPage) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	all, _ := u.svc.Tasks() // start from just these three
	for _, task := range all {
		u.svc.DeleteTask(task.ID)
	}
	for _, txt := range []string{"Alpha", "Bravo", "Charlie"} {
		if _, err := u.svc.QuickAdd(txt); err != nil {
			t.Fatal(err)
		}
	}
	u.dash.refresh()
	return u, u.dash
}

func TestChecklistCurrentTask(t *testing.T) {
	u, d := newChecklistUI(t)
	now := time.Now()
	d.tick(now)
	if d.taskFg.Text != "" || strings.Contains(d.taskFg.Text, "Next") {
		t.Fatalf("clock shows %q with no current task", d.taskFg.Text)
	}
	i := strings.Index(","+titles(d)+",", ",Bravo,")
	idx := strings.Count(titles(d)[:i], ",")
	_, cur, _ := rowButtons(t, d, idx)
	test.Tap(cur)
	id := u.svc.Focus().TaskID
	if u.svc.TaskTitle(id) != "Bravo" {
		t.Fatalf("current task is %q", u.svc.TaskTitle(id))
	}
	d.refresh()
	if _, cur, _ = rowButtons(t, d, idx); cur.Importance != widget.HighImportance {
		t.Fatal("the current task's button should be highlighted")
	}
	// Only one task is current: choosing another replaces it.
	_, other, _ := rowButtons(t, d, (idx+1)%len(d.items))
	test.Tap(other)
	if u.svc.Focus().TaskID == id {
		t.Fatal("choosing another task should replace the current one")
	}
	_, cur, _ = rowButtons(t, d, idx)
	test.Tap(cur) // Bravo again
	d.tick(now)
	if d.taskFg.Text != "Bravo" {
		t.Fatalf("clock line %q, want the current task", d.taskFg.Text)
	}
	// Starting the timer shows what you're working on.
	test.Tap(d.startBtn)
	d.tick(time.Now())
	if !d.workingOn.Visible() || d.workingOn.Text != "Working on: Bravo" {
		t.Fatalf("working on label %q visible=%v", d.workingOn.Text, d.workingOn.Visible())
	}
	if u.svc.Focus().TaskID != id {
		t.Fatal("the session should record time for the current task")
	}
}

func TestChecklistFilters(t *testing.T) {
	u, d := newChecklistUI(t)
	now := time.Now()
	yesterday := now.AddDate(0, 0, -1)
	u.svc.SaveTask(model.Task{Title: "Late", DueAt: yesterday})
	u.svc.SaveTask(model.Task{Title: "Later today", DueAt: time.Date(now.Year(), now.Month(), now.Day(), 23, 58, 0, 0, time.Local)})
	cases := map[string]string{
		filterAll:     "Alpha,Bravo,Charlie,Late,Later today",
		filterToday:   "Later today",
		filterOverdue: "Late",
		filterNoDate:  "Alpha,Bravo,Charlie",
	}
	for f, want := range cases {
		test.Tap(d.filterBtns[f])
		if got := titles(d); got != want {
			t.Errorf("%s: %s, want %s", f, got, want)
		}
		if d.filterBtns[f].Importance != widget.HighImportance {
			t.Errorf("%s chip not highlighted", f)
		}
	}
	test.Tap(d.filterBtns[filterOverdue])
	var saved string
	u.svc.LoadPref("dash.filter", &saved)
	if saved != filterOverdue {
		t.Fatalf("filter not remembered: %q", saved)
	}
}

func TestChecklistUndo(t *testing.T) {
	u, d := newChecklistUI(t)
	var expire func()
	u.toast.after = func(_ time.Duration, f func()) { expire = f }

	// Completing offers Undo; Undo reopens.
	alpha := d.items[0]
	findAll[*widget.Check](d.rows.Objects[0])[0].SetChecked(true)
	if got, _ := u.svc.Task(alpha.ID); got.Status != model.TaskDone || !u.toast.bar.Visible() {
		t.Fatal("ticking completes the task and shows the Undo bar")
	}
	u.toast.doUndo()
	if got, _ := u.svc.Task(alpha.ID); got.Status != model.TaskTodo || u.toast.bar.Visible() {
		t.Fatal("Undo should reopen the task and hide the bar")
	}

	// Deleting hides at once without asking; Undo brings it back.
	_, _, del := rowButtons(t, d, 0)
	test.Tap(del)
	if strings.Contains(titles(d), "Alpha") {
		t.Fatal("deleted task should disappear at once")
	}
	if _, err := u.svc.Task(alpha.ID); err != nil {
		t.Fatal("the delete waits for the Undo offer to end")
	}
	u.toast.doUndo()
	if !strings.HasPrefix(titles(d), "Alpha") {
		t.Fatalf("Undo should bring it back: %s", titles(d))
	}
	// Without Undo the delete happens when the bar goes away.
	_, _, del = rowButtons(t, d, 0)
	test.Tap(del)
	expire()
	if _, err := u.svc.Task(alpha.ID); err == nil {
		t.Fatal("the task should be deleted once Undo is no longer offered")
	}
	// A pending delete is made final on quit.
	bravo := d.items[0]
	_, _, del = rowButtons(t, d, 0)
	test.Tap(del)
	u.toast.flush()
	if _, err := u.svc.Task(bravo.ID); err == nil {
		t.Fatal("quitting makes a pending delete final")
	}
}

func TestChecklistReorderByDragging(t *testing.T) {
	u, d := newChecklistUI(t)
	if titles(d) != "Alpha,Bravo,Charlie" {
		t.Fatalf("start %s", titles(d))
	}
	surface := func(i int) *rowSurface { return findAll[*rowSurface](d.rows.Objects[i])[0] }
	alpha := surface(0)
	if alpha.Cursor() != grabCursor {
		t.Fatal("a task shows an open hand: it can be picked up")
	}
	rowH := d.rows.Objects[0].Size().Height
	// Pick Alpha up by its middle and move it down past Bravo.
	alpha.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(100, rowH/2)}, Dragged: fyne.NewDelta(0, 0)})
	if heldCursor != grabbingCursor || alpha.Cursor() != grabbingCursor || surface(1).Cursor() != grabbingCursor {
		t.Fatal("while held, the pointer is a closed hand everywhere on the list")
	}
	if alpha.bg.StrokeWidth != 2 || !alpha.grip.held {
		t.Fatal("the held task should lift (outline, accent grip)")
	}
	step := rowH + 8 // past the middle of the next row (rows have a small gap)
	alpha.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, step)})
	if d.rows.Objects[1] != alpha.box {
		t.Fatal("the held task moves into place while dragging, the others make room")
	}
	// A refresh during the drag waits for the drop.
	d.refreshChecklist()
	if d.rows.Objects[1] != alpha.box {
		t.Fatal("refreshing must not rebuild the list under a drag")
	}
	alpha.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, step)})
	if d.rows.Objects[2] != alpha.box {
		t.Fatal("…and further down past Charlie")
	}
	alpha.DragEnd()
	if titles(d) != "Bravo,Charlie,Alpha" || heldCursor != nil {
		t.Fatalf("after the drop: %s (cursor %v)", titles(d), heldCursor)
	}
	all, _ := u.svc.Tasks()
	if all[2].Title != "Alpha" {
		t.Fatal("the new order is saved")
	}
	// Dropping where it started changes nothing.
	b := surface(0)
	b.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(100, rowH/2)}})
	b.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, 3)})
	b.DragEnd()
	if titles(d) != "Bravo,Charlie,Alpha" {
		t.Fatalf("small move: %s", titles(d))
	}
	// Sorted by due date or priority there is no own order to change.
	test.Tap(d.sortBtn)
	if len(findAll[*rowGrip](d.rows)) != 0 || surface(0).Cursor() != desktop.DefaultCursor {
		t.Fatal("no grab hand or grip when the list is sorted")
	}
}

func TestChecklistAutoScroll(t *testing.T) {
	u, d := newChecklistUI(t)
	for i := range 20 {
		u.svc.QuickAdd(fmt.Sprintf("Task %02d", i))
	}
	d.refresh()
	sc := d.rowsScroll
	first := findAll[*rowSurface](d.rows.Objects[0])[0]
	first.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(100, 5)}})
	for range 150 { // hold it at the bottom edge of the list
		first.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, sc.Size().Height-d.drag.y+sc.Offset.Y-6)})
	}
	if sc.Offset.Y == 0 {
		t.Fatal("dragging at the bottom edge should scroll the list")
	}
	first.DragEnd()
	if d.items[len(d.items)-1].ID != first.id {
		t.Fatalf("the task should land at the end, got %s", titles(d))
	}
}

func TestChecklistSteps(t *testing.T) {
	u, d := newChecklistUI(t)
	steps, _, _ := rowButtons(t, d, 0)
	test.Tap(steps)
	entries := findAll[*widget.Entry](d.rows.Objects[0])
	if len(entries) != 1 {
		t.Fatal("expanding a task shows the Add a step field")
	}
	entries[0].OnSubmitted("Outline")
	entries = findAll[*widget.Entry](d.rows.Objects[0])
	entries[0].OnSubmitted("Draft")
	if steps, _, _ = rowButtons(t, d, 0); steps.Text != "0/2" {
		t.Fatalf("steps button %q", steps.Text)
	}
	checks := findAll[*widget.Check](d.rows.Objects[0])
	if len(checks) != 3 { // the task + two steps
		t.Fatalf("%d checks", len(checks))
	}
	checks[1].SetChecked(true)
	if steps, _, _ = rowButtons(t, d, 0); steps.Text != "1/2" {
		t.Fatalf("steps button %q after ticking one", steps.Text)
	}
	if u.w.Canvas().Focused() == nil {
		t.Fatal("the Add a step field should keep focus for the next step")
	}
}

func TestQuickAddPreview(t *testing.T) {
	_, d := newChecklistUI(t)
	test.Type(d.addEntry, "Read ch. 4 #french ~2 !3 tomorrow 9am *weekdays")
	got := d.preview.Text
	for _, want := range []string{"Adds “Read ch. 4”", "list french", "due tomorrow 09:00", "2 pomodoros", "high priority", "repeats"} {
		if !strings.Contains(got, want) {
			t.Errorf("preview %q lacks %q", got, want)
		}
	}
	d.addEntry.SetText("Essay ~99")
	if d.preview.Importance != widget.DangerImportance || !strings.Contains(d.preview.Text, "~99") {
		t.Fatalf("bad input should show the problem: %q", d.preview.Text)
	}
	d.addEntry.SetText("")
	if d.preview.Visible() {
		t.Fatal("no preview for an empty field")
	}
}

func TestTasksPageStepsAndUndo(t *testing.T) {
	u, _ := newChecklistUI(t)
	all, _ := u.svc.Tasks()
	alpha := all[0]
	ed := u.tasks.stepsEditor(alpha.ID)
	entry := findAll[*widget.Entry](ed)[0]
	entry.OnSubmitted("Read")
	entry.OnSubmitted("Summarise")
	if steps, _ := u.svc.Subtasks(alpha.ID); len(steps) != 2 {
		t.Fatalf("steps %+v", steps)
	}
	if n := len(findAll[*widget.Check](ed)); n != 2 {
		t.Fatalf("editor shows %d steps", n)
	}
	u.tasks.refresh()
	if u.tasks.steps[alpha.ID] != [2]int{0, 2} {
		t.Fatalf("step counts %v", u.tasks.steps[alpha.ID])
	}
	// Deleting from the Tasks page hides the task there too, with Undo.
	u.toast.after = func(time.Duration, func()) {}
	u.deleteTask(alpha)
	for _, s := range u.tasks.shown {
		if s.ID == alpha.ID {
			t.Fatal("a task waiting to be deleted is hidden on the Tasks page")
		}
	}
	u.toast.doUndo()
	if len(u.tasks.shown) != 3 {
		t.Fatalf("Undo should bring it back, shown %d", len(u.tasks.shown))
	}
}
