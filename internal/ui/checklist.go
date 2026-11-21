package ui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/tasks"
)

// The Home page task list is kept simple: today's daily tasks and the
// to-dos, each with a tick box, its title and, for a to-do with a due
// date, how many days are left. Drag a row to reorder; the target button
// makes a task the current one (the timer records time for it). Details
// are edited on the Tasks page.

// Home's task panel: some room under the field.
const taskFieldGap = 8

// panelTitleText is the size of Home's panel titles (Tasks, Notes,
// Sounds): the same for all, well above body text, as the clock's date.
const panelTitleText = 19

// panelTitle is a Home panel's title, in capitals, in the middle of its
// row's height. It is drawn text, not a Label in a theme override: Fyne
// remakes the renderers of a panel hidden a while, and a remade Label's
// text forgets the override, so Sounds' title (hidden at first) shrank.
func panelTitle(text string) fyne.CanvasObject {
	t := canvas.NewText(strings.ToUpper(text), cInk())
	t.TextSize = panelTitleText
	t.TextStyle = headingStyle
	pad := theme.InnerPadding() // where a Label's text starts
	return container.New(layout.NewCustomPaddedLayout(0, 0, pad, pad), t)
}

func (p *dashPage) buildChecklist() fyne.CanvasObject {
	title := panelTitle("Tasks")
	manage := newIconButton("Open the Tasks page", theme.MenuIcon(), func() { p.u.showPage(pageTasks) })
	manage.Importance = widget.LowImportance
	head := container.NewBorder(nil, nil, nil, manage, title)

	p.rowCache = newRowCache()
	p.sort = newSortable(p.canReorder, func(keys []int64, id int64, to int) {
		showErr(p.u.w, p.u.svc.MoveTaskTo(keys, id, to))
	})
	p.sort.limit = p.dropRange

	p.doneBar = newChart(fyne.NewSize(100, 8), nil)
	p.doneLbl = widget.NewLabelWithStyle("0/0", fyne.TextAlignTrailing, headingStyle)

	// Enter adds the task; the field is the only way to add one here.
	p.addEntry = newKeyEntry(p.u.typedKey)
	p.addEntry.SetPlaceHolder("Create new task")
	p.addEntry.OnSubmitted = func(string) { p.addTask() }
	p.addHint = widget.NewLabel("")
	p.addHint.Wrapping = fyne.TextWrapWord
	p.addHint.Hide()
	p.addEntry.OnChanged = p.previewAdd

	p.doneRow = container.NewBorder(nil, nil, nil, p.doneLbl, p.doneBar)
	bottom := container.New(layout.NewCustomPaddedLayout(0, taskFieldGap, 0, 0), container.NewVBox(
		p.doneRow,
		p.addEntry,
		p.addHint,
	))
	return glassTop(container.NewBorder(head, bottom, nil, nil, p.sort.scroll), titledPadTop)
}

// ---------------------------------------------------------------- preview

// previewText describes a parsed quick-add, e.g. "Adds to-do “Essay” ·
// due Fri 17 Oct · 2 days left · 3 pomodoros" or "Adds daily task
// “Stretch” · every day".
func previewText(t tasks.Parsed, now time.Time) string {
	var parts []string
	if t.Recurrence != "" {
		parts = append(parts, "Adds daily task “"+t.Title+"”", strings.ToLower(tasks.DescribeRecurrence(t.Recurrence)))
	} else {
		parts = append(parts, "Adds to-do “"+t.Title+"”")
		if !t.Due.IsZero() {
			parts = append(parts, "due "+lowerDay(dueText(t.Due, now)), strings.ToLower(daysLeft(t.Due, now)))
		}
	}
	if t.EstimatePomos > 0 {
		parts = append(parts, plural(t.EstimatePomos, "pomodoro"))
	}
	if t.Priority > 0 {
		parts = append(parts, []string{"", "low", "medium", "high"}[t.Priority]+" priority")
	}
	return strings.Join(parts, " · ")
}

// lowerDay lower-cases a leading Today/Tomorrow/Yesterday.
func lowerDay(d string) string {
	for _, w := range []string{"Today", "Tomorrow", "Yesterday"} {
		if strings.HasPrefix(d, w) {
			return strings.ToLower(w) + d[len(w):]
		}
	}
	return d
}

// daysLeft is how long a to-do has: "3 days left", "1 day left", "Due
// today", or "2 days late".
func daysLeft(due, now time.Time) string {
	switch n := int(dayNumber(due) - dayNumber(now)); {
	case n > 0:
		return plural(n, "day") + " left"
	case n == 0:
		return "Due today"
	default:
		return plural(-n, "day") + " late"
	}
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
	all, err := svc.Checklist()
	if err != nil {
		showErrAt(p.u.w, "Show the tasks", err)
		return
	}
	now := svc.Now()
	p.items = append(p.items[:0], all...)
	current := svc.Focus().WorkTask() // not one ticked off
	keys := make([]int64, 0, len(p.items))
	objs := make([]fyne.CanvasObject, 0, len(p.items)+1)
	done := 0
	p.rowCache.begin()
	for _, it := range p.items {
		it, cur := it, it.Task.ID == current
		if it.Done {
			done++
		}
		left := p.leftLabel(it, now)
		sig := fmt.Sprintf("%s|%v|%s|%v", it.Task.Title, it.Done, left, cur)
		keys = append(keys, it.Task.ID)
		objs = append(objs, p.rowCache.get(it.Task.ID, sig, func() fyne.CanvasObject { return p.taskRow(it, left, cur) }))
	}
	p.rowCache.end()
	if len(p.items) == 0 {
		l := widget.NewLabel("Nothing here yet. Write a task below.")
		l.Importance = widget.LowImportance
		objs = append(objs, l)
	}
	p.sort.set(keys, objs)

	// With nothing on the list there is no progress to show.
	if len(p.items) == 0 {
		p.doneRow.Hide()
		return
	}
	p.doneRow.Show()
	p.doneLbl.SetText(fmt.Sprintf("%d/%d", done, len(p.items)))
	p.doneBar.setDraw(barLine(float64(done) / float64(len(p.items))))
}

// leftLabel is what a row shows after its title: the days left for an
// open to-do with a due date, nothing otherwise.
func (p *dashPage) leftLabel(it app.ChecklistItem, now time.Time) string {
	t := it.Task
	if t.Daily() || it.Done || t.DueAt.IsZero() {
		return ""
	}
	return daysLeft(t.DueAt, now)
}

// taskRow is one task: [grip][check] title … days left [current]. The
// row's background picks the task up for reordering.
func (p *dashPage) taskRow(it app.ChecklistItem, left string, current bool) fyne.CanvasObject {
	svc, t := p.u.svc, it.Task
	chk := widget.NewCheck("", nil)
	chk.SetChecked(it.Done)
	chk.OnChanged = func(on bool) {
		if on {
			p.u.completeTask(t)
		} else {
			p.u.reopenTask(t.ID)
		}
	}
	txt := newStrikeText()
	txt.set(t.Title, it.Done)

	right := container.NewHBox()
	if left != "" {
		l := canvas.NewText(left, cMuted())
		if strings.HasSuffix(left, "late") {
			l.Color = blockInk // late: the error red is under 4.5:1 over a bright background
		}
		l.TextSize = theme.CaptionTextSize() + 1
		right.Add(container.NewCenter(l))
	}
	cur := newIconButton("Focus on this task", iconTarget, func() {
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
	if it.Done {
		cur.Disable()
	}
	right.Add(cur)

	grip := newRowGrip()
	line := container.NewBorder(nil, nil, container.NewHBox(grip, chk), right, txt)
	bg := canvas.NewRectangle(color.Transparent)
	bg.CornerRadius = 6
	styleRow(bg, current, false)
	held := func(on bool) {
		styleRow(bg, current, on)
		grip.setHeld(on)
	}
	return p.sort.row(t.ID, bg, held, container.New(layout.NewCustomPaddedLayout(1, 1, 2, 2), line))
}

// styleRow colours a row's background: the current task is tinted, a
// task being held is lifted with a stronger outline.
func styleRow(bg *canvas.Rectangle, current, held bool) {
	bg.FillColor, bg.StrokeColor, bg.StrokeWidth = color.Transparent, color.Transparent, 0
	switch {
	case held:
		bg.FillColor = accentA(0x66)
		bg.StrokeColor, bg.StrokeWidth = accent(), 2
	case current:
		bg.FillColor = accentA(0x40)
		bg.StrokeColor, bg.StrokeWidth = accent(), 1
	}
	bg.Refresh()
}

// dropRange is where a held task may go: among its own group. The list
// shows today's daily tasks first, then the to-dos (open ones and those
// done today together, in the saved order), whatever the saved order of
// daily tasks and to-dos, so a task dropped in the other group would jump
// back after the drop.
func (p *dashPage) dropRange(id int64) (first, last int) {
	group := func(it app.ChecklistItem) int {
		if it.Task.Daily() {
			return 0
		}
		return 1
	}
	g := -1
	for _, it := range p.items {
		if it.Task.ID == id {
			g = group(it)
		}
	}
	first, last = -1, -1
	for i, it := range p.items {
		if group(it) == g {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 { // not listed: no limit
		return 0, len(p.items) - 1
	}
	return first, last
}

// canReorder: the Home list can always be put in your own order.
func (p *dashPage) canReorder() bool { return true }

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
