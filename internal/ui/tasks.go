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
	"nogame/internal/stats"
	"nogame/internal/tasks"
)

// The Tasks page has three views:
//
//   - Daily tasks repeat on chosen days of the week. Each day they start
//     unticked; ticking one records it as done for that day.
//   - To-dos are done once and may have a due date.
//   - History lists what happened each day: tasks done, daily tasks left
//     unticked and to-dos not done by their due date.
const (
	viewDaily   = "Daily tasks"
	viewTodos   = "To-dos"
	viewHistory = "History"
)

// historyDays is how far back the History view goes.
const historyDays = 60

type tasksPage struct {
	subs *subtaskView // the tasks' sub-tasks (subtaskui.go)
	u    *UI
	root fyne.CanvasObject

	view     *viewTabs
	pick     quickPickers // under the add field (quickpick.go)
	quick    *keyEntry
	hint     *widget.Label
	addArea  fyne.CanvasObject
	sort     *sortable // task rows; drag to reorder
	rows     *rowCache
	history  *fyne.Container
	histView *container.Scroll
	footer   *widget.Label
	showDone *kbCheck // To-dos: list the completed ones too

	shown     []model.Task
	open      int              // how many of shown are open; the completed ones follow
	doneToday map[int64]bool   // daily tasks ticked off today
	week      map[int64][2]int // daily tasks: days done / days on, over the last 7 days
	current   int64            // the timer's task, its sub-tasks open
	panel     fyne.CanvasObject
}

func newTasksPage(u *UI) *tasksPage {
	p := &tasksPage{u: u}
	p.subs = newSubtaskView(u, p.refresh)
	// Defaults are set before callbacks are attached: SetSelected fires
	// OnChanged, and the page is not fully built yet.
	p.view = newViewTabs([]string{viewDaily, viewTodos, viewHistory}, []fyne.Resource{theme.ViewRefreshIcon(), theme.ListIcon(), theme.HistoryIcon()})
	p.view.SetSelected(viewTodos)
	p.view.OnChanged = func(string) {
		p.quick.SetText("")
		p.refresh()
	}

	p.quick = newKeyEntry(u.typedKey)
	p.quick.OnSubmitted = func(s string) { p.addTask(s) }
	addBtn := newButtonWithIcon("Add", theme.ContentAddIcon(), func() { p.addTask(p.quick.Text) })
	addBtn.Importance = widget.HighImportance
	p.hint = widget.NewLabel("")
	p.hint.Importance = widget.LowImportance
	p.hint.Wrapping = fyne.TextWrapWord
	// While typing, the hint becomes a preview of the task.
	p.quick.OnChanged = func(s string) {
		p.updateHint()
		p.offerTags()
	}
	p.addArea = container.NewVBox(container.NewBorder(nil, nil, nil, addBtn, p.quick), p.buildPickers(), p.hint)

	p.rows = newRowCache()
	p.sort = newSortable(p.canReorder, func(keys []int64, id int64, to int) {
		// Only the open ones are reordered (see dropRange): the completed
		// ones keep their places in the saved order.
		showErr(u.w, u.svc.MoveTaskTo(keys[:min(p.open, len(keys))], id, to))
	})
	p.sort.limit = p.dropRange
	p.history = container.NewVBox()
	p.histView = container.NewVScroll(container.NewPadded(p.history))
	p.footer = widget.NewLabel("")
	p.footer.Importance = widget.LowImportance
	p.showDone = newCheck("Show completed", func(bool) { p.refresh() })

	top := container.NewVBox(p.view.obj, p.addArea)
	bottom := container.NewBorder(nil, nil, nil, p.showDone, p.footer)
	p.panel = glass(container.NewBorder(top, bottom, nil, nil, container.NewStack(p.sort.scroll, p.histView)))
	p.root = u.newPageFrame("Tasks", "Daily tasks repeat on the days you pick; to-dos are done once.", u.helpButton("tasks"), p.panel)
	return p
}

func (p *tasksPage) content() fyne.CanvasObject { return p.root }

const (
	dailySyntax = "*daily  *weekdays  *weekends  *mon *wed *fri  (every day if none)   ~N pomodoros"
	todoSyntax  = "today/tomorrow/fri/next week/in 3 days/2026-10-31   9am/14:30   !1–!3 priority   ~N pomodoros"
)

// updateHint shows the syntax for the view, or a preview of what the text
// being typed will add.
func (p *tasksPage) updateHint() {
	s := strings.TrimSpace(p.quick.Text)
	if p.view.Selected == viewDaily {
		p.quick.SetPlaceHolder("Add a daily task, e.g. Stretch, or Gym *mon *thu")
	} else {
		p.quick.SetPlaceHolder("Add a to-do, e.g. Essay draft fri ~2")
	}
	if s == "" {
		p.hint.Importance = widget.LowImportance
		if p.view.Selected == viewDaily {
			p.hint.SetText(dailySyntax)
		} else {
			p.hint.SetText(todoSyntax)
		}
		return
	}
	parsed, err := p.u.svc.QuickAddPreview(s)
	if err != nil {
		p.hint.Importance = widget.DangerImportance
		p.hint.SetText(capitalize(err.Error()))
		return
	}
	if p.view.Selected == viewDaily && parsed.Recurrence == "" {
		parsed.Recurrence, parsed.Due = tasks.RecurDaily, time.Time{}
	}
	p.hint.Importance = widget.LowImportance
	p.hint.SetText(previewText(parsed, p.u.svc.Now()))
}

// addTask adds a daily task in the Daily view (every day unless the text
// names days) and a to-do in the To-dos view; a to-do written with a
// repeat becomes a daily task, and the view follows it.
func (p *tasksPage) addTask(s string) {
	if strings.TrimSpace(s) == "" {
		return
	}
	add := p.u.svc.QuickAdd
	if p.view.Selected == viewDaily {
		add = p.u.svc.QuickAddDaily
	}
	t, err := add(s)
	if err != nil {
		showErrAt(p.u.w, "Add the task", err)
		return
	}
	p.quick.SetText("")
	if t.Daily() && p.view.Selected != viewDaily {
		p.view.SetSelected(viewDaily)
	}
	p.u.w.Canvas().Focus(p.quick) // keep typing the next one
}

func (p *tasksPage) refresh() {
	if p.sort.deferRefresh(p.refresh) { // not under a drag
		return
	}
	history := p.view.Selected == viewHistory
	if history {
		p.sort.scroll.Hide()
		p.addArea.Hide()
		p.showDone.Hide()
		p.histView.Show()
		p.refreshHistory()
		return
	}
	p.histView.Hide()
	p.sort.scroll.Show()
	p.addArea.Show()
	p.showDone.Hidden = p.view.Selected != viewTodos
	p.showDone.Refresh()
	p.showPickers()
	p.updateHint()

	svc := p.u.svc
	all, err := svc.Tasks()
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	now := svc.Now()
	titles := make([]string, len(all))
	for i, t := range all {
		titles[i] = t.Title
	}
	p.pick.known = tasks.Tags(titles)
	p.doneToday, _ = svc.DailyDone(now)
	p.week = p.lastWeek(all, now)
	p.shown = p.shown[:0]
	var done []model.Task
	for _, t := range all {
		open := t.Status == model.TaskTodo || t.Status == model.TaskDoing
		switch {
		case p.view.Selected == viewDaily && t.Daily():
			p.shown = append(p.shown, t)
		case p.view.Selected == viewTodos && !t.Daily() && open:
			p.shown = append(p.shown, t)
		case p.view.Selected == viewTodos && !t.Daily() && t.Status == model.TaskDone && p.showDone.Checked:
			done = append(done, t)
		}
	}
	p.open = len(p.shown)
	sort.SliceStable(done, func(i, j int) bool { return done[i].CompletedAt.After(done[j].CompletedAt) })
	p.shown = append(p.shown, done...)

	keys := make([]int64, len(p.shown))
	objs := make([]fyne.CanvasObject, len(p.shown))
	ids := make([]int64, len(p.shown))
	for i, t := range p.shown {
		ids[i] = t.ID
	}
	p.current = p.u.svc.Focus().WorkTask()
	p.subs.load(ids, p.current)
	p.rows.begin()
	for i, t := range p.shown {
		t := t
		keys[i] = t.ID
		objs[i] = p.rows.get(t.ID, p.rowSig(t, now), func() fyne.CanvasObject { return p.taskRow(t, now) })
	}
	p.rows.end()
	p.sort.set(keys, objs)
	p.subs.focusField()

	switch p.view.Selected {
	case viewDaily:
		today := 0
		ticked := 0
		for _, t := range p.shown {
			if tasks.OnDay(t.Recurrence, now.Weekday()) {
				today++
				if p.doneToday[t.ID] {
					ticked++
				}
			}
		}
		if len(p.shown) == 0 {
			p.footer.SetText("No daily tasks yet. Add one above, e.g. Stretch *daily or Gym *mon *thu.")
		} else {
			p.footer.SetText(fmt.Sprintf("%s · %d of %d done today", plural(len(p.shown), "daily task"), ticked, today))
		}
	default:
		if len(p.shown) == 0 {
			p.footer.SetText("No to-dos. Add one above.")
		} else {
			p.footer.SetText(plural(p.open, "open to-do"))
		}
	}
}

// lastWeek counts, for each daily task, the days it was on and the days
// it was done over the last 7 days (today included).
func (p *tasksPage) lastWeek(all []model.Task, now time.Time) map[int64][2]int {
	out := map[int64][2]int{}
	hist, _ := p.u.svc.TaskHistory(7)
	done := map[string]bool{}
	for _, e := range hist {
		if e.Daily && e.Status == model.LogDone {
			done[fmt.Sprint(e.TaskID, e.Day)] = true
		}
	}
	for _, t := range all {
		if !t.Daily() {
			continue
		}
		var c [2]int
		for i := 0; i < 7; i++ {
			d := now.AddDate(0, 0, -i)
			y, m, dd := d.Date()
			end := stats.StartOfDay(time.Date(y, m, dd+1, 12, 0, 0, 0, d.Location())) // not 00:00: it may not exist
			if !tasks.OnDay(t.Recurrence, d.Weekday()) || !t.CreatedAt.Before(end) {
				continue
			}
			c[1]++
			if done[fmt.Sprint(t.ID, d.Format("2006-01-02"))] {
				c[0]++
			}
		}
		out[t.ID] = c
	}
	return out
}

// canReorder: daily tasks and to-dos keep your own order.
func (p *tasksPage) canReorder() bool { return p.view.Selected != viewHistory }

// dropRange is where a held task may go: an open one among the open ones.
// The completed to-dos (with "Show completed") follow them, latest first
// whatever the saved order, so one of those stays where it is.
func (p *tasksPage) dropRange(id int64) (first, last int) {
	for i, t := range p.shown {
		if t.ID == id && i >= p.open {
			return i, i
		}
	}
	return 0, max(p.open-1, 0)
}

// rowSig is everything a task row shows, so unchanged rows are reused.
// The date and whether the task is overdue are part of it: "Tomorrow"
// must become "Today" after midnight, and a task turns overdue when its
// due time passes.
func (p *tasksPage) rowSig(t model.Task, now time.Time) string {
	overdue := !t.DueAt.IsZero() && t.DueAt.Before(now)
	return fmt.Sprintf("%s|%d|%s|%v|%d|%s|%s|%v|%s|%v|%v|%s|%v", t.Title, t.Priority, t.Status, t.DueAt.Unix(), t.EstimatePomos,
		t.Recurrence, t.Notes, t.CompletedAt.Unix(), p.subs.sig(t.ID), p.doneToday[t.ID], p.week[t.ID],
		now.Format("2006-01-02"), overdue)
}

// taskRow: [grip][check] title / details ............ [focus][edit][delete].
// Drag the row's background to reorder.
func (p *tasksPage) taskRow(t model.Task, now time.Time) fyne.CanvasObject {
	done := t.Status == model.TaskDone
	if t.Daily() {
		done = p.doneToday[t.ID]
	}
	// The row lights while the pointer is over it (see styleTaskRow).
	bg := canvas.NewRectangle(color.Transparent)
	rounded(bg, 6)
	isHeld, lit := false, false
	hov := p.sort.hover(t.ID, func(on bool) { lit = on; styleTaskRow(bg, isHeld, lit) })
	check := newHoverCheck(hov)
	check.SetChecked(done)
	check.OnChanged = func(on bool) {
		if on {
			p.u.completeTask(t)
		} else {
			p.u.reopenTask(t.ID)
		}
	}
	onToday := !t.Daily() || tasks.OnDay(t.Recurrence, now.Weekday())
	if !onToday && !done {
		check.Disable() // not one of its days
	}
	// The title leads the row; its details sit quieter under it.
	title := newStrikeText().emphasis(taskTitleSize(), !done)
	title.set(t.Title, done && !t.Daily())
	var head fyne.CanvasObject = title
	if t.Priority > 0 {
		head = container.NewBorder(nil, nil, container.NewCenter(priorityChip(t.Priority)), nil, title)
	}

	var parts []string
	if t.Daily() {
		parts = append(parts, tasks.DescribeRecurrence(t.Recurrence))
		if !onToday {
			parts = append(parts, "not today")
		}
		if w := p.week[t.ID]; w[1] > 0 {
			parts = append(parts, fmt.Sprintf("done %d of %d in the last 7 days", w[0], w[1]))
		}
	} else if done {
		parts = append(parts, "done "+lowerDay(relDay(t.CompletedAt, now)))
	} else if !t.DueAt.IsZero() {
		due := "due " + lowerDay(dueText(t.DueAt, now))
		if n := dayNumber(t.DueAt) - dayNumber(now); n == 0 || n == 1 {
			parts = append(parts, due) // "due today 17:00" says it all
		} else {
			parts = append(parts, daysLeft(t.DueAt, now), due)
		}
	}
	if t.EstimatePomos > 0 {
		parts = append(parts, "~"+plural(t.EstimatePomos, "pomodoro"))
	}
	if t.Notes != "" {
		parts = append(parts, strings.SplitN(t.Notes, "\n", 2)[0])
	}
	// The details are muted ink (red when late), as on Home, flush with
	// the title. A row without any is as tall, its title level with the box.
	ink := cMuted()
	if !done && !t.Daily() && !t.DueAt.IsZero() && dayNumber(t.DueAt) < dayNumber(now) {
		ink = blockInk // late
	}
	metaTxt := canvas.NewText(strings.Join(parts, "  ·  "), ink)
	metaTxt.TextSize = theme.CaptionTextSize() + 1
	meta := newFitLabel(false, metaTxt)
	text := container.NewVBox(head, meta.obj)
	if len(parts) == 0 {
		text = container.New(midLayout{h: text.MinSize().Height}, head)
	}

	btn := func(name string, icon fyne.Resource, tap func()) *hoverButton {
		b := newHoverButton(hov, icon, tap)
		b.name = name + " " + t.Title
		b.Importance = widget.LowImportance
		return b
	}
	buttons := container.NewHBox()
	for _, o := range p.subs.controls(t.ID, p.current, done, func(name, text string, icon fyne.Resource, tap func()) fyne.CanvasObject {
		b := btn(name+" of", icon, tap)
		subtaskButton(&b.Button, text)
		return b
	}) {
		buttons.Add(o)
	}
	if !done {
		buttons.Add(btn("Focus on", theme.MediaPlayIcon(), func() { p.u.svc.FocusStartNow(t.ID); p.u.showPage(pageDash) }))
	}
	buttons.Add(btn("Edit", theme.DocumentCreateIcon(), func() { p.editDialog(t) }))
	buttons.Add(btn("Delete", theme.DeleteIcon(), func() { p.u.deleteTask(t, p.toastSpot) })) // offers Undo

	grip := newRowGrip()
	held := func(on bool) {
		isHeld = on
		styleTaskRow(bg, isHeld, lit)
		grip.setHeld(on)
	}
	// Room inside the outline, so it doesn't touch the details or the
	// grip's dots; a little more below, where the details sit lowest.
	line := container.NewBorder(nil, nil, container.NewHBox(grip, check), buttons, text)
	var content fyne.CanvasObject = line
	if b := p.subs.block(t.ID, subtaskIndent); b != nil {
		content = container.NewVBox(line, b)
	}
	return p.sort.litRow(hov, bg, held, container.New(layout.NewCustomPaddedLayout(rowPadTop, rowPadBottom, rowPadLeft, 0), content))
}

// taskTitleSize is a Tasks page row's title size: a step over the text.
func taskTitleSize() float32 { return theme.TextSize() + 2 }

// The room inside a Tasks page row: above and below its line, and on the
// left of the grip.
const rowPadTop, rowPadBottom, rowPadLeft = 4, 6, 6

// styleTaskRow outlines a Tasks page row in the accent while the pointer
// is over it, as when it is held; holding it fills it a little more.
func styleTaskRow(bg *canvas.Rectangle, held, lit bool) {
	styleRow(bg, false, held)
	if lit && !held {
		bg.FillColor = accentA(0x40)
		bg.StrokeColor, bg.StrokeWidth = accent(), 2
		bg.Refresh()
	}
}

// midLayout centres its one object down its height, which is at least h.
type midLayout struct{ h float32 }

func (m midLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	h := objs[0].MinSize().Height
	objs[0].Move(fyne.NewPos(0, (size.Height-h)/2))
	objs[0].Resize(fyne.NewSize(size.Width, h))
}

func (m midLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	s := objs[0].MinSize()
	return fyne.NewSize(s.Width, max(s.Height, m.h))
}

// priorityNames name a task's priority, 1 to 3.
var priorityNames = []string{"", "Low", "Medium", "High"}

// priorityChip is a task's priority as a small pill: High in the error
// colour, Medium in the warning one, Low grey.
func priorityChip(pr int) fyne.CanvasObject {
	ink := map[int]fyne.ThemeColorName{1: theme.ColorNamePlaceHolder, 2: theme.ColorNameWarning, 3: theme.ColorNameError}[pr]
	c := theme.Color(ink)
	r, g, b, _ := c.RGBA()
	bg := canvas.NewRectangle(color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 0x30})
	if pr == 3 {
		c = blockInk // the error red is under 4.5:1 on its own tint
	}
	rounded(bg, 8)
	t := canvas.NewText(priorityNames[pr], c)
	t.TextSize = theme.CaptionTextSize()
	t.TextStyle.Bold = true
	return container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(1, 1, 7, 7), t))
}

// ---------------------------------------------------------------- history

// refreshHistory lists the last historyDays days, newest first: each day
// with what was done and what was missed.
func (p *tasksPage) refreshHistory() {
	svc := p.u.svc
	entries, err := svc.TaskHistory(historyDays)
	if err != nil {
		showErrAt(p.u.w, "Show the history", err)
		return
	}
	now := svc.Now()
	p.history.RemoveAll()
	doneIcon := theme.NewColoredResource(theme.ConfirmIcon(), theme.ColorNameSuccess)
	missedIcon := theme.NewColoredResource(theme.CancelIcon(), theme.ColorNameError)
	var nDone, nMissed int
	for i := 0; i < len(entries); {
		day := entries[i].Day
		j := i
		var done, missed int
		for ; j < len(entries) && entries[j].Day == day; j++ {
			if entries[j].Status == model.LogDone {
				done++
			} else {
				missed++
			}
		}
		nDone, nMissed = nDone+done, nMissed+missed
		d, _ := time.ParseInLocation("2006-01-02", day, now.Location())
		head := widget.NewLabelWithStyle(relDay(d, now), fyne.TextAlignLeading, headingStyle)
		sum := widget.NewLabel(fmt.Sprintf("%d done · %d missed", done, missed))
		sum.Importance = widget.LowImportance
		p.history.Add(container.NewHBox(head, sum))
		for _, e := range entries[i:j] {
			icon, what := doneIcon, "done "+e.At.Format("15:04")
			if e.Status == model.LogMissed {
				icon, what = missedIcon, "not done"
				if !e.Daily {
					what = "not done by its due date"
				}
			}
			kind := "To-do"
			if e.Daily {
				kind = "Daily"
			}
			detail := widget.NewLabel(kind + " · " + what)
			detail.Importance = widget.LowImportance
			title := widget.NewLabel(e.Title)
			title.Truncation = fyne.TextTruncateEllipsis
			p.history.Add(container.NewBorder(nil, nil, widget.NewIcon(icon), detail, title))
		}
		i = j
	}
	if len(entries) == 0 {
		l := widget.NewLabel("Nothing recorded yet. Tasks you tick off appear here, and so do daily tasks left unticked at the end of a day and to-dos not done by their due date.")
		l.Wrapping = fyne.TextWrapWord
		l.Importance = widget.LowImportance
		p.history.Add(l)
	}
	p.history.Refresh()
	p.footer.SetText(fmt.Sprintf("Last %d days: %d done · %d missed", historyDays, nDone, nMissed))
}

// ---------------------------------------------------------------- editing

// weekOrderMonFirst lists weekdays Monday first, for the day toggles.
var weekOrderMonFirst = []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday}

func (p *tasksPage) editDialog(t model.Task) {
	opened := t // as the dialog shows it: saving checks it wasn't changed elsewhere since
	title := newEntry()
	title.SetText(t.Title)
	notes := newMultiLineEntry()
	notes.SetText(t.Notes)
	notes.SetMinRowsVisible(3)
	est := intEntry(t.EstimatePomos)
	items := []*widget.FormItem{
		widget.NewFormItem("Title", title),
		widget.NewFormItem("Notes", notes),
	}

	// A daily task picks its days; a to-do its priority and due date.
	var dayChecks []*kbCheck
	prio := widget.NewSelect([]string{"None", "Low", "Medium", "High"}, nil)
	date := newKeyDateEntry()
	tm := newEntry()
	if t.Daily() {
		days, _ := tasks.Days(t.Recurrence)
		row := container.NewHBox()
		for _, wd := range weekOrderMonFirst {
			c := newCheck(tasks.DayNames[wd], nil)
			c.SetChecked(days[wd])
			dayChecks = append(dayChecks, c)
			row.Add(c)
		}
		items = append(items, widget.NewFormItem("Days", row))
	} else {
		prio.SetSelectedIndex(t.Priority)
		tm.SetPlaceHolder("HH:MM (optional)")
		if !t.DueAt.IsZero() {
			d := t.DueAt
			date.SetDate(&d)
			if !(d.Hour() == 23 && d.Minute() == 59) {
				tm.SetText(d.Format("15:04"))
			}
		}
		items = append(items,
			widget.NewFormItem("Priority", prio),
			widget.NewFormItem("Due date", date),
			widget.NewFormItem("Due time", tm))
	}
	items = append(items, widget.NewFormItem("Estimate (pomodoros)", est))
	if t.ID != 0 { // steps are saved as they are edited
		items = append(items, widget.NewFormItem("Sub-tasks", p.stepsEditor(t.ID)))
	}
	name := "Edit to-do"
	if t.Daily() {
		name = "Edit daily task"
	}
	// Saving checks the fields: a mistake keeps the dialog open with what
	// was typed, and says what is wrong.
	d := newForm(name, "Save", "Cancel", items, nil, p.u.w)
	d.check = func() error {
		// Edit the task as it is now, not the copy the dialog was opened
		// with: rows are reused, so that copy may be old, and saving it would
		// undo a reorder or re-arm a reminder already shown. Only the fields
		// of the dialog change.
		if t.ID != 0 {
			now, err := p.u.svc.Task(t.ID)
			if err != nil {
				return err
			}
			t = now
		}
		t.Title, t.Notes = title.Text, notes.Text
		t.EstimatePomos = atoi(est.Text, 0)
		if t.Daily() {
			var days [7]bool
			for i, wd := range weekOrderMonFirst {
				days[wd] = dayChecks[i].Checked
			}
			if days == [7]bool{} {
				return fmt.Errorf("a daily task needs at least one day")
			}
			t.Recurrence = tasks.RuleFor(days)
		} else {
			t.Priority = max(prio.SelectedIndex(), 0)
			t.DueAt = time.Time{}
			if date.Date != nil {
				dd := *date.Date
				h, m := 23, 59
				if s := strings.TrimSpace(tm.Text); s != "" {
					pt, err := time.Parse("15:04", s)
					if err != nil {
						return fmt.Errorf("due time must look like 14:30")
					}
					h, m = pt.Hour(), pt.Minute()
				}
				t.DueAt = time.Date(dd.Year(), dd.Month(), dd.Day(), h, m, 0, 0, time.Local)
			}
		}
		// Changed in Voxel Study while the dialog was open: its change stands (open it again).
		_, err := p.u.svc.SaveTaskOver(opened, t)
		return err
	}
	d.Resize(fyne.NewSize(560, 1)) // as tall as its content
	d.Show()
}

// stepsEditor lists a task's steps with tick boxes and delete buttons, and
// a field to add one. Changes are saved straight away.
func (p *tasksPage) stepsEditor(taskID int64) fyne.CanvasObject {
	box := container.NewVBox()
	entry := newEntry()
	entry.SetPlaceHolder("Add a sub-task and press Enter")
	var fill func()
	fill = func() {
		box.RemoveAll()
		steps, err := p.u.svc.Subtasks(taskID)
		showErrAt(p.u.w, "Show the sub-tasks", err)
		for _, st := range steps {
			st := st
			txt := newStrikeText()
			txt.set(st.Title, st.Done)
			c := newCheck("", func(on bool) {
				txt.set(st.Title, on)
				showErr(p.u.w, p.u.svc.SetSubtaskDone(st.ID, on))
			})
			c.Checked = st.Done
			x := newIconButton("Remove sub-task", theme.ContentClearIcon(), func() {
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
			showErrAt(p.u.w, "Add the sub-task", err)
			return
		}
		entry.SetText("")
		fill()
		p.u.w.Canvas().Focus(entry)
	}
	fill()
	return box
}

// toastSpot puts the Undo bar inside the task panel, at its bottom.
func (p *tasksPage) toastSpot(bar fyne.Size) fyne.Position {
	o := fyne.CurrentApp().Driver().AbsolutePositionForObject(p.panel)
	s := p.panel.Size()
	return o.AddXY((s.Width-bar.Width)/2, s.Height-bar.Height-12)
}
