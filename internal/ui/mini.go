package ui

import (
	"errors"
	"fmt"
	"image/color"
	"log/slog"
	"runtime"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/platform"
)

// The mini timer is No-Game made small: a little borderless panel, drawn
// like the app's own (rounded, a hairline edge, slightly see-through),
// kept above other windows and dragged by its body, so it can sit in a
// corner while you work. Three lines: what the timer is doing (idle, a
// Pomodoro / Flow switch) with minimize and back to No-Game; the time and
// its buttons; the current task, which drops down today's tasks. A thin
// bar along the bottom shows how far the step has gone. On Windows it
// opens where it was left. It opens from Home's More, the tray or Ctrl+M,
// or at start with Settings → Appearance → Open as the mini timer. The
// main window hides meanwhile.

const (
	miniPosPref   = "mini.pos"   // [x, y] in screen pixels, where it was left
	miniStartPref = "mini.start" // open as the mini timer
	miniTopPref   = "mini.top"   // kept above other windows (default on)
	miniSeePref   = "mini.see"   // see-through while the pointer is away (default on)
)

// miniOpacity is how opaque the mini timer is (of 255): the desktop shows
// through it a little, the time still easy to read. With the mouse over
// it, it is solid (miniSolid).
const (
	miniOpacity = 204 // 80 %
	miniSolid   = 255
)

// miniHoverEvery is how often the mini timer looks whether the mouse is
// over it (Windows tells a window's controls, not the window, when the
// pointer comes and goes, so it asks where the pointer is).
const miniHoverEvery = 100 * time.Millisecond

// miniCornerD is the size of the buttons at its top right.
const miniCornerD = 20

// miniW, miniH are the mini timer's size; miniAskW, miniAskH its size
// while it asks something (the unlock, why a session stopped).
const (
	miniW, miniH       = 320, 104
	miniAskW, miniAskH = 460, 400
)

// miniWinW, miniWinH are the window's size, made once: room for the timer,
// its list and what it asks. Windows draws a window resized after it shows
// squeezed into its old size, so the window never changes size: it is cut
// to the panel (clip), the rest neither drawn nor in the way of clicks,
// and the panel grows and shrinks inside it.
const miniWinW, miniWinH = miniAskW, max(miniAskH, miniH+miniListH)

type miniTimer struct {
	u     *UI
	w     fyne.Window
	shown bool

	panel  *canvas.Rectangle // the panel: all of the window that shows
	phase  *canvas.Text      // the step, while one is on
	modes  fyne.CanvasObject // idle: Pomodoro / Flow
	pomo   *miniChip
	flow   *miniChip
	hint   *canvas.Text // beside the modes: "then 5 min break"
	time   *canvas.Text
	toggle *miniRound    // Start, Pause, Resume or Focus
	brk    *miniButton   // Flow: take a break; shown during Flow's focus
	skip   *miniButton   // a break: skip it
	stop   *miniButton   // a step on: stop it
	music  *miniButton   // during focus with music: plays and pauses it
	small  []*miniButton // minimize and back, at the top right
	task   *miniTaskLine
	prog   *miniEdgeBar
	edge   *canvas.Rectangle // the panel's edge line, over the rest
	line   *canvas.Rectangle // between the timer and its open list
	list   *miniList
	body   *fyne.Container
	// buttons is the row of buttons beside the time.
	buttons *fyne.Container

	listOpen  bool
	listUp    bool // the list opened above the timer (near the screen's bottom)
	listShift int  // the pixels the window moved up for it, to move back
	asking    bool // enlarged while it asks something
	askFrom   [2]int
	laidOut   string      // layoutKey when last laid out
	clipped   [5]int      // the window's cut, as last set (see clip)
	lineKey   miniLineKey // what the task line shows, to redo it on a change
	taskGen   int         // bumped as the tasks change
	pending   int         // the focus length being chosen with the wheel (0: none)
	pendingN  int         // counts wheel turns: only the last saves

	// Solid while the mouse is over it. Fyne says when the pointer comes
	// and goes, over the body (miniDrag) and over each button, which count
	// the pointer in and out (inside); a short wait before turning
	// see-through again lets the pointer move from one to the next without
	// a flicker. Windows can also say when the pointer has gone (Fyne may
	// not hear it leave a window it isn't focused on), so a goroutine asks
	// it every miniHoverEvery while the mini timer shows (watchHover). The
	// opacity is set on the UI thread.
	solid     bool
	inside    int                         // the parts the pointer is over (0 or 1, but counted)
	after     func(time.Duration, func()) // runs f on the UI thread after d; tests replace it
	stopHover chan struct{}
	minimized bool                                  // put away with its Minimize (until brought back or closed)
	over      func(hwnd uintptr) bool               // platform.CursorOver; tests replace it
	overNow   func() bool                           // overWindow; tests replace it
	opacity   func(hwnd uintptr, alpha uint8) error // platform.SetOpacity; tests replace it
	menu      func(hwnd uintptr, items []platform.MenuItem) int
	warned    bool // a failed opacity change is logged once
	logged    int  // opacity changes logged since it opened (the first few)
}

// miniLineKey is what decides the task line's text.
type miniLineKey struct {
	task  int64
	phase model.Phase
	wait  bool
	n     int // bumped by task changes
}

// openMini shows the mini timer in place of the main window, or brings
// it back if it was minimized.
//
// Each opening builds a new window. One kept hidden between openings
// could come back showing what it last drew (a graphics driver can lose a
// window's surface while it is hidden or the screen is off), and while
// shut it took no updates: the mini timer stayed on "Break over" over a
// focus started in the full window. A new window draws the present.
func (u *UI) openMini() {
	if u.mini != nil && u.mini.shown {
		u.mini.restore()
		return
	}
	u.mini = newMiniTimer(u)
	m := u.mini
	if u.visible {
		u.hide()
	}
	m.shown, m.inside = true, 0
	m.refresh()
	m.w.Show()
	m.place()
	m.native(func(hwnd uintptr) {
		platform.KeepOnTop(hwnd, m.pref(miniTopPref))
		m.clip(hwnd)
		m.solid, m.logged = true, 0 // so setSolid makes it see-through
		m.setSolid(false, "opening")
		m.watchHover(hwnd)
	})
}

// minimize puts the mini timer away: on Windows to the taskbar, elsewhere
// (no minimize there) hidden. The tray's Mini timer brings it back.
func (m *miniTimer) minimize() {
	done := false
	m.native(func(hwnd uintptr) {
		done = true
		platform.MinimizeWindow(hwnd)
	})
	if !done {
		m.w.Hide()
	}
	m.minimized = true
}

// restore brings the mini timer back from minimized.
func (m *miniTimer) restore() {
	if !m.minimized {
		m.w.RequestFocus()
		return
	}
	m.minimized = false
	done := false
	m.native(func(hwnd uintptr) {
		done = true
		platform.RestoreWindow(hwnd)
	})
	if !done {
		m.w.Show()
	}
	m.update()
}

// closeMini hides the mini timer, remembering where it was.
func (u *UI) closeMini() {
	m := u.mini
	if m == nil || !m.shown {
		return
	}
	m.closeList() // first: a list opened upward moved the window up
	// A question still showing goes (unanswered): it would keep the mini
	// timer asking when it opens again.
	for top := m.w.Canvas().Overlays().Top(); top != nil; top = m.w.Canvas().Overlays().Top() {
		m.w.Canvas().Overlays().Remove(top)
	}
	if m.asking {
		m.asking = false
		m.resize()
	}
	if !m.minimized { // a minimized window is off the screen
		m.native(func(hwnd uintptr) {
			if x, y, ok := platform.WindowPos(hwnd); ok {
				u.svc.SavePref(miniPosPref, [2]int{x, y})
			}
		})
	}
	m.shown, m.minimized, m.pending = false, false, 0
	if m.stopHover != nil {
		close(m.stopHover)
		m.stopHover = nil
	}
	m.w.Close() // not hidden: the next opening builds it anew (openMini)
}

// setSolid makes the mini timer solid (on) or see-through, if it isn't
// already. On the UI thread.
// why says what asked (for the log: the first few changes each time it
// opens are logged, to tell where hovering goes wrong if it does).
func (m *miniTimer) setSolid(on bool, why string) {
	if on == m.solid || !m.shown {
		return
	}
	m.solid = on
	alpha := uint8(miniOpacity)
	if on || !m.pref(miniSeePref) {
		alpha = miniSolid
	}
	done := false
	m.native(func(hwnd uintptr) {
		done = true
		err := m.opacity(hwnd, alpha)
		if m.logged < 6 {
			m.logged++
			slog.Info("mini timer: opacity", "solid", on, "alpha", alpha, "asked by", why, "err", err)
		}
		if err != nil && !m.warned {
			m.warned = true
			slog.Warn("mini timer: its opacity can't be changed", "err", err)
		}
	})
	if !done && m.logged < 6 && runtime.GOOS == "windows" {
		m.logged++
		slog.Warn("mini timer: no window handle to change its opacity", "solid", on, "asked by", why)
	}
}

// watchHover asks Windows, while the mini timer shows, whether the mouse is
// over the window hwnd, and has the UI thread make it solid or see-through
// as that changes. The goroutine keeps its own state: one left from a mini
// timer closed and opened again at once shares nothing with the next.
func (m *miniTimer) watchHover(hwnd uintptr) {
	if m.stopHover != nil {
		return
	}
	stop := make(chan struct{})
	m.stopHover = stop
	over := m.over
	if r := platform.CursorReport(hwnd); r != "" {
		slog.Info("mini timer: watching the pointer", "where", r, "over", over(hwnd))
	}
	go func() {
		t := time.NewTicker(miniHoverEvery)
		defer t.Stop()
		was := false
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if now := over(hwnd); now != was {
					was = now
					slog.Debug("mini timer: pointer", "over", now)
					fyne.Do(func() { m.setSolid(now, "the pointer check") })
				}
			}
		}
	}()
}

// relayout closes the gap a hidden button leaves (and opens room for one
// shown): a container hidden or shown doesn't lay its row out again.
func (m *miniTimer) relayout() {
	if m.body != nil {
		m.buttons.Refresh()
		m.body.Refresh()
	}
}

// miniLeaveWait is how long the mini timer stays solid after the pointer
// leaves a part of it: long enough for the pointer to come over the next.
const miniLeaveWait = 120 * time.Millisecond

// pointerIn is the pointer coming over a part of the mini timer.
func (m *miniTimer) pointerIn(why string) {
	m.inside++
	m.setSolid(true, why)
}

// pointerOut is the pointer leaving a part: see-through again, unless it
// has come over another part meanwhile.
func (m *miniTimer) pointerOut() {
	if m.inside > 0 {
		m.inside--
	}
	m.after(miniLeaveWait, func() {
		// Fyne says the pointer has left the body when it goes onto a part
		// that takes the pointer itself (a task's tick, the add field) and
		// isn't counted in: ask Windows whether it is still over the window.
		if m.inside == 0 && !m.overNow() {
			m.setSolid(false, "the pointer going out")
		}
	})
}

// overWindow is whether the pointer is over the mini timer's window, as
// Windows tells it (false where it can't).
func (m *miniTimer) overWindow() bool {
	over := false
	m.native(func(hwnd uintptr) { over = m.over(hwnd) })
	return over
}

// miniButton is a mini timer button that answers the pointer at once: a
// round light behind it while the pointer is over it, brighter while
// pressed, and a hand cursor. It also counts towards the window's hover.
type miniButton struct {
	namedButton
	m     *miniTimer
	ring  *canvas.Rectangle // its faint round ground and edge
	glow  *canvas.Rectangle // over the ground: lighter under the pointer
	box   *fyne.Container   // the ground, the glow and the button, for the button row
	pill  bool              // as wide as its text (Flow's break), not round
	small bool              // a window button at the top right
}

// miniButtonD is the size of the round buttons beside the time.
const miniButtonD = 30

// Its glow: none, over, pressed (of the foreground colour, of 255).
const (
	miniGlowOver    = 0x30
	miniGlowPressed = 0x58
)

func newMiniButton(m *miniTimer, name string, icon fyne.Resource, tapped func()) *miniButton {
	b := &miniButton{m: m, glow: canvas.NewRectangle(color.NRGBA{}),
		ring: canvas.NewRectangle(color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x0f})}
	b.ring.StrokeColor, b.ring.StrokeWidth = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1a}, 1
	b.name, b.Icon, b.OnTapped = name, icon, tapped
	b.Importance = widget.LowImportance
	rounded(b.ring, miniButtonD/2) // round, or a pill: round at the ends
	rounded(b.glow, miniButtonD/2)
	b.ExtendBaseWidget(b)
	b.box = container.New(&miniButtonLayout{b: b}, b.ring, b.glow, b)
	return b
}

// Show and Hide show and hide the glow with the button, so a hidden
// button takes no room in the row.
func (b *miniButton) Show() {
	if b.box.Visible() {
		return
	}
	b.namedButton.Show()
	b.box.Show()
	b.m.relayout()
}

func (b *miniButton) Hide() {
	if !b.box.Visible() {
		return
	}
	b.namedButton.Hide()
	b.box.Hide()
	b.setGlow(0)
	b.m.relayout()
}

// miniButtonLayout sizes a button's box: round at miniButtonD, a pill as
// wide as its text, a window button as it is placed.
type miniButtonLayout struct{ b *miniButton }

func (l *miniButtonLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

func (l *miniButtonLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	switch {
	case l.b.small:
		return fyne.NewSquareSize(miniCornerD)
	case l.b.pill:
		return fyne.NewSize(max(l.b.namedButton.MinSize().Width-6, miniButtonD), miniButtonD)
	}
	return fyne.NewSquareSize(miniButtonD)
}

func (b *miniButton) setGlow(alpha uint8) {
	c := color.NRGBAModel.Convert(theme.Color(theme.ColorNameForeground)).(color.NRGBA)
	c.A = alpha
	if alpha == 0 {
		c = color.NRGBA{}
	}
	if b.glow.FillColor != c {
		b.glow.FillColor = c
		b.glow.Refresh()
	}
}

func (b *miniButton) MouseIn(e *desktop.MouseEvent) {
	b.namedButton.MouseIn(e)
	if !b.Disabled() {
		b.setGlow(miniGlowOver)
	}
	b.m.pointerIn("the pointer over a button")
}

func (b *miniButton) MouseOut() {
	b.namedButton.MouseOut()
	b.setGlow(0)
	b.m.pointerOut()
}

func (b *miniButton) MouseDown(*desktop.MouseEvent) {
	if !b.Disabled() {
		b.setGlow(miniGlowPressed)
	}
}
func (b *miniButton) MouseUp(*desktop.MouseEvent) {
	if b.hovered() {
		b.setGlow(miniGlowOver)
	} else {
		b.setGlow(0)
	}
}
func (b *miniButton) Cursor() desktop.Cursor { return desktop.PointerCursor }

// hovered is whether the glow shows (the pointer is over the button).
func (b *miniButton) hovered() bool { return b.glow.FillColor != color.NRGBA{} }

// fromMini goes back to the full window.
func (u *UI) fromMini() {
	u.closeMini()
	u.Show()
}

// toggleMini opens the mini timer, or goes back from it.
func (u *UI) toggleMini() {
	if u.mini != nil && u.mini.shown {
		u.fromMini()
	} else {
		u.openMini()
	}
}

func newMiniTimer(u *UI) *miniTimer {
	m := &miniTimer{u: u, over: platform.CursorOver, menu: platform.PopupMenu,
		opacity: platform.SetOpacity,
		after:   func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }}
	m.overNow = m.overWindow
	if d, ok := u.a.Driver().(desktop.Driver); ok {
		m.w = d.CreateSplashWindow() // borderless
	} else {
		m.w = u.a.NewWindow("No-Game timer")
	}
	m.w.SetTitle("No-Game timer")
	m.w.SetCloseIntercept(u.fromMini) // Alt+F4: back to the full window

	// A rounded panel; round it the window is cut away (clip), and dark
	// where it isn't (off Windows).
	// Under the panel, its own colour: a pixel the cut leaves at a corner
	// shows that, not black.
	key := canvas.NewRectangle(widgetFill())
	m.panel = canvas.NewRectangle(widgetFill())
	rounded(m.panel, widgetRadius)
	// Its edge line, over all the rest: over the progress strip along the
	// foot too, so the line runs unbroken round the corners.
	m.edge = canvas.NewRectangle(color.Transparent)
	m.edge.StrokeColor, m.edge.StrokeWidth = panelStroke(), 1
	rounded(m.edge, widgetRadius)

	m.phase = canvas.NewText("", cMuted())
	m.phase.TextSize, m.phase.TextStyle = theme.CaptionTextSize(), fyne.TextStyle{Bold: true}
	m.pomo = newMiniChip(m, "Pomodoro", accent(), func() { m.setMode(model.TimerPomodoro) })
	m.flow = newMiniChip(m, "Flow", accent(), func() { m.setMode(model.TimerFlow) })
	m.modes = miniSeg(m.pomo, m.flow)
	m.hint = canvas.NewText("", cMuted())
	m.hint.TextSize = theme.CaptionTextSize()
	m.time = canvas.NewText("25:00", cInk())
	m.time.TextSize, m.time.TextStyle = miniTimeSize, fyne.TextStyle{Bold: true}

	m.toggle = newMiniRound(m, func() {
		u.trayFocusAction()
		m.update()
	})
	btn := func(name string, icon fyne.Resource, tap func()) *miniButton {
		return newMiniButton(m, name, icon, tap)
	}
	m.brk = btn("Take a break", iconBreak, func() {
		u.svc.FocusTakeBreak(false)
		m.update()
	})
	m.brk.pill = true
	m.skip = btn("Skip the break", theme.MediaSkipNextIcon(), m.skipBreak)
	m.stop = btn("Stop", theme.MediaStopIcon(), m.stopTimer)
	m.music = btn("Play music", iconMusicOff, func() {
		u.music.toggle()
		m.update()
	})
	u.music.onChange(m.update)
	m.buttons = container.New(miniGapRow{gap: 6}, m.brk.box, m.skip.box, m.stop.box, m.music.box, m.toggle)
	for _, b := range []*miniButton{m.brk, m.skip, m.stop, m.music} {
		b.Hide()
	}

	// Top right, small, as a window's own buttons: minimize, and back to
	// the full No-Game window.
	minimize := btn("Minimize", theme.WindowMinimizeIcon(), m.minimize)
	back := btn("Open No-Game", theme.ViewFullScreenIcon(), u.fromMini)
	for _, b := range []*miniButton{minimize, back} {
		b.small = true
		b.ring.Hide()
		rounded(b.glow, 6)
		rounded(b.ring, 6)
	}
	m.small = []*miniButton{minimize, back}

	m.task = newMiniTaskLine(m, m.toggleList)
	m.prog = newMiniEdgeBar()
	m.line = canvas.NewRectangle(color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x14})
	m.list = newMiniList(m)
	m.line.Hide()
	m.list.obj.Hide()

	// Keys, for when the mini timer has the keyboard: Space starts or
	// pauses, F switches Pomodoro and Flow, T shows the tasks, M plays or
	// pauses the music, Esc closes the tasks or brings No-Game back.
	m.w.Canvas().SetOnTypedKey(func(e *fyne.KeyEvent) {
		if m.asking { // the keys are the dialog's meanwhile
			return
		}
		switch e.Name {
		case fyne.KeySpace:
			m.toggle.OnTapped()
		case fyne.KeyF:
			m.switchMode()
		case fyne.KeyT:
			m.toggleList()
		case fyne.KeyM:
			if !u.music.empty() {
				u.music.toggle()
				m.update()
			}
		case fyne.KeyEscape:
			if m.listOpen {
				m.closeList()
			} else {
				u.fromMini()
			}
		}
	})

	drag := newMiniDrag(m)
	m.body = container.New(&miniLayout{m: m}, key, m.panel, drag, m.prog.obj, m.phase, m.modes, m.hint,
		minimize.box, back.box, m.time, m.buttons, m.task, m.line, m.list.obj, m.edge)
	m.w.SetContent(m.body)
	m.w.SetPadded(false) // the key colour to the window's edges
	m.w.SetFixedSize(true)
	m.w.Resize(fyne.NewSize(miniWinW, miniWinH))
	return m
}

// miniLayout places the mini timer's parts: the timer in its 320 × 104
// (at the top, or under the list when that opened upward), the list in
// the rest, and the panel under all of it.
type miniLayout struct{ m *miniTimer }

func (l *miniLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	m := l.m
	objs[0].Move(fyne.NewPos(0, 0)) // the key colour
	objs[0].Resize(size)
	at, ps := m.panelRect(size)
	objs[1].Move(at) // the panel
	objs[1].Resize(ps)
	objs[2].Move(at) // the drag, under the rest
	objs[2].Resize(ps)
	y := float32(0) // the timer's top
	if m.listOpen && m.listUp {
		y = miniListH
	}
	put := func(o fyne.CanvasObject, x, top, w, h float32) {
		o.Move(fyne.NewPos(x, y+top))
		o.Resize(fyne.NewSize(w, h))
	}
	mid := func(o fyne.CanvasObject, x, top, h float32) fyne.Size {
		s := o.MinSize()
		put(o, x, top+(h-s.Height)/2, s.Width, s.Height)
		return s
	}
	// The top line, 20 high at 8: the step, or the modes and the hint; the
	// small buttons at the right.
	mid(m.phase, 14, 8, 20)
	seg := mid(m.modes, 13, 8, 20)
	mid(m.hint, 13+seg.Width+8, 8, 20)
	put(m.small[0].box, miniW-7-2*miniCornerD-2, 8, miniCornerD, miniCornerD)
	put(m.small[1].box, miniW-7-miniCornerD, 8, miniCornerD, miniCornerD)
	// The time and the buttons, 44 high at 28.
	b := m.buttons.MinSize()
	put(m.buttons, miniW-12-b.Width, 28+(44-b.Height)/2, b.Width, b.Height)
	mid(m.time, 14, 28, 44)
	// The task line, 22 high, 9 above the bottom; the bar along the bottom.
	put(m.task, 8, miniH-9-22, miniW-16, 22)
	// Its corners round as the panel's where the timer's foot is the
	// panel's (not over a list below it, nor while asking).
	m.prog.r = 0
	if !m.asking && !(m.listOpen && !m.listUp) {
		m.prog.r = m.panel.CornerRadius
	}
	eh := m.prog.height(m.prog.r)
	put(m.prog.obj, 0, miniH-eh, miniW, eh)
	m.edge.Move(at)
	m.edge.Resize(ps)
	// The list.
	if m.listOpen {
		top := float32(miniH)
		if m.listUp {
			top = 0
		}
		m.list.obj.Move(fyne.NewPos(0, top))
		m.list.obj.Resize(fyne.NewSize(miniW, miniListH))
		ly := top
		if m.listUp {
			ly = miniListH - 1
		}
		m.line.Move(fyne.NewPos(0, ly))
		m.line.Resize(fyne.NewSize(miniW, 1))
	}
}

func (l *miniLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(miniWinW, miniWinH) }

// miniGapRow lays its shown objects out side by side, gap apart, each at
// its own size, centred in height.
type miniGapRow struct{ gap float32 }

func (r miniGapRow) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	x := float32(0)
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		s := o.MinSize()
		o.Move(fyne.NewPos(x, (size.Height-s.Height)/2))
		o.Resize(s)
		x += s.Width + r.gap
	}
}

func (r miniGapRow) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	n := 0
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		s.Width += m.Width
		s.Height = max(s.Height, m.Height)
		n++
	}
	if n > 1 {
		s.Width += r.gap * float32(n-1)
	}
	return s
}

// native runs f with the window's HWND, on Windows (and not at all
// elsewhere, or before the window has one).
func (m *miniTimer) native(f func(hwnd uintptr)) {
	nw, ok := m.w.(driver.NativeWindow)
	if !ok {
		return
	}
	nw.RunNative(func(ctx any) {
		if c, ok := ctx.(driver.WindowsWindowContext); ok && c.HWND != 0 {
			f(c.HWND)
		}
	})
}

// place puts the window where it was last left, if it was.
func (m *miniTimer) place() {
	var pos [2]int
	if !m.u.svc.LoadPref(miniPosPref, &pos) {
		return // centred, as it opens
	}
	m.native(func(hwnd uintptr) {
		sc := m.scale(hwnd) // the timer kept on the screen, not the cut-away rest
		r := platform.Rect{X: pos[0], Y: pos[1], W: int(miniW * sc), H: int(miniH * sc)}
		r = fitInto(r, platform.WorkAreas()) // a monitor gone, or a position saved off the screen
		platform.MoveWindow(hwnd, r.X, r.Y)
	})
}

// pref is a yes-or-no preference of the mini timer's, on unless set off.
func (m *miniTimer) pref(key string) bool {
	on := true
	m.u.svc.LoadPref(key, &on)
	return on
}

// resize shows the panel at its size now: the timer, with its list when
// open, or all of the window while it asks something. The window itself
// keeps its size (see miniWinW).
func (m *miniTimer) resize() {
	m.laidOut = ""
	m.body.Refresh()
	m.native(m.clip)
}

// clip shows only the panel of the window (on Windows): the rest is
// neither drawn nor in the way of clicks.
func (m *miniTimer) clip(hwnd uintptr) {
	sc := m.scale(hwnd)
	px := func(v float32) int { return int(v*sc + 0.5) }
	at, size := m.panelRect(m.w.Canvas().Size())
	// The panel's corners as drawn: at the roundness chosen in Settings.
	c := [5]int{px(at.X), px(at.Y), px(size.Width), px(size.Height), px(roundness(widgetRadius))}
	if c == m.clipped {
		return // set already: setting it again redraws the window
	}
	m.clipped = c
	platform.ClipWindow(hwnd, c[0], c[1], c[2], c[3], c[4])
}

// panelRect is where the panel shows in the window: the timer (and its
// list when open), or all of it while it asks something.
func (m *miniTimer) panelRect(size fyne.Size) (fyne.Position, fyne.Size) {
	switch {
	case m.asking:
		return fyne.Position{}, size
	case m.listOpen:
		return fyne.Position{}, fyne.NewSize(miniW, miniH+miniListH)
	}
	return fyne.Position{}, fyne.NewSize(miniW, miniH)
}

// scale is the window's pixels per Fyne unit (the display's scaling).
func (m *miniTimer) scale(hwnd uintptr) float32 {
	r, ok := platform.WindowRect(hwnd)
	h := m.w.Canvas().Size().Height
	if !ok || h <= 0 {
		return 1
	}
	return float32(r.H) / h
}

// ---------------------------------------------------------------- update

// refresh is update after the tasks or the timer changed: the task line
// and an open list are made again too.
func (m *miniTimer) refresh() {
	if !m.shown {
		return
	}
	m.taskGen++
	m.update()
	m.native(m.clip) // the corners' roundness may have changed
	if m.listOpen {
		m.list.refresh()
	}
}

// update shows what the timer is doing now: its step and time, in the
// step's colour, the buttons that fit, the task, and the progress.
func (m *miniTimer) update() {
	if !m.shown {
		return
	}
	svc := m.u.svc
	fs, st, at := svc.Focus(), svc.Settings(), svc.Now()
	phase, t, ink := miniFace(fs, st, at)
	idle := !fs.Active() && !fs.Wait.On()
	flow := fs.Mode == focus.ModeFlow

	// The top line: the step, or (idle) the modes and what they mean.
	if idle {
		m.phase.Hide()
		m.modes.Show()
		m.hint.Show()
		m.pomo.setOn(!flow)
		m.flow.setOn(flow)
		setText(m.hint, miniHint(fs, st), cMuted())
	} else {
		m.modes.Hide()
		m.hint.Hide()
		m.phase.Show()
		setText(m.phase, phase, ink)
	}

	// The time: a focus length being chosen with the wheel shows in the
	// accent until it is saved.
	timeInk := cInk()
	switch {
	case fs.Wait.On():
		timeInk = ink
	case m.pending > 0 && m.wheelable(fs):
		t, timeInk = clock(time.Duration(m.pending)*time.Minute), accent()
	}
	setText(m.time, t, timeInk)

	// The main button.
	switch {
	case fs.Running():
		icon := miniPauseDark
		if fs.Phase.IsBreak() {
			icon = miniPauseBreak
		}
		m.toggle.set("Pause", ink, icon)
	case fs.Active():
		m.toggle.set("Resume", accent(), miniPlayLight)
	case fs.Wait.On():
		m.toggle.set("Focus", accent(), miniPlayLight)
	default:
		m.toggle.set("Start", accent(), miniPlayLight)
	}
	m.showIf(m.stop, fs.Active())
	m.showIf(m.skip, fs.Active() && fs.Phase.IsBreak())
	v := m.updateBreak(fs)
	m.updateMusic(fs)
	m.updateTask(fs)
	m.updateProgress(fs, v, at, ink)
	m.fitTime()
}

// setText sets a text and its colour, refreshing it only on a change.
func setText(t *canvas.Text, s string, c color.Color) {
	if t.Text != s || t.Color != c {
		t.Text, t.Color = s, c
		t.Refresh()
	}
}

func (m *miniTimer) showIf(b *miniButton, on bool) {
	if on {
		b.Show()
	} else {
		b.Hide()
	}
}

// miniHint says, beside the idle modes, what the next focus brings: its
// break, or Flow's earning.
func miniHint(fs focus.State, st model.Settings) string {
	if fs.Mode == focus.ModeFlow {
		return "1 min break per " + halfMin(st.FlowEarnEverySec) + " min"
	}
	switch fs.Next {
	case model.PhaseShortBreak, model.PhaseLongBreak:
		return strings.ToLower(fs.Next.Label()) + " next"
	}
	if fs.Cycle+1 >= max(st.LongBreakEvery, 1) {
		return "then " + itoa(st.LongBreakMin) + " min long break"
	}
	return "then " + itoa(st.ShortBreakMin) + " min break"
}

// miniTimeSize is the time's size, as long as it fits beside the buttons.
const miniTimeSize = 34

// fitTime makes the time smaller when it wouldn't fit beside the buttons
// shown: past an hour ("1:12:00") with Flow's four buttons, say.
func (m *miniTimer) fitTime() {
	room := miniW - 14 - 12 - 8 - m.buttons.MinSize().Width
	size := float32(miniTimeSize)
	if w := fyne.MeasureText(m.time.Text, size, m.time.TextStyle).Width; w > room {
		size = max(float32(int(size*room/w)), 16)
	}
	if m.time.TextSize != size {
		m.time.TextSize = size
		m.time.Refresh()
	}
	// Laid out again only when what decides the layout changed (each
	// text is laid out at its width), not every second.
	if k := m.layoutKey(); k != m.laidOut {
		m.laidOut = k
		m.relayout()
	}
}

// layoutKey is what the layout depends on beyond the window's size: the
// texts' widths, what shows, and the buttons' row.
func (m *miniTimer) layoutKey() string {
	w := func(t *canvas.Text) int {
		if !t.Visible() {
			return -1
		}
		return int(t.MinSize().Width)
	}
	return fmt.Sprint(w(m.phase), w(m.hint), w(m.time), m.modes.Visible(), m.buttons.MinSize())
}

// updateBreak shows Flow's break button during its focus: on once a
// break can be taken, and saying the break earned, or the focus still
// needed for one.
func (m *miniTimer) updateBreak(fs focus.State) focus.FlowView {
	if fs.Mode != focus.ModeFlow || fs.Phase != model.PhaseFocus || !fs.Active() {
		m.brk.Hide()
		return focus.FlowView{}
	}
	m.brk.Show()
	v := m.u.svc.FocusFlow()
	name, text := "Take a break ("+mins(v.Break)+")", mins(v.Break)
	switch {
	case v.BreakIn > 0:
		name, text = "Take a break (after "+mins(v.BreakIn)+" more focus)", "after "+mins(v.BreakIn)
	case v.Break < time.Minute:
		name, text = "Take a break (under a minute)", "< 1 min"
	}
	m.brk.name = name
	if m.brk.Text != text {
		m.brk.SetText(text)
		m.relayout()
	}
	if v.CanBreak && m.brk.Disabled() {
		m.brk.Enable()
	} else if !v.CanBreak && !m.brk.Disabled() {
		m.brk.Disable()
		m.brk.setGlow(0)
	}
	return v
}

// updateMusic shows the music's button during focus, while there is
// music: whether it plays, and what.
func (m *miniTimer) updateMusic(fs focus.State) {
	c := m.u.music
	if c.empty() || !fs.Active() || fs.Phase != model.PhaseFocus {
		m.music.Hide()
		return
	}
	m.music.Show()
	name, icon := "Play music", iconMusicOff
	if c.playing {
		name, icon = "Pause music", theme.MediaMusicIcon()
	}
	if t, ok := c.track(); ok {
		name += " (" + ellipsize(t.Title, 32) + ")"
	}
	if m.music.name != name {
		m.music.name = name
		m.music.SetIcon(icon)
	}
}

// updateTask shows the task line: the task the time goes to (on a break,
// the one that comes next), with its sub-tasks done; or, with none, an
// offer to pick one.
func (m *miniTimer) updateTask(fs focus.State) {
	k := miniLineKey{task: fs.WorkTask(), phase: fs.Phase, wait: fs.Wait.On(), n: m.taskGen}
	if k == m.lineKey && m.task.title.Text != "" {
		return
	}
	m.lineKey = k
	svc := m.u.svc
	title := ""
	if k.task > 0 {
		title = svc.TaskTitle(k.task)
	}
	if title == "" {
		m.task.set(nil, "", "Pick a task", "", cMuted())
		return
	}
	dot, lead := color.Color(cMuted()), ""
	switch {
	case fs.Phase.IsBreak() || fs.Wait.On():
		dot, lead = breakInk, "Next"
	case fs.Running():
		dot = focusInk
	}
	note := ""
	if subs, err := svc.Subtasks(k.task); err == nil && len(subs) > 0 {
		done := 0
		for _, s := range subs {
			if s.Done {
				done++
			}
		}
		note = itoa(done) + "/" + itoa(len(subs))
	}
	m.task.set(dot, lead, title, note, cInk())
}

// updateProgress fills the bar along the bottom: how far the step has
// gone, or in Flow's focus how near the first break is.
func (m *miniTimer) updateProgress(fs focus.State, v focus.FlowView, at time.Time, ink color.Color) {
	frac := float32(0)
	switch {
	case fs.Mode == focus.ModeFlow && fs.Phase == model.PhaseFocus && fs.Active():
		frac = 1
		if v.BreakIn > 0 {
			frac = float32(v.Focused) / float32(v.Focused+v.BreakIn)
		}
	case fs.Active():
		if total := fs.EndsAt.Sub(fs.StartedAt) - fs.PausedTotal; total > 0 {
			frac = 1 - float32(fs.Remaining(at))/float32(total)
		}
	}
	m.prog.set(frac, ink)
}

// miniFace is what the mini timer shows for fs: the step ("FOCUS · 2 OF
// 4", "FLOW · FOCUS", "SHORT BREAK", "BREAK OVER"; nothing while no timer
// runs, where the modes show), the time (left, or counted up in Flow's
// focus and after a break; when idle, the next step's length), and the
// step's colour.
func miniFace(fs focus.State, st model.Settings, at time.Time) (phase, t string, ink color.Color) {
	flow := fs.Mode == focus.ModeFlow
	switch {
	case fs.Active():
		phase = strings.ToUpper(fs.Phase.Label())
		switch {
		case flow && fs.Phase == model.PhaseFocus:
			phase = "FLOW · FOCUS"
		case !fs.Phase.IsBreak():
			phase += " · " + itoa(min(fs.Cycle+1, max(st.LongBreakEvery, 1))) + " OF " + itoa(max(st.LongBreakEvery, 1))
		}
		t, ink = clock(fs.Remaining(at)), breakInk
		if flow && fs.Phase == model.PhaseFocus {
			t = clock(fs.Elapsed(at))
		}
		if !fs.Phase.IsBreak() {
			ink = focusInk
		}
		if fs.Paused {
			phase += " · PAUSED"
			ink = cMuted()
		}
	case fs.Wait.On():
		since := at.Sub(fs.Wait.EndedAt)
		return "BREAK OVER", clock(since), driftInk(since)
	default:
		next := fs.Next
		if next == "" {
			next = model.PhaseFocus
		}
		ink = cMuted()
		mins := st.FocusMin
		switch {
		case flow:
			mins = 0 // Flow's focus counts up
		case next == model.PhaseShortBreak:
			mins = st.ShortBreakMin
		case next == model.PhaseLongBreak:
			mins = st.LongBreakMin
		}
		t = clock(time.Duration(mins) * time.Minute)
	}
	return phase, t, ink
}

func itoa(n int) string {
	if n < 0 {
		return "-" + itoa(-n)
	}
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// ---------------------------------------------------------------- actions

// setMode switches Pomodoro and Flow, while no timer runs.
func (m *miniTimer) setMode(mode string) {
	if err := m.u.svc.SetTimerMode(mode); err != nil && !errors.Is(err, app.ErrTimerRunning) {
		slog.Warn("mini timer: the mode can't be switched", "err", err)
	}
	m.pending = 0
	m.update()
}

// switchMode is F: Pomodoro to Flow and back, while no timer runs.
func (m *miniTimer) switchMode() {
	fs := m.u.svc.Focus()
	if fs.Active() {
		return
	}
	if fs.Mode == focus.ModeFlow {
		m.setMode(model.TimerPomodoro)
	} else {
		m.setMode(model.TimerFlow)
	}
}

// stopTimer stops the step, asking (in the mini timer itself) why a
// Pomodoro focus stopped early and the unlock, if either is needed.
func (m *miniTimer) stopTimer() {
	svc := m.u.svc
	fs := svc.Focus()
	if fs.Phase == model.PhaseFocus && fs.Mode != focus.ModeFlow {
		m.ask(func(w fyne.Window, done func()) { m.u.stopFocusIn(w, done) })
		return
	}
	m.unlocked("Stop the focus session", "", func(tok string) error { return svc.FocusStop("", tok) })
}

// skipBreak ends a break now: Flow's at once (its time not taken is kept),
// a Pomodoro break as its Skip, with the unlock if that needs one.
func (m *miniTimer) skipBreak() {
	svc := m.u.svc
	if svc.Focus().Mode == focus.ModeFlow {
		svc.FocusEndBreak()
		m.update()
		return
	}
	m.unlocked("Skip the break", "", svc.FocusSkip)
}

// unlocked does fn, and when it needs the unlock (or fails), asks for it
// (or says why) in the mini timer, enlarged meanwhile.
func (m *miniTimer) unlocked(title, what string, fn func(token string) error) {
	if err := fn(""); err == nil {
		m.update()
		return
	}
	m.ask(func(w fyne.Window, done func()) { withUnlockWhat(w, m.u.svc, title, what, fn, done) })
}

// miniAskWait is how often the mini timer looks whether what it asked has
// gone, to shrink back.
const miniAskWait = 250 * time.Millisecond

// ask enlarges the mini timer so f can ask something in it (a dialog
// needs the room), and shrinks it back once f calls done and no dialog is
// left showing. The window is kept on the screen meanwhile, and goes back
// where it was.
func (m *miniTimer) ask(f func(w fyne.Window, done func())) {
	if m.asking {
		return
	}
	m.closeList()
	m.asking = true
	m.askFrom = [2]int{}
	moved := false
	m.native(func(hwnd uintptr) {
		r, ok := platform.WindowRect(hwnd)
		if !ok {
			return
		}
		m.askFrom = [2]int{r.X, r.Y}
		s := m.scale(hwnd)
		r.W, r.H = int(miniAskW*s), int(miniAskH*s)
		if fit := fitInto(r, platform.WorkAreas()); fit != r {
			platform.MoveWindow(hwnd, fit.X, fit.Y)
			moved = true
		}
	})
	m.resize()
	m.setSolid(true, "asking")
	var back func()
	back = func() {
		if m.w.Canvas().Overlays().Top() != nil {
			m.after(miniAskWait, back)
			return
		}
		m.asking = false
		m.resize()
		if moved {
			m.native(func(hwnd uintptr) { platform.MoveWindow(hwnd, m.askFrom[0], m.askFrom[1]) })
		}
		m.update()
	}
	f(m.w, func() { m.after(0, back) })
}

// showErr says what went wrong, if anything, in the mini timer (the full
// window is hidden).
func (m *miniTimer) showErr(err error) {
	if err == nil {
		return
	}
	m.ask(func(w fyne.Window, done func()) { showErr(w, err); done() })
}

// fitInto moves r wholly into the work area it is most on (as far as it
// fits).
func fitInto(r platform.Rect, areas []platform.Rect) platform.Rect {
	if len(areas) == 0 {
		return r
	}
	best, most := areas[0], -1
	for _, a := range areas {
		w := min(r.X+r.W, a.X+a.W) - max(r.X, a.X)
		h := min(r.Y+r.H, a.Y+a.H) - max(r.Y, a.Y)
		if o := max(w, 0) * max(h, 0); o > most {
			best, most = a, o
		}
	}
	r.X = max(min(r.X, best.X+best.W-r.W), best.X)
	r.Y = max(min(r.Y, best.Y+best.H-r.H), best.Y)
	return r
}

// ---------------------------------------------------------------- the list

// toggleList opens or closes the task list (a click on the task line, T).
func (m *miniTimer) toggleList() {
	if m.listOpen {
		m.closeList()
	} else {
		m.openList()
	}
}

// openList drops the task list down under the timer, or, when that would
// go past the bottom of the screen, opens it above, moving the window up.
func (m *miniTimer) openList() {
	if m.listOpen || m.asking {
		return
	}
	m.listOpen, m.listUp, m.listShift = true, false, 0
	m.native(func(hwnd uintptr) {
		r, ok := platform.WindowRect(hwnd)
		if !ok {
			return
		}
		// The timer's own size: the window is larger (see miniWinW).
		sc := m.scale(hwnd)
		tw, th, extra := int(miniW*sc), int(miniH*sc), int(miniListH*sc)
		for _, a := range platform.WorkAreas() {
			cx, cy := r.X+tw/2, r.Y+th/2
			if cx < a.X || cx >= a.X+a.W || cy < a.Y || cy >= a.Y+a.H {
				continue
			}
			// Upward only when the list wouldn't fit below, and would above.
			if r.Y+th+extra > a.Y+a.H && r.Y-extra >= a.Y {
				m.listUp, m.listShift = true, extra
				platform.MoveWindow(hwnd, r.X, r.Y-extra)
			}
			break
		}
	})
	m.list.refresh()
	m.list.obj.Show()
	m.line.Show()
	m.task.setOpen(true)
	m.resize()
}

// closeList puts the task list away, moving the window back down if it
// opened upward.
func (m *miniTimer) closeList() {
	if !m.listOpen {
		return
	}
	m.listOpen = false
	m.list.obj.Hide()
	m.line.Hide()
	m.task.setOpen(false)
	if c := m.w.Canvas(); c.Focused() != nil {
		c.Unfocus()
	}
	m.resize()
	if m.listUp {
		shift := m.listShift
		m.native(func(hwnd uintptr) {
			if r, ok := platform.WindowRect(hwnd); ok {
				platform.MoveWindow(hwnd, r.X, r.Y+shift)
			}
		})
	}
	m.listUp, m.listShift = false, 0
}

// ---------------------------------------------------------------- the menu

// menuChoices is what the right-click menu offers: the mode, the tasks,
// the music, keeping it on top, see-through, and No-Game.
func (m *miniTimer) menuChoices() []miniChoice {
	u := m.u
	fs := u.svc.Focus()
	flow := fs.Mode == focus.ModeFlow
	sep := miniChoice{item: platform.MenuItem{Separator: true}}
	top, see := m.pref(miniTopPref), m.pref(miniSeePref)
	music := "Play music"
	if u.music.playing {
		music = "Pause music"
	}
	return []miniChoice{
		{item: platform.MenuItem{Label: "Pomodoro", Checked: !flow, Disabled: fs.Active()}, key: "F", do: func() { m.setMode(model.TimerPomodoro) }},
		{item: platform.MenuItem{Label: "Flow", Checked: flow, Disabled: fs.Active()}, key: "F", do: func() { m.setMode(model.TimerFlow) }},
		sep,
		{item: platform.MenuItem{Label: "Tasks", Checked: m.listOpen}, key: "T", do: m.toggleList},
		{item: platform.MenuItem{Label: music, Disabled: u.music.empty()}, key: "M", do: func() { u.music.toggle(); m.update() }},
		sep,
		{item: platform.MenuItem{Label: "Keep on top", Checked: top}, do: func() { m.setTop(!top) }},
		{item: platform.MenuItem{Label: "See-through (80%)", Checked: see}, do: func() { m.setSeeThrough(!see) }},
		sep,
		{item: platform.MenuItem{Label: "Open No-Game"}, key: "Esc", do: u.fromMini},
	}
}

// miniChoice is one line of the mini timer's menu, with its key.
type miniChoice struct {
	item platform.MenuItem
	key  string
	do   func()
}

// showMenu shows the right-click menu: Windows' own (the mini timer is
// too small to hold one drawn in it), or elsewhere Fyne's, at pos.
func (m *miniTimer) showMenu(pos fyne.Position) {
	choices := m.menuChoices()
	items := make([]platform.MenuItem, len(choices))
	for i, c := range choices {
		items[i] = c.item
		if c.key != "" {
			items[i].Label += "\t" + c.key // Windows puts it at the right
		}
	}
	native := false
	m.native(func(hwnd uintptr) {
		native = true
		if i := m.menu(hwnd, items); i >= 0 && choices[i].do != nil {
			choices[i].do()
		}
	})
	if native {
		return
	}
	var fm []*fyne.MenuItem
	for _, c := range choices {
		if c.item.Separator {
			fm = append(fm, fyne.NewMenuItemSeparator())
			continue
		}
		it := fyne.NewMenuItem(c.item.Label, c.do)
		it.Checked, it.Disabled = c.item.Checked, c.item.Disabled
		fm = append(fm, it)
	}
	widget.ShowPopUpMenuAtPosition(fyne.NewMenu("", fm...), m.w.Canvas(), pos)
}

// setTop keeps the mini timer above other windows, or lets them cover it.
func (m *miniTimer) setTop(on bool) {
	m.u.svc.SavePref(miniTopPref, on)
	m.native(func(hwnd uintptr) { platform.KeepOnTop(hwnd, on) })
}

// setSeeThrough makes the mini timer see-through while the pointer is
// away, or solid always.
func (m *miniTimer) setSeeThrough(on bool) {
	m.u.svc.SavePref(miniSeePref, on)
	over := m.inside > 0
	m.solid = !over // so setSolid applies it again
	m.setSolid(over, "the menu")
}

// ---------------------------------------------------------------- the wheel

// miniWheelWait is how long after the wheel stops a new focus length is
// saved.
const miniWheelWait = 900 * time.Millisecond

// wheelable is whether the wheel over the time changes the focus length:
// idle, in Pomodoro, before a focus.
func (m *miniTimer) wheelable(fs focus.State) bool {
	return !fs.Active() && !fs.Wait.On() && fs.Mode != focus.ModeFlow &&
		(fs.Next == "" || fs.Next == model.PhaseFocus)
}

// wheel changes the focus length a minute a notch (up longer), shown at
// once and saved once the wheel rests (with the unlock, if a longer or
// shorter focus needs it).
func (m *miniTimer) wheel(notches int) {
	svc := m.u.svc
	if notches == 0 || !m.wheelable(svc.Focus()) {
		return
	}
	if m.pending == 0 {
		m.pending = svc.Settings().FocusMin
	}
	m.pending = min(max(m.pending+notches, 1), 240)
	m.pendingN++
	n := m.pendingN
	m.update()
	m.after(miniWheelWait, func() {
		if n != m.pendingN || m.pending == 0 {
			return // turned again since
		}
		want := m.pending
		st := svc.Settings()
		if st.FocusMin == want {
			m.pending = 0
			m.update()
			return
		}
		st.FocusMin = want
		m.unlocked("Change the focus length", "Focus: "+itoa(want)+" min", func(tok string) error {
			return svc.SaveSettings(st, tok)
		})
		m.pending = 0
		m.update()
	})
}

// overTime is whether pos (in the window) is over the time.
func (m *miniTimer) overTime(pos fyne.Position) bool {
	p, s := m.time.Position(), m.time.Size()
	return pos.X >= p.X-4 && pos.X <= p.X+s.Width+4 && pos.Y >= p.Y-4 && pos.Y <= p.Y+s.Height+4
}

// miniDrag lies under the mini timer's parts: pressing on it moves the
// window (on Windows), as a title bar would; right-clicking opens the
// menu; the wheel over the idle time changes the focus length.
type miniDrag struct {
	widget.BaseWidget
	m *miniTimer
}

func newMiniDrag(m *miniTimer) *miniDrag {
	d := &miniDrag{m: m}
	d.ExtendBaseWidget(d)
	return d
}

func (d *miniDrag) MouseDown(e *desktop.MouseEvent) {
	switch e.Button {
	case desktop.MouseButtonPrimary:
		if d.m.listOpen { // a click on the timer, off the list, focuses it
			d.m.w.Canvas().Unfocus()
		}
		d.m.native(platform.DragWindow)
	case desktop.MouseButtonSecondary:
		d.m.showMenu(e.Position)
	}
}
func (d *miniDrag) MouseUp(*desktop.MouseEvent) {}

func (d *miniDrag) Scrolled(e *fyne.ScrollEvent) {
	if !d.m.overTime(e.Position) {
		return
	}
	switch {
	case e.Scrolled.DY > 0:
		d.m.wheel(1)
	case e.Scrolled.DY < 0:
		d.m.wheel(-1)
	}
}

// Over the body, the window is solid, as over its buttons.
func (d *miniDrag) MouseIn(*desktop.MouseEvent)    { d.m.pointerIn("the pointer coming in") }
func (d *miniDrag) MouseMoved(*desktop.MouseEvent) {}
func (d *miniDrag) MouseOut()                      { d.m.pointerOut() }
func (d *miniDrag) Cursor() desktop.Cursor         { return desktop.DefaultCursor }

func (d *miniDrag) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}
