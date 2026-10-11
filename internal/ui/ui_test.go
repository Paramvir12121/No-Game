package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// newTestUI builds the whole UI on Fyne's software test driver.
func newTestUI(t *testing.T) *UI {
	t.Helper()
	a := test.NewTempApp(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc, err := app.New(app.Options{Store: st, Controller: platform.NewFake()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QuickAdd("Read chapter 4 #french !2 ~3 today 9pm"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveSchedule(model.Schedule{Title: "Study", DaysMask: model.AllDays, StartMin: 22 * 60, EndMin: 2 * 60,
		BlockListID: svc.Settings().FocusBlockListID, Enabled: true, Color: "#2a78d6"}, ""); err != nil {
		t.Fatal(err)
	}
	return New(a, svc, assets.Icon, "test", nil)
}

func TestAllPagesBuildAndFitTheWindow(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	names := []string{"dashboard", "focus", "tasks", "schedule", "lists", "stats", "settings"}
	for i, p := range u.pages {
		u.showPage(i)
		p.refresh()
		if tk, ok := p.(ticker); ok {
			tk.tick(time.Now())
		}
		min := p.content().MinSize()
		t.Logf("%-10s min %v", names[i], min)
		if min.Width > 1000 {
			t.Errorf("%s page is %v wide; it must fit a 1100px window", names[i], min.Width)
		}
	}
	u.w.Resize(fyne.NewSize(1100, 760))
	if got := u.w.Canvas().Size().Width; got > 1100 {
		t.Errorf("window grew to %v", got)
	}
}

func TestFocusFlowFromUI(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	test.Tap(u.focus.startBtn)
	if !u.svc.Focus().Running() {
		t.Fatal("start button should start the timer")
	}
	u.focus.tick(time.Now())
	if u.focus.startBtn.Text != "Pause" {
		t.Fatalf("button text %q", u.focus.startBtn.Text)
	}
	test.Tap(u.focus.startBtn)
	if !u.svc.Focus().Paused {
		t.Fatal("second tap should pause")
	}
}

func TestNiceScale(t *testing.T) {
	cases := []struct {
		max       float64
		steps     []float64
		top, step float64
	}{
		{200, minuteSteps, 240, 60}, // 3h20 of focus → grid every hour
		{50, minuteSteps, 60, 15},
		{7, nil, 8, 2},
		{0, nil, 1, 0.25},
	}
	for _, c := range cases {
		top, step := niceScale(c.max, c.steps)
		if top != c.top || step != c.step {
			t.Errorf("niceScale(%v) = %v,%v want %v,%v", c.max, top, step, c.top, c.step)
		}
	}
}

func TestDashboardTypedTasksAndChecklist(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	d := u.dash
	d.refresh()

	// Write what you're working on, then start: the task is created and linked.
	test.Type(d.working, "Speaking tâche 3")
	test.Tap(d.startBtn)
	fs := u.svc.Focus()
	if !fs.Running() || u.svc.TaskTitle(fs.TaskID) != "Speaking tâche 3" {
		t.Fatalf("typed task should start the session: %+v", fs)
	}
	d.tick(time.Now())
	if d.runView.Hidden || !d.idleView.Hidden {
		t.Fatal("running view should replace the steppers")
	}

	// Steppers change the settings.
	u.svc.FocusStop("")
	before := u.svc.Settings().FocusMin
	d.refresh()
	test.Tap(d.steppers[0].up)
	if got := u.svc.Settings().FocusMin; got != before+5 {
		t.Fatalf("session stepper: %d → %d", before, got)
	}

	// Add tasks by writing them; tick one; reset.
	test.Type(d.addEntry, "Anki grammar")
	d.addTask()
	d.refreshChecklist()
	var anki int64
	for _, it := range d.items {
		if it.Title == "Anki grammar" {
			anki = it.ID
		}
	}
	if anki == 0 || d.addEntry.Text != "" {
		t.Fatal("written task should be added and the field cleared")
	}
	u.svc.CompleteTask(anki)
	d.refreshChecklist()
	if !strings.HasPrefix(d.doneLbl.Text, "1/") {
		t.Fatalf("progress label %q", d.doneLbl.Text)
	}
	u.svc.ResetChecks(-1)
	d.refreshChecklist()
	if !strings.HasPrefix(d.doneLbl.Text, "0/") {
		t.Fatalf("after reset %q", d.doneLbl.Text)
	}
}

func TestCycleState(t *testing.T) {
	cases := []struct {
		cycle      int
		phase, nxt model.Phase
		done, cur  int
	}{
		{0, model.PhaseIdle, model.PhaseFocus, 0, 0},
		{0, model.PhaseFocus, "", 0, 0},
		{1, model.PhaseShortBreak, "", 1, 1},
		{1, model.PhaseFocus, "", 2, 2},
		{3, model.PhaseLongBreak, "", 5, 5},
		{3, model.PhaseIdle, model.PhaseLongBreak, 5, 5},
	}
	for _, c := range cases {
		got := cycleState(c.cycle, c.phase, c.nxt, 3)
		if got.doneSteps != c.done || got.currentStep != c.cur {
			t.Errorf("%+v → %+v", c, got)
		}
	}
}

func TestDockTogglesPanelsAndRemembers(t *testing.T) {
	u := newTestUI(t)
	d := u.dash
	panel := func(key string) *dockPanel {
		for _, p := range d.panels {
			if p.key == key {
				return p
			}
		}
		t.Fatalf("no panel %s", key)
		return nil
	}
	if !panel("timer").obj.Visible() || panel("notes").obj.Visible() {
		t.Fatal("defaults: timer shown, notes hidden")
	}
	test.Tap(panel("timer").btn)
	test.Tap(panel("tasks").btn)
	test.Tap(panel("notes").btn)
	if panel("timer").obj.Visible() || !panel("notes").obj.Visible() {
		t.Fatal("dock buttons should toggle panels")
	}
	if d.rightCol.Visible() {
		t.Fatal("with timer and tasks hidden the right column should collapse")
	}
	test.Type(d.notes, "Read ch. 5")

	// A new window over the same data restores the layout and the notes.
	u2 := New(test.NewTempApp(t), u.svc, nil, "test", nil)
	d2 := u2.dash
	for _, p := range d2.panels {
		want := map[string]bool{"tasks": false, "timer": false, "today": true, "notes": true, "clock": true}[p.key]
		if p.obj.Visible() != want || p.btn.selected != want {
			t.Errorf("%s visible=%v want %v", p.key, p.obj.Visible(), want)
		}
	}
	if d2.notes.Text != "Read ch. 5" {
		t.Fatalf("notes not restored: %q", d2.notes.Text)
	}
}
