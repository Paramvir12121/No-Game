package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// rowOf is the dashboard row of the task titled title.
func rowOf(t *testing.T, d *dashPage, title string) fyne.CanvasObject {
	t.Helper()
	for i, it := range d.items {
		if it.Task.Title == title {
			return d.sort.rows.Objects[i]
		}
	}
	t.Fatalf("no row %q", title)
	return nil
}

// buttonNamed is the row's button named name (for screen readers).
func buttonNamed(t *testing.T, row fyne.CanvasObject, name string) *namedButton {
	t.Helper()
	for _, b := range findAll[*namedButton](row) {
		if b.name == name {
			return b
		}
	}
	t.Fatalf("no button %q", name)
	return nil
}

// On Home, a task's small + opens a field under it: Enter adds a
// sub-task and keeps the field for the next, Enter on an empty field
// closes it. The count opens and closes the sub-tasks, and ticking the
// last one ticks the task off.
func TestHomeSubtasks(t *testing.T) {
	u, d := newChecklistUI(t)

	test.Tap(buttonNamed(t, rowOf(t, d, "Alpha"), "Add a sub-task of Alpha"))
	entries := findAll[*keyEntry](rowOf(t, d, "Alpha"))
	if len(entries) != 1 || u.w.Canvas().Focused() != entries[0] {
		t.Fatalf("the + opens a field with the keyboard: %d", len(entries))
	}
	entries[0].OnSubmitted("Outline")
	entries = findAll[*keyEntry](rowOf(t, d, "Alpha"))
	if len(entries) != 1 {
		t.Fatal("the field stays for the next sub-task")
	}
	entries[0].OnSubmitted("Draft")
	findAll[*keyEntry](rowOf(t, d, "Alpha"))[0].OnSubmitted("")
	row := rowOf(t, d, "Alpha")
	if len(findAll[*keyEntry](row)) != 0 {
		t.Fatal("an empty Enter closes the field")
	}
	count := buttonNamed(t, row, "Hide the sub-tasks of Alpha")
	if count.Text != "0/2" || len(findAll[*strikeText](row)) != 3 {
		t.Fatalf("count %q, %d texts (the title and two sub-tasks)", count.Text, len(findAll[*strikeText](row)))
	}
	test.Tap(count)
	row = rowOf(t, d, "Alpha")
	if len(findAll[*strikeText](row)) != 1 {
		t.Fatal("closed: only the title")
	}
	test.Tap(buttonNamed(t, row, "Show the sub-tasks of Alpha"))

	// Tick both: the task is ticked off (the default setting).
	for i := 0; i < 2; i++ {
		checks := findAll[*widget.Check](rowOf(t, d, "Alpha"))
		checks[1+i].SetChecked(true) // [0] is the task's own
	}
	all, _ := u.svc.Tasks()
	for _, tk := range all {
		if tk.Title == "Alpha" && tk.Status != model.TaskDone {
			t.Fatalf("Alpha is %s after its last sub-task", tk.Status)
		}
	}
	if buttonNamed(t, rowOf(t, d, "Alpha"), "Hide the sub-tasks of Alpha").Text != "2/2" {
		t.Fatal("the count")
	}
}
