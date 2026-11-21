package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// findAll returns the objects of type T under o, in tree order.
// asButton is o as a button: a button, or the button an icon-only
// (named) one is; nil if it is neither.
func asButton(o fyne.CanvasObject) *widget.Button {
	switch b := o.(type) {
	case *widget.Button:
		return b
	case *kbButton:
		return &b.Button
	case *namedButton:
		return &b.Button
	}
	return nil
}

func findAll[T any](o fyne.CanvasObject) []T {
	var out []T
	var walk func(fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		if v, ok := o.(T); ok {
			out = append(out, v)
		} else if v, ok := any(unwrapped(o)).(T); ok && unwrapped(o) != nil {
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

// rowCurrent returns a Home task row's one button: make it the current task.
func rowCurrent(t *testing.T, d *dashPage, i int) *widget.Button {
	t.Helper()
	b := findAll[*widget.Button](d.sort.rows.Objects[i])
	if len(b) != 1 {
		t.Fatalf("row %d has %d buttons, want just the current-task one", i, len(b))
	}
	return b[0]
}

func titles(d *dashPage) string {
	var s []string
	for _, it := range d.items {
		s = append(s, it.Task.Title)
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
	cur := rowCurrent(t, d, idx)
	test.Tap(cur)
	id := u.svc.Focus().TaskID
	if u.svc.TaskTitle(id) != "Bravo" {
		t.Fatalf("current task is %q", u.svc.TaskTitle(id))
	}
	d.refresh()
	if cur = rowCurrent(t, d, idx); cur.Importance != widget.HighImportance {
		t.Fatal("the current task's button should be highlighted")
	}
	// Only one task is current: choosing another replaces it.
	other := rowCurrent(t, d, (idx+1)%len(d.items))
	test.Tap(other)
	if u.svc.Focus().TaskID == id {
		t.Fatal("choosing another task should replace the current one")
	}
	cur = rowCurrent(t, d, idx)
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

func TestHomeTaskRowsAreSimple(t *testing.T) {
	u, d := newChecklistUI(t)
	now := u.svc.Now()
	day := func(n int) time.Time {
		return time.Date(now.Year(), now.Month(), now.Day()+n, 23, 59, 0, 0, time.Local)
	}
	u.svc.SaveTask(model.Task{Title: "Essay", DueAt: day(3), Priority: 3, EstimatePomos: 4, Notes: "notes"})
	u.svc.SaveTask(model.Task{Title: "Tax form", DueAt: day(0)})
	u.svc.SaveTask(model.Task{Title: "Late bill", DueAt: day(-2)})
	u.svc.SaveTask(model.Task{Title: "Stretch", Recurrence: "daily"})
	other := (now.Weekday() + 1) % 7
	u.svc.SaveTask(model.Task{Title: "Not today", Recurrence: fmt.Sprintf("weekly:%d", other)})
	d.refreshChecklist()
	// Today's daily tasks first, then the to-dos; daily tasks for other
	// days don't show.
	if got := titles(d); got != "Stretch,Alpha,Bravo,Charlie,Essay,Tax form,Late bill" {
		t.Fatalf("order %s", got)
	}
	// A row is the tick box, the title, the days left (to-dos with a due
	// date) and the current-task button; nothing else.
	texts := func(i int) []string {
		var out []string
		for _, x := range findAll[*canvas.Text](d.sort.rows.Objects[i]) {
			if x.Text != "" {
				out = append(out, x.Text)
			}
		}
		return out
	}
	want := map[string]string{"Stretch": "", "Alpha": "", "Essay": "3 days left", "Tax form": "Due today", "Late bill": "2 days late"}
	for i, it := range d.items {
		w, ok := want[it.Task.Title]
		if !ok {
			continue
		}
		got := texts(i)
		if w == "" && len(got) != 0 || w != "" && (len(got) != 1 || got[0] != w) {
			t.Errorf("%s row shows %q besides its title, want %q", it.Task.Title, got, w)
		}
		if n := len(findAll[*strikeText](d.sort.rows.Objects[i])); n != 1 {
			t.Errorf("%s row has %d titles", it.Task.Title, n)
		}
		rowCurrent(t, d, i)
		if n := len(findAll[*widget.Check](d.sort.rows.Objects[i])); n != 1 {
			t.Errorf("%s row has %d tick boxes", it.Task.Title, n)
		}
	}
	// Ticking the daily task marks it done for today.
	findAll[*widget.Check](d.sort.rows.Objects[0])[0].SetChecked(true)
	if !d.items[0].Done || !strings.HasPrefix(d.doneLbl.Text, "1/") {
		t.Fatalf("daily task should be done today: %+v %s", d.items[0], d.doneLbl.Text)
	}
}

func TestChecklistUndo(t *testing.T) {
	u, d := newChecklistUI(t)
	var expire func()
	u.toast.after = func(_ time.Duration, f func()) { expire = f }

	// Ticking off offers no Undo (TestTickingOffOffersNoUndo). Deleting
	// (from the Tasks page) hides at once without asking; Undo brings it
	// back.
	alpha := d.items[0].Task
	u.deleteTask(alpha, d.toastSpot)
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
	u.deleteTask(alpha, d.toastSpot)
	expire()
	if _, err := u.svc.Task(alpha.ID); err == nil {
		t.Fatal("the task should be deleted once Undo is no longer offered")
	}
	// A pending delete is made final on quit.
	bravo := d.items[0].Task
	u.deleteTask(bravo, d.toastSpot)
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
	surface := func(i int) *sortSurface { return findAll[*sortSurface](d.sort.rows.Objects[i])[0] }
	alpha := surface(0)
	if alpha.Cursor() != grabCursor {
		t.Fatal("a task shows an open hand: it can be picked up")
	}
	rowH := d.sort.rows.Objects[0].Size().Height
	// Pick Alpha up by its middle and move it down past Bravo.
	alpha.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(100, rowH/2)}, Dragged: fyne.NewDelta(0, 0)})
	if heldCursor != grabbingCursor || alpha.Cursor() != grabbingCursor || surface(1).Cursor() != grabbingCursor {
		t.Fatal("while held, the pointer is a closed hand everywhere on the list")
	}
	bg := alpha.box.(*fyne.Container).Objects[0].(*canvas.Rectangle)
	if bg.StrokeWidth != 2 || !findAll[*rowGrip](alpha.box)[0].held {
		t.Fatal("the held task should lift (outline, accent grip)")
	}
	step := rowH + 8 // past the middle of the next row (rows have a small gap)
	alpha.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, step)})
	if d.sort.rows.Objects[1] != alpha.box {
		t.Fatal("the held task moves into place while dragging, the others make room")
	}
	// A refresh during the drag waits for the drop.
	d.refreshChecklist()
	if d.sort.rows.Objects[1] != alpha.box {
		t.Fatal("refreshing must not rebuild the list under a drag")
	}
	alpha.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, step)})
	if d.sort.rows.Objects[2] != alpha.box {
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
}

func TestChecklistAutoScroll(t *testing.T) {
	u, d := newChecklistUI(t)
	for i := range 20 {
		u.svc.QuickAdd(fmt.Sprintf("Task %02d", i))
	}
	d.refresh()
	sc := d.sort.scroll
	first := findAll[*sortSurface](d.sort.rows.Objects[0])[0]
	first.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(100, 5)}})
	for range 150 { // hold it at the bottom edge of the list
		first.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, sc.Size().Height-d.sort.drag.y+sc.Offset.Y-6)})
	}
	if sc.Offset.Y == 0 {
		t.Fatal("dragging at the bottom edge should scroll the list")
	}
	first.DragEnd()
	if d.items[len(d.items)-1].Task.ID != first.key {
		t.Fatalf("the task should land at the end, got %s", titles(d))
	}
}

func TestQuickAddPreview(t *testing.T) {
	u, _ := newChecklistUI(t)
	preview := func(text string) string {
		parsed, err := u.svc.QuickAddPreview(text)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		return previewText(parsed, u.svc.Now())
	}
	got := preview("Read ch. 4 ~2 !3 tomorrow 9am")
	for _, want := range []string{"Adds to-do “Read ch. 4”", "due tomorrow 09:00", "1 day left", "2 pomodoros", "high priority"} {
		if !strings.Contains(got, want) {
			t.Errorf("preview %q lacks %q", got, want)
		}
	}
	if got := preview("Stretch *mon *wed"); got != "Adds daily task “Stretch” · mon, wed" {
		t.Errorf("daily preview %q", got)
	}
}

// TestHomeTaskField: Home adds tasks from one plain field, "Create new
// task", with Enter; there is no button and no line under the field.
func TestHomeTaskField(t *testing.T) {
	u, d := newChecklistUI(t)
	if d.addEntry.PlaceHolder != "Create new task" || d.addEntry.MultiLine {
		t.Fatalf("field %q, multi-line %v", d.addEntry.PlaceHolder, d.addEntry.MultiLine)
	}
	for _, b := range findAll[*widget.Button](u.dash.root) {
		if strings.Contains(strings.ToLower(b.Text), "new task") {
			t.Fatalf("Home still has a %q button", b.Text)
		}
	}
	before, _ := u.svc.Tasks()
	test.Type(d.addEntry, "Buy milk")
	d.addEntry.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	after, _ := u.svc.Tasks()
	if len(after) != len(before)+1 {
		t.Fatalf("Enter should add one task: %d -> %d", len(before), len(after))
	}
	var added string
	for _, tk := range after {
		if tk.Title == "Buy milk" {
			added = tk.Title
		}
	}
	if added == "" || d.addEntry.Text != "" {
		t.Fatalf("added %q, field left with %q", added, d.addEntry.Text)
	}
}

func TestTasksPageStepsAndUndo(t *testing.T) {
	u, _ := newChecklistUI(t)
	all, _ := u.svc.Tasks()
	alpha := all[0]
	ed := u.tasks.stepsEditor(alpha.ID)
	entry := findAll[*keyEntry](ed)[0]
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
	u.deleteTask(alpha, nil)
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

func TestTasksPageDragReorder(t *testing.T) {
	u, _ := newChecklistUI(t)
	u.showPage(pageTasks) // laid out in the window, to drag on
	p := u.tasks
	p.view.SetSelected(viewTodos)
	order := func() string {
		var s []string
		for _, task := range p.shown {
			s = append(s, task.Title)
		}
		return strings.Join(s, ",")
	}
	if order() != "Alpha,Bravo,Charlie" {
		t.Fatalf("start %s", order())
	}
	rows := p.sort.rows.Objects
	if len(findAll[*hoverButton](rows[0])) != 3 {
		t.Fatal("rows have focus, edit and delete buttons (no up/down any more)")
	}
	charlie := rowSurface(rows[2])
	if charlie.Cursor() != grabCursor {
		t.Fatal("tasks show an open hand")
	}
	h := rows[0].Size().Height
	charlie.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(100, h/2)}})
	if shield == nil || !shield.Visible() || shield.Cursor() != grabbingCursor {
		t.Fatal("while holding, the whole window shows the closed hand (even over buttons)")
	}
	charlie.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, -2*(h+8))})
	charlie.DragEnd()
	if order() != "Charlie,Alpha,Bravo" || shield.Visible() {
		t.Fatalf("after drop %s", order())
	}
	// The dashboard sees the same order.
	if titles(u.dash) != "Charlie,Alpha,Bravo" {
		t.Fatalf("dashboard order %s", titles(u.dash))
	}
	// History is a record: nothing to drag there.
	p.view.SetSelected(viewHistory)
	if p.canReorder() {
		t.Fatal("History can't be reordered")
	}
}

func TestRowsAreReused(t *testing.T) {
	u, d := newChecklistUI(t)
	u.visible = false // skip the page refresh after each add
	for i := range 300 {
		u.svc.QuickAdd(fmt.Sprintf("Task %03d", i))
	}
	start := time.Now()
	d.refreshChecklist()
	first := time.Since(start)
	before := append([]fyne.CanvasObject{}, d.sort.rows.Objects...)
	start = time.Now()
	d.refreshChecklist()
	again := time.Since(start)
	t.Logf("303 rows: first build %v, refresh %v", first, again)
	for i, o := range d.sort.rows.Objects {
		if o != before[i] {
			t.Fatalf("row %d rebuilt although nothing changed", i)
		}
	}
	// Changing one task rebuilds just that row.
	task := d.items[5].Task
	task.Title = "Renamed"
	u.svc.SaveTask(task)
	d.refreshChecklist()
	changed := 0
	for i, o := range d.sort.rows.Objects {
		if o != before[i] {
			changed++
		}
	}
	if changed != 1 {
		t.Fatalf("%d rows rebuilt, want 1", changed)
	}
}

func TestUndoStacksActions(t *testing.T) {
	u, d := newChecklistUI(t)
	var expire func()
	u.toast.after = func(_ time.Duration, f func()) { expire = f }
	a, b, c := d.items[0].Task, d.items[1].Task, d.items[2].Task
	u.deleteTask(a, d.toastSpot)
	u.deleteTask(b, d.toastSpot)
	u.deleteTask(c, d.toastSpot)
	if got := u.toast.msg.Text; got != "Deleted 3 tasks" {
		t.Fatalf("message %q", got)
	}
	if _, err := u.svc.Task(a.ID); err != nil {
		t.Fatal("a second action must not make the first delete final")
	}
	u.toast.doUndo()
	if titles(d) != "Alpha,Bravo,Charlie" {
		t.Fatalf("Undo should revert all three: %s", titles(d))
	}
	// Two deletes become final together.
	u.deleteTask(b, d.toastSpot)
	u.deleteTask(c, d.toastSpot)
	if u.toast.msg.Text != "Deleted 2 tasks" {
		t.Fatalf("message %q", u.toast.msg.Text)
	}
	expire()
	if _, err := u.svc.Task(b.ID); err == nil {
		t.Fatal("expired deletes are final")
	}
	if _, err := u.svc.Task(c.ID); err == nil {
		t.Fatal("expired deletes are final")
	}
}

func TestUndoBarAvoidsPanels(t *testing.T) {
	u, d := newChecklistUI(t)
	u.toast.after = func(time.Duration, func()) {}
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	check := func(when string) {
		t.Helper()
		bar := u.toast.bar
		br := rect{bar.Position().X, bar.Position().Y, bar.Size().Width, bar.Size().Height}
		tasks := d.board.item("tasks")
		for _, it := range d.board.items {
			if !it.obj.Visible() {
				continue
			}
			p := abs(it.obj)
			r := rect{p.X, p.Y, it.obj.Size().Width, it.obj.Size().Height}
			hit := br.x < r.x+r.w && r.x < br.x+br.w && br.y < r.y+r.h && r.y < br.y+br.h
			inside := br.x >= r.x && br.x+br.w <= r.x+r.w && br.y >= r.y && br.y+br.h <= r.y+r.h
			if hit && !(it == tasks && inside) {
				t.Errorf("%s: Undo bar %+v covers the %s panel %+v", when, br, it.key, r)
			}
		}
	}
	u.deleteTask(d.items[0].Task, d.toastSpot)
	check("default layout")
	u.toast.doUndo()

	// With every panel shown there may be no free space: it then stays
	// inside the task panel.
	for _, dp := range d.panels {
		if !dp.obj.Visible() {
			test.Tap(dp.btn)
		}
	}
	u.w.Resize(fyne.NewSize(900, 700))
	u.deleteTask(d.items[0].Task, d.toastSpot)
	check("crowded window")
	u.toast.doUndo()

	// The Tasks page shows it inside its own panel.
	u.showPage(pageTasks)
	u.deleteTask(u.tasks.shown[0], u.tasks.toastSpot)
	bar, panel := u.toast.bar, u.tasks.panel
	pp := abs(panel)
	if bar.Position().Y+bar.Size().Height > pp.Y+panel.Size().Height || bar.Position().Y < pp.Y {
		t.Fatal("on the Tasks page the Undo bar sits inside the task panel")
	}
}

func TestBlockListWebsitesTab(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	p := u.lists
	u.showPage(pageLists)
	if p.tabs.Items[1].Text != "Websites (0)" {
		t.Fatalf("websites tab %q", p.tabs.Items[1].Text)
	}
	// "Website" in the Programs dropdown opens the Websites tab.
	kinds := deepFind[*widget.Select](p.tabs.Items[0].Content)
	if len(kinds) != 1 {
		t.Fatal("the Programs tab has one rule-type dropdown")
	}
	kinds[0].SetSelected("Website")
	if p.tabs.SelectedIndex() != 1 || kinds[0].Selected != "Program name" {
		t.Fatalf("choosing Website should open the Websites tab (tab %d, dropdown %q)", p.tabs.SelectedIndex(), kinds[0].Selected)
	}
	if !p.siteAdd.Items[0].Open {
		t.Fatal("with no websites, the ways to add them are open")
	}
	yt := p.quick["youtube.com"]
	test.Tap(yt)
	if p.tabs.Items[1].Text != "Websites (1)" || yt.Icon == nil || yt.Importance != widget.HighImportance {
		t.Fatal("quick add puts the site in the list, and the button shows it")
	}
	// Tapped again, it takes the site off.
	test.Tap(yt)
	if p.tabs.Items[1].Text != "Websites (0)" || yt.Icon != nil || p.saveBtn.dirty {
		t.Fatal("tapped again, the site comes off: nothing left to save")
	}
	test.Tap(yt)
	if err := p.addRule(model.BlockRule{Kind: model.RuleWebsite, Value: "https://www.Reddit.com/r/golang/"}); err != nil {
		t.Fatal(err)
	}
	last := p.rules[len(p.rules)-1]
	if last.Kind != model.RuleWebsite || last.Value != "reddit.com" {
		t.Fatalf("pasted link stored as %+v", last)
	}
	if err := p.addRule(model.BlockRule{Kind: model.RuleWebsite, Value: "not a site"}); err == nil {
		t.Fatal("nonsense must be rejected")
	}
}

func TestBlockListQuickAddPrograms(t *testing.T) {
	a := test.NewTempApp(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.AddAppUsage(time.Now().Format("2006-01-02"), map[string]int{"code.exe": 500, "discord.exe": 900, "chrome.exe": 300, "explorer.exe": 999}); err != nil {
		t.Fatal(err)
	}
	relaxProtection(t, st)
	svc, err := app.New(app.Options{Store: st, Controller: platform.NewFake(), DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	testLook(t, svc)
	u := New(a, svc, assets.Icon, "test", nil)
	u.Show()
	p := u.lists
	u.showPage(pageLists) // the seeded Games list, which has Steam

	btn := func(bs []appButton, name string) *fitButton {
		for _, b := range bs {
			if b.b.full == name {
				return b.b
			}
		}
		t.Fatalf("no quick-add button %q", name)
		return nil
	}
	in := func(b *fitButton) bool {
		return b.Icon != nil && b.Importance == widget.HighImportance && !b.Disabled()
	}
	if !in(btn(p.appBtns, "Steam")) || in(btn(p.appBtns, "Discord")) {
		t.Fatal("Steam is already in Games; Discord isn't")
	}
	before := len(p.rules)
	test.Tap(btn(p.appBtns, "WhatsApp"))
	if len(p.rules) != before+2 || !in(btn(p.appBtns, "WhatsApp")) {
		t.Fatal("WhatsApp adds both of its program names, once")
	}
	// Tapped again, both come off.
	test.Tap(btn(p.appBtns, "WhatsApp"))
	if len(p.rules) != before || in(btn(p.appBtns, "WhatsApp")) {
		t.Fatal("WhatsApp taps off again")
	}
	// Most used: busiest first, minus system apps and apps offered above.
	var most []string
	for _, b := range p.mostBtns {
		most = append(most, b.b.full)
	}
	if strings.Join(most, ",") != "code.exe,chrome.exe" {
		t.Fatalf("most used %v", most)
	}
	test.Tap(btn(p.mostBtns, "code.exe"))
	if r := p.rules[len(p.rules)-1]; r.Kind != model.RuleExeName || r.Value != "code.exe" {
		t.Fatalf("added %+v", r)
	}
}

// Ticking a task off, on Home or the Tasks page, offers no Undo: it is
// done at once, and unticking it takes it back. An action on the same
// task again replaces the one already offered.
func TestTickingOffOffersNoUndo(t *testing.T) {
	u, d := newChecklistUI(t)
	u.toast.after = func(time.Duration, func()) {}
	alpha := d.items[0].Task
	status := func(id int64) model.TaskStatus {
		got, err := u.svc.Task(id)
		if err != nil {
			t.Fatal(err)
		}
		return got.Status
	}
	chk := func() *widget.Check { return findAll[*widget.Check](d.sort.rows.Objects[0])[0] }
	chk().SetChecked(true)
	if u.toast.bar.Visible() || len(u.toast.pending) != 0 || status(alpha.ID) != model.TaskDone {
		t.Fatalf("ticked off: done, nothing offered (%q)", u.toast.msg.Text)
	}
	chk().SetChecked(false)
	if status(alpha.ID) != model.TaskTodo {
		t.Fatal("unticked: to do again")
	}

	u.showPage(pageTasks)
	bravo := u.tasks.shown[0]
	findAll[*hoverCheck](u.tasks.sort.rows.Objects[0])[0].SetChecked(true)
	if u.toast.bar.Visible() || status(bravo.ID) != model.TaskDone {
		t.Fatal("ticked off on the Tasks page: done, nothing offered")
	}

	// The same task twice (deleted elsewhere) is counted once.
	u.toast.show("Deleted", 7, "Bravo", nil, nil, nil)
	u.toast.show("Deleted", 7, "Bravo", nil, nil, nil)
	if got := u.toast.msg.Text; got != "Deleted “Bravo”" {
		t.Fatalf("message %q", got)
	}
}

// A task deleted while Undo is offered is gone from the calendar and from
// the tasks the timer and Stats offer, not just from the task lists.
func TestPendingDeleteHiddenEverywhere(t *testing.T) {
	u, d := newChecklistUI(t)
	u.toast.after = func(time.Duration, func()) {}
	exam, err := u.svc.QuickAdd("Exam today 23:59")
	if err != nil {
		t.Fatal(err)
	}
	where := func() (out []string) {
		w, _ := u.svc.CalendarWeek(time.Now())
		for _, x := range w.Tasks {
			if x.TaskID == exam.ID {
				out = append(out, "calendar")
			}
		}
		for _, x := range u.openTasks() {
			if x.ID == exam.ID {
				out = append(out, "open tasks")
			}
		}
		if strings.Contains(titles(d), "Exam") {
			out = append(out, "Home")
		}
		return out
	}
	if len(where()) != 3 {
		t.Fatalf("setup: %v", where())
	}
	u.deleteTask(exam, d.toastSpot)
	if got := where(); len(got) != 0 {
		t.Fatalf("a task being deleted still shows in %v", got)
	}
	u.toast.doUndo()
	if got := where(); len(got) != 3 {
		t.Fatalf("Undo brings it back everywhere: %v", got)
	}
}

// Changing page drops the keyboard focus, so a selected Home panel (or
// Home's task field) doesn't keep taking keys on another page, and ends
// the Undo offer, whose bar belongs to the page it came from.
func TestChangingPageDropsFocusAndUndo(t *testing.T) {
	u, d := newChecklistUI(t)
	u.toast.after = func(time.Duration, func()) {}
	c := u.w.Canvas()
	clock := d.board.item("clock")
	test.Tap(clock.surface)
	if c.Focused() != fyne.Focusable(clock.surface) {
		t.Fatal("setup: tapping a panel selects it")
	}
	p0 := clock.obj.Position()
	alpha := d.items[0].Task
	u.deleteTask(alpha, d.toastSpot)
	u.showPage(pageTasks)
	if f := c.Focused(); f != nil {
		f.TypedKey(&fyne.KeyEvent{Name: fyne.KeyUp})
		t.Errorf("%T still has the focus on the Tasks page", f)
	}
	if clock.obj.Position() != p0 {
		t.Error("arrow keys on the Tasks page moved the hidden clock panel")
	}
	if u.toast.bar.Visible() || len(u.toast.pending) != 0 {
		t.Error("the Undo bar should go when the page changes")
	}
	if _, err := u.svc.Task(alpha.ID); err == nil {
		t.Error("the delete becomes final when the Undo offer ends")
	}
}

// Home lists daily tasks first, then the to-dos, whatever the saved order:
// a to-do held over the daily tasks stops below them, so it lands where it
// is shown instead of jumping back after the drop.
func TestHomeDropStaysInItsGroup(t *testing.T) {
	u, d := newChecklistUI(t)
	for _, s := range []string{"Stretch *daily", "Gym *daily"} {
		if _, err := u.svc.QuickAdd(s); err != nil {
			t.Fatal(err)
		}
	}
	d.refresh()
	if titles(d) != "Stretch,Gym,Alpha,Bravo,Charlie" {
		t.Fatalf("start %s", titles(d))
	}
	shown := func() string {
		var s []string
		for _, o := range d.sort.rows.Objects {
			for i, it := range d.items {
				if findAll[*sortSurface](o)[0].key == it.Task.ID {
					s = append(s, d.items[i].Task.Title)
				}
			}
		}
		return strings.Join(s, ",")
	}
	surface := func(i int) *sortSurface { return findAll[*sortSurface](d.sort.rows.Objects[i])[0] }
	rowH := d.sort.rows.Objects[0].Size().Height
	drag := func(s *sortSurface, dy float32) string {
		s.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(100, rowH/2)}})
		s.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, dy)})
		during := shown()
		s.DragEnd()
		return during
	}
	// Charlie (last) to the very top: it stops under the daily tasks.
	if during := drag(surface(4), -10*rowH); during != "Stretch,Gym,Charlie,Alpha,Bravo" {
		t.Fatalf("while held over the daily tasks: %s", during)
	}
	if titles(d) != "Stretch,Gym,Charlie,Alpha,Bravo" {
		t.Fatalf("after the drop: %s", titles(d))
	}
	// A daily task stays among the daily tasks.
	if during := drag(surface(0), 10*rowH); during != "Gym,Stretch,Charlie,Alpha,Bravo" {
		t.Fatalf("daily task held over the to-dos: %s", during)
	}
	if titles(d) != "Gym,Stretch,Charlie,Alpha,Bravo" {
		t.Fatalf("after the drop: %s", titles(d))
	}
}

// rowSurface is the surface that picks up a row, lit on hover or not.
func rowSurface(row fyne.CanvasObject) *sortSurface {
	if s := findAll[*sortSurface](row); len(s) > 0 {
		return s[0]
	}
	return &findAll[*litSurface](row)[0].sortSurface
}

// dragRow picks up row i of l by its middle, moves it by dy and drops it.
// It returns the order shown while the row is held (each row's key named
// by name).
func dragRow(l *sortable, i int, dy float32, name func(key int64) string) string {
	rowH := l.rows.Objects[0].Size().Height
	s := rowSurface(l.rows.Objects[i])
	s.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(100, rowH/2)}})
	s.Dragged(&fyne.DragEvent{Dragged: fyne.NewDelta(0, dy)})
	var during []string
	for _, o := range l.rows.Objects {
		during = append(during, name(rowSurface(o).key))
	}
	s.DragEnd()
	return strings.Join(during, ",")
}

// savedOrder is the titles of all tasks in their saved order.
func savedOrder(t *testing.T, u *UI) string {
	t.Helper()
	all, err := u.svc.Tasks()
	if err != nil {
		t.Fatal(err)
	}
	var s []string
	for _, task := range all {
		s = append(s, task.Title)
	}
	return strings.Join(s, ",")
}

// Home lists the to-dos done today among the open ones, struck through,
// in the saved order: they are dragged among them as one group.
func TestHomeDoneTodosReorderWithTheOpenOnes(t *testing.T) {
	u, d := newChecklistUI(t)
	alpha := d.items[0].Task
	if err := u.svc.CompleteTask(alpha.ID); err != nil {
		t.Fatal(err)
	}
	d.refresh()
	if titles(d) != "Alpha,Bravo,Charlie" || !d.items[0].Done {
		t.Fatalf("start %s", titles(d))
	}
	name := func(key int64) string {
		for _, it := range d.items {
			if it.Task.ID == key {
				return it.Task.Title
			}
		}
		return "?"
	}
	rowH := d.sort.rows.Objects[0].Size().Height
	// Alpha, done, moves down past Bravo.
	if during := dragRow(d.sort, 0, rowH+8, name); during != "Bravo,Alpha,Charlie" {
		t.Fatalf("Alpha held past Bravo: %s", during)
	}
	if titles(d) != "Bravo,Alpha,Charlie" {
		t.Fatalf("after the drop: %s", titles(d))
	}
	// Charlie, open, goes above Alpha, done, to the top.
	if during := dragRow(d.sort, 2, -10*rowH, name); during != "Charlie,Bravo,Alpha" {
		t.Fatalf("Charlie held at the top: %s", during)
	}
	if titles(d) != "Charlie,Bravo,Alpha" || savedOrder(t, u) != "Charlie,Bravo,Alpha" {
		t.Fatalf("after the drop: %s, saved %s", titles(d), savedOrder(t, u))
	}
}

// With "Show completed", the Tasks page lists the open to-dos, then the
// completed ones: an open one is dragged among the open ones only, and a
// completed one stays put, its place in the saved order kept.
func TestTasksPageDragKeepsCompletedApart(t *testing.T) {
	u, _ := newChecklistUI(t)
	if _, err := u.svc.QuickAdd("Delta"); err != nil {
		t.Fatal(err)
	}
	all, _ := u.svc.Tasks()
	alpha := all[0]
	if err := u.svc.CompleteTask(alpha.ID); err != nil {
		t.Fatal(err)
	}
	u.showPage(pageTasks) // laid out in the window, to drag on
	p := u.tasks
	p.view.SetSelected(viewTodos)
	p.showDone.SetChecked(true)
	order := func() string {
		var s []string
		for _, task := range p.shown {
			s = append(s, task.Title)
		}
		return strings.Join(s, ",")
	}
	if order() != "Bravo,Charlie,Delta,Alpha" {
		t.Fatalf("start %s", order())
	}
	name := func(key int64) string {
		for _, task := range p.shown {
			if task.ID == key {
				return task.Title
			}
		}
		return "?"
	}
	rowH := p.sort.rows.Objects[0].Size().Height
	// Bravo, dragged to the very bottom, stops above the completed Alpha.
	if during := dragRow(p.sort, 0, 10*rowH, name); during != "Charlie,Delta,Bravo,Alpha" {
		t.Fatalf("Bravo held at the bottom: %s", during)
	}
	if order() != "Charlie,Delta,Bravo,Alpha" {
		t.Fatalf("after the drop: %s", order())
	}
	if got := savedOrder(t, u); got != "Alpha,Charlie,Delta,Bravo" {
		t.Fatalf("Alpha keeps its saved place: %s", got)
	}
	// Alpha, completed, can't be moved up among the open ones.
	if during := dragRow(p.sort, 3, -10*rowH, name); during != "Charlie,Delta,Bravo,Alpha" {
		t.Fatalf("Alpha held at the top: %s", during)
	}
	if order() != "Charlie,Delta,Bravo,Alpha" || savedOrder(t, u) != "Alpha,Charlie,Delta,Bravo" {
		t.Fatalf("after the drop: %s, saved %s", order(), savedOrder(t, u))
	}
	// Opened again, it is back where it was.
	if err := u.svc.ReopenTask(alpha.ID); err != nil {
		t.Fatal(err)
	}
	p.refresh()
	if order() != "Alpha,Charlie,Delta,Bravo" {
		t.Fatalf("reopened: %s", order())
	}
}

// Fyne drops the renderers of widgets not drawn for a minute (the window
// hidden while signed out, another page) and makes new ones. A refresh
// then must lay the rows out at the list's width and show titles whole,
// not one letter and "…" each.
func TestTaskRowsAfterTheirRenderersAreRemade(t *testing.T) {
	test.NewTempApp(t)
	txt := newStrikeText()
	txt.set("Laundry", false)
	row := container.NewStack(txt)
	b := newRowsBody()
	b.Objects = []fyne.CanvasObject{row}
	b.Resize(fyne.NewSize(300, 40))
	txt.Resize(fyne.NewSize(260, 30))

	rows := b.CreateRenderer() // as Fyne makes it again
	rows.Refresh()
	if w := row.Size().Width; w != 300 {
		t.Fatalf("a row is %v wide, want the list's 300", w)
	}
	r := txt.CreateRenderer()
	r.Refresh()
	if got := r.Objects()[0].(*canvas.Text).Text; got != "Laundry" {
		t.Fatalf("the title shows %q", got)
	}
}

// While the checklist scrolls, its rows keep clear of the scroll bar
// (which Fyne draws over the content), so the bar doesn't cover a selected
// row's outline and its button; with nothing to scroll they use the whole
// width.
func TestChecklistRowsClearTheScrollBar(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	right := func() (rows, view float32) {
		d.refreshChecklist()
		sc := d.sort.scroll
		sc.Refresh()
		return d.sort.rows.Size().Width, sc.Size().Width
	}
	u.svc.QuickAdd("One task")
	if rows, view := right(); rows != view {
		t.Fatalf("one task, nothing to scroll: rows %v wide in a %v view", rows, view)
	}
	for i := 0; i < 30; i++ {
		u.svc.QuickAdd(fmt.Sprintf("Task %02d", i))
	}
	if rows, view := right(); rows != view-scrollGap {
		t.Fatalf("31 tasks, scrolling: rows %v wide in a %v view, want %v clear for the bar", rows, view, scrollGap)
	}
}
