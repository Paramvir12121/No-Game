package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/storage"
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
	svc, err := app.New(app.Options{Store: st, Controller: platform.NewFake(), DataDir: t.TempDir()})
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

func TestDashboardPanelsDragAndRemember(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	item := func(d *dashPage, key string) *boardItem { return d.board.item(key) }
	at := func(d *dashPage, key string) fyne.Position { return item(d, key).obj.Position() }

	// Default: the checklist sits under the timer in the right column and
	// moves up when the timer is hidden.
	W := d.board.size.Width
	timerH := item(d, "timer").obj.Size().Height
	if p := at(d, "tasks"); p.X != W-dashRightW || p.Y != timerH+dashGap {
		t.Fatalf("tasks at %v, want under the timer", p)
	}
	var timer *dockPanel
	for _, dp := range d.panels {
		if dp.key == "timer" {
			timer = dp
		}
	}
	test.Tap(timer.btn)
	if p := at(d, "tasks"); p.Y != 0 {
		t.Fatalf("tasks at %v, want top once the timer is hidden", p)
	}
	test.Tap(timer.btn)

	// Drag "today" by its background into the lower right area.
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	before := at(d, "today")
	test.Drag(u.w.Canvas(), abs(item(d, "today").obj).AddXY(3, 3), 500, 300)
	after := at(d, "today")
	if after.X != before.X+500 || after.Y != before.Y+300 {
		t.Fatalf("today moved %v → %v, want +500,+300", before, after)
	}
	a := item(d, "today").saved
	if a == nil || !a.Right || !a.Bottom {
		t.Fatalf("a panel dropped bottom-right should anchor there, got %+v", a)
	}

	// The other panels are pinned where they were.
	tasksAt := at(d, "tasks")
	test.Drag(u.w.Canvas(), abs(item(d, "timer").obj).AddXY(3, 3), -300, 100)
	if at(d, "tasks") != tasksAt {
		t.Fatalf("moving the timer moved the checklist: %v → %v", tasksAt, at(d, "tasks"))
	}

	// The checklist moves as a whole: its bottom no longer follows the
	// window's bottom edge once it has been dragged.
	tasksSize := item(d, "tasks").obj.Size()
	test.Drag(u.w.Canvas(), abs(item(d, "tasks").obj).AddXY(tasksSize.Width-4, tasksSize.Height-4), -200, -150)
	if p, s := at(d, "tasks"), item(d, "tasks").obj.Size(); p != tasksAt.AddXY(-200, -150) || s != tasksSize {
		t.Fatalf("tasks at %v size %v, want %v size %v", p, s, tasksAt.AddXY(-200, -150), tasksSize)
	}

	// Dragging never pushes a panel off the board.
	test.Drag(u.w.Canvas(), abs(item(d, "clock").obj).AddXY(3, 3), -2000, 2000)
	if p, s := at(d, "clock"), item(d, "clock").obj.Size(); p.X != 0 || p.Y+s.Height != d.board.size.Height {
		t.Fatalf("clock at %v size %v, want clamped to the bottom-left corner", p, s)
	}

	// A wider window keeps the dropped panel the same distance from the
	// right and bottom edges.
	gapR := W - after.X - item(d, "today").obj.Size().Width
	u.w.Resize(fyne.NewSize(1300, 860))
	W2 := d.board.size.Width
	if got := W2 - at(d, "today").X - item(d, "today").obj.Size().Width; got != gapR {
		t.Fatalf("right gap %v after resize, want %v", got, gapR)
	}

	// A new window over the same data restores the positions.
	u2 := New(test.NewTempApp(t), u.svc, nil, "test", nil)
	u2.Show()
	u2.w.Resize(fyne.NewSize(1300, 860))
	if got, want := at(u2.dash, "today"), at(d, "today"); got != want {
		t.Fatalf("restored today at %v, want %v", got, want)
	}

	d.resetLayout()
	if p := at(d, "today"); p != (fyne.Position{}) {
		t.Fatalf("after reset today at %v, want top-left", p)
	}
	saved := map[string]anchor{}
	u.svc.LoadPref("dash.layout", &saved)
	if len(saved) != 0 {
		t.Fatalf("reset should clear saved positions, got %v", saved)
	}
}

func TestDroppedImageBecomesBackground(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	dir := t.TempDir()
	src := filepath.Join(dir, "room.png")
	img := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	for i := range img.Pix { // opaque green
		img.Pix[i] = []uint8{0, 255, 0, 255}[i%4]
	}
	f, _ := os.Create(src)
	png.Encode(f, img)
	f.Close()
	st := u.svc.Settings()
	st.BackgroundDim = 0
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}

	u.background = func(f func()) { f() } // the test driver has no UI thread to hand back to
	u.onDropped(fyne.Position{}, []fyne.URI{storage.NewFileURI(filepath.Join(dir, "notes.txt")), storage.NewFileURI(src)})
	if u.svc.Settings().BackgroundImage == "" {
		t.Fatal("dropping an image should set the background")
	}
	if !u.bg.img.Visible() || u.bg.img.File != u.svc.Settings().BackgroundImage {
		t.Fatal("backdrop should show the new image")
	}
	if u.settings.bgName.Text != "Your image" {
		t.Fatalf("settings still says %q", u.settings.bgName.Text)
	}
	// Empty space between the panels shows the image.
	if r, g, b, _ := u.w.Canvas().Capture().At(600, 400).RGBA(); g>>8 < 200 || r>>8 > 60 || b>>8 > 60 {
		t.Fatalf("background pixel is %d,%d,%d; want the green image", r>>8, g>>8, b>>8)
	}
}

// Regression: the background picker used to crash the app (Resize before
// Show on a Fyne file dialog).
func TestChooseBackgroundOpensDialog(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.chooseBackground()
	if len(u.w.Canvas().Overlays().List()) == 0 {
		t.Fatal("the file dialog should be showing")
	}
}

func TestGripDotsShowOnlyOnHover(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	shown := func(key string) bool { return d.board.item(key).grip.dots[0].Visible() }
	for _, it := range d.board.items {
		if it.grip.dots[0].Visible() {
			t.Fatalf("%s grip visible before any hover", it.key)
		}
	}
	if n := len(d.board.item("today").grip.dots); n != 10 {
		t.Fatalf("grip has %d dots, want 2 rows of 5", n)
	}

	today := d.board.item("today").obj
	test.MoveMouse(u.w.Canvas(), abs(today).AddXY(4, 4))
	if !shown("today") || shown("timer") {
		t.Fatal("hovering a panel shows only its grip")
	}
	// Over a button inside the panel the grip stays.
	test.MoveMouse(u.w.Canvas(), abs(d.focusNowBtn).AddXY(5, 5))
	if !shown("today") {
		t.Fatal("grip should stay while over a button in the panel")
	}
	// Another panel takes over; empty space hides them all.
	test.MoveMouse(u.w.Canvas(), abs(d.board.item("timer").obj).AddXY(4, 4))
	if shown("today") || !shown("timer") {
		t.Fatal("moving to another panel should switch grips")
	}
	test.MoveMouse(u.w.Canvas(), abs(today).AddXY(today.Size().Width+40, today.Size().Height+120))
	if shown("timer") || shown("today") {
		t.Fatal("empty space should hide the grips")
	}
}
