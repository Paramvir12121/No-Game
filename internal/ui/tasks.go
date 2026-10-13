package ui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
	"nogame/internal/tasks"
)

const (
	viewToday    = "Today"
	viewUpcoming = "Upcoming"
	viewOpen     = "All open"
	viewDone     = "Completed"
	allProjects  = "All projects"
	noProject    = "No project"
)

type tasksPage struct {
	u    *UI
	root fyne.CanvasObject

	view    *widget.RadioGroup
	project *widget.Select
	quick   *widget.Entry
	list    *widget.List
	empty   *widget.Label

	shown    []model.Task
	steps    map[int64][2]int // done/total steps per task
	projects map[int64]model.Project
	projIDs  map[string]int64
}

func newTasksPage(u *UI) *tasksPage {
	p := &tasksPage{u: u, projects: map[int64]model.Project{}, projIDs: map[string]int64{}}
	// Defaults are set before callbacks are attached: SetSelected fires
	// OnChanged, and the page is not fully built yet.
	p.view = widget.NewRadioGroup([]string{viewToday, viewUpcoming, viewOpen, viewDone}, nil)
	p.view.Horizontal = true
	p.view.SetSelected(viewOpen)
	p.view.OnChanged = func(string) { p.refresh() }
	p.project = widget.NewSelect([]string{allProjects}, nil)
	p.project.SetSelected(allProjects)
	p.project.OnChanged = func(string) { p.refresh() }
	manage := widget.NewButtonWithIcon("Projects…", theme.FolderIcon(), p.projectsDialog)

	p.quick = widget.NewEntry()
	p.quick.SetPlaceHolder("Add a task: Read ch.4 #french !2 ~3 tomorrow 9am *weekdays")
	p.quick.OnSubmitted = func(s string) {
		if strings.TrimSpace(s) == "" {
			return
		}
		if _, err := u.svc.QuickAdd(s); err != nil {
			showErr(u.w, err)
			return
		}
		p.quick.SetText("")
	}
	addBtn := widget.NewButtonWithIcon("Add", theme.ContentAddIcon(), func() { p.quick.OnSubmitted(p.quick.Text) })
	addBtn.Importance = widget.HighImportance
	const syntax = "#project   !1–!3 priority   ~N pomodoros   today/tomorrow/mon…/2026-10-31   9am/14:30   *daily *weekdays *weekly *every3"
	hint := widget.NewLabel(syntax)
	hint.Importance = widget.LowImportance
	hint.Wrapping = fyne.TextWrapWord
	// While typing, the hint becomes a preview of the task.
	p.quick.OnChanged = func(s string) {
		if strings.TrimSpace(s) == "" {
			hint.Importance = widget.LowImportance
			hint.SetText(syntax)
			return
		}
		parsed, err := u.svc.QuickAddPreview(s)
		if err != nil {
			hint.Importance = widget.DangerImportance
			hint.SetText(capitalize(err.Error()))
			return
		}
		hint.Importance = widget.LowImportance
		hint.SetText(previewText(parsed, parsed.Project, u.svc.Now()))
	}

	p.list = widget.NewList(func() int { return len(p.shown) }, p.newRow, p.updateRow)
	p.empty = widget.NewLabel("")
	p.empty.Importance = widget.LowImportance

	top := container.NewVBox(
		container.NewBorder(nil, nil, nil, addBtn, p.quick), hint,
		container.NewBorder(nil, nil, p.view, container.NewHBox(p.project, manage)),
	)
	panel := glass(container.NewBorder(top, p.empty, nil, nil, p.list))
	p.root = container.NewPadded(container.NewBorder(header("Tasks", ""), nil, nil, nil, panel))
	return p
}

func (p *tasksPage) content() fyne.CanvasObject { return p.root }

func (p *tasksPage) refresh() {
	projects, _ := p.u.svc.Projects()
	p.projects = map[int64]model.Project{}
	p.projIDs = map[string]int64{allProjects: -1, noProject: 0}
	opts := []string{allProjects, noProject}
	for _, pr := range projects {
		p.projects[pr.ID] = pr
		if !pr.Archived {
			p.projIDs[pr.Name] = pr.ID
			opts = append(opts, pr.Name)
		}
	}
	sel := p.project.Selected
	p.project.Options = opts
	if _, ok := p.projIDs[sel]; !ok {
		sel = allProjects
	}
	p.project.Selected = sel
	p.project.Refresh()

	all, err := p.u.svc.Tasks()
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	now := time.Now()
	endToday := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
	proj := p.projIDs[sel]
	p.steps, _ = p.u.svc.SubtaskCounts()
	p.shown = p.shown[:0]
	for _, t := range all {
		if (proj >= 0 && t.ProjectID != proj) || p.u.pendingDelete[t.ID] {
			continue
		}
		open := t.Status == model.TaskTodo || t.Status == model.TaskDoing
		switch p.view.Selected {
		case viewToday:
			if !open || t.DueAt.IsZero() || t.DueAt.After(endToday) {
				continue
			}
		case viewUpcoming:
			if !open || t.DueAt.IsZero() || !t.DueAt.After(endToday) {
				continue
			}
		case viewDone:
			if t.Status != model.TaskDone {
				continue
			}
		default:
			if !open {
				continue
			}
		}
		p.shown = append(p.shown, t)
	}
	switch p.view.Selected {
	case viewUpcoming:
		sort.SliceStable(p.shown, func(i, j int) bool { return p.shown[i].DueAt.Before(p.shown[j].DueAt) })
	case viewDone:
		sort.SliceStable(p.shown, func(i, j int) bool { return p.shown[i].CompletedAt.After(p.shown[j].CompletedAt) })
	}
	p.list.Refresh()
	if len(p.shown) == 0 {
		p.empty.SetText("No tasks here.")
	} else {
		p.empty.SetText(fmt.Sprintf("%d tasks", len(p.shown)))
	}
}

// Row layout: [check] title / meta ............ [focus][up][down][edit][delete]
func (p *tasksPage) newRow() fyne.CanvasObject {
	check := widget.NewCheck("", nil)
	title := widget.NewLabel("")
	title.Truncation = fyne.TextTruncateEllipsis
	meta := widget.NewLabel("")
	meta.Importance = widget.LowImportance
	meta.Truncation = fyne.TextTruncateEllipsis
	btn := func(icon fyne.Resource) *widget.Button {
		b := widget.NewButtonWithIcon("", icon, nil)
		b.Importance = widget.LowImportance
		return b
	}
	buttons := container.NewHBox(btn(theme.MediaPlayIcon()), btn(theme.MoveUpIcon()), btn(theme.MoveDownIcon()), btn(theme.DocumentCreateIcon()), btn(theme.DeleteIcon()))
	return container.NewBorder(nil, nil, check, buttons, container.NewVBox(title, meta))
}

func (p *tasksPage) updateRow(i widget.ListItemID, o fyne.CanvasObject) {
	if i >= len(p.shown) {
		return
	}
	t := p.shown[i]
	row := o.(*fyne.Container)
	var check *widget.Check
	var buttons, text *fyne.Container
	for _, obj := range row.Objects {
		switch v := obj.(type) {
		case *widget.Check:
			check = v
		case *fyne.Container:
			if _, ok := v.Objects[0].(*widget.Button); ok {
				buttons = v
			} else {
				text = v
			}
		}
	}
	title, meta := text.Objects[0].(*widget.Label), text.Objects[1].(*widget.Label)
	title.TextStyle.Bold = t.Priority == 3 // set before SetText, which refreshes
	if t.Priority > 0 {
		title.SetText(strings.Repeat("!", t.Priority) + " " + t.Title)
	} else {
		title.SetText(t.Title)
	}
	var parts []string
	if pr, ok := p.projects[t.ProjectID]; ok {
		parts = append(parts, "#"+pr.Name)
	}
	now := time.Now()
	if !t.DueAt.IsZero() {
		d := "due " + dueText(t.DueAt, now)
		if t.Status != model.TaskDone && t.DueAt.Before(now) {
			d = "overdue · " + d
		}
		parts = append(parts, d)
	}
	if t.EstimatePomos > 0 {
		parts = append(parts, fmt.Sprintf("~%d pomodoros", t.EstimatePomos))
	}
	if c := p.steps[t.ID]; c[1] > 0 {
		parts = append(parts, fmt.Sprintf("%d/%d steps", c[0], c[1]))
	}
	if r := tasks.DescribeRecurrence(t.Recurrence); r != "" {
		parts = append(parts, "repeats "+strings.ToLower(r))
	}
	if t.Status == model.TaskDone {
		parts = append(parts, "done "+relDay(t.CompletedAt, now))
	}
	if t.Notes != "" {
		parts = append(parts, strings.SplitN(t.Notes, "\n", 2)[0])
	}
	meta.SetText(strings.Join(parts, "  ·  "))

	check.OnChanged = nil
	check.SetChecked(t.Status == model.TaskDone)
	check.OnChanged = func(on bool) {
		if on {
			p.u.completeTask(t) // offers Undo
		} else {
			showErr(p.u.w, p.u.svc.ReopenTask(t.ID))
		}
	}

	ids := make([]int64, len(p.shown))
	for k, s := range p.shown {
		ids[k] = s.ID
	}
	b := buttons.Objects
	b[0].(*widget.Button).OnTapped = func() { p.u.svc.FocusStartNow(t.ID); p.u.showPage(pageFocus) }
	b[1].(*widget.Button).OnTapped = func() { showErr(p.u.w, p.u.svc.MoveTask(ids, t.ID, -1)) }
	b[2].(*widget.Button).OnTapped = func() { showErr(p.u.w, p.u.svc.MoveTask(ids, t.ID, 1)) }
	b[3].(*widget.Button).OnTapped = func() { p.editDialog(t) }
	b[4].(*widget.Button).OnTapped = func() { p.u.deleteTask(t) } // offers Undo
	reorder := p.view.Selected == viewOpen || p.view.Selected == viewToday
	for _, k := range []int{1, 2} {
		if reorder {
			b[k].(*widget.Button).Show()
		} else {
			b[k].(*widget.Button).Hide()
		}
	}
	if t.Status == model.TaskDone {
		b[0].(*widget.Button).Hide()
	} else {
		b[0].(*widget.Button).Show()
	}
}

var repeatOptions = []string{"Never", "Every day", "Weekdays", "Weekly on the due day", "Every N days"}

func (p *tasksPage) editDialog(t model.Task) {
	title := widget.NewEntry()
	title.SetText(t.Title)
	notes := widget.NewMultiLineEntry()
	notes.SetText(t.Notes)
	notes.SetMinRowsVisible(3)
	proj := widget.NewSelect(nil, nil)
	opts := []string{noProject}
	ids := map[string]int64{noProject: 0}
	selProj := noProject
	for id, pr := range p.projects {
		if pr.Archived && id != t.ProjectID {
			continue
		}
		opts = append(opts, pr.Name)
		ids[pr.Name] = id
		if id == t.ProjectID {
			selProj = pr.Name
		}
	}
	sort.Strings(opts[1:])
	proj.Options = opts
	proj.SetSelected(selProj)
	prio := widget.NewSelect([]string{"None", "Low", "Medium", "High"}, nil)
	prio.SetSelectedIndex(t.Priority)
	est := intEntry(t.EstimatePomos)
	date := widget.NewDateEntry()
	tm := widget.NewEntry()
	tm.SetPlaceHolder("HH:MM (optional)")
	if !t.DueAt.IsZero() {
		d := t.DueAt
		date.SetDate(&d)
		if !(d.Hour() == 23 && d.Minute() == 59) {
			tm.SetText(d.Format("15:04"))
		}
	}
	repeat := widget.NewSelect(repeatOptions, nil)
	every := widget.NewEntry()
	every.SetPlaceHolder("N")
	switch {
	case t.Recurrence == "":
		repeat.SetSelectedIndex(0)
	case t.Recurrence == tasks.RecurDaily:
		repeat.SetSelectedIndex(1)
	case t.Recurrence == tasks.RecurWeekdays:
		repeat.SetSelectedIndex(2)
	case strings.HasPrefix(t.Recurrence, "weekly:"):
		repeat.SetSelectedIndex(3)
	case strings.HasPrefix(t.Recurrence, "every:"):
		repeat.SetSelectedIndex(4)
		every.SetText(strings.TrimPrefix(t.Recurrence, "every:"))
	}
	name := "Edit task"
	if t.ID == 0 {
		name = "New task"
	}
	items := []*widget.FormItem{
		widget.NewFormItem("Title", title),
		widget.NewFormItem("Notes", notes),
		widget.NewFormItem("Project", proj),
		widget.NewFormItem("Priority", prio),
		widget.NewFormItem("Estimate (pomodoros)", est),
		widget.NewFormItem("Due date", date),
		widget.NewFormItem("Due time", tm),
		widget.NewFormItem("Repeat", container.NewBorder(nil, nil, nil, container.NewGridWrap(fyne.NewSize(60, 36), every), repeat)),
	}
	if t.ID != 0 { // steps are saved as they are edited
		items = append(items, widget.NewFormItem("Steps", p.stepsEditor(t.ID)))
	}
	d := dialog.NewForm(name, "Save", "Cancel", items, func(ok bool) {
		if !ok {
			return
		}
		t.Title, t.Notes = title.Text, notes.Text
		t.ProjectID = ids[proj.Selected]
		t.Priority = prio.SelectedIndex()
		if t.Priority < 0 {
			t.Priority = 0
		}
		t.EstimatePomos = atoi(est.Text, 0)
		t.DueAt = time.Time{}
		if date.Date != nil {
			dd := *date.Date
			h, m := 23, 59
			if s := strings.TrimSpace(tm.Text); s != "" {
				pt, err := time.Parse("15:04", s)
				if err != nil {
					showErr(p.u.w, fmt.Errorf("due time must look like 14:30"))
					return
				}
				h, m = pt.Hour(), pt.Minute()
			}
			t.DueAt = time.Date(dd.Year(), dd.Month(), dd.Day(), h, m, 0, 0, time.Local)
		}
		switch repeat.SelectedIndex() {
		case 1:
			t.Recurrence = tasks.RecurDaily
		case 2:
			t.Recurrence = tasks.RecurWeekdays
		case 3:
			base := t.DueAt
			if base.IsZero() {
				base = time.Now()
			}
			t.Recurrence = fmt.Sprintf("weekly:%d", int(base.Weekday()))
		case 4:
			t.Recurrence = "every:" + strings.TrimSpace(every.Text)
		default:
			t.Recurrence = ""
		}
		_, err := p.u.svc.SaveTask(t)
		showErr(p.u.w, err)
	}, p.u.w)
	d.Resize(fyne.NewSize(540, 640))
	d.Show()
}

func (p *tasksPage) projectsDialog() {
	projects, _ := p.u.svc.Projects()
	box := container.NewVBox()
	var d dialog.Dialog
	for _, pr := range projects {
		pr := pr
		name := widget.NewEntry()
		name.SetText(pr.Name)
		arch := widget.NewCheck("Archived", nil)
		arch.SetChecked(pr.Archived)
		save := widget.NewButtonWithIcon("", theme.DocumentSaveIcon(), func() {
			pr.Name, pr.Archived = name.Text, arch.Checked
			_, err := p.u.svc.SaveProject(pr)
			showErr(p.u.w, err)
		})
		del := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
			showErr(p.u.w, p.u.svc.DeleteProject(pr.ID))
			d.Hide()
		})
		box.Add(container.NewBorder(nil, nil, nil, container.NewHBox(arch, save, del), name))
	}
	newName := widget.NewEntry()
	newName.SetPlaceHolder("New project name")
	add := widget.NewButtonWithIcon("Add", theme.ContentAddIcon(), func() {
		if _, err := p.u.svc.SaveProject(model.Project{Name: newName.Text}); err != nil {
			showErr(p.u.w, err)
			return
		}
		d.Hide()
	})
	box.Add(container.NewBorder(nil, nil, nil, add, newName))
	d = dialog.NewCustom("Projects", "Close", container.NewVScroll(box), p.u.w)
	d.Resize(fyne.NewSize(520, 420))
	d.Show()
}

// stepsEditor lists a task's steps with tick boxes and delete buttons, and
// a field to add one. Changes are saved straight away.
func (p *tasksPage) stepsEditor(taskID int64) fyne.CanvasObject {
	box := container.NewVBox()
	entry := widget.NewEntry()
	entry.SetPlaceHolder("Add a step and press Enter")
	var fill func()
	fill = func() {
		box.RemoveAll()
		steps, err := p.u.svc.Subtasks(taskID)
		showErr(p.u.w, err)
		for _, st := range steps {
			st := st
			txt := newStrikeText()
			txt.set(st.Title, st.Done)
			c := widget.NewCheck("", func(on bool) {
				txt.set(st.Title, on)
				showErr(p.u.w, p.u.svc.SetSubtaskDone(st.ID, on))
			})
			c.Checked = st.Done
			x := widget.NewButtonWithIcon("", theme.ContentClearIcon(), func() {
				showErr(p.u.w, p.u.svc.DeleteSubtask(st.ID))
				fill()
			})
			x.Importance = widget.LowImportance
			box.Add(container.NewBorder(nil, nil, c, x, txt))
		}
		box.Add(entry)
	}
	entry.OnSubmitted = func(s string) {
		if _, err := p.u.svc.AddSubtask(taskID, s); err != nil {
			showErr(p.u.w, err)
			return
		}
		entry.SetText("")
		fill()
		p.u.w.Canvas().Focus(entry)
	}
	fill()
	return box
}
