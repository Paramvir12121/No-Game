package ui

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/policy"
)

// The dashboard floats on the backdrop: a Pomodoro panel and a checklist on
// the right, today's status top-left and a big clock bottom-left.

type dashPage struct {
	u      *UI
	root   *fyne.Container
	board  *board
	panels []*dockPanel
	notes  *keyEntry // the Home note's text (dashnotes.go)
	noteEd *noteEditor
	pick   *namedButton // the Home note's name: a menu of the notes
	sounds *soundsPanel
	music  *musicBar
	more   *navButton // the dock's other actions: the layout lock, full screen, reset (dashmore.go)
	// More's column of buttons (dashmore.go): open, or sliding in, while
	// moreUp; moreShown is how far out it is, 0 to 1
	moreBtns  []*navButton
	moreLayer *fyne.Container
	moreOpen  bool
	moreUp    bool
	moreShown float32
	moreAnim  *fyne.Animation
	dockRow   *fyne.Container // the dock buttons and the music player
	notesBtn  *navButton      // shows and hides the Notes panel, from More's column
	// widgetsMenu is the Widgets button's menu, once opened (widgetbodies.go)
	widgetsMenu *widget.PopUpMenu
	// widget: this is the desktop widgets' copy of Home's parts
	// (widgetbodies.go), with no board, dock or backdrop; widgetParts are
	// its parts by widget.
	widget      bool
	widgetParts map[string]fyne.CanvasObject

	// Pomodoro panel
	idleView  *fyne.Container
	runView   *fyne.Container
	steppers  []*stepper
	pomoBatch *stepBatch // the Pomodoro arrows' changes, asked about together
	phase     *canvas.Text
	countdown *canvas.Text
	workingOn *canvas.Text
	cycle     *chart
	cycleView cycleKey     // what the cycle shows, to redraw it only when that changes
	stepLbl   *canvas.Text // under the cycle: the step outlined in it, and the next
	controls  *fyne.Container
	startBtn  *kbButton
	// After a break: Start now and Done for now, and what coming back
	// earns (the service's pitch, asked again now and then: it reads the
	// day's numbers).
	waitCtl  *fyne.Container
	pitch    []string
	pitchFor time.Time // the wait's break end it was asked for
	pitchAt  time.Time
	pauseBtn *kbButton
	skipBtn  *kbButton
	flow     flowParts         // the Flow timer's side (flowpanel.go)
	lift     *canvas.Rectangle // drops the time to the middle (see buildPomodoro)

	// Task panel (checklist.go)
	items    []app.ChecklistItem // shown, in order
	sort     *sortable           // the task rows; drag to reorder
	rowCache *rowCache
	doneBar  *chart
	doneLbl  *widget.Label
	doneRow  *fyne.Container // the bar and its count, hidden with no tasks
	addEntry *keyEntry
	addHint  *widget.Label // what the text typed will add, while it is typed

	// Clock
	clock                                          fyne.CanvasObject
	dateFg, dateSh, timeFg, timeSh, taskFg, taskSh *canvas.Text
	ampmFg, ampmSh                                 *canvas.Text
	ampm                                           fyne.CanvasObject
	clockScale                                     float32
	// While a session runs, a line under the clock says what it is doing
	// ("" when idle); the timer panel has its time and task (see tick).
	faceLine         string
	stateFg, stateSh *canvas.Text
	stateLine        fyne.CanvasObject
	taskLine         fyne.CanvasObject // the task under the clock

	// Status panel: today's numbers, what blocks now, the next block today
	stats      []*miniStat       // focus today, pomodoros, day streak, tasks done
	timerFrame *canvas.Rectangle // the timer panel's edge, in the session's colour (showFrame)
	statGrid   *fyne.Container   // the tiles in a row (tileRow)
	blockRows  *fyne.Container
	next       *widget.Label
	guard      guardLines // the restrictions and what waits (dashstatus.go)
}

// Default arrangement: timer and checklist in a 370px column on the right,
// today's status and notes top-left, the clock bottom-left.
const (
	dashRightW = 370
	dashGap    = boardGap
	dashColGap = 14 // between columns
)

func newDashPage(u *UI) *dashPage {
	p := &dashPage{u: u}
	p.board = newBoard()
	p.board.place = dashPlace
	p.board.minSize = p.minBoardSize
	right := func(float32, float32) float32 { return dashRightW }
	left := func(w, _ float32) float32 {
		room := w - dashRightW - dashColGap
		if p.clockBeside(p.board.size.Height) { // leave the clock its column
			room -= p.board.item("clock").content.MinSize().Width + dashColGap
		}
		return min(480, room)
	}
	tasks := p.board.add("tasks", p.buildChecklist(), right)
	tasks.fill, tasks.fillMin = true, 300
	tasks.resizable(p.board, true, true)
	p.board.add("timer", p.buildPomodoro(), right).resizable(p.board, true, true)
	p.board.add("today", p.buildStatus(), left).resizable(p.board, true, false)
	p.board.add("notes", p.buildNotes(), left).resizable(p.board, true, true)
	p.board.add("sounds", p.buildSounds(), left).resizable(p.board, true, true)
	p.board.add("clock", p.buildClock(), func(_, m float32) float32 { return max(m, p.clockWidth()) })

	// The music player sits in the dock row, between the docks.
	p.music = newMusicBar(u.music)

	// Panels the bottom docks show and hide (like the reference app): the
	// clock, sounds and music on the left, the rest on the right.
	p.panels = []*dockPanel{
		{key: "tasks", name: "Tasks", icon: iconTasksDock, on: true},
		{key: "timer", name: "Timer", icon: iconTomato, on: true},
		{key: "today", name: "Today", icon: theme.CalendarIcon(), on: true},
		{key: "notes", name: "Notes", icon: theme.DocumentCreateIcon(), on: false},
		{key: "clock", name: "Clock", icon: iconBreak, on: true, left: true},
		{key: "sounds", name: "Sounds", icon: iconSoundsDock, on: false, left: true},
		{key: "music", name: "Music", icon: theme.MediaMusicIcon(), on: true, left: true, obj: p.music.obj},
	}
	saved := map[string]bool{}
	u.svc.LoadPref("dash.panels", &saved)
	leftDock, dock := container.NewHBox(), container.NewHBox()
	for _, dp := range p.panels {
		dp := dp
		if it := p.board.item(dp.key); it != nil {
			dp.obj = it.obj
		}
		if v, ok := saved[dp.key]; ok {
			dp.on = v
		}
		dp.btn = newNavButton(dp.icon, dp.name, func() { p.toggle(dp) })
		dp.btn.d, dp.btn.fit = 48, true
		dp.btn.onHover = func() { p.board.clearHot() }
		dp.btn.setSelected(dp.on)
		if !dp.on {
			dp.obj.Hide()
		}
		switch {
		case dp.key == "notes":
			p.notesBtn = dp.btn // in More's column (dashmore.go), to leave the dock room
		case dp.left:
			leftDock.Add(dp.btn)
		default:
			dock.Add(dp.btn)
		}
		if dp.key == "notes" {
			// The mini timer, in Notes' place: not a panel, it swaps the
			// window for the timer alone.
			mini := newNavButton(theme.ViewRestoreIcon(), "Mini timer", u.openMini)
			mini.d, mini.fit = 48, true
			mini.onHover = func() { p.board.clearHot() }
			dock.Add(mini)
			// The desktop widgets, beside it: a menu to show and hide them.
			var wb *navButton
			wb = newNavButton(theme.GridIcon(), "Widgets", func() { p.showWidgetsMenu(wb) })
			wb.d, wb.fit = 48, true
			wb.onHover = func() { p.board.clearHot() }
			dock.Add(wb)
		}
	}

	p.showMusicBar()
	// The dock's other actions are under More: the lock that keeps panels
	// from being moved or resized by accident, full screen, and putting the
	// panels back.
	var locked bool
	u.svc.LoadPref("dash.locked", &locked)
	p.setLocked(locked)
	p.more = newNavButton(theme.MoreHorizontalIcon(), "More", p.showMore)
	p.more.d, p.more.fit = 48, true
	p.more.onHover = func() { p.board.clearHot() }
	p.buildMore()

	positions := map[string]anchor{}
	u.svc.LoadPref("dash.layout", &positions)
	p.board.restore(positions)
	p.board.onMoved = func(pos map[string]anchor) {
		if err := u.svc.SavePref("dash.layout", pos); err != nil {
			showErr(u.w, err)
		}
	}

	// A 10px margin to the window edge.
	p.dockRow = container.New(layout.NewCustomPaddedLayout(dockGap, 0, 0, 0),
		container.NewBorder(nil, nil, container.NewCenter(leftDock), container.NewHBox(
			container.New(layout.NewCustomPaddedLayout(0, 0, 10, 0), dock), container.NewCenter(p.more)),
			container.New(&musicSlot{}, p.music.obj, u.video.btn)))
	p.root = container.New(stackThen{p.placeMore}, p.board.catcher,
		container.New(layout.NewCustomPaddedLayout(dashMargin, dashMargin, dashMargin, dashMargin),
			container.NewBorder(nil, p.dockRow, nil, nil, p.board.obj)))
	return p
}

// inWindow is f, for an action that may ask something in the main window
// (the unlock, say): from a desktop widget, the window is brought up
// first, as the mini timer does.
func (p *dashPage) inWindow(f func()) func() {
	return func() {
		if p.widget && !p.u.visible {
			p.u.Show()
		}
		f()
	}
}

// errWindow is the window to show an error in: the main window, brought
// up first if the error came from a desktop widget while it was hidden.
func (p *dashPage) errWindow() fyne.Window {
	if p.widget && !p.u.visible {
		p.u.Show()
	}
	return p.u.w
}

// dashMargin is Home's margin to the window edge; dockGap is the room
// above the dock row.
const dashMargin, dockGap = 10, 8

// dockMid is how far the middle of the dock buttons' circles (centred in
// the dock row, their captions under them) is above the bottom of the page
// area, on any page: the rail puts Settings level with them.
func (p *dashPage) dockMid() float32 {
	row := p.dockRow.MinSize().Height - dockGap
	return dashMargin + row - p.panels[0].btn.circleMid(row)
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
	case "sounds":
		return fyne.NewPos(0, below("today")+below("notes"))
	case "clock":
		if dashClockBeside(b, H) { // no room under the left column
			var leftW float32
			for _, k := range []string{"today", "notes", "sounds"} {
				if o := b.item(k); o.obj.Visible() && (o.saved == nil || b.defaults) {
					leftW = max(leftW, b.sizeOf(o, 0).Width)
				}
			}
			return fyne.NewPos(leftW+dashColGap, H-h)
		}
		return fyne.NewPos(0, H-h)
	}
	return fyne.NewPos(0, 0)
}

// dashClockBeside reports whether the default arrangement puts the clock
// beside the left column, at the bottom, rather than under it: when the
// left column with the clock under it is taller than the board (notes and
// sounds shown, a short window).
func dashClockBeside(b *board, H float32) bool {
	inDefault := func(o *boardItem) bool { return o != nil && o.obj.Visible() && (o.saved == nil || b.defaults) }
	clock := b.item("clock")
	if !inDefault(clock) {
		return false
	}
	var stack float32
	for _, k := range []string{"today", "notes", "sounds"} {
		if o := b.item(k); inDefault(o) {
			stack += o.content.MinSize().Height + dashGap
		}
	}
	return stack > 0 && stack+clock.content.MinSize().Height > H
}

func (p *dashPage) clockBeside(H float32) bool { return dashClockBeside(p.board, H) }

// toggleLock locks or unlocks the layout and remembers it.
func (p *dashPage) toggleLock() {
	p.setLocked(!p.board.locked)
	if err := p.u.svc.SavePref("dash.locked", p.board.locked); err != nil {
		showErr(p.u.w, err)
	}
}

func (p *dashPage) setLocked(on bool) {
	p.board.setLocked(on)
	if on {
		if c := p.u.w.Canvas(); c != nil {
			for _, it := range p.board.items {
				if c.Focused() == fyne.Focusable(it.surface) {
					c.Unfocus()
				}
			}
		}
	}
}

// showMusicBar shows the music player if its dock button is on and there
// is music: with none, the button opens the song list to add some.
func (p *dashPage) showMusicBar() {
	for _, dp := range p.panels {
		if dp.key == "music" {
			setVisible(dp.obj, dp.on && !p.u.music.empty())
			dp.btn.setSelected(dp.on && !p.u.music.empty())
		}
	}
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
	lw, lh := column("today", "notes", "sounds", "clock")
	rw, rh := column("timer", "tasks")
	// With notes and sounds shown, the clock under the left column would
	// make it the tallest, too tall for small screens (1080p at 150% leaves
	// about 700 px): the clock then takes a column of its own between the
	// other two (see dashPlace), trading height for width.
	if sw, sh := column("today", "notes", "sounds"); sw > 0 && lh > rh && p.board.item("clock").obj.Visible() {
		cw, ch := column("clock")
		lw, lh = sw+dashColGap+cw, max(sh, ch)
	}
	w := lw + rw
	if lw > 0 && rw > 0 {
		w = lw + dashColGap + max(rw, dashRightW)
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

// dockPanel is one dashboard panel and its dock button. obj is set for a
// panel that isn't on the board (the music bar).
type dockPanel struct {
	key  string
	name string // under its button
	icon fyne.Resource
	obj  fyne.CanvasObject
	btn  *navButton
	on   bool
	left bool // in the dock at the bottom left
}

// toggle shows or hides a panel and remembers the choice.
func (p *dashPage) toggle(dp *dockPanel) {
	if dp.key == "music" && p.u.music.empty() {
		p.u.showMusicList() // nothing to play yet: add some
		return
	}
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
	it := p.board.item(dp.key)
	if it == nil { // not a board panel (the music bar)
		return
	}
	if dp.on {
		p.board.yield(it) // take free space, don't push others
	}
	p.board.relayout()
	if dp.on {
		p.refresh()
	}
}

func (p *dashPage) content() fyne.CanvasObject { return p.root }

// ---------------------------------------------------------------- Pomodoro

// stepper is one "Focus / Short break / Long break / Long break after"
// column: named as in Settings.
type stepper struct {
	value    *canvas.Text
	up, down *chevButton
	get      func(model.Settings) int
	obj      fyne.CanvasObject
	batch    *stepBatch // its timer's: changes are gathered, then asked about together
	// The label and unit for the question, how to set the value, and the
	// value chosen but not yet made (nil: none).
	label, unit string
	set         func(*model.Settings, int)
	pending     *int
	format      func(int) string // how a value shows (nil: as is)
}

// lead makes the stepper the row's first voice: its value larger, in the
// same white as the rest. The others' values are smaller, so START and the
// next step carry the panel.
func (s *stepper) lead() *stepper {
	s.value.TextSize = stepperLeadSize
	return s
}

// The steppers' value sizes: the one that leads, and the rest.
const stepperLeadSize, stepperSize = 28, 22

// text is v as the stepper shows it.
func (s *stepper) text(v int) string {
	if s.format != nil {
		return s.format(v)
	}
	return fmt.Sprint(v)
}

// shown is the value the stepper shows: the one chosen, if any, or the
// saved one.
func (s *stepper) shown(st model.Settings) int {
	if s.pending != nil {
		return *s.pending
	}
	return s.get(st)
}

// show draws the value, in the accent colour while it is only chosen.
func (s *stepper) show(st model.Settings) {
	s.value.Text = s.text(s.shown(st))
	s.value.Color = theme.Color(theme.ColorNameForeground)
	if s.pending != nil {
		s.value.Color = accent()
	}
	s.value.Refresh()
}

func (p *dashPage) newStepper(label, unit string, step, lo, hi int, get func(model.Settings) int, set func(*model.Settings, int)) *stepper {
	s := &stepper{get: get, label: label, unit: unit, set: set}
	s.value = canvas.NewText("0", theme.Color(theme.ColorNameForeground))
	s.value.TextSize = stepperSize
	s.value.TextStyle = headingStyle
	s.value.Alignment = fyne.TextAlignCenter
	change := func(d int) {
		st := p.u.svc.Settings()
		// Into the range, but never against the arrow pressed (a value
		// set lower in Settings stays put when Down is pressed).
		cur := s.shown(st)
		v := cur + d
		if v < lo {
			v = min(lo, cur)
		}
		if v > hi {
			v = max(hi, cur)
		}
		// The value is only chosen; once the arrows rest, the changes made
		// to the timer are asked about together (stepBatch).
		s.pending = &v
		if v == get(st) {
			s.pending = nil // back where it was
		}
		s.show(st)
		s.batch.edited()
	}
	s.up = newChevButton(iconChevUp, func() { change(step) })
	s.down = newChevButton(iconChevDown, func() { change(-step) })
	s.up.name, s.down.name = label+": more", label+": less"
	cap := func(t string) *canvas.Text {
		c := canvas.NewText(t, cMuted())
		c.TextSize = theme.CaptionTextSize() + 1
		c.Alignment = fyne.TextAlignCenter
		return c
	}
	// Every value keeps the leading one's height, so the row's labels line up.
	room := canvas.NewRectangle(color.Transparent)
	room.SetMinSize(fyne.NewSize(1, fyne.MeasureText("0", stepperLeadSize, headingStyle).Height))
	value := container.NewStack(room, container.NewCenter(s.value))
	s.obj = container.New(vstack{gap: 2}, cap(label), tile(container.New(vstack{gap: 1}, s.up, value, cap(unit), s.down)))
	return s
}

func (p *dashPage) buildPomodoro() fyne.CanvasObject {
	p.steppers = []*stepper{
		p.newStepper("Focus", "min", 5, 5, 240, func(s model.Settings) int { return s.FocusMin }, func(s *model.Settings, v int) { s.FocusMin = v }).lead(),
		p.newStepper("Short break", "min", 1, 1, 60, func(s model.Settings) int { return s.ShortBreakMin }, func(s *model.Settings, v int) { s.ShortBreakMin = v }),
		p.newStepper("Long break", "min", 5, 5, 120, func(s model.Settings) int { return s.LongBreakMin }, func(s *model.Settings, v int) { s.LongBreakMin = v }),
		p.newStepper("Long break after", "sessions", 1, 1, 12, func(s model.Settings) int { return s.LongBreakEvery }, func(s *model.Settings, v int) { s.LongBreakEvery = v }),
	}
	p.pomoBatch = &stepBatch{p: p, title: "Change the Pomodoro timer", steppers: p.steppers}
	cols := make([]fyne.CanvasObject, len(p.steppers))
	for i, s := range p.steppers {
		s.batch = p.pomoBatch
		cols[i] = s.obj
	}
	p.flow.pomoIdle = container.New(vstack{}, container.NewGridWithColumns(4, cols...))
	p.buildFlow()
	p.idleView = container.New(maxStack{}, p.flow.pomoIdle, p.flow.idle)

	p.phase = canvas.NewText("", cMuted())
	p.phase.TextSize = theme.TextSize()
	p.phase.TextStyle = headingStyle
	p.phase.Alignment = fyne.TextAlignCenter
	p.countdown = canvas.NewText("25:00", theme.Color(theme.ColorNameForeground))
	p.countdown.TextSize = 58 // the panel's peak while a session runs
	p.countdown.TextStyle = headingStyle
	p.countdown.Alignment = fyne.TextAlignCenter
	p.pauseBtn = newButtonWithIcon("PAUSE", theme.MediaPauseIcon(), p.u.trayFocusAction)
	p.skipBtn = newButtonWithIcon("SKIP", theme.MediaSkipNextIcon(), p.inWindow(func() {
		withUnlock(p.u.w, p.u.svc, "Skip the focus session", p.u.svc.FocusSkip)
	}))
	stop := newButtonWithIcon("STOP", theme.MediaStopIcon(), p.inWindow(p.u.stopFocusDialog))
	more := newButtonWithIcon("+5", theme.ContentAddIcon(), func() { p.u.svc.FocusExtend(5) })
	p.workingOn = canvas.NewText("", cInk()) // empty when no task, but keeps its line so the panel doesn't grow
	p.workingOn.TextSize = theme.TextSize()
	p.workingOn.TextStyle.Bold = true
	p.workingOn.Alignment = fyne.TextAlignCenter
	// lift: with no line under the time (Flow without a task, whose break
	// line is lower down), the time drops to the middle of the room
	// between the tabs and that line.
	p.lift = canvas.NewRectangle(color.Transparent)
	p.lift.SetMinSize(fyne.NewSize(1, 8))
	p.lift.Hide()
	p.runView = container.New(vstack{gap: 2}, p.lift, p.phase, p.countdown, p.workingOn)
	p.runView.Hide()
	p.controls = container.NewGridWithColumns(4, p.pauseBtn, p.skipBtn, stop, more)
	p.controls.Hide()

	p.cycle = newChart(fyne.NewSize(260, 40), nil)
	p.stepLbl = smallGrey("")
	p.stepLbl.Color, p.stepLbl.TextStyle.Bold = cInk(), true // what START starts
	p.stepLbl.Alignment = fyne.TextAlignCenter
	p.startBtn = newButtonWithIcon("START SESSION", theme.MediaPlayIcon(), p.start)
	p.startBtn.Importance = widget.HighImportance
	startNow := newButtonWithIcon("START NOW", theme.MediaPlayIcon(), p.start)
	startNow.Importance = widget.HighImportance
	p.waitCtl = container.NewGridWithColumns(2, startNow, newButtonWithIcon("DONE FOR NOW", theme.MediaStopIcon(), p.u.doneForNow))
	p.waitCtl.Hide()

	// Idle: steppers, the cycle and START. Running: the countdown, the cycle
	// (with the current step filling up) and the controls. Each area keeps
	// the size of its larger view, so the panel doesn't change height.
	// When the panel is made taller, the top area takes the extra room and
	// keeps its content centred.
	top := container.New(topFill{gap: 3}, container.NewCenter(p.flow.tabs), container.New(maxStack{}, p.idleView, p.runView))
	bottom := container.New(maxStack{}, p.startBtn, p.waitCtl, p.controls, p.flow.focusCtl, p.flow.breakCtl)
	// The cycle is drawn after the buttons under it, so its tooltip (shown
	// under the pointer) is over them rather than hidden by them.
	panel := glassTop(container.NewBorder(nil, container.New(firstDrawnLast{}, p.stepLbl, bottom, p.cycle), nil, nil, top), boardPadTop)
	p.timerFrame = panel.(*fyne.Container).Objects[1].(*canvas.Rectangle)
	return panel
}

// showFrame outlines the timer panel in the colour of what it is doing:
// focus, a break, the wait after one (turning to blocking's colour as it
// drags on); faint while paused; the plain glass edge when idle. The
// panel is then Home's peak whenever a session runs. at is the app's time.
// sessionFrameW is the timer panel's outline while a session runs or
// waits, and the step outlined in its cycle: as thin as its plain edge,
// the colour saying what it does.
const sessionFrameW = 1

func (p *dashPage) showFrame(fs focus.State, at time.Time) {
	if p.timerFrame == nil {
		return
	}
	p.showFrameOn(p.timerFrame, fs, at)
}

// showFrameOn outlines f as showFrame does the timer panel (the mini
// timer's edge too).
func (p *dashPage) showFrameOn(f *canvas.Rectangle, fs focus.State, at time.Time) {
	c, w := panelStroke(), float32(1)
	switch {
	case fs.Active() && fs.Phase == model.PhaseFocus:
		c, w = cFocus(), sessionFrameW
	case fs.Active():
		c, w = cBreak(), sessionFrameW
	case fs.Wait.On():
		c, w = driftInk(at.Sub(fs.Wait.EndedAt)), sessionFrameW
	}
	if fs.Paused {
		c = withAlpha(c, 0x80)
	}
	if f.StrokeColor != c || f.StrokeWidth != w {
		f.StrokeColor, f.StrokeWidth = c, w
		f.Refresh()
	}
}

// topFill puts its first object on top at its height and gives the second
// the rest, gap below the first: a slimmer Border.
type topFill struct{ gap float32 }

func (l topFill) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	h := objs[0].MinSize().Height
	objs[0].Move(fyne.Position{})
	objs[0].Resize(fyne.NewSize(size.Width, h))
	objs[1].Move(fyne.NewPos(0, h+l.gap))
	objs[1].Resize(fyne.NewSize(size.Width, size.Height-h-l.gap))
}

func (l topFill) MinSize(objs []fyne.CanvasObject) fyne.Size {
	a, b := objs[0].MinSize(), objs[1].MinSize()
	return fyne.NewSize(max(a.Width, b.Width), a.Height+l.gap+b.Height)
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

// start begins the next phase with the current task, or pauses/resumes a
// running one.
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
			c     color.Color // the session's colour: focus or a break
		}
		var steps []step
		for i := 0; i < n; i++ {
			steps = append(steps, step{iconTomato, 2, fmt.Sprintf("Session %d", i+1), cFocus()})
			if i < n-1 {
				steps = append(steps, step{iconBreak, 1, "Short break", cBreak()})
			}
		}
		steps = append(steps, step{iconStar, 2, "Long break", cBreak()})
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
			rounded(bg, 8)
			state := "upcoming"
			switch {
			case i < fs.doneSteps:
				bg.FillColor = withAlpha(s.c, 0x88)
				state = "done"
			case i == fs.currentStep:
				bg.StrokeColor = s.c
				bg.StrokeWidth = sessionFrameW // as the panel's own outline
				state = "now"
			}
			objs = append(objs, place(bg, x, 0, w, h))
			if i == fs.currentStep && fs.progress > 0 {
				// The running step fills up from the left, inside the outline,
				// from nothing at the start to the whole tile at the end.
				if fill := progressFill(float32(fs.progress), w, h, s.c); fill != nil {
					fill.Move(fill.Position().AddXY(x, 0))
					objs = append(objs, fill)
				}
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

// stepName names step i of a cycle of n sessions (see focusView): "focus
// session 2 of 4", "short break", "long break".
func stepName(i, n int) string {
	switch {
	case i == 2*n-1:
		return "long break"
	case i%2 == 1:
		return "short break"
	}
	return fmt.Sprintf("focus session %d of %d", i/2+1, n)
}

// progressFill is the filled part of a w×h step tile at progress (0–1):
// as wide as the progress, 2 px inside the tile's outline. While it is
// narrower than the inner corners' rounding, it is shortened to stay inside
// them (as if the tile clipped it), so it grows smoothly from nothing. c
// is the session's colour it fills with.
func progressFill(progress, w, h float32, c color.Color) *canvas.Rectangle {
	x, y, fw, fh, r, ok := progressRect(progress, w, h)
	if !ok {
		return nil
	}
	fill := canvas.NewRectangle(withAlpha(c, 0x88))
	fill.CornerRadius = r
	return place(fill, x, y, fw, fh).(*canvas.Rectangle)
}

// progressRect is where progress fills a w×h tile: from its left, inside
// its outline, rounded as its corners are (ok false: too little to draw).
func progressRect(progress, w, h float32) (x, y, fw, fh, radius float32, ok bool) {
	const inset = 2
	r := roundness(6) // the rounding inside the tile's outline
	iw, ih := w-2*inset, h-2*inset
	fw = min(iw*progress, iw)
	if fw < 0.5 {
		return 0, 0, 0, 0, 0, false
	}
	dy := float32(0)
	if mid := fw / 2; mid < r { // the corner arc's height at the fill's middle
		dy = r - float32(math.Sqrt(float64(r*r-(r-mid)*(r-mid))))
	}
	return inset, inset + dy, fw, ih - 2*dy, min(r, fw/2, (ih-2*dy)/2), true
}

// cycleKey is what the cycle shows: the steps, which are done and running,
// and the running one's progress in tenths of a percent.
type cycleKey struct{ steps, done, current, permille int }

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

// previewAdd says what the text typed in Home's field will add, as the
// Tasks page does: the to-do, its due date, priority and pomodoros.
func (p *dashPage) previewAdd(s string) {
	s = strings.TrimSpace(s)
	shown := p.addHint.Visible()
	defer func() {
		if p.addHint.Visible() != shown { // a line more or less under the field
			p.board.item("tasks").content.Refresh()
		}
	}()
	if s == "" {
		p.addHint.Hide()
		return
	}
	parsed, err := p.u.svc.QuickAddPreview(s)
	p.addHint.Importance = widget.LowImportance
	if err != nil {
		p.addHint.Importance = widget.DangerImportance
		p.addHint.SetText(capitalize(err.Error()))
	} else {
		p.addHint.SetText(previewText(parsed, p.u.svc.Now()))
	}
	p.addHint.Show()
}

func (p *dashPage) addTask() {
	text := strings.TrimSpace(p.addEntry.Text)
	if text == "" {
		return
	}
	if _, err := p.u.svc.QuickAdd(text); err != nil {
		showErrAt(p.errWindow(), "Add the task", err)
		return
	}
	p.addEntry.SetText("")
	if c := fyne.CurrentApp().Driver().CanvasForObject(p.addEntry); c != nil {
		c.Focus(p.addEntry) // keep typing the next one (in a widget, in its window)
	}
}

// barLine is a thin rounded progress bar.
func barLine(frac float64) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		h := float32(6)
		y := (size.Height - h) / 2
		track := canvas.NewRectangle(tileFill())
		track.CornerRadius = roundness(h / 2)
		objs := []fyne.CanvasObject{place(track, 0, y, size.Width, h)}
		if frac > 0 {
			f := canvas.NewRectangle(tint(color.NRGBA{R: 0xc9, G: 0xc2, B: 0xd6, A: 0xff}))
			f.CornerRadius = roundness(h / 2)
			objs = append(objs, place(f, 0, y, size.Width*float32(frac), h))
		}
		return objs, nil
	}
}

// ---------------------------------------------------------------- Clock

func (p *dashPage) buildClock() fyne.CanvasObject {
	var d, t, k fyne.CanvasObject
	p.dateFg, p.dateSh, d = shadowText("", 17, fyne.TextStyle{})
	p.timeFg, p.timeSh, t = shadowText("", 76, headingStyle)
	p.taskFg, p.taskSh, k = shadowText("", 17, fyne.TextStyle{})
	p.taskLine = k
	p.ampmFg, p.ampmSh, p.ampm = shadowText("", 24, headingStyle)
	p.stateFg, p.stateSh, p.stateLine = shadowText("", 17, fyne.TextStyle{})
	p.ampm.Hide()
	p.stateLine.Hide()
	// AM/PM sits small next to the time, on its baseline.
	timeRow := container.NewHBox(t, container.NewVBox(layout.NewSpacer(), p.ampm, layout.NewSpacer()))
	p.clock = container.New(layout.NewCustomPaddedLayout(boardPadTop, 6, 6, 6), container.NewVBox(d, timeRow, p.stateLine, k))
	p.applyClock(p.u.svc.Settings())
	return p.clock
}

// clockPad is the clock's left and right padding plus the text shadow.
const clockPad = 6 + 6 + 2

// clockWidth is just wide enough for today's date and the current time,
// so the panel takes no room it doesn't need. It changes at most when the
// hour gains a digit or the date changes. The task under the clock is
// shortened to fit; the line about a running session may widen it (up to
// maxFaceLine).
func (p *dashPage) clockWidth() float32 {
	now := time.Now()
	var w float32
	if p.u.svc.Settings().Clock12h {
		w = fyne.MeasureText(now.Format("3:04"), p.timeFg.TextSize, headingStyle).Width +
			theme.Padding() + fyne.MeasureText("PM", p.ampmFg.TextSize, headingStyle).Width
	} else {
		w = fyne.MeasureText(now.Format("15:04"), p.timeFg.TextSize, headingStyle).Width
	}
	date := fyne.MeasureText(now.Format(clockDate), p.dateFg.TextSize, fyne.TextStyle{}).Width
	var line float32
	if p.faceLine != "" {
		line = min(fyne.MeasureText(p.faceLine, p.stateFg.TextSize, fyne.TextStyle{}).Width, maxFaceLine*p.clockScale)
	}
	return max(w, date, line) + clockPad
}

// clockDate is the date line's format.
const clockDate = "Monday January 2"

// maxFaceLine is how wide the line about a running session may make the
// clock (at its normal size); a longer one is shortened.
const maxFaceLine = 380

// sessionLine says what the session is doing, in its colour: in focus
// what it blocks and until when, on a break when focus is back.
func (p *dashPage) sessionLine(fs focus.State, now, at time.Time, h12 bool) (string, color.Color) {
	blocked := ""
	if pol := p.u.svc.Policy(); len(pol.Active) > 0 {
		src := pol.Active[0]
		what := src.Title // the list's name, as Today's pill has it
		if l, ok := p.u.svc.BlockList(src.ListID); ok {
			what = l.Name
		}
		if n := len(pol.Active); n > 1 {
			what = fmt.Sprintf("%s and %d more", what, n-1)
		}
		blocked = what + " blocked until " + hhmm(src.Until.Add(now.Sub(at)), h12) // the app's time shown as the computer's
	}
	join := func(a, b string) string {
		if b == "" {
			return a
		}
		return a + " · " + b
	}
	switch {
	case fs.Paused:
		return join("Paused", blocked), cMuted()
	case fs.Phase.IsBreak():
		return "Break · back to focus at " + hhmm(now.Add(fs.Remaining(at)), h12), breakInk
	}
	return join("Focus", blocked), focusInk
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
	}{{[]*canvas.Text{p.dateFg, p.dateSh, p.taskFg, p.taskSh, p.stateFg, p.stateSh}, 17}, {[]*canvas.Text{p.timeFg, p.timeSh}, 76}, {[]*canvas.Text{p.ampmFg, p.ampmSh}, 24}} {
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

// miniStat is a number of today's on a tile, with what it counts under it
// and, on hovering, a sentence about it. Focus today's tile fills toward
// the daily goal, as the timer's steps fill.
type miniStat struct {
	ink   func() color.Color // what the value means, in colour (nil: plain ink)
	value *canvas.Text
	label *canvas.Text
	fill  *fillTile // nil but on focus today
	tip   string
	obj   fyne.CanvasObject
}

func newMiniStat(tips *tipLayer, label string, fill bool) *miniStat {
	m := &miniStat{value: canvas.NewText("–", theme.Color(theme.ColorNameForeground)), label: canvas.NewText(label, cMuted())}
	m.value.TextSize = theme.TextSize() * 1.55
	m.value.TextStyle = headingStyle
	m.label.TextSize = theme.CaptionTextSize() + 1
	content := container.NewVBox(m.value, m.label)
	t := tile(content)
	if fill {
		m.fill = newFillTile(content)
		t = m.fill.obj
	}
	m.obj = newTipArea(tips, t, func() string { return m.tip })
	return m
}

// set shows v, muted when it is nothing yet, over label.
func (m *miniStat) set(v, label string, none bool) {
	m.value.Text, m.label.Text = v, label
	m.value.Color = theme.Color(theme.ColorNameForeground)
	if m.ink != nil {
		m.value.Color = m.ink()
	}
	if none {
		m.value.Color = cMuted()
	}
	m.value.Refresh()
	m.label.Color = cMuted()
	m.label.Refresh()
}

// fillTile is a tile filled from the left in the accent colour as far as
// frac, under its content: a progress bar the size of the tile.
type fillTile struct {
	bg, fill *canvas.Rectangle
	frac     float32
	obj      *fyne.Container
}

func newFillTile(content fyne.CanvasObject) *fillTile {
	f := &fillTile{bg: canvas.NewRectangle(tileFill()), fill: canvas.NewRectangle(color.Transparent)}
	rounded(f.bg, 8)
	tileFills = append(tileFills, f.bg) // recoloured with the other tiles
	f.obj = container.NewStack(f.bg, container.New(fillTileLayout{f}, f.fill),
		container.New(layout.NewCustomPaddedLayout(5, 5, 7, 7), content))
	return f
}

func (f *fillTile) set(frac float32) {
	f.frac = min(max(frac, 0), 1)
	// Focus toward the day's goal or the streak's.
	f.fill.FillColor = withAlpha(cFocus(), 0x88)
	f.obj.Refresh() // laid out again: the fill's width
}

type fillTileLayout struct{ f *fillTile }

// Layout fills as the timer's steps do (progressFill), inside the tile's
// rounded corners.
func (l fillTileLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	x, y, w, h, r, ok := progressRect(l.f.frac, size.Width, size.Height)
	l.f.fill.Hidden = !ok
	l.f.fill.CornerRadius = r
	l.f.fill.Move(fyne.NewPos(x, y))
	l.f.fill.Resize(fyne.NewSize(w, h))
	l.f.fill.Refresh()
}

func (fillTileLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

// buildStatus is the Today panel: the day's numbers, what is blocked now
// and the next block today; nothing to press (Focus now and Pause
// blocking are on the Block page and in the tray).
func (p *dashPage) buildStatus() fyne.CanvasObject {
	tips := p.u.tips
	p.stats = []*miniStat{newMiniStat(tips, "focus today", true), newMiniStat(tips, "pomodoros", false),
		newMiniStat(tips, "day streak", false), newMiniStat(tips, "tasks done", false)}
	// The numbers wear what they mean: focus amber, tasks done the green of
	// things done. Focus today keeps plain ink: its tile fills amber.
	p.stats[1].ink, p.stats[2].ink, p.stats[3].ink = cFocus, cFocus, cBreak
	p.statGrid = container.New(tileRow{})
	for _, m := range p.stats {
		p.statGrid.Add(m.obj)
	}
	p.blockRows = container.NewVBox()
	p.next = widget.NewLabel("")
	p.next.Wrapping = fyne.TextWrapWord
	p.next.Importance = widget.LowImportance
	return glassTop(container.NewVBox(p.statGrid, p.blockRows, p.next, p.buildGuard()), boardPadTop)
}

// ---------------------------------------------------------------- refresh

func (p *dashPage) refresh() {
	svc, now := p.u.svc, time.Now()
	st := svc.Settings()
	p.applyClock(st)
	if p.sounds != nil { // none in the widgets' copy
		p.sounds.refresh()
	}
	for _, s := range append(p.steppers, p.flow.steppers...) {
		s.show(st)
	}
	p.refreshToday()
	p.refreshBlocking()
	p.refreshChecklist()
	p.tick(now)
}

// refreshToday shows today's numbers and the next block today. Besides
// on events, it runs each minute: focus time grows while the timer runs,
// and a new day starts at midnight, with nothing to tell.
func (p *dashPage) refreshToday() {
	svc := p.u.svc
	st := svc.Settings()
	if t, err := svc.Today(); err == nil {
		p.showToday(t, st)
	}
	p.refreshGuard()
	// The next block, if it starts later today (one on now shows above).
	p.next.Hide()
	if sc, w, ok := svc.NextBlock(); ok && dayNumber(w.Start) == dayNumber(svc.Now()) {
		h12 := st.Clock12h
		what := ""
		if l, ok := svc.BlockList(sc.BlockListID); ok {
			what = " · blocks " + l.Name
		}
		p.next.SetText(fmt.Sprintf("Next block: %s, %s–%s%s", sc.Title, hhmm(w.Start, h12), hhmm(w.End, h12), what))
		p.next.Show()
	}
}

// showToday shows today's numbers. Pomodoros are the Pomodoro timer's:
// with Flow on Home, their tile goes.
func (p *dashPage) showToday(t app.Today, st model.Settings) {
	focus := p.stats[0]
	label, tip := "focus today", "Time focused today."
	frac := float32(0)
	if t.GoalSec > 0 {
		frac = float32(t.FocusSec) / float32(t.GoalSec)
		label = "of " + shortDur(t.GoalSec) + " goal"
		tip = fmt.Sprintf("%s of your daily goal of %s (%d%%).", shortDur(t.FocusSec), shortDur(t.GoalSec), int(min(frac, 1)*100))
		if t.FocusSec >= t.GoalSec {
			label, tip = "goal reached", fmt.Sprintf("Daily goal of %s reached: %s focused today.", shortDur(t.GoalSec), shortDur(t.FocusSec))
		}
	}
	focus.set(shortDur(t.FocusSec), label, t.FocusSec == 0)
	focus.tip = tip
	focus.fill.set(frac)

	pomos := p.stats[1]
	pomos.set(fmt.Sprint(t.Pomodoros), "pomodoros", t.Pomodoros == 0)
	pomos.tip = "Pomodoros completed today."

	// Today counts toward the streak once it has the focus a day needs.
	streak, need := p.stats[2], st.StreakMinMin*60
	left := need - t.FocusSec
	label = "streak incl. today"
	tip = fmt.Sprintf("Days in a row with at least %d min of focus, today included. Longest: %s.", st.StreakMinMin, plural(t.LongestStreak, "day"))
	if left > 0 {
		label = "streak · " + shortDur(max(left, 60)) + " to go"
		tip = fmt.Sprintf("Days in a row with at least %d min of focus, up to yesterday. Today counts after %s more. Longest: %s.",
			st.StreakMinMin, shortDur(max(left, 60)), plural(t.LongestStreak, "day"))
	}
	streak.set(fmt.Sprint(t.Streak), label, t.Streak == 0)
	streak.tip = tip

	// Tasks ticked off today, of those to do today.
	tasks := p.stats[3]
	done, total, _ := p.u.svc.TasksToday()
	tasks.set(fmt.Sprintf("%d/%d", done, total), "tasks done", done == 0)
	tasks.tip = fmt.Sprintf("%d ticked off today, of %d to do today: today's daily tasks and the to-dos due today. "+
		"Any to-do ticked off today counts.", done, total)

	if st.TimerMode == model.TimerFlow {
		pomos.obj.Hide()
	} else {
		pomos.obj.Show()
	}
	p.statGrid.Refresh()
}

// tileRow lays the tiles shown out in a row: each as wide as it needs and
// an equal share of the room left, so a long label widens its own tile,
// not all of them (Home has to fit a 900 px window).
type tileRow struct{}

func (tileRow) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	n := 0
	for _, o := range objs {
		if o.Visible() {
			m := o.MinSize()
			s.Width += m.Width
			s.Height = max(s.Height, m.Height)
			n++
		}
	}
	if n > 1 {
		s.Width += float32(n-1) * theme.Padding()
	}
	return s
}

func (l tileRow) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	var shown []fyne.CanvasObject
	for _, o := range objs {
		if o.Visible() {
			shown = append(shown, o)
		}
	}
	if len(shown) == 0 {
		return
	}
	share := (size.Width - l.MinSize(objs).Width) / float32(len(shown))
	x := float32(0)
	for _, o := range shown {
		w := o.MinSize().Width + share
		o.Move(fyne.NewPos(x, 0))
		o.Resize(fyne.NewSize(w, size.Height))
		x += w + theme.Padding()
	}
}

// shortDur is a time in whole minutes, as short as it reads: "45m",
// "2h", "1h 5m".
func shortDur(secs int) string {
	m := secs / 60
	switch {
	case m < 60:
		return fmt.Sprintf("%dm", m)
	case m%60 == 0:
		return fmt.Sprintf("%dh", m/60)
	}
	return fmt.Sprintf("%dh %dm", m/60, m%60)
}

// refreshBlocking shows what blocks now, a pill each: the list and until
// when in the accent colour, with what started it beside; a paused one in
// grey. Nothing blocked, nothing shows.
func (p *dashPage) refreshBlocking() {
	pol := p.u.svc.Policy()
	h12 := p.u.svc.Settings().Clock12h
	listName := func(src policy.Source) string {
		if l, ok := p.u.svc.BlockList(src.ListID); ok {
			return l.Name
		}
		return src.Title
	}
	var rows []fyne.CanvasObject
	for _, src := range pol.Active {
		about := src.Title
		if src.Kind == model.SourceFocus {
			about = "" // the clock and the timer say so
		}
		if src.Strict {
			about += " · strict"
		}
		until := " · until " + hhmm(src.Until, h12)
		if src.Kind == model.SourceFocus && src.Title == policy.BetweenSessions {
			until = " · until the next session"
		}
		rows = append(rows, blockRow(iconLock, listName(src)+until, true, about))
	}
	for _, src := range pol.Overridden {
		rows = append(rows, blockRow(theme.MediaPauseIcon(), listName(src)+" · paused", false, src.Title))
	}
	if web := p.u.svc.WebStatus(); web.Sites > 0 {
		switch {
		case web.Active && len(pol.Active) > 0:
			rows = append(rows, smallGrey(fmt.Sprintf("Websites: %s blocked in every browser", plural(web.Sites, "site"))))
		case web.Err != nil:
			l := widget.NewLabel("Website blocking is off: " + web.Err.Error())
			l.Wrapping, l.Importance = fyne.TextWrapWord, widget.WarningImportance
			rows = append(rows, l)
		}
	}
	p.blockRows.Objects = rows
	p.blockRows.Hidden = len(rows) == 0
	p.blockRows.Refresh()
}

// blockRow is a pill (icon and text; ember, blocking's colour, if on)
// and, beside it, what it is about in grey.
func blockRow(icon fyne.Resource, text string, on bool, about string) fyne.CanvasObject {
	bg := canvas.NewRectangle(tileFill())
	rounded(bg, 10)
	ink := theme.ColorNameForeground
	if on {
		bg.FillColor = cBlocks() // light text on it: 5:1
	}
	img := canvas.NewImageFromResource(theme.NewColoredResource(icon, ink))
	img.SetMinSize(fyne.NewSize(14, 14))
	img.FillMode = canvas.ImageFillContain
	t := canvas.NewText(text, theme.Color(ink))
	t.TextStyle.Bold = true
	t.TextSize = theme.CaptionTextSize() + 1
	pill := container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(3, 3, 8, 10),
		container.NewHBox(container.NewCenter(img), t)))
	row := container.NewHBox(pill)
	if about != "" {
		row.Add(container.NewCenter(smallGrey(about)))
	}
	return row
}

// smallGrey is a line of small grey text.
func smallGrey(s string) *canvas.Text {
	t := canvas.NewText(s, cMuted())
	t.TextSize = theme.CaptionTextSize() + 1
	return t
}

func (p *dashPage) tick(now time.Time) {
	svc := p.u.svc
	fs := svc.Focus()
	st := svc.Settings()
	// The clock face shows the computer's time; the timer counts in the
	// app's (at: the clock with a change of it taken out), as the timer
	// itself does.
	at := svc.Now()
	p.showFrame(fs, at)

	// The clock is the time of day. While a session runs, one line under
	// it says what the session is doing, in its colour; its time and task
	// are the timer panel's, so they show once.
	p.faceLine = ""
	var faceInk color.Color
	switch {
	case fs.Active():
		p.faceLine, faceInk = p.sessionLine(fs, now, at, st.Clock12h)
	case fs.Wait.On():
		p.faceLine, faceInk = p.waitLine(fs, at)
	}
	textW := p.clockWidth() - clockPad
	setShadowText(p.dateFg, p.dateSh, fitText(now.Format(clockDate), p.dateFg.TextSize, false, textW))
	if p.faceLine != "" {
		setShadowText(p.stateFg, p.stateSh, fitText(p.faceLine, p.stateFg.TextSize, false, textW))
		if p.stateFg.Color != faceInk {
			p.stateFg.Color = faceInk
			p.stateFg.Refresh()
		}
		p.stateLine.Show()
	} else {
		p.stateLine.Hide()
	}
	switch {
	case st.Clock12h:
		setShadowText(p.timeFg, p.timeSh, now.Format("3:04"))
		setShadowText(p.ampmFg, p.ampmSh, now.Format("PM"))
		p.ampm.Show()
	default:
		setShadowText(p.timeFg, p.timeSh, now.Format("15:04"))
		p.ampm.Hide()
	}
	// Under the clock: the task chosen for the next session; once one
	// runs, the timer panel says what you're working on.
	task := svc.TaskTitle(fs.WorkTask()) // not one ticked off
	setShadowText(p.taskFg, p.taskSh, fitText(task, p.taskFg.TextSize, false, textW))
	if fs.Active() {
		p.taskLine.Hide()
	} else {
		p.taskLine.Show()
	}
	n := st.LongBreakEvery
	flow := fs.Mode == focus.ModeFlow // when idle, the timer chosen on the tabs
	if v := cycleProgress(fs, n, at); !flow {
		if key := (cycleKey{n, v.doneSteps, v.currentStep, int(v.progress * 1000)}); key != p.cycleView || p.cycle.draw == nil {
			p.cycleView = key
			p.flow.barKey = ""
			p.cycle.setDraw(cycleDraw(n, v))
		}
		line := "Next: " + stepName(v.currentStep, n)
		if fs.Active() {
			line = "Now: " + stepName(v.currentStep, n) + " · then " + stepName((v.currentStep+1)%(2*n), n)
		}
		// Redrawn only when it changes: this runs every second, and any
		// redraw repaints the window (its frosted panels too).
		if line != p.stepLbl.Text || !p.stepLbl.Visible() {
			p.stepLbl.Text = line
			p.stepLbl.Show()
			p.stepLbl.Refresh()
		}
	} else {
		p.stepLbl.Hide()
	}

	// The scene's light follows the session (as a lamp: warm in focus,
	// cool on a break).
	m := moodIdle
	switch {
	case fs.Wait.On() && fs.Wait.RestartAt.IsZero() && !fs.Active():
		m = moodDrift // waiting after a break, with nothing to start it
	case !fs.Running():
	case fs.Phase.IsBreak():
		m = moodBreak
	default:
		m = moodFocus
	}
	p.u.bg.setMood(m, svc.ReduceMotion())
	if !fs.Active() && fs.Wait.On() {
		p.showWait(fs, at)
	} else if fs.Active() {
		p.waitCtl.Hide()
		p.idleView.Hide()
		p.runView.Show()
		label := strings.ToUpper(fs.Phase.Label())
		switch {
		case flow && !fs.Phase.IsBreak():
			label += " · FLOW"
		case !fs.Phase.IsBreak():
			label += fmt.Sprintf(" · %d OF %d", min(fs.Cycle+1, n), n)
		}
		if fs.Paused {
			label += " · PAUSED"
		}
		p.phase.Text = label
		p.phase.Color = cMuted() // paused
		switch {
		case fs.Paused:
		case fs.Phase.IsBreak():
			p.phase.Color = breakInk
		default:
			p.phase.Color = focusInk
		}
		p.phase.Refresh()
		p.countdown.Text = clock(fs.Remaining(at))
		if flow && fs.Phase == model.PhaseFocus { // Flow focus counts up
			p.countdown.Text = clock(fs.Elapsed(at))
		}
		p.countdown.Color = theme.Color(theme.ColorNameForeground)
		p.countdown.Refresh()
		line := ""
		switch {
		case fs.Phase.IsBreak():
			line = "Breathe. Stretch. Drink water."
		case task != "":
			line = "Working on: " + task
		}
		// A session the phone started runs here too: say so.
		if by := p.u.svc.StartedBy(); by != "" {
			if line == "" || fs.Phase.IsBreak() {
				line = "Started on " + by
			} else {
				line += " · started on " + by
			}
		}
		if w := p.runView.Size().Width; w > 0 {
			line = fitText(line, p.workingOn.TextSize, true, w)
		}
		if p.workingOn.Text != line {
			p.workingOn.Text = line
			p.workingOn.Refresh()
		}
		if bare := flow && line == ""; bare != p.lift.Visible() {
			p.lift.Hidden, p.workingOn.Hidden = !bare, bare
			p.runView.Refresh()
		}
		p.workingOn.Color = cInk()
		if fs.Paused {
			p.pauseBtn.show("RESUME", theme.MediaPlayIcon())
		} else {
			p.pauseBtn.show("PAUSE", theme.MediaPauseIcon())
		}
		p.startBtn.Hide()
		p.controls.Show()
	} else {
		p.waitCtl.Hide()
		p.runView.Hide()
		p.idleView.Show()
		p.controls.Hide()
		p.startBtn.Show()
		switch {
		case fs.Next == model.PhaseShortBreak, fs.Next == model.PhaseLongBreak:
			p.startBtn.show("START "+strings.ToUpper(fs.Next.Label()), nil)
		case flow:
			p.startBtn.show("START FLOW", nil)
		default:
			p.startBtn.show("START SESSION", nil)
		}
	}
	p.tickFlow(fs, st, flow, now, at)
	if p.board != nil { // none in the widgets' copy
		p.board.refit() // a panel's content may have grown or shrunk
	}
}

// vstack stacks objects at their minimum heights with a fixed gap, each as
// wide as the container, and centres the stack vertically when there is
// room to spare (or, top, keeps it at the top).
type vstack struct {
	gap float32
	top bool
}

func (l vstack) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	y := (size.Height - l.MinSize(objs).Height) / 2
	if l.top {
		y = 0
	}
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		h := o.MinSize().Height
		o.Move(fyne.NewPos(0, max(y, 0)))
		o.Resize(fyne.NewSize(size.Width, h))
		y += h + l.gap
	}
}

func (l vstack) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	n := 0
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		s.Width = max(s.Width, m.Width)
		s.Height += m.Height
		n++
	}
	if n > 1 {
		s.Height += float32(n-1) * l.gap
	}
	return s
}

// wrapLayout lays objects out left to right at their minimum sizes, as
// many to a row as fit the width, each row as tall as its tallest. How
// tall that is depends on the width, which MinSize isn't told: it takes
// the width last laid out at (wrapWidth before any), and changed is called
// when a layout finds the height is no longer that (the panel then takes
// its new height).
type wrapLayout struct {
	gap     float32
	width   float32 // laid out at last; 0: not yet
	height  float32 // that needed then
	changed func()
}

// wrapWidth is the width a wrapLayout is taken to have before it is laid out.
const wrapWidth = 420

// lay places objs in rows w wide (only if place) and returns the height.
func (l *wrapLayout) lay(objs []fyne.CanvasObject, w float32, place bool) float32 {
	var x, y, rowH float32
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		if x > 0 && x+m.Width > w {
			x, y, rowH = 0, y+rowH+l.gap, 0
		}
		if place {
			o.Move(fyne.NewPos(x, y))
			o.Resize(fyne.NewSize(min(m.Width, w), m.Height))
		}
		x += m.Width + l.gap
		rowH = max(rowH, m.Height)
	}
	return y + rowH
}

func (l *wrapLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	h := l.lay(objs, size.Width, true)
	l.width = size.Width
	if h != l.height {
		l.height = h
		if l.changed != nil {
			l.changed()
		}
	}
}

func (l *wrapLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var w float32
	for _, o := range objs {
		if o.Visible() {
			w = max(w, o.MinSize().Width)
		}
	}
	at := l.width
	if at <= 0 {
		at = wrapWidth
	}
	return fyne.NewSize(w, l.lay(objs, max(at, w), false))
}

// chevButton is a stepper's slim arrow button: as wide as the tile but
// only as tall as its icon, so the Pomodoro panel stays compact.
type chevButton struct {
	widget.BaseWidget
	keyFocus
	icon    fyne.Resource
	onTap   func()
	hovered bool
	name    string // for screen readers: "Focus longer"
}

func newChevButton(icon fyne.Resource, onTap func()) *chevButton {
	b := &chevButton{icon: icon, onTap: onTap}
	b.ExtendBaseWidget(b)
	return b
}

func (b *chevButton) Tapped(*fyne.PointEvent)        { b.onTap() }
func (b *chevButton) Cursor() desktop.Cursor         { return desktop.PointerCursor }
func (b *chevButton) MouseMoved(*desktop.MouseEvent) {}
func (b *chevButton) MouseIn(*desktop.MouseEvent) {
	b.hovered = true
	b.Refresh()
}
func (b *chevButton) MouseOut() {
	b.hovered = false
	b.Refresh()
}

func (b *chevButton) CreateRenderer() fyne.WidgetRenderer {
	b.focusable(b, func() string { return b.name }, func() { b.Tapped(nil) })
	return focusRinged(&b.keyFocus, b.drawn(), 6)
}

func (b *chevButton) drawn() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(color.Transparent)
	rounded(bg, 5)
	img := canvas.NewImageFromResource(b.icon)
	img.FillMode = canvas.ImageFillContain
	r := &chevRenderer{b: b, bg: bg, img: img}
	r.Refresh()
	return r
}

type chevRenderer struct {
	b   *chevButton
	bg  *canvas.Rectangle
	img *canvas.Image
}

const chevIcon = 14

func (r *chevRenderer) Layout(size fyne.Size) {
	r.bg.Resize(size)
	r.img.Move(fyne.NewPos((size.Width-chevIcon)/2, (size.Height-chevIcon)/2))
	r.img.Resize(fyne.NewSize(chevIcon, chevIcon))
}

func (r *chevRenderer) MinSize() fyne.Size { return fyne.NewSize(chevIcon+10, chevIcon+3) }

func (r *chevRenderer) Refresh() {
	r.Layout(r.b.Size()) // a remade renderer is never laid out (see rowsRenderer)
	if r.b.hovered {
		r.bg.FillColor = theme.Color(theme.ColorNameHover)
	} else {
		r.bg.FillColor = color.Transparent
	}
	r.bg.Refresh()
	r.img.Refresh()
}

func (r *chevRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.bg, r.img} }
func (r *chevRenderer) Destroy()                     {}

// firstDrawnLast is a VBox whose first row is its last object: that row is
// drawn over the others, so what it draws past its bottom edge (a chart's
// tooltip) is seen.
type firstDrawnLast struct{}

func (firstDrawnLast) rows(objs []fyne.CanvasObject) []fyne.CanvasObject {
	return append([]fyne.CanvasObject{objs[len(objs)-1]}, objs[:len(objs)-1]...)
}

func (l firstDrawnLast) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	layout.NewVBoxLayout().Layout(l.rows(objs), size)
}

func (l firstDrawnLast) MinSize(objs []fyne.CanvasObject) fyne.Size {
	return layout.NewVBoxLayout().MinSize(l.rows(objs))
}

// musicSlot centres the music bar between the docks, at most musicBarMaxW
// wide, and gives it its height. It asks for no more width than the bar's
// narrowest arrangement, so the bar never makes the window wider.
type musicSlot struct{}

// musicSlot centres the music bar, and the background video's button
// right after it when it shows (the two centred together).
func (musicSlot) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	bar := objs[0]
	extra := float32(0)
	if len(objs) > 1 && objs[1].Visible() {
		extra = objs[1].MinSize().Width + musicSlotGap
	}
	w := min(size.Width-16-extra, musicBarMaxW)
	h := bar.MinSize().Height
	x := (size.Width - w - extra) / 2
	bar.Move(fyne.NewPos(x, (size.Height-h)/2))
	bar.Resize(fyne.NewSize(w, h))
	if extra > 0 {
		b := objs[1].MinSize()
		objs[1].Move(fyne.NewPos(x+w+musicSlotGap, (size.Height-b.Height)/2))
		objs[1].Resize(b)
	}
}

const musicSlotGap = 10

func (musicSlot) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	if m := objs[0]; m.Visible() {
		s = fyne.NewSize(m.MinSize().Width+16, m.MinSize().Height)
	}
	if len(objs) > 1 && objs[1].Visible() {
		b := objs[1].MinSize()
		s = fyne.NewSize(s.Width+b.Width+musicSlotGap, max(s.Height, b.Height))
	}
	return s
}
