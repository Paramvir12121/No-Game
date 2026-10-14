package ui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
	"nogame/internal/tasks"
)

// The dashboard checklist: written tasks with a tick box, drag handles to
// reorder them, a button to make one the current task (the one the timer
// records time for), steps that fold out under a task, filters and a
// preview of what the add field will create.

// Checklist filters.
const (
	filterAll     = "All"
	filterToday   = "Today"
	filterOverdue = "Overdue"
	filterNoDate  = "No date"
)

var checklistFilters = []string{filterAll, filterToday, filterOverdue, filterNoDate}

func (p *dashPage) buildChecklist() fyne.CanvasObject {
	p.listSel = widget.NewSelect([]string{allTasksList}, nil)
	p.listSel.SetSelected(allTasksList)
	p.listSel.OnChanged = func(s string) {
		p.listID = -1
		if id, ok := p.listIDs[s]; ok {
			p.listID = id
		}
		p.refreshChecklist()
		p.updatePreview()
	}
	p.renameBtn = widget.NewButtonWithIcon("", theme.DocumentCreateIcon(), p.renameList)
	manage := widget.NewButtonWithIcon("", theme.MenuIcon(), func() { p.u.showPage(pageTasks) })
	p.sortBtn = widget.NewButtonWithIcon("", iconSort, func() {
		p.sortMode = (p.sortMode + 1) % len(sortModes)
		p.refreshChecklist()
	})
	for _, b := range []*widget.Button{p.renameBtn, manage, p.sortBtn} {
		b.Importance = widget.LowImportance
	}
	head := container.NewBorder(nil, nil, nil, container.NewHBox(p.renameBtn, manage, p.sortBtn), p.listSel)

	// Filter chips.
	p.filter = filterAll
	p.u.svc.LoadPref("dash.filter", &p.filter)
	p.filterBtns = map[string]*widget.Button{}
	chips := container.NewHBox()
	for _, f := range checklistFilters {
		f := f
		b := widget.NewButton(f, func() { p.setFilter(f) })
		p.filterBtns[f] = b
		chips.Add(b)
	}
	p.styleFilters()

	p.rowCache = newRowCache()
	p.sort = newSortable(p.canReorder, func(keys []int64, id int64, to int) {
		showErr(p.u.w, p.u.svc.MoveTaskTo(keys, id, to))
	})

	p.doneBar = newChart(fyne.NewSize(100, 8), nil)
	p.doneLbl = widget.NewLabelWithStyle("0/0", fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})

	p.addEntry = widget.NewEntry()
	p.addEntry.SetPlaceHolder("Write a task, e.g. Anki grammar ~2 tomorrow 9am")
	p.addEntry.OnSubmitted = func(string) { p.addTask() }
	p.addEntry.OnChanged = func(string) { p.updatePreview() }
	p.preview = widget.NewLabel("")
	p.preview.Wrapping = fyne.TextWrapWord
	p.preview.Importance = widget.LowImportance
	p.preview.Hide()
	add := widget.NewButtonWithIcon("ADD NEW TASK", theme.ContentAddIcon(), func() {
		if strings.TrimSpace(p.addEntry.Text) == "" {
			p.u.w.Canvas().Focus(p.addEntry)
			return
		}
		p.addTask()
	})
	reset := widget.NewButton("RESET ALL CHECKBOXES", p.resetChecks)
	reset.Importance = widget.LowImportance

	top := container.NewVBox(head, chips)
	bottom := container.NewVBox(
		container.NewBorder(nil, nil, nil, p.doneLbl, p.doneBar),
		p.addEntry, p.preview, add, reset,
	)
	return glassTop(container.NewBorder(top, bottom, nil, nil, p.sort.scroll), boardPadTop)
}

func (p *dashPage) setFilter(f string) {
	p.filter = f
	p.styleFilters()
	if err := p.u.svc.SavePref("dash.filter", f); err != nil {
		showErr(p.u.w, err)
	}
	p.refreshChecklist()
}

func (p *dashPage) styleFilters() {
	for f, b := range p.filterBtns {
		if f == p.filter {
			b.Importance = widget.HighImportance
		} else {
			b.Importance = widget.LowImportance
		}
		b.Refresh()
	}
}

// matchesFilter reports whether a task passes the checklist filter.
func matchesFilter(t model.Task, filter string, now time.Time) bool {
	switch filter {
	case filterToday:
		y, m, d := now.Date()
		ty, tm, td := t.DueAt.Date()
		return !t.DueAt.IsZero() && y == ty && m == tm && d == td
	case filterOverdue:
		return !t.DueAt.IsZero() && t.Status != model.TaskDone && t.DueAt.Before(now)
	case filterNoDate:
		return t.DueAt.IsZero()
	}
	return true
}

// ---------------------------------------------------------------- preview

// updatePreview shows what the add field will create as it is typed.
func (p *dashPage) updatePreview() {
	text := strings.TrimSpace(p.addEntry.Text)
	if text == "" {
		p.preview.Hide()
		return
	}
	parsed, err := p.u.svc.QuickAddPreview(text)
	if err != nil {
		p.preview.Importance = widget.DangerImportance
		p.preview.SetText(capitalize(err.Error()))
	} else {
		list := parsed.Project
		if list == "" && p.listID > 0 {
			list = p.listSel.Selected
		}
		p.preview.Importance = widget.LowImportance
		p.preview.SetText(previewText(parsed, list, p.u.svc.Now()))
	}
	p.preview.Show()
}

// previewText describes a parsed quick-add, e.g.
// "Adds “Read ch. 4” · list french · due tomorrow 09:00 · 3 pomodoros".
func previewText(t tasks.Parsed, list string, now time.Time) string {
	parts := []string{"Adds “" + t.Title + "”"}
	if list != "" {
		parts = append(parts, "list "+strings.ReplaceAll(list, "_", " "))
	}
	if !t.Due.IsZero() {
		d := dueText(t.Due, now)
		for _, w := range []string{"Today", "Tomorrow", "Yesterday"} {
			if strings.HasPrefix(d, w) {
				d = strings.ToLower(w) + d[len(w):]
			}
		}
		parts = append(parts, "due "+d)
	}
	if t.EstimatePomos > 0 {
		unit := "pomodoros"
		if t.EstimatePomos == 1 {
			unit = "pomodoro"
		}
		parts = append(parts, fmt.Sprintf("%d %s", t.EstimatePomos, unit))
	}
	if t.Priority > 0 {
		parts = append(parts, []string{"", "low", "medium", "high"}[t.Priority]+" priority")
	}
	if t.Recurrence != "" {
		parts = append(parts, "repeats "+strings.ToLower(tasks.DescribeRecurrence(t.Recurrence)))
	}
	return strings.Join(parts, " · ")
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// ---------------------------------------------------------------- rows

func (p *dashPage) refreshChecklist() {
	if p.sort.deferRefresh(p.refreshChecklist) { // not under a drag
		return
	}
	svc := p.u.svc
	projects, _ := svc.Projects()
	opts := []string{allTasksList}
	p.listIDs = map[string]int64{}
	for _, pr := range projects {
		if !pr.Archived {
			opts = append(opts, pr.Name)
			p.listIDs[pr.Name] = pr.ID
		}
	}
	p.listSel.Options = opts
	sel := allTasksList
	for name, id := range p.listIDs {
		if id == p.listID {
			sel = name
		}
	}
	if sel == allTasksList {
		p.listID = -1
	}
	p.listSel.Selected = sel
	p.listSel.Refresh()
	if p.listID > 0 {
		p.renameBtn.Enable()
	} else {
		p.renameBtn.Disable()
	}

	all, err := svc.Checklist(p.listID)
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	now := svc.Now()
	var items []model.Task
	for _, t := range all {
		if !p.u.pendingDelete[t.ID] && matchesFilter(t, p.filter, now) {
			items = append(items, t)
		}
	}
	switch sortModes[p.sortMode] {
	case "Due date":
		sort.SliceStable(items, func(i, j int) bool {
			a, b := items[i].DueAt, items[j].DueAt
			if a.IsZero() != b.IsZero() {
				return !a.IsZero()
			}
			return a.Before(b)
		})
	case "Priority":
		sort.SliceStable(items, func(i, j int) bool { return items[i].Priority > items[j].Priority })
	}
	p.items = items

	counts, _ := svc.SubtaskCounts()
	current := svc.Focus().TaskID
	// Rows are reused unless something they show changed; open steps are
	// always rebuilt (they are few and have their own content).
	var focusEntry *widget.Entry
	keys := make([]int64, 0, len(items))
	objs := make([]fyne.CanvasObject, 0, len(items)+1)
	p.rowCache.begin()
	for _, t := range items {
		t, cur := t, t.ID == current
		var row fyne.CanvasObject
		if p.expanded[t.ID] {
			p.rowCache.forget(t.ID)
			var entry *widget.Entry
			row, entry = p.taskRow(t, counts[t.ID], cur)
			if t.ID == p.stepFocus {
				focusEntry = entry
			}
		} else {
			sig := fmt.Sprintf("%s|%s|%s|%v|%v|%v", t.Title, t.Status, p.dueLabel(t, now), counts[t.ID], cur, p.canReorder())
			row = p.rowCache.get(t.ID, sig, func() fyne.CanvasObject { r, _ := p.taskRow(t, counts[t.ID], cur); return r })
		}
		keys = append(keys, t.ID)
		objs = append(objs, row)
	}
	p.rowCache.end()
	if len(items) == 0 {
		msg := "Nothing here yet. Write a task below."
		if p.filter != filterAll {
			msg = "No tasks match “" + p.filter + "”."
		}
		l := widget.NewLabel(msg)
		l.Importance = widget.LowImportance
		objs = append(objs, l)
	}
	p.sort.set(keys, objs)
	if focusEntry != nil {
		p.u.w.Canvas().Focus(focusEntry)
	}

	done := 0
	for _, t := range items {
		if t.Status == model.TaskDone {
			done++
		}
	}
	p.doneLbl.SetText(fmt.Sprintf("%d/%d", done, len(items)))
	frac := 0.0
	if len(items) > 0 {
		frac = float64(done) / float64(len(items))
	}
	p.doneBar.setDraw(barLine(frac))
	if p.sortMode == 0 {
		p.sortBtn.SetText("")
	} else {
		p.sortBtn.SetText(sortModes[p.sortMode])
	}
}

// taskRow is one task: [grip][check] title … [steps][current][delete],
// with its steps folded out underneath when expanded. The row's
// background picks the task up for reordering. It returns the "Add a
// step" entry when the steps are open.
func (p *dashPage) taskRow(t model.Task, steps [2]int, current bool) (fyne.CanvasObject, *widget.Entry) {
	svc := p.u.svc
	done := t.Status == model.TaskDone

	chk := widget.NewCheck("", nil)
	chk.SetChecked(done)
	chk.OnChanged = func(on bool) {
		if on {
			p.u.completeTask(t, p.toastSpot)
		} else {
			showErr(p.u.w, svc.ReopenTask(t.ID))
		}
	}
	label := t.Title
	if due := p.dueLabel(t, svc.Now()); due != "" {
		label += "  · " + due
	}
	txt := newStrikeText()
	txt.set(label, done)

	stepsBtn := widget.NewButtonWithIcon("", theme.ListIcon(), func() {
		p.expanded[t.ID] = !p.expanded[t.ID]
		if p.expanded[t.ID] {
			p.stepFocus = t.ID
		}
		p.refreshChecklist()
	})
	if steps[1] > 0 {
		stepsBtn.SetText(fmt.Sprintf("%d/%d", steps[0], steps[1]))
	}
	stepsBtn.Importance = widget.LowImportance

	cur := widget.NewButtonWithIcon("", iconTarget, func() {
		if current {
			svc.FocusSetTask(0)
		} else {
			svc.FocusSetTask(t.ID)
		}
	})
	cur.Importance = widget.LowImportance
	if current {
		cur.Importance = widget.HighImportance
	}
	if done {
		cur.Disable()
	}
	del := widget.NewButtonWithIcon("", theme.ContentClearIcon(), func() { p.u.deleteTask(t, p.toastSpot) })
	del.Importance = widget.LowImportance

	grip := newRowGrip()
	left := container.NewHBox(chk)
	if p.canReorder() { // reordering only makes sense in your own order
		left = container.NewHBox(grip, chk)
	}
	line := container.NewBorder(nil, nil, left, container.NewHBox(stepsBtn, cur, del), txt)

	bg := canvas.NewRectangle(color.Transparent)
	bg.CornerRadius = 6
	styleRow(bg, current, false)
	content := container.NewVBox(line)
	var entry *widget.Entry
	if p.expanded[t.ID] {
		list, err := svc.Subtasks(t.ID)
		showErr(p.u.w, err)
		for _, st := range list {
			st := st
			c := widget.NewCheck("", func(on bool) { showErr(p.u.w, svc.SetSubtaskDone(st.ID, on)) })
			c.Checked = st.Done
			s := newStrikeText()
			s.set(st.Title, st.Done)
			x := widget.NewButtonWithIcon("", theme.ContentClearIcon(), func() { showErr(p.u.w, svc.DeleteSubtask(st.ID)) })
			x.Importance = widget.LowImportance
			content.Add(indent(container.NewBorder(nil, nil, c, x, s)))
		}
		entry = widget.NewEntry()
		entry.SetPlaceHolder("Add a step…")
		entry.OnSubmitted = func(text string) {
			p.stepFocus = t.ID
			if _, err := svc.AddSubtask(t.ID, text); err != nil {
				showErr(p.u.w, err)
			}
		}
		content.Add(indent(entry))
	}
	held := func(on bool) {
		styleRow(bg, current, on)
		grip.setHeld(on)
	}
	return p.sort.row(t.ID, bg, held, container.New(layout.NewCustomPaddedLayout(1, 1, 2, 2), content)), entry
}

// dueLabel is the due date shown after an open task's title.
func (p *dashPage) dueLabel(t model.Task, now time.Time) string {
	if t.DueAt.IsZero() || t.Status == model.TaskDone {
		return ""
	}
	return dueText(t.DueAt, now)
}

// styleRow colours a row's background: the current task is tinted, a
// task being held is lifted with a stronger outline.
func styleRow(bg *canvas.Rectangle, current, held bool) {
	bg.FillColor, bg.StrokeColor, bg.StrokeWidth = color.Transparent, color.Transparent, 0
	switch {
	case held:
		bg.FillColor = color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: 0x66}
		bg.StrokeColor, bg.StrokeWidth = accent, 2
	case current:
		bg.FillColor = color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: 0x40}
		bg.StrokeColor, bg.StrokeWidth = accent, 1
	}
	bg.Refresh()
}

// indent shifts step rows in under their task's title.
func indent(o fyne.CanvasObject) fyne.CanvasObject {
	return container.New(layout.NewCustomPaddedLayout(0, 0, 44, 0), o)
}

// canReorder reports whether tasks can be dragged: only in your own
// order, not when sorted by due date or priority.
func (p *dashPage) canReorder() bool { return p.sortMode == 0 }

// toastSpot puts the Undo bar in empty space next to the task panel, so it
// covers no panel; if there is no room it sits inside the task panel's
// bottom edge rather than over another panel.
func (p *dashPage) toastSpot(bar fyne.Size) fyne.Position {
	b := p.board
	tasks := b.item("tasks")
	origin := fyne.CurrentApp().Driver().AbsolutePositionForObject(b.obj)
	tr := tasks.rect()
	var others []rect
	for _, it := range b.items {
		if it.obj.Visible() {
			others = append(others, it.rect())
		}
	}
	want := rect{tr.x + (tr.w-bar.Width)/2, tr.y + tr.h + boardGap, bar.Width, bar.Height}
	if r, ok := b.freeSpot(want, others); ok {
		return origin.AddXY(r.x, r.y)
	}
	return origin.AddXY(tr.x+(tr.w-bar.Width)/2, tr.y+tr.h-bar.Height-10)
}
