package app

import (
	"testing"
	"time"

	"nogame/internal/model"
)

func TestSubtasks(t *testing.T) {
	e := newEnv(t)
	task, err := e.s.QuickAdd("Essay *daily today 18:00")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.AddSubtask(task.ID, "  "); err == nil {
		t.Fatal("empty step must be rejected")
	}
	a, _ := e.s.AddSubtask(task.ID, "Outline")
	b, _ := e.s.AddSubtask(task.ID, "Draft")
	if err := e.s.SetSubtaskDone(a.ID, true); err != nil {
		t.Fatal(err)
	}
	if c, _ := e.s.SubtaskCounts(); c[task.ID] != [2]int{1, 2} {
		t.Fatalf("counts %v", c[task.ID])
	}
	steps, _ := e.s.Subtasks(task.ID)
	if len(steps) != 2 || steps[0].Title != "Outline" || !steps[0].Done || steps[1].ID != b.ID {
		t.Fatalf("steps %+v", steps)
	}

	// Completing a repeating task copies its steps, unticked, to the next one.
	c, err := e.s.CompleteTaskUndoable(task.ID)
	if err != nil || c.Spawned == 0 {
		t.Fatalf("complete: %+v %v", c, err)
	}
	next, _ := e.s.Subtasks(c.Spawned)
	if len(next) != 2 || next[0].Done || next[1].Done {
		t.Fatalf("next occurrence steps %+v", next)
	}

	// Reset unticks steps; deleting a task deletes its steps.
	e.s.SetSubtaskDone(next[0].ID, true)
	if _, err := e.s.ResetChecks(-1); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.s.Subtasks(c.Spawned); s[0].Done {
		t.Fatal("reset should untick steps")
	}
	e.s.DeleteTask(c.Spawned)
	if s, _ := e.s.Subtasks(c.Spawned); len(s) != 0 {
		t.Fatal("steps should go with their task")
	}
	if err := e.s.DeleteSubtask(b.ID); err != nil {
		t.Fatal(err)
	}
	if s, _ := e.s.Subtasks(task.ID); len(s) != 1 {
		t.Fatalf("after delete %+v", s)
	}
}

func TestUndoComplete(t *testing.T) {
	e := newEnv(t)
	rep, _ := e.s.QuickAdd("Anki *daily today 20:00")
	e.s.FocusSetTask(rep.ID)
	c, err := e.s.CompleteTaskUndoable(rep.ID)
	if err != nil || c.Spawned == 0 || !c.WasCurrent || e.s.Focus().TaskID != 0 {
		t.Fatalf("complete %+v %v (current %d)", c, err, e.s.Focus().TaskID)
	}
	if err := e.s.UndoComplete(c); err != nil {
		t.Fatal(err)
	}
	got, _ := e.s.Task(rep.ID)
	if got.Status != model.TaskTodo || !got.CompletedAt.IsZero() {
		t.Fatalf("task not reopened: %+v", got)
	}
	if _, err := e.s.Task(c.Spawned); err == nil {
		t.Fatal("the next occurrence should be removed")
	}
	if e.s.Focus().TaskID != rep.ID {
		t.Fatal("the task should be current again")
	}
}

func TestMoveTaskTo(t *testing.T) {
	e := newEnv(t)
	var ids []int64
	for _, n := range []string{"A", "B", "C", "D"} {
		task, _ := e.s.QuickAdd(n)
		ids = append(ids, task.ID)
	}
	hidden, _ := e.s.QuickAdd("Hidden")
	order := func() string {
		all, _ := e.s.Tasks()
		s := ""
		for _, t := range all {
			s += t.Title[:1]
		}
		return s
	}
	e.s.MoveTaskTo(ids, ids[0], 2) // A after C
	if got := order(); got != "BCADH" {
		t.Fatalf("order %s", got)
	}
	all, _ := e.s.Tasks()
	var vis []int64
	for _, t := range all {
		if t.ID != hidden.ID {
			vis = append(vis, t.ID)
		}
	}
	e.s.MoveTaskTo(vis, ids[3], 0) // D first
	if got := order(); got != "DBCAH" {
		t.Fatalf("order %s", got)
	}
	vis = append([]int64{ids[3]}, ids[1], ids[2], ids[0]) // D B C A
	e.s.MoveTask(vis, ids[1], 1)                          // B down one, still works
	if got := order(); got != "DCBAH" {
		t.Fatalf("order %s", got)
	}

	// In a filtered view only the visible tasks trade places; the others
	// keep their slots (here C and H stay 2nd and 5th).
	e.s.MoveTaskTo([]int64{ids[3], ids[1], ids[0]}, ids[0], 0) // view D B A: A first
	if got := order(); got != "ACDBH" {
		t.Fatalf("filtered move: order %s, want ACDBH", got)
	}
}

func TestQuickAddInListWithSpaces(t *testing.T) {
	e := newEnv(t)
	list, err := e.s.SaveProject(model.Project{Name: "My List"})
	if err != nil {
		t.Fatal(err)
	}
	task, err := e.s.QuickAddIn("Buy milk tomorrow", list.ID)
	if err != nil || task.ProjectID != list.ID {
		t.Fatalf("task %+v %v, want it in My List", task, err)
	}
	other, _ := e.s.QuickAddIn("Essay #school", list.ID) // #name wins
	if other.ProjectID == list.ID {
		t.Fatal("#name in the text should choose the list")
	}
	projects, _ := e.s.Projects()
	for _, p := range projects {
		if p.Name == "My_List" {
			t.Fatal("no duplicate list may be created")
		}
	}
}

func TestReopenRepeatingTaskRemovesItsNextOccurrence(t *testing.T) {
	e := newEnv(t)
	open := func() []model.Task {
		all, _ := e.s.Tasks()
		var out []model.Task
		for _, x := range all {
			if x.Status == model.TaskTodo {
				out = append(out, x)
			}
		}
		return out
	}
	task, err := e.s.QuickAdd("Water plants today *daily")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.CompleteTask(task.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(open()); n != 1 || open()[0].ID == task.ID {
		t.Fatalf("completing should leave just the next occurrence open, got %d", n)
	}
	// Un-ticking it brings the original back and drops the copy.
	if err := e.s.ReopenTask(task.ID); err != nil {
		t.Fatal(err)
	}
	if o := open(); len(o) != 1 || o[0].ID != task.ID {
		t.Fatalf("after reopening: %+v, want only the original", o)
	}

	// A next occurrence that has been worked on is kept.
	e.s.CompleteTask(task.ID)
	next := open()[0]
	if err := e.s.AddManualEntry(next.ID, e.now.Add(-time.Hour), 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	e.s.ReopenTask(task.ID)
	if n := len(open()); n != 2 {
		t.Fatalf("a worked-on occurrence must be kept, %d open", n)
	}
	// So is one that was changed.
	e2 := newEnv(t)
	task2, _ := e2.s.QuickAdd("Stretch today *daily")
	e2.s.CompleteTask(task2.ID)
	all, _ := e2.s.Tasks()
	for _, x := range all {
		if x.Status == model.TaskTodo {
			x.Title = "Stretch (longer)"
			e2.s.SaveTask(x)
		}
	}
	e2.s.ReopenTask(task2.ID)
	all, _ = e2.s.Tasks()
	if len(all) != 2 {
		t.Fatalf("a renamed occurrence must be kept, %d tasks", len(all))
	}
}

func TestProjectNamesAreUnique(t *testing.T) {
	e := newEnv(t)
	school, err := e.s.SaveProject(model.Project{Name: "School"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SaveProject(model.Project{Name: " school "}); err == nil {
		t.Fatal("a second project called school must be refused")
	}
	work, _ := e.s.SaveProject(model.Project{Name: "Work"})
	work.Name = "SCHOOL"
	if _, err := e.s.SaveProject(work); err == nil {
		t.Fatal("renaming onto another project's name must be refused")
	}
	school.Name, school.Archived = "School", true // saving itself is fine
	if _, err := e.s.SaveProject(school); err != nil {
		t.Fatal(err)
	}
	// Quick add with #school finds the existing project.
	task, _ := e.s.QuickAdd("Essay #school")
	if task.ProjectID != school.ID {
		t.Fatalf("quick add made project %d, want %d", task.ProjectID, school.ID)
	}
}
