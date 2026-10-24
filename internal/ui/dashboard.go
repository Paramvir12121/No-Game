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
)

// The dashboard floats on the backdrop: a Pomodoro panel and a checklist on
// the right, today's status top-left and a big clock bottom-left.

type dashPage struct {
	u       *UI
	root    *fyne.Container
	board   *board
	panels  []*dockPanel
	notes   *keyEntry // the Home note's text (dashnotes.go)
	noteEd  *noteEditor
	pick    *widget.Button // the Home note's name: a menu of the notes
	sounds  *soundsPanel
	music   *musicBar
	lock    *navButton
	full    *navButton      // full screen on and off
	dockRow *fyne.Container // the dock buttons and the music player

	// Pomodoro panel
	idleView  *fyne.Container
	runView   *fyne.Container
	steppers  []*stepper
	phase     *canvas.Text
	countdown *canvas.Text
	workingOn *canvas.Text
	cycle     *chart
	cycleView cycleKey // what the cycle shows, to redraw it only when that changes
	controls  *fyne.Container
	startBtn  *widget.Button
	pauseBtn  *widget.Button
	skipBtn   *widget.Button
	flow      flowParts         // the Flow timer's side (flowpanel.go)
	lift      *canvas.Rectangle // drops the time to the middle (see buildPomodoro)

	// Task panel (checklist.go)
	items    []app.ChecklistItem // shown, in order
	sort     *sortable           // the task rows; drag to reorder
	rowCache *rowCache
	doneBar  *chart
	doneLbl  *widget.Label
	addEntry *keyEntry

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
		{key: "tasks", icon: iconTasksDock, on: true},
		{key: "timer", icon: iconTomato, on: true},
		{key: "today", icon: theme.CalendarIcon(), on: true},
		{key: "notes", icon: theme.DocumentCreateIcon(), on: false},
		{key: "clock", icon: iconBreak, on: true, left: true},
		{key: "sounds", icon: iconSoundsDock, on: false, left: true},
		{key: "music", icon: theme.MediaMusicIcon(), on: true, left: true, obj: p.music.obj},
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
		dp.btn = newNavButton(dp.icon, "", func() { p.toggle(dp) })
		dp.btn.d = 48
		dp.btn.onHover = func() { p.board.clearHot() }
		dp.btn.setSelected(dp.on)
		if !dp.on {
			dp.obj.Hide()
		}
		if dp.left {
			leftDock.Add(dp.btn)
		} else {
			dock.Add(dp.btn)
		}
	}

	// The lock keeps panels from being moved or resized by accident.
	p.lock = newNavButton(iconUnlock, "", p.toggleLock)
	p.lock.d = 36
	p.lock.onHover = func() { p.board.clearHot() }
	var locked bool
	u.svc.LoadPref("dash.locked", &locked)
	p.setLocked(locked)

	p.full = newNavButton(theme.ViewFullScreenIcon(), "", u.toggleFullScreen)
	p.full.d = 36
	p.full.onHover = func() { p.board.clearHot() }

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
		container.NewBorder(nil, nil, container.NewCenter(leftDock), container.NewHBox(container.NewCenter(p.lock),
			container.New(layout.NewCustomPaddedLayout(0, 0, 10, 10), dock), container.NewCenter(p.full)),
			container.New(&musicSlot{}, p.music.obj, u.video.btn)))
	p.root = container.NewStack(p.board.catcher,
		container.New(layout.NewCustomPaddedLayout(dashMargin, dashMargin, dashMargin, dashMargin),
			container.NewBorder(nil, p.dockRow, nil, nil, p.board.obj)))
	return p
}

// dashMargin is Home's margin to the window edge; dockGap is the room
// above the dock row.
const dashMargin, dockGap = 10, 8

// dockMid is how far the middle of the dock buttons (centred in the dock
// row) is above the bottom of the page area, on any page: the rail puts
// Settings level with them.
func (p *dashPage) dockMid() float32 {
	return dashMargin + (p.dockRow.MinSize().Height-dockGap)/2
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

// showFullScreen shows on the full-screen button whether the window fills
// the screen; tapping it then goes back to a window.
func (p *dashPage) showFullScreen(on bool) {
	p.full.setSelected(on)
	if on {
		p.full.icon = theme.ViewRestoreIcon()
	} else {
		p.full.icon = theme.ViewFullScreenIcon()
	}
	p.full.Refresh()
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
	icon fyne.Resource
	obj  fyne.CanvasObject
	btn  *navButton
	on   bool
	left bool // in the dock at the bottom left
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

// stepper is one "Session / Short break / Long break / Repeat" column.
type stepper struct {
	value    *canvas.Text
	up, down *chevButton
	get      func(model.Settings) int
	obj      fyne.CanvasObject
	flow     bool // one of Flow's: changes are gathered, then asked about together
	// Flow's: the label and unit for the question, how to set the value,
	// and the value chosen but not yet made (nil: none).
	label, unit string
	set         func(*model.Settings, int)
	pending     *int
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
	s.value.Text = fmt.Sprint(s.shown(st))
	s.value.Color = theme.Color(theme.ColorNameForeground)
	if s.pending != nil {
		s.value.Color = accent()
	}
	s.value.Refresh()
}

func (p *dashPage) newStepper(label, unit string, step, lo, hi int, get func(model.Settings) int, set func(*model.Settings, int)) *stepper {
	s := &stepper{get: get, label: label, unit: unit, set: set}
	title := func(v int) string { return fmt.Sprintf("Set %s to %d %s", strings.ToLower(label), v, unit) }
	s.value = canvas.NewText("0", theme.Color(theme.ColorNameForeground))
	s.value.TextSize = 28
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
		if s.flow {
			// Flow's timer: the value is only chosen; once the arrows rest,
			// the changes are asked about together (flowEdited).
			s.pending = &v
			if v == get(st) {
				s.pending = nil // back where it was
			}
			s.show(st)
			p.flowEdited()
			return
		}
		set(&st, v)
		withUnlock(p.u.w, p.u.svc, title(v), func(tok string) error { return p.u.svc.SaveSettings(st, tok) })
	}
	s.up = newChevButton(iconChevUp, func() { change(step) })
	s.down = newChevButton(iconChevDown, func() { change(-step) })
	cap := func(t string) *canvas.Text {
		c := canvas.NewText(t, cMuted())
		c.TextSize = theme.CaptionTextSize() + 1
		c.Alignment = fyne.TextAlignCenter
		return c
	}
	s.obj = container.New(vstack{gap: 3}, cap(label), tile(container.New(vstack{gap: 1}, s.up, s.value, cap(unit), s.down)))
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
	p.flow.pomoIdle = container.New(vstack{}, container.NewGridWithColumns(4, cols...))
	p.buildFlow()
	p.idleView = container.New(maxStack{}, p.flow.pomoIdle, p.flow.idle)

	p.phase = canvas.NewText("", cMuted())
	p.phase.TextSize = theme.TextSize()
	p.phase.TextStyle = headingStyle
	p.phase.Alignment = fyne.TextAlignCenter
	p.countdown = canvas.NewText("25:00", theme.Color(theme.ColorNameForeground))
	p.countdown.TextSize = 46
	p.countdown.TextStyle = headingStyle
	p.countdown.Alignment = fyne.TextAlignCenter
	p.pauseBtn = widget.NewButtonWithIcon("PAUSE", theme.MediaPauseIcon(), p.u.trayFocusAction)
	p.skipBtn = widget.NewButtonWithIcon("SKIP", theme.MediaSkipNextIcon(), func() {
		withUnlock(p.u.w, p.u.svc, "Skip the focus session", p.u.svc.FocusSkip)
	})
	stop := widget.NewButtonWithIcon("STOP", theme.MediaStopIcon(), p.u.stopFocusDialog)
	more := widget.NewButtonWithIcon("+5", theme.ContentAddIcon(), func() { p.u.svc.FocusExtend(5) })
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
	p.startBtn = widget.NewButtonWithIcon("START SESSION", theme.MediaPlayIcon(), p.start)
	p.startBtn.Importance = widget.HighImportance

	// Idle: steppers, the cycle and START. Running: the countdown, the cycle
	// (with the current step filling up) and the controls. Each area keeps
	// the size of its larger view, so the panel doesn't change height.
	// When the panel is made taller, the top area takes the extra room and
	// keeps its content centred.
	top := container.New(topFill{gap: 3}, container.NewCenter(p.flow.tabs), container.New(maxStack{}, p.idleView, p.runView))
	bottom := container.New(maxStack{}, p.startBtn, p.controls, p.flow.focusCtl, p.flow.breakCtl)
	// The cycle is drawn after the buttons under it, so its tooltip (shown
	// under the pointer) is over them rather than hidden by them.
	return glassTop(container.NewBorder(nil, container.New(firstDrawnLast{}, bottom, p.cycle), nil, nil, top), boardPadTop)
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
				bg.FillColor = accentA(0x88)
				state = "done"
			case i == fs.currentStep:
				bg.StrokeColor = accent()
				bg.StrokeWidth = 2
				state = "now"
			}
			objs = append(objs, place(bg, x, 0, w, h))
			if i == fs.currentStep && fs.progress > 0 {
				// The running step fills up from the left, inside the outline,
				// from nothing at the start to the whole tile at the end.
				if fill := progressFill(float32(fs.progress), w, h); fill != nil {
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

// progressFill is the filled part of a w×h step tile at progress (0–1):
// as wide as the progress, 2 px inside the tile's outline. While it is
// narrower than the inner corners' rounding, it is shortened to stay inside
// them (as if the tile clipped it), so it grows smoothly from nothing.
func progressFill(progress, w, h float32) *canvas.Rectangle {
	const inset, r = 2, 6 // r: the rounding inside the tile's outline
	iw, ih := w-2*inset, h-2*inset
	fw := min(iw*progress, iw)
	if fw < 0.5 {
		return nil
	}
	dy := float32(0)
	if mid := fw / 2; mid < r { // the corner arc's height at the fill's middle
		dy = r - float32(math.Sqrt(float64(r*r-(r-mid)*(r-mid))))
	}
	fill := canvas.NewRectangle(accentA(0x88))
	fill.CornerRadius = min(r, fw/2, (ih-2*dy)/2)
	return place(fill, inset, inset+dy, fw, ih-2*dy).(*canvas.Rectangle)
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

func (p *dashPage) addTask() {
	text := strings.TrimSpace(p.addEntry.Text)
	if text == "" {
		return
	}
	if _, err := p.u.svc.QuickAdd(text); err != nil {
		showErr(p.u.w, err)
		return
	}
	p.addEntry.SetText("")
	p.u.w.Canvas().Focus(p.addEntry) // keep typing the next one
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
			f := canvas.NewRectangle(pick(variant(), accent(), tint(color.NRGBA{R: 0xc9, G: 0xc2, B: 0xd6, A: 0xff})))
			f.CornerRadius = h / 2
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
	p.ampmFg, p.ampmSh, p.ampm = shadowText("", 24, headingStyle)
	p.ampm.Hide()
	// AM/PM sits small next to the time, on its baseline.
	timeRow := container.NewHBox(t, container.NewVBox(layout.NewSpacer(), p.ampm, layout.NewSpacer()))
	p.clock = container.New(layout.NewCustomPaddedLayout(boardPadTop, 6, 6, 6), container.NewVBox(d, timeRow, k))
	p.applyClock(p.u.svc.Settings())
	return p.clock
}

// clockPad is the clock's left and right padding plus the text shadow.
const clockPad = 6 + 6 + 2

// clockWidth is just wide enough for today's date and the current time,
// so the panel takes no room it doesn't need. It changes at most when the
// hour gains a digit or the date changes. The task under the clock is
// shortened to fit.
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
	return max(w, date) + clockPad
}

// clockDate is the date line's format.
const clockDate = "Monday January 2"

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
	m.value.TextStyle = headingStyle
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
	p.sounds.refreshTheme()
	for _, s := range append(p.steppers, p.flow.steppers...) {
		s.show(st)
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
		h12 := svc.Settings().Clock12h
		when := relDay(w.Start, now) + " " + hhmm(w.Start, h12) + "–" + hhmm(w.End, h12)
		if !w.Start.After(now) {
			when = "now, until " + hhmm(w.End, h12)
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
	h12 := p.u.svc.Settings().Clock12h
	var lines []string
	for _, src := range pol.Active {
		name := src.Title
		if l, ok := p.u.svc.BlockList(src.ListID); ok {
			name += ": " + l.Name
		}
		line := fmt.Sprintf("Blocking (%s) until %s", name, hhmm(src.Until, h12))
		if src.Strict {
			line += " (strict)"
		}
		lines = append(lines, line)
	}
	for _, src := range pol.Overridden {
		lines = append(lines, src.Title+" is paused")
	}
	if web := p.u.svc.WebStatus(); web.Sites > 0 {
		switch {
		case web.Active:
			lines = append(lines, fmt.Sprintf("Websites: %d blocked in every browser", web.Sites))
		case web.Err != nil:
			lines = append(lines, "Website blocking is off: "+web.Err.Error())
		}
	}
	if len(lines) == 0 {
		lines = append(lines, "Nothing is blocked right now.")
	}
	p.blockStatus.SetText(strings.Join(lines, "\n"))
	if _, ok := p.u.svc.ManualFocus(); ok {
		p.focusNowBtn.SetText("Stop focus now")
		p.focusNowBtn.OnTapped = func() {
			withUnlock(p.u.w, p.u.svc, "Stop focus now", p.u.svc.StopManualFocus)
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

	textW := p.clockWidth() - clockPad
	setShadowText(p.dateFg, p.dateSh, fitText(now.Format(clockDate), p.dateFg.TextSize, false, textW))
	if st.Clock12h {
		setShadowText(p.timeFg, p.timeSh, now.Format("3:04"))
		setShadowText(p.ampmFg, p.ampmSh, now.Format("PM"))
		p.ampm.Show()
	} else {
		setShadowText(p.timeFg, p.timeSh, now.Format("15:04"))
		p.ampm.Hide()
	}
	// Under the clock: the current task, if one is chosen.
	task := svc.TaskTitle(fs.TaskID)
	setShadowText(p.taskFg, p.taskSh, fitText(task, p.taskFg.TextSize, false, textW))
	n := st.LongBreakEvery
	flow := fs.Mode == focus.ModeFlow // when idle, the timer chosen on the tabs
	if v := cycleProgress(fs, n, now); !flow {
		if key := (cycleKey{n, v.doneSteps, v.currentStep, int(v.progress * 1000)}); key != p.cycleView || p.cycle.draw == nil {
			p.cycleView = key
			p.flow.barKey = ""
			p.cycle.setDraw(cycleDraw(n, v))
		}
	}

	if fs.Active() {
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
		p.phase.Color = cMuted()
		p.phase.Refresh()
		p.countdown.Text = clock(fs.Remaining(now))
		if flow && fs.Phase == model.PhaseFocus { // Flow focus counts up
			p.countdown.Text = clock(fs.Elapsed(now))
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
		switch {
		case fs.Next == model.PhaseShortBreak, fs.Next == model.PhaseLongBreak:
			p.startBtn.SetText("START " + strings.ToUpper(fs.Next.Label()))
		case flow:
			p.startBtn.SetText("START FLOW")
		default:
			p.startBtn.SetText("START SESSION")
		}
	}
	p.tickFlow(fs, st, flow, now)
	p.board.refit() // a panel's content may have grown or shrunk
}

// focusNowDialog starts a manual block ("Focus now for N minutes").
func (p *dashPage) focusNowDialog() {
	svc := p.u.svc
	lists := newListPicker("")
	lists.load(svc.BlockLists(), svc.Settings().FocusBlockListID)
	mins := newKeySelectEntry([]string{"25", "50", "90", "120"})
	mins.SetText("50")
	action := widget.NewSelect(actionOptions(), nil)
	action.SetSelected(actionLabels[model.ActionTerminate])
	strict := widget.NewCheck("Strict: no pausing, no quitting until it ends", nil)
	strictCloses(strict, action)
	showForm("Focus now", "Start", "Cancel", []*widget.FormItem{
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
	mins := newKeySelectEntry([]string{"5", "10", "15", "30"})
	mins.SetText(fmt.Sprint(min(10, st.MaxOverrideMin)))
	items := []*widget.FormItem{widget.NewFormItem("Minutes", mins)}
	budget := "unlimited"
	if st.DailyOverrideBudget > 0 {
		budget = fmt.Sprintf("%d per day", st.DailyOverrideBudget)
	}
	hint := widget.NewLabel(fmt.Sprintf("Up to %d minutes. Pauses: %s.", st.MaxOverrideMin, budget))
	hint.Importance = widget.LowImportance
	items = append(items, widget.NewFormItem("", hint))
	showForm("Pause blocking", "Pause", "Cancel", items, func(ok bool) {
		if ok {
			n := atoi(mins.Text, 0)
			withUnlock(p.u.w, svc, fmt.Sprintf("Pause blocking for %d minutes", min(n, st.MaxOverrideMin)),
				func(tok string) error { return svc.PauseAll(n, tok) })
		}
	}, p.u.w)
}

// vstack stacks objects at their minimum heights with a fixed gap, each as
// wide as the container, and centres the stack vertically when there is
// room to spare.
type vstack struct{ gap float32 }

func (l vstack) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	y := (size.Height - l.MinSize(objs).Height) / 2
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

// chevButton is a stepper's slim arrow button: as wide as the tile but
// only as tall as its icon, so the Pomodoro panel stays compact.
type chevButton struct {
	widget.BaseWidget
	icon    fyne.Resource
	onTap   func()
	hovered bool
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
	bg := canvas.NewRectangle(color.Transparent)
	bg.CornerRadius = 5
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
