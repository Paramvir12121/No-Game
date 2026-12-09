package ui

import (
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"

	"nogame/internal/model"
)

// The mini timer's task list: today's tasks, dropped down from the task
// line (or above the timer, near the bottom of the screen). Daily tasks
// and to-dos on two tabs, ticked off here; the current task highlighted,
// with its sub-tasks to tick; a target on each to make it current; a
// field to add one; and today's focus against the goal at the foot.

// miniListH is the list's height, under (or over) the timer.
const miniListH = 272

type miniList struct {
	m       *miniTimer
	daily   bool // the Daily tab is shown (else To-dos)
	picked  bool // a tab was chosen (else the one with tasks left is shown)
	dailyT  *miniChip
	todoT   *miniChip
	count   *canvas.Text // "2 of 5 done"
	rows    *fyne.Container
	scroll  *container.Scroll
	add     *keyEntry
	today   *canvas.Text
	goal    *miniBar
	obj     *fyne.Container
	checks  []*kbCheck // the rows' ticks, for tests
	targets []*miniButton
	subs    []*kbCheck
	toggles map[int64]*miniButton // each task's show-or-hide of its sub-tasks, for tests
	// Which tasks show their sub-tasks: those opened, and the current task
	// unless closed.
	opened, closed map[int64]bool
}

func newMiniList(m *miniTimer) *miniList {
	l := &miniList{m: m, daily: true, opened: map[int64]bool{}, closed: map[int64]bool{}}
	tabOn := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1f}
	l.dailyT = newMiniChip(m, "Daily", tabOn, func() { l.show(true) })
	l.todoT = newMiniChip(m, "To-dos", tabOn, func() { l.show(false) })
	l.count = canvas.NewText("", cMuted())
	l.count.TextSize = theme.CaptionTextSize()
	head := container.NewBorder(nil, nil, miniSeg(l.dailyT, l.todoT), container.NewCenter(l.count))

	l.rows = container.New(&miniRowsLayout{})
	l.scroll = container.NewVScroll(l.rows)

	l.add = newEntry()
	l.add.OnSubmitted = l.addTask
	l.today = canvas.NewText("", cMuted())
	l.today.TextSize = theme.CaptionTextSize()
	l.goal = newMiniBar(3, color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x14})
	foot := container.NewVBox(l.add,
		container.New(layout.NewCustomPaddedLayout(2, 0, 4, 4), container.NewBorder(nil, nil, l.today, nil, container.New(&miniBarFill{}, l.goal.obj))))

	l.obj = container.New(layout.NewCustomPaddedLayout(8, 10, 8, 8),
		container.NewBorder(container.New(layout.NewCustomPaddedLayout(0, 4, 4, 4), head), foot, nil, nil, l.scroll))
	return l
}

// miniBarFill centres a bar in height, across the width it has.
type miniBarFill struct{}

func (miniBarFill) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		h := o.MinSize().Height
		o.Move(fyne.NewPos(8, (size.Height-h)/2))
		o.Resize(fyne.NewSize(max(size.Width-8, 0), h))
	}
}

func (miniBarFill) MinSize(objs []fyne.CanvasObject) fyne.Size {
	s := fyne.NewSize(20, 0)
	for _, o := range objs {
		s.Height = max(s.Height, o.MinSize().Height)
	}
	return s
}

// show shows the Daily tab (daily) or To-dos.
func (l *miniList) show(daily bool) {
	l.daily, l.picked = daily, true
	l.refresh()
}

// addTask adds what was typed to the tab shown: a daily task or a to-do.
func (l *miniList) addTask(text string) {
	if text = strings.TrimSpace(text); text == "" {
		return
	}
	svc := l.m.u.svc
	var err error
	if l.daily {
		_, err = svc.QuickAddDaily(text)
	} else {
		_, err = svc.QuickAdd(text)
	}
	if err != nil {
		l.m.showErr(err)
		return
	}
	l.add.SetText("")
	l.refresh()
}

// refresh makes the list again from today's tasks.
func (l *miniList) refresh() {
	m := l.m
	svc := m.u.svc
	items, err := svc.Checklist()
	if err != nil {
		items = nil
	}
	fs := svc.Focus()
	current := fs.TaskID
	now := svc.Now()

	// With no tab chosen, show the one that has tasks left, daily first.
	if !l.picked {
		left := func(daily bool) bool {
			for _, it := range items {
				if it.Task.Daily() == daily && !it.Done {
					return true
				}
			}
			return false
		}
		l.daily = left(true) || !left(false)
	}
	l.dailyT.setOn(l.daily)
	l.todoT.setOn(!l.daily)
	if l.daily {
		l.add.SetPlaceHolder("Add a daily task")
	} else {
		l.add.SetPlaceHolder("Add a to-do")
	}

	l.checks, l.targets, l.subs = nil, nil, nil
	l.toggles = map[int64]*miniButton{}
	var objs []fyne.CanvasObject
	done, n := 0, 0
	for _, it := range items {
		t := it.Task
		if t.Daily() != l.daily {
			continue
		}
		// The count takes in sub-tasks: each is done, or not, as a task is.
		n++
		if it.Done {
			done++
		}
		subs, _ := svc.Subtasks(t.ID)
		subsDone := 0
		for _, s := range subs {
			n++
			if s.Done || it.Done {
				done++
				subsDone++
			}
		}
		open := l.opened[t.ID] || (t.ID == current && !l.closed[t.ID])
		objs = append(objs, l.taskRow(t, it.Done, t.ID == current, now, len(subs), subsDone, open))
		if open {
			for _, s := range subs {
				objs = append(objs, l.subRow(s, it.Done))
			}
		}
	}
	if n == 0 {
		empty := canvas.NewText("No to-dos for today", cMuted())
		if l.daily {
			empty.Text = "No daily tasks today"
		}
		empty.TextSize = theme.CaptionTextSize() + 1
		objs = append(objs, container.New(layout.NewCustomPaddedLayout(10, 10, 6, 6), empty))
		setText(l.count, "", cMuted())
	} else {
		setText(l.count, itoa(done)+" of "+itoa(n)+" done", cMuted())
	}
	l.rows.Objects = objs
	l.rows.Refresh()

	td, err := svc.Today()
	if err == nil {
		s := "Today " + fmtDur(td.FocusSec)
		frac := float32(0)
		if td.GoalSec > 0 {
			s += " of " + fmtDur(td.GoalSec)
			frac = float32(td.FocusSec) / float32(td.GoalSec)
		}
		setText(l.today, s, cMuted())
		l.goal.set(frac, focusInk)
	}
}

// miniRowH is a task row's height; a sub-task's is a little less.
const (
	miniRowH = 28
	miniSubH = 25
)

// taskRow is one task: its tick, its title (struck through once done),
// when it's due (in red once late), and the target that makes it
// current (lit on the current one, whose row is highlighted).
func (l *miniList) taskRow(t model.Task, done, current bool, now time.Time, nSubs, subsDone int, open bool) fyne.CanvasObject {
	m := l.m
	u := m.u
	check := newCheck("", nil)
	check.Checked = done
	check.OnChanged = func(on bool) {
		if on {
			m.showErr(u.svc.CompleteTask(t.ID))
		} else {
			m.showErr(u.svc.ReopenTask(t.ID))
		}
		m.refresh()
	}
	l.checks = append(l.checks, check)
	title := newStrikeText()
	title.size = theme.TextSize() - 0.5
	title.set(t.Title, done)

	var right []fyne.CanvasObject
	if nSubs > 0 { // its sub-tasks done, and an arrow to show or hide them
		note := canvas.NewText(itoa(subsDone)+"/"+itoa(nSubs), cMuted())
		note.TextSize = theme.CaptionTextSize()
		icon, name := iconChevDown, "Show sub-tasks"
		if open {
			icon, name = iconChevUp, "Hide sub-tasks"
		}
		toggle := newMiniButton(m, name, icon, func() {
			if open {
				l.opened[t.ID], l.closed[t.ID] = false, true
			} else {
				l.opened[t.ID], l.closed[t.ID] = true, false
			}
			l.refresh()
		})
		toggle.small = true
		toggle.ring.Hide()
		rounded(toggle.glow, 6)
		l.toggles[t.ID] = toggle
		right = append(right, container.NewCenter(note), container.NewCenter(toggle.box))
	}
	if !t.DueAt.IsZero() && !done {
		due := canvas.NewText(dueText(t.DueAt, now), cMuted())
		due.TextSize = theme.CaptionTextSize()
		if t.DueAt.Before(now) {
			due.Text, due.Color = "late", blockInk
		}
		right = append(right, container.NewCenter(due))
	}
	if !done {
		target := newMiniButton(m, "Make current", iconTarget, func() {
			u.svc.FocusSetTask(t.ID)
			m.refresh()
		})
		target.small = true
		target.ring.Hide()
		rounded(target.glow, 6)
		if current {
			target.name = "Current task"
		}
		l.targets = append(l.targets, target)
		right = append(right, container.NewCenter(target.box))
	}
	bg := canvas.NewRectangle(color.Transparent)
	if current {
		bg.FillColor = accentA(0x38)
	}
	rounded(bg, 7)
	row := container.NewBorder(nil, nil, container.NewCenter(check), container.NewHBox(right...), title)
	return container.New(&miniFixedH{h: miniRowH}, bg, container.New(layout.NewCustomPaddedLayout(0, 0, 0, 2), row))
}

// subRow is one of the current task's sub-tasks, indented, to tick.
func (l *miniList) subRow(s model.Subtask, taskDone bool) fyne.CanvasObject {
	m := l.m
	check := newCheck("", nil)
	check.Checked = s.Done || taskDone // a done task's are all done
	check.OnChanged = func(on bool) {
		m.showErr(m.u.svc.SetSubtaskDone(s.ID, on))
		m.refresh()
	}
	l.subs = append(l.subs, check)
	title := newStrikeText()
	title.size = theme.TextSize() - 1
	title.set(s.Title, s.Done || taskDone)
	row := container.NewBorder(nil, nil, container.NewCenter(check), nil, title)
	return container.New(&miniFixedH{h: miniSubH}, container.New(layout.NewCustomPaddedLayout(0, 0, 22, 2), row))
}

// miniFixedH stacks its objects at a fixed height.
type miniFixedH struct{ h float32 }

func (f *miniFixedH) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

func (f *miniFixedH) MinSize(objs []fyne.CanvasObject) fyne.Size {
	w := float32(0)
	for _, o := range objs {
		w = max(w, o.MinSize().Width)
	}
	return fyne.NewSize(w, f.h)
}

// miniRowsLayout stacks the rows with no gap, each across the width.
type miniRowsLayout struct{}

func (miniRowsLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	y := float32(0)
	for _, o := range objs {
		h := o.MinSize().Height
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, h))
		y += h
	}
}

func (miniRowsLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for _, o := range objs {
		m := o.MinSize()
		s.Width = max(s.Width, m.Width)
		s.Height += m.Height
	}
	return s
}
