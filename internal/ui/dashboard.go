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
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/focus"
	"nogame/internal/model"
)

// The dashboard floats on the backdrop: a Pomodoro panel and a checklist on
// the right, today's status top-left and a big clock bottom-left.

const allTasksList = "All tasks"

var sortModes = []string{"My order", "Due date", "Priority"}

type dashPage struct {
	u      *UI
	root   *fyne.Container
	board  *board
	panels []*dockPanel
	notes  *widget.Entry
	lock   *navButton

	// Pomodoro panel
	idleView  *fyne.Container
	runView   *fyne.Container
	steppers  []*stepper
	phase     *canvas.Text
	countdown *canvas.Text
	runSub    *widget.Label
	cycle     *chart
	controls  *fyne.Container
	startBtn  *widget.Button
	pauseBtn  *widget.Button
	skipBtn   *widget.Button

	// Checklist panel
	listSel   *widget.Select
	listIDs   map[string]int64
	listID    int64 // -1 = all tasks
	sortMode  int
	sortBtn   *widget.Button
	items     []model.Task
	list      *widget.List
	doneBar   *chart
	doneLbl   *widget.Label
	addEntry  *widget.Entry
	renameBtn *widget.Button

	// Clock
	clock                                          fyne.CanvasObject
	dateFg, dateSh, timeFg, timeSh, taskFg, taskSh *canvas.Text
	ampmFg, ampmSh                                 *canvas.Text
	ampm                                           fyne.CanvasObject
	clockScale                                     float32

	// Status panel
	stats       []*miniStat
	blockStatus *widget.Label
	focusNowBtn *widget.Button
	pauseBlkBtn *widget.Button
	next        *widget.Label
}

// Default arrangement: timer and checklist in a 370px column on the right,
// today's status and notes top-left, the clock bottom-left.
const (
	dashRightW = 370
	dashGap    = boardGap
)

func newDashPage(u *UI) *dashPage {
	p := &dashPage{u: u, listID: -1, listIDs: map[string]int64{}}
	p.board = newBoard()
	p.board.place = dashPlace
	p.board.minSize = p.minBoardSize
	right := func(float32, float32) float32 { return dashRightW }
	left := func(w, _ float32) float32 { return min(480, w-dashRightW-14) }
	tasks := p.board.add("tasks", p.buildChecklist(), right)
	tasks.fill, tasks.fillMin = true, 300
	tasks.resizable(p.board, true, true)
	p.board.add("timer", p.buildPomodoro(), right).resizable(p.board, true, false)
	p.board.add("today", p.buildStatus(), left).resizable(p.board, true, false)
	p.board.add("notes", p.buildNotes(), left).resizable(p.board, true, true)
	p.board.add("clock", p.buildClock(), func(_, m float32) float32 { return max(m, clockBaseW*p.clockScale) })

	// Panels the bottom dock shows and hides (like the reference app).
	p.panels = []*dockPanel{
		{key: "tasks", icon: iconTasksDock, on: true},
		{key: "timer", icon: iconTomato, on: true},
		{key: "today", icon: theme.CalendarIcon(), on: true},
		{key: "notes", icon: theme.DocumentCreateIcon(), on: false},
		{key: "clock", icon: iconBreak, on: true},
	}
	saved := map[string]bool{}
	u.svc.LoadPref("dash.panels", &saved)
	dock := container.NewHBox()
	for _, dp := range p.panels {
		dp := dp
		dp.obj = p.board.item(dp.key).obj
		if v, ok := saved[dp.key]; ok {
			dp.on = v
		}
		dp.btn = newNavButton(dp.icon, "", func() { p.toggle(dp) })
		dp.btn.d = 48
		dp.btn.onHover = func() { p.board.clearHot() }
		dp.btn.setSelected(dp.on)
		if !dp.on {
			dp.obj.Hide()
		}
		dock.Add(dp.btn)
	}

	// The lock keeps panels from being moved or resized by accident.
	p.lock = newNavButton(iconUnlock, "", p.toggleLock)
	p.lock.d = 36
	p.lock.onHover = func() { p.board.clearHot() }
	var locked bool
	u.svc.LoadPref("dash.locked", &locked)
	p.setLocked(locked)

	positions := map[string]anchor{}
	u.svc.LoadPref("dash.layout", &positions)
	p.board.restore(positions)
	p.board.onMoved = func(pos map[string]anchor) {
		if err := u.svc.SavePref("dash.layout", pos); err != nil {
			showErr(u.w, err)
		}
	}

	// A 10px margin to the window edge.
	dockRow := container.New(layout.NewCustomPaddedLayout(8, 0, 0, 0),
		container.NewHBox(layout.NewSpacer(), container.NewCenter(p.lock), container.New(layout.NewCustomPaddedLayout(0, 0, 10, 0), dock)))
	p.root = container.NewStack(p.board.catcher,
		container.New(layout.NewCustomPaddedLayout(10, 10, 10, 10), container.NewBorder(nil, dockRow, nil, nil, p.board.obj)))
	return p
}

// dashPlace is where a panel goes until it is dragged somewhere else.
// The first drag pins every visible panel, so defaults only matter until then.
func dashPlace(b *board, it *boardItem, w, h float32) fyne.Position {
	W, H := b.size.Width, b.size.Height
	below := func(key string) float32 {
		if o := b.item(key); o != nil && o.obj.Visible() && (o.saved == nil || b.defaults) {
			return o.content.MinSize().Height + dashGap
		}
		return 0
	}
	switch it.key {
	case "timer":
		return fyne.NewPos(W-w, 0)
	case "tasks":
		return fyne.NewPos(W-w, below("timer"))
	case "notes":
		return fyne.NewPos(0, below("today"))
	case "clock":
		return fyne.NewPos(0, H-h)
	}
	return fyne.NewPos(0, 0)
}

// toggleLock locks or unlocks the layout and remembers it.
func (p *dashPage) toggleLock() {
	p.setLocked(!p.board.locked)
	if err := p.u.svc.SavePref("dash.locked", p.board.locked); err != nil {
		showErr(p.u.w, err)
	}
}

func (p *dashPage) setLocked(on bool) {
	p.board.setLocked(on)
	p.lock.setSelected(on)
	if on {
		p.lock.icon = iconLock
		if c := p.u.w.Canvas(); c != nil {
			for _, it := range p.board.items {
				if c.Focused() == fyne.Focusable(it.surface) {
					c.Unfocus()
				}
			}
		}
	} else {
		p.lock.icon = iconUnlock
	}
	p.lock.Refresh()
}

// minBoardSize is the room the default arrangement needs: the left and
// right columns side by side, each as tall as its visible panels stacked.
// The window can't get smaller, so panels always fit without overlapping.
func (p *dashPage) minBoardSize() fyne.Size {
	column := func(keys ...string) (w, h float32) {
		n := 0
		for _, k := range keys {
			it := p.board.item(k)
			if !it.obj.Visible() {
				continue
			}
			m := it.content.MinSize()
			if it.fill {
				m.Height = max(m.Height, it.fillMin)
			}
			w, h = max(w, m.Width), h+m.Height
			n++
		}
		if n > 1 {
			h += float32(n-1) * dashGap
		}
		return w, h
	}
	lw, lh := column("today", "notes", "clock")
	rw, rh := column("timer", "tasks")
	w := lw + rw
	if lw > 0 && rw > 0 {
		w = lw + 14 + max(rw, dashRightW)
	}
	return fyne.NewSize(w, max(lh, rh))
}

// resetLayout puts every panel back in its default place.
func (p *dashPage) resetLayout() {
	p.board.restore(nil)
	if err := p.u.svc.SavePref("dash.layout", map[string]anchor{}); err != nil {
		showErr(p.u.w, err)
	}
}

// dockPanel is one dashboard panel and its dock button.
type dockPanel struct {
	key  string
	icon fyne.Resource
	obj  fyne.CanvasObject
	btn  *navButton
	on   bool
}

// toggle shows or hides a panel and remembers the choice.
func (p *dashPage) toggle(dp *dockPanel) {
	dp.on = !dp.on
	dp.btn.setSelected(dp.on)
	if dp.on {
		dp.obj.Show()
	} else {
		dp.obj.Hide()
	}
	state := map[string]bool{}
	for _, x := range p.panels {
		state[x.key] = x.on
	}
	if err := p.u.svc.SavePref("dash.panels", state); err != nil {
		showErr(p.u.w, err)
	}
	if dp.on {
		p.board.yield(p.board.item(dp.key)) // take free space, don't push others
	}
	p.board.relayout()
	if dp.on {
		p.refresh()
	}
}

// buildNotes is a free-text scratchpad saved as you type.
func (p *dashPage) buildNotes() fyne.CanvasObject {
	p.notes = widget.NewMultiLineEntry()
	p.notes.Wrapping = fyne.TextWrapWord
	p.notes.SetMinRowsVisible(5)
	p.notes.SetPlaceHolder("Notes for today…")
	var text string
	p.u.svc.LoadPref("dash.notes", &text)
	p.notes.SetText(text)
	p.notes.OnChanged = func(s string) {
		if err := p.u.svc.SavePref("dash.notes", s); err != nil {
			showErr(p.u.w, err)
		}
	}
	title := widget.NewLabelWithStyle("Notes", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	return glassTop(container.NewBorder(title, nil, nil, nil, p.notes), boardPadTop)
}

func (p *dashPage) content() fyne.CanvasObject { return p.root }

// ---------------------------------------------------------------- Pomodoro

// stepper is one "Session / Short break / Long break / Repeat" column.
type stepper struct {
	value    *canvas.Text
	up, down *widget.Button
	get      func(model.Settings) int
	obj      fyne.CanvasObject
}

func (p *dashPage) newStepper(label, unit string, step, lo, hi int, get func(model.Settings) int, set func(*model.Settings, int)) *stepper {
	s := &stepper{get: get}
	s.value = canvas.NewText("0", theme.Color(theme.ColorNameForeground))
	s.value.TextSize = 32
	s.value.TextStyle.Bold = true
	s.value.Alignment = fyne.TextAlignCenter
	change := func(d int) {
		st := p.u.svc.Settings()
		v := get(st) + d
		if v < lo {
			v = lo
		}
		if v > hi {
			v = hi
		}
		set(&st, v)
		showErr(p.u.w, p.u.svc.SaveSettings(st, ""))
	}
	up := widget.NewButtonWithIcon("", iconChevUp, func() { change(step) })
	down := widget.NewButtonWithIcon("", iconChevDown, func() { change(-step) })
	up.Importance, down.Importance = widget.LowImportance, widget.LowImportance
	s.up, s.down = up, down
	cap := func(t string) *canvas.Text {
		c := canvas.NewText(t, cMuted())
		c.TextSize = theme.CaptionTextSize() + 1
		c.Alignment = fyne.TextAlignCenter
		return c
	}
	s.obj = container.NewVBox(cap(label), tile(container.NewVBox(up, s.value, cap(unit), down)))
	return s
}

func (p *dashPage) buildPomodoro() fyne.CanvasObject {
	p.steppers = []*stepper{
		p.newStepper("Session", "min", 5, 5, 240, func(s model.Settings) int { return s.FocusMin }, func(s *model.Settings, v int) { s.FocusMin = v }),
		p.newStepper("Short break", "min", 1, 1, 60, func(s model.Settings) int { return s.ShortBreakMin }, func(s *model.Settings, v int) { s.ShortBreakMin = v }),
		p.newStepper("Long break", "min", 5, 5, 120, func(s model.Settings) int { return s.LongBreakMin }, func(s *model.Settings, v int) { s.LongBreakMin = v }),
		p.newStepper("Repeat", "times", 1, 1, 12, func(s model.Settings) int { return s.LongBreakEvery }, func(s *model.Settings, v int) { s.LongBreakEvery = v }),
	}
	cols := make([]fyne.CanvasObject, len(p.steppers))
	for i, s := range p.steppers {
		cols[i] = s.obj
	}
	p.idleView = container.NewGridWithColumns(4, cols...)

	p.phase = canvas.NewText("", cMuted())
	p.phase.TextSize = theme.TextSize()
	p.phase.TextStyle.Bold = true
	p.phase.Alignment = fyne.TextAlignCenter
	p.countdown = canvas.NewText("25:00", theme.Color(theme.ColorNameForeground))
	p.countdown.TextSize = 52
	p.countdown.TextStyle = fyne.TextStyle{Bold: true}
	p.countdown.Alignment = fyne.TextAlignCenter
	p.runSub = widget.NewLabel("")
	p.runSub.Alignment = fyne.TextAlignCenter
	p.runSub.Truncation = fyne.TextTruncateEllipsis
	p.pauseBtn = widget.NewButtonWithIcon("PAUSE", theme.MediaPauseIcon(), p.u.trayFocusAction)
	p.skipBtn = widget.NewButtonWithIcon("SKIP", theme.MediaSkipNextIcon(), p.u.svc.FocusSkip)
	stop := widget.NewButtonWithIcon("STOP", theme.MediaStopIcon(), func() { p.u.focus.stopDialog() })
	more := widget.NewButtonWithIcon("+5", theme.ContentAddIcon(), func() { p.u.svc.FocusExtend(5) })
	p.runView = container.NewVBox(layout.NewSpacer(), p.phase, p.countdown, p.runSub, layout.NewSpacer())
	p.runView.Hide()
	p.controls = container.NewGridWithColumns(4, p.pauseBtn, p.skipBtn, stop, more)
	p.controls.Hide()

	p.cycle = newChart(fyne.NewSize(260, 46), nil)
	p.startBtn = widget.NewButtonWithIcon("START SESSION", theme.MediaPlayIcon(), p.start)
	p.startBtn.Importance = widget.HighImportance

	// Idle: steppers, the cycle and START. Running: the countdown, the cycle
	// (with the current step filling up) and the controls. Each area keeps
	// the size of its larger view, so the panel doesn't change height.
	top := container.New(maxStack{}, p.idleView, p.runView)
	bottom := container.New(maxStack{}, p.startBtn, p.controls)
	return glassTop(container.NewVBox(top, p.cycle, bottom), boardPadTop)
}

// maxStack stacks its objects and is as big as the largest one, hidden or
// not, so switching between them never changes the size.
type maxStack struct{}

func (maxStack) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.Position{})
		o.Resize(size)
	}
}

func (maxStack) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for _, o := range objs {
		s = s.Max(o.MinSize())
	}
	return s
}

// start begins the next phase with the task last used by the timer (set
// on the Focus page), or pauses/resumes a running one.
func (p *dashPage) start() {
	fs := p.u.svc.Focus()
	if fs.Active() {
		p.u.trayFocusAction()
		return
	}
	p.u.svc.FocusStart(fs.TaskID)
}

// cycleDraw draws the sessions of one cycle: a tomato per focus session,
// a clock per short break and a star for the long break. Done steps are
// filled, the current one is outlined.
func cycleDraw(n int, fs focusView) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		type step struct {
			icon  fyne.Resource
			units float32
			tip   string
		}
		var steps []step
		for i := 0; i < n; i++ {
			steps = append(steps, step{iconTomato, 2, fmt.Sprintf("Session %d", i+1)})
			if i < n-1 {
				steps = append(steps, step{iconBreak, 1, "Short break"})
			}
		}
		steps = append(steps, step{iconStar, 2, "Long break"})
		var units float32
		for _, s := range steps {
			units += s.units
		}
		gap := float32(6)
		unit := (size.Width - gap*float32(len(steps)-1)) / units
		h := size.Height
		var objs []fyne.CanvasObject
		var hits []hit
		x := float32(0)
		for i, s := range steps {
			w := unit * s.units
			bg := canvas.NewRectangle(tileFill())
			bg.CornerRadius = 8
			state := "upcoming"
			switch {
			case i < fs.doneSteps:
				bg.FillColor = color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: 0x88}
				state = "done"
			case i == fs.currentStep:
				bg.StrokeColor = accent
				bg.StrokeWidth = 2
				state = "now"
			}
			objs = append(objs, place(bg, x, 0, w, h))
			if i == fs.currentStep && fs.progress > 0 {
				// The running step fills up from the left, inside the outline.
				// It starts as a small pill, so its rounded ends always sit
				// within the tile's rounded corners.
				const inset, r = 2, 6
				iw, ih := w-2*inset, h-2*inset
				fw := min(2*r+(iw-2*r)*float32(fs.progress), iw)
				fill := canvas.NewRectangle(color.NRGBA{R: accent.R, G: accent.G, B: accent.B, A: 0x88})
				fill.CornerRadius = min(r, fw/2, ih/2)
				objs = append(objs, place(fill, x+inset, inset, fw, ih))
				state = fmt.Sprintf("now · %d%%", int(fs.progress*100))
			}
			d := h * 0.6
			if s.units == 1 {
				d = h * 0.36
			}
			if d > w-8 {
				d = w - 8
			}
			img := canvas.NewImageFromResource(s.icon)
			img.FillMode = canvas.ImageFillContain
			objs = append(objs, place(img, x+(w-d)/2, (h-d)/2, d, d))
			hits = append(hits, hit{pos: fyne.NewPos(x, 0), size: fyne.NewSize(w, h), tip: s.tip + " · " + state})
			x += w + gap
		}
		return objs, hits
	}
}

// focusView marks progress through the cycle's steps. Steps are indexed
// session i → 2i, the break after it → 2i+1, and the long break → 2n-1.
type focusView struct {
	doneSteps, currentStep int
	progress               float64 // 0–1 through the current step while it runs
}

// cycleProgress is cycleState plus how far the running phase has got.
func cycleProgress(fs focus.State, n int, now time.Time) focusView {
	v := cycleState(fs.Cycle, fs.Phase, fs.Next, n)
	if fs.Active() {
		if total := fs.EndsAt.Sub(fs.StartedAt) - fs.PausedTotal; total > 0 {
			v.progress = min(max(1-float64(fs.Remaining(now))/float64(total), 0), 1)
		}
	}
	return v
}

func cycleState(cycle int, phase, next model.Phase, n int) focusView {
	if cycle > n {
		cycle = n
	}
	// A short break always follows at least one session (a session stopped
	// early leaves the count at 0); otherwise no tile would be marked.
	brk := max(cycle, 1)
	switch phase {
	case model.PhaseFocus:
		return focusView{doneSteps: 2 * cycle, currentStep: 2 * cycle}
	case model.PhaseShortBreak:
		return focusView{doneSteps: 2*brk - 1, currentStep: 2*brk - 1}
	case model.PhaseLongBreak:
		return focusView{doneSteps: 2*n - 1, currentStep: 2*n - 1}
	}
	// Idle: outline what Start will begin.
	switch next {
	case model.PhaseShortBreak:
		return focusView{doneSteps: 2*brk - 1, currentStep: 2*brk - 1}
	case model.PhaseLongBreak:
		return focusView{doneSteps: 2*n - 1, currentStep: 2*n - 1}
	}
	if cycle >= n {
		return focusView{doneSteps: 0, currentStep: 0}
	}
	return focusView{doneSteps: 2 * cycle, currentStep: 2 * cycle}
}

// ---------------------------------------------------------------- Checklist

func (p *dashPage) buildChecklist() fyne.CanvasObject {
	p.listSel = widget.NewSelect([]string{allTasksList}, nil)
	p.listSel.SetSelected(allTasksList)
	p.listSel.OnChanged = func(s string) {
		p.listID = -1
		if id, ok := p.listIDs[s]; ok {
			p.listID = id
		}
		p.refreshChecklist()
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

	p.list = widget.NewList(func() int { return len(p.items) }, newCheckRow, p.updateCheckRow)
	p.doneBar = newChart(fyne.NewSize(100, 8), nil)
	p.doneLbl = widget.NewLabelWithStyle("0/0", fyne.TextAlignTrailing, fyne.TextStyle{Bold: true})

	p.addEntry = widget.NewEntry()
	p.addEntry.SetPlaceHolder("Write a task, e.g. Anki grammar ~2 tomorrow 9am")
	p.addEntry.OnSubmitted = func(string) { p.addTask() }
	add := widget.NewButtonWithIcon("ADD NEW TASK", theme.ContentAddIcon(), func() {
		if strings.TrimSpace(p.addEntry.Text) == "" {
			p.u.w.Canvas().Focus(p.addEntry)
			return
		}
		p.addTask()
	})
	reset := widget.NewButton("RESET ALL CHECKBOXES", p.resetChecks)
	reset.Importance = widget.LowImportance

	bottom := container.NewVBox(
		container.NewBorder(nil, nil, nil, p.doneLbl, p.doneBar),
		p.addEntry, add, reset,
	)
	return glassTop(container.NewBorder(head, bottom, nil, nil, p.list), boardPadTop)
}

func (p *dashPage) addTask() {
	text := strings.TrimSpace(p.addEntry.Text)
	if text == "" {
		return
	}
	if p.listID > 0 && !strings.Contains(text, "#") {
		if name := p.listSel.Selected; name != allTasksList {
			text += " #" + strings.ReplaceAll(name, " ", "_")
		}
	}
	if _, err := p.u.svc.QuickAdd(text); err != nil {
		showErr(p.u.w, err)
		return
	}
	p.addEntry.SetText("")
	p.u.w.Canvas().Focus(p.addEntry) // keep typing the next one
}

func (p *dashPage) resetChecks() {
	dialog.ShowConfirm("Reset checkboxes", "Untick the tasks you ticked today in this list?", func(ok bool) {
		if ok {
			_, err := p.u.svc.ResetChecks(p.listID)
			showErr(p.u.w, err)
		}
	}, p.u.w)
}

func (p *dashPage) renameList() {
	if p.listID <= 0 {
		dialog.ShowInformation("Lists", "Pick a list to rename it. Lists are your task projects; add one with #name when writing a task.", p.u.w)
		return
	}
	name := widget.NewEntry()
	name.SetText(p.listSel.Selected)
	dialog.ShowForm("Rename list", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Name", name)}, func(ok bool) {
		if !ok {
			return
		}
		projects, _ := p.u.svc.Projects()
		for _, pr := range projects {
			if pr.ID == p.listID {
				pr.Name = name.Text
				if _, err := p.u.svc.SaveProject(pr); err != nil {
					showErr(p.u.w, err)
					return
				}
				p.listSel.Selected = strings.TrimSpace(name.Text)
			}
		}
	}, p.u.w)
}

// checkRow: [check] task text (struck through when done) [delete]
func newCheckRow() fyne.CanvasObject {
	chk := widget.NewCheck("", nil)
	del := widget.NewButtonWithIcon("", theme.ContentClearIcon(), nil)
	del.Importance = widget.LowImportance
	return container.NewBorder(nil, nil, chk, del, newStrikeText())
}

func (p *dashPage) updateCheckRow(i widget.ListItemID, o fyne.CanvasObject) {
	if i >= len(p.items) {
		return
	}
	t := p.items[i]
	row := o.(*fyne.Container)
	var chk *widget.Check
	var del *widget.Button
	var txt *strikeText
	for _, obj := range row.Objects {
		switch v := obj.(type) {
		case *widget.Check:
			chk = v
		case *widget.Button:
			del = v
		case *strikeText:
			txt = v
		}
	}
	done := t.Status == model.TaskDone
	label := t.Title
	if !t.DueAt.IsZero() && !done {
		label += "  · " + dueText(t.DueAt, time.Now())
	}
	txt.set(label, done)
	chk.OnChanged = nil
	chk.SetChecked(done)
	chk.OnChanged = func(on bool) {
		if on {
			showErr(p.u.w, p.u.svc.CompleteTask(t.ID))
		} else {
			showErr(p.u.w, p.u.svc.ReopenTask(t.ID))
		}
	}
	del.OnTapped = func() {
		dialog.ShowConfirm("Delete task", fmt.Sprintf("Delete “%s”?", t.Title), func(ok bool) {
			if ok {
				showErr(p.u.w, p.u.svc.DeleteTask(t.ID))
			}
		}, p.u.w)
	}
}

func (p *dashPage) refreshChecklist() {
	projects, _ := p.u.svc.Projects()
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

	items, err := p.u.svc.Checklist(p.listID)
	if err != nil {
		showErr(p.u.w, err)
		return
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
	p.list.Refresh()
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

// barLine is a thin rounded progress bar.
func barLine(frac float64) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		h := float32(6)
		y := (size.Height - h) / 2
		track := canvas.NewRectangle(tileFill())
		track.CornerRadius = h / 2
		objs := []fyne.CanvasObject{place(track, 0, y, size.Width, h)}
		if frac > 0 {
			f := canvas.NewRectangle(pick(variant(), accent, color.NRGBA{R: 0xc9, G: 0xc2, B: 0xd6, A: 0xff}))
			f.CornerRadius = h / 2
			objs = append(objs, place(f, 0, y, size.Width*float32(frac), h))
		}
		return objs, nil
	}
}

// ---------------------------------------------------------------- Clock

// clockBaseW is the clock panel's width at 100 %; longer text is cut.
const clockBaseW = 420

func (p *dashPage) buildClock() fyne.CanvasObject {
	var d, t, k fyne.CanvasObject
	p.dateFg, p.dateSh, d = shadowText("", 17, false)
	p.timeFg, p.timeSh, t = shadowText("", 76, true)
	p.taskFg, p.taskSh, k = shadowText("", 17, false)
	p.ampmFg, p.ampmSh, p.ampm = shadowText("", 24, true)
	p.ampm.Hide()
	// AM/PM sits small next to the time, on its baseline.
	timeRow := container.NewHBox(t, container.NewVBox(layout.NewSpacer(), p.ampm, layout.NewSpacer()))
	p.clock = container.New(layout.NewCustomPaddedLayout(boardPadTop, 6, 6, 6), container.NewVBox(d, timeRow, k))
	p.applyClock(p.u.svc.Settings())
	return p.clock
}

// applyClock sets the clock's size from the settings.
func (p *dashPage) applyClock(st model.Settings) {
	scale := float32(st.ClockSize) / 100
	if scale == p.clockScale {
		return
	}
	p.clockScale = scale
	for _, x := range []struct {
		t    []*canvas.Text
		size float32
	}{{[]*canvas.Text{p.dateFg, p.dateSh, p.taskFg, p.taskSh}, 17}, {[]*canvas.Text{p.timeFg, p.timeSh}, 76}, {[]*canvas.Text{p.ampmFg, p.ampmSh}, 24}} {
		for _, t := range x.t {
			t.TextSize = x.size * scale
			t.Refresh()
		}
	}
}

// fitText cuts s with "…" so it is at most w wide.
func fitText(s string, size float32, bold bool, w float32) string {
	style := fyne.TextStyle{Bold: bold}
	if fyne.MeasureText(s, size, style).Width <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && fyne.MeasureText(string(r)+"…", size, style).Width > w {
		r = r[:len(r)-1]
	}
	return strings.TrimSpace(string(r)) + "…"
}

// ---------------------------------------------------------------- Status

type miniStat struct {
	value *canvas.Text
	label *canvas.Text
	obj   fyne.CanvasObject
}

func newMiniStat(label string) *miniStat {
	m := &miniStat{value: canvas.NewText("–", theme.Color(theme.ColorNameForeground)), label: canvas.NewText(label, cMuted())}
	m.value.TextSize = theme.TextSize() * 1.55
	m.value.TextStyle.Bold = true
	m.label.TextSize = theme.CaptionTextSize() + 1
	m.obj = tile(container.NewVBox(m.value, m.label))
	return m
}

func (m *miniStat) set(v string) {
	m.value.Text = v
	m.value.Color = theme.Color(theme.ColorNameForeground)
	m.value.Refresh()
	m.label.Color = cMuted()
	m.label.Refresh()
}

func (p *dashPage) buildStatus() fyne.CanvasObject {
	p.stats = []*miniStat{newMiniStat("focus today"), newMiniStat("pomodoros"), newMiniStat("day streak"), newMiniStat("blocked")}
	tiles := make([]fyne.CanvasObject, len(p.stats))
	for i, s := range p.stats {
		tiles[i] = s.obj
	}
	p.blockStatus = widget.NewLabel("")
	p.blockStatus.Wrapping = fyne.TextWrapWord
	p.focusNowBtn = widget.NewButtonWithIcon("Focus now…", theme.VisibilityOffIcon(), p.focusNowDialog)
	p.pauseBlkBtn = widget.NewButtonWithIcon("Pause blocking…", theme.MediaPauseIcon(), p.pauseDialog)
	p.next = widget.NewLabel("")
	p.next.Wrapping = fyne.TextWrapWord
	p.next.Importance = widget.LowImportance
	return glassTop(container.NewVBox(
		container.NewGridWithColumns(4, tiles...),
		p.blockStatus,
		container.NewHBox(p.focusNowBtn, p.pauseBlkBtn, layout.NewSpacer(),
			widget.NewButtonWithIcon("Background", theme.FileImageIcon(), p.u.chooseBackground)),
		p.next,
	), boardPadTop)
}

// ---------------------------------------------------------------- refresh

func (p *dashPage) refresh() {
	svc, now := p.u.svc, time.Now()
	st := svc.Settings()
	p.applyClock(st)
	for _, s := range p.steppers {
		v := s.get(st)
		if s == p.steppers[3] {
			s.value.Text = fmt.Sprintf("%02d", v)
		} else {
			s.value.Text = fmt.Sprint(v)
		}
		s.value.Color = theme.Color(theme.ColorNameForeground)
		s.value.Refresh()
	}
	if t, err := svc.Today(); err == nil {
		p.stats[0].set(fmtDur(t.FocusSec))
		p.stats[1].set(fmt.Sprint(t.Pomodoros))
		p.stats[2].set(fmt.Sprint(t.Streak))
		p.stats[3].set(fmt.Sprint(t.Blocks))
	}
	p.refreshBlocking()
	p.refreshChecklist()
	p.tick(now)

	if sc, w, ok := svc.UpcomingBlock(); ok {
		when := relDay(w.Start, now) + " " + w.Start.Format("15:04") + "–" + w.End.Format("15:04")
		if !w.Start.After(now) {
			when = "now, until " + w.End.Format("15:04")
		}
		what := ""
		if l, ok := svc.BlockList(sc.BlockListID); ok {
			what = " · blocks " + l.Name
		}
		p.next.SetText(fmt.Sprintf("Next block: %s, %s%s", sc.Title, when, what))
	} else {
		p.next.SetText("No scheduled blocks yet.")
	}
}

func (p *dashPage) refreshBlocking() {
	pol := p.u.svc.Policy()
	var lines []string
	for _, src := range pol.Active {
		name := src.Title
		if l, ok := p.u.svc.BlockList(src.ListID); ok {
			name += ": " + l.Name
		}
		line := fmt.Sprintf("Blocking (%s) until %s", name, src.Until.Format("15:04"))
		if src.Strict {
			line += " (strict)"
		}
		lines = append(lines, line)
	}
	for _, src := range pol.Overridden {
		lines = append(lines, src.Title+" is paused")
	}
	if len(lines) == 0 {
		lines = append(lines, "Nothing is blocked right now.")
	}
	p.blockStatus.SetText(strings.Join(lines, "\n"))
	if _, ok := p.u.svc.ManualFocus(); ok {
		p.focusNowBtn.SetText("Stop focus now")
		p.focusNowBtn.OnTapped = func() {
			withPassword(p.u.w, p.u.svc, "Stop focus now", p.u.svc.StopManualFocus)
		}
	} else {
		p.focusNowBtn.SetText("Focus now…")
		p.focusNowBtn.OnTapped = p.focusNowDialog
	}
	if len(pol.Overridden) > 0 && len(pol.Active) == 0 {
		p.pauseBlkBtn.SetText("Resume blocking")
		p.pauseBlkBtn.SetIcon(theme.MediaPlayIcon())
		p.pauseBlkBtn.OnTapped = p.u.svc.ResumeBlocking
	} else {
		p.pauseBlkBtn.SetText("Pause blocking…")
		p.pauseBlkBtn.SetIcon(theme.MediaPauseIcon())
		p.pauseBlkBtn.OnTapped = p.pauseDialog
	}
	if len(pol.Active) == 0 && len(pol.Overridden) == 0 {
		p.pauseBlkBtn.Disable()
	} else {
		p.pauseBlkBtn.Enable()
	}
}

func (p *dashPage) tick(now time.Time) {
	svc := p.u.svc
	fs := svc.Focus()
	st := svc.Settings()

	textW := clockBaseW*p.clockScale - 12
	setShadowText(p.dateFg, p.dateSh, fitText(now.Format("Monday January 2"), p.dateFg.TextSize, false, textW))
	if st.Clock12h {
		setShadowText(p.timeFg, p.timeSh, now.Format("3:04"))
		setShadowText(p.ampmFg, p.ampmSh, now.Format("PM"))
		p.ampm.Show()
	} else {
		setShadowText(p.timeFg, p.timeSh, now.Format("15:04"))
		p.ampm.Hide()
	}
	task := svc.TaskTitle(fs.TaskID)
	if task == "" {
		for _, t := range p.items {
			if t.Status != model.TaskDone {
				task = "Next: " + t.Title
				break
			}
		}
	}
	setShadowText(p.taskFg, p.taskSh, fitText(task, p.taskFg.TextSize, false, textW))
	n := st.LongBreakEvery
	p.cycle.setDraw(cycleDraw(n, cycleProgress(fs, n, now)))

	if fs.Active() {
		p.idleView.Hide()
		p.runView.Show()
		label := strings.ToUpper(fs.Phase.Label())
		if fs.Paused {
			label += " · PAUSED"
		}
		p.phase.Text = label
		p.phase.Color = cMuted()
		p.phase.Refresh()
		p.countdown.Text = clock(fs.Remaining(now))
		p.countdown.Color = theme.Color(theme.ColorNameForeground)
		p.countdown.Refresh()
		sub := fmt.Sprintf("Session %d of %d", min(fs.Cycle+1, n), n)
		if fs.Phase.IsBreak() {
			sub = "Breathe. Stretch. Drink water."
		}
		p.runSub.SetText(sub)
		if fs.Paused {
			p.pauseBtn.SetText("RESUME")
			p.pauseBtn.SetIcon(theme.MediaPlayIcon())
		} else {
			p.pauseBtn.SetText("PAUSE")
			p.pauseBtn.SetIcon(theme.MediaPauseIcon())
		}
		p.startBtn.Hide()
		p.controls.Show()
	} else {
		p.runView.Hide()
		p.idleView.Show()
		p.controls.Hide()
		p.startBtn.Show()
		switch fs.Next {
		case model.PhaseShortBreak, model.PhaseLongBreak:
			p.startBtn.SetText("START " + strings.ToUpper(fs.Next.Label()))
		default:
			p.startBtn.SetText("START SESSION")
		}
	}
	p.board.refit() // a panel's content may have grown or shrunk
}

// focusNowDialog starts a manual block ("Focus now for N minutes").
func (p *dashPage) focusNowDialog() {
	svc := p.u.svc
	lists := newListPicker("")
	lists.load(svc.BlockLists(), svc.Settings().FocusBlockListID)
	mins := widget.NewSelectEntry([]string{"25", "50", "90", "120"})
	mins.SetText("50")
	action := widget.NewSelect(actionOptions(), nil)
	action.SetSelected(actionLabels[model.ActionTerminate])
	strict := widget.NewCheck("Strict: no pausing, no quitting until it ends", nil)
	dialog.ShowForm("Focus now", "Start", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Block", lists.sel),
		widget.NewFormItem("Minutes", mins),
		widget.NewFormItem("When opened", action),
		widget.NewFormItem("", strict),
	}, func(ok bool) {
		if ok {
			showErr(p.u.w, svc.StartManualFocus(lists.selected(), atoi(mins.Text, 0), actionFromLabel(action.Selected), strict.Checked))
		}
	}, p.u.w)
}

// pauseDialog suspends all non-strict blocking for a while.
func (p *dashPage) pauseDialog() {
	svc := p.u.svc
	st := svc.Settings()
	if len(svc.Policy().Active) == 0 {
		showErr(p.u.w, fmt.Errorf("nothing is being blocked right now"))
		return
	}
	mins := widget.NewSelectEntry([]string{"5", "10", "15", "30"})
	mins.SetText(fmt.Sprint(min(10, st.MaxOverrideMin)))
	pw := widget.NewPasswordEntry()
	items := []*widget.FormItem{widget.NewFormItem("Minutes", mins)}
	if st.RequirePassword && st.Password != "" {
		items = append(items, widget.NewFormItem("Password", pw))
	}
	budget := "unlimited"
	if st.DailyOverrideBudget > 0 {
		budget = fmt.Sprintf("%d per day", st.DailyOverrideBudget)
	}
	hint := widget.NewLabel(fmt.Sprintf("Up to %d minutes. Pauses: %s.", st.MaxOverrideMin, budget))
	hint.Importance = widget.LowImportance
	items = append(items, widget.NewFormItem("", hint))
	dialog.ShowForm("Pause blocking", "Pause", "Cancel", items, func(ok bool) {
		if ok {
			showErr(p.u.w, svc.PauseAll(atoi(mins.Text, 0), pw.Text))
		}
	}, p.u.w)
}
