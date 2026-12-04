package ui

import (
	"image/color"
	"log/slog"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/platform"
)

// Desktop widgets: each part of Home can also live on the Windows desktop
// as its own small borderless window (today's numbers, the timer, the
// tasks), moved, hidden and resized on its own, as the mini
// timer is. This file is the frame they share: the window, dragging and
// resizing, where it is left, whether it floats over other windows or
// sits behind them, and its right-click menu. What each shows is Home's
// own part, made again for the desktop (widgetbodies.go), so a widget
// looks just as the panel does on Home.
//
// On Windows a widget is a tool window, so it has no taskbar button and
// isn't in Alt+Tab, and, unless it takes typing, it never takes the focus
// from the window being worked in: clicking its buttons works all the
// same. Its window is cut to the panel's round corners, and is a little
// see-through (widgetOpacity), so the desktop shows through the glass as
// Home's backdrop does. Glass blur is off: there is no backdrop to blur.
// (Windows won't show an OpenGL window's own transparency, so the corners
// are cut, and the window as a whole is see-through.)

// widgetMode is how a widget lives with the other windows.
type widgetMode string

const (
	widgetOnTop  widgetMode = "top"    // above every window
	widgetBehind widgetMode = "behind" // under every window, on the desktop
	// Only while no program window shows on its monitor: faded out
	// meanwhile. Until that watch is built, it sits behind windows.
	widgetClear widgetMode = "clear"
)

// widgetModes are the modes in the order menus offer them, with their names.
var widgetModes = []struct {
	mode widgetMode
	name string
}{
	{widgetOnTop, "Keep on top of windows"},
	{widgetBehind, "Behind windows"},
	{widgetClear, "Only when the desktop is clear"},
}

// widgetPrefs is what a widget keeps between runs, as the pref
// "widgets.<key>".
type widgetPrefs struct {
	Shown  bool       `json:"shown"`
	Placed bool       `json:"placed"` // X, Y were saved: it opens there
	X      int        `json:"x"`      // screen pixels
	Y      int        `json:"y"`
	W      float32    `json:"w"` // its size in Fyne units (display scaling aside); 0: the widget's own
	H      float32    `json:"h"`
	Mode   widgetMode `json:"mode"` // "": widgetDefaultMode
}

const (
	widgetDefaultMode = widgetBehind
	widgetGripD       = 18 // the resize grip, bottom right, while arranging
)

// widgetOpacity is how opaque a widget is (of 255): the desktop shows
// through its glass a little, as Home's backdrop shows through the panels,
// the text still easy to read.
const widgetOpacity = 0xd8 // 85 %

// widgetSpec says what a widget is.
type widgetSpec struct {
	key, name string
	typing    bool      // takes the keyboard, so takes the focus when clicked
	size      fyne.Size // its size when first shown (at least what it shows)
	minSize   fyne.Size // the smallest it can be made (at least what it shows)
	// part is what it shows: one of Home's parts, from the widgets' own
	// copy of Home (widgetSet.home).
	part func(home *dashPage) fyne.CanvasObject
}

// deskWidget is one widget: its window, once first shown, and its prefs.
type deskWidget struct {
	widgetSpec
	set   *widgetSet
	prefs widgetPrefs
	w     fyne.Window // nil until first shown
	shown bool

	body    fyne.CanvasObject // what it shows; nil until its window is made
	outline *canvas.Rectangle // its edge while arranging
	grip    *widgetGrip
	corner  *fyne.Container // holds the grip: laid out again as it shows or hides
	drag    *widgetDrag
}

// widgetSet is the desktop widgets.
type widgetSet struct {
	u         *UI
	all       []*deskWidget
	arranging bool      // each widget outlined, with a grip to resize it
	home      *dashPage // Home's parts made again for the widgets; nil until one is shown

	// Windows' parts, replaced by tests.
	areas func() []platform.Rect
	menu  func(hwnd uintptr, items []platform.MenuItem) int

	warned bool // a failed opacity change is logged once
}

func newWidgetSet(u *UI) *widgetSet {
	return &widgetSet{u: u, areas: platform.WorkAreas, menu: platform.PopupMenu}
}

// add makes the widget spec known, with what it kept from the last run.
func (s *widgetSet) add(spec widgetSpec) *deskWidget {
	d := &deskWidget{widgetSpec: spec, set: s}
	s.u.svc.LoadPref(d.prefKey(), &d.prefs)
	s.all = append(s.all, d)
	return d
}

func (s *widgetSet) widget(key string) *deskWidget {
	for _, d := range s.all {
		if d.key == key {
			return d
		}
	}
	return nil
}

// restore shows the widgets that were showing when No-Game last closed.
func (s *widgetSet) restore() {
	for _, d := range s.all {
		if d.prefs.Shown {
			d.show()
		}
	}
}

// saveAll saves where each widget shown is, as No-Game quits.
func (s *widgetSet) saveAll() {
	for _, d := range s.all {
		if d.shown {
			d.notePlace()
			d.save()
		}
	}
}

// resetPlaces forgets where the widgets were left and their sizes: each
// goes back to its own size, where Windows puts a new window.
func (s *widgetSet) resetPlaces() {
	for _, d := range s.all {
		d.prefs.Placed, d.prefs.X, d.prefs.Y, d.prefs.W, d.prefs.H = false, 0, 0, 0, 0
		d.save()
		if d.shown && d.w != nil {
			d.resize(d.wantSize())
			d.w.CenterOnScreen()
			d.keepOnScreen()
		}
	}
}

// setArranging outlines every widget shown, solid, with a grip to resize
// it (on), or puts them back as they were.
func (s *widgetSet) setArranging(on bool) {
	if s.arranging == on {
		return
	}
	s.arranging = on
	for _, d := range s.all {
		if d.shown {
			d.showArranging()
		}
	}
}

// setModeAll puts every widget in mode m (Settings › Widgets).
func (s *widgetSet) setModeAll(m widgetMode) {
	for _, d := range s.all {
		d.setMode(m)
	}
}

func (d *deskWidget) prefKey() string { return "widgets." + d.key }

func (d *deskWidget) save() {
	if err := d.set.u.svc.SavePref(d.prefKey(), d.prefs); err != nil {
		slog.Warn("widgets: can't save", "widget", d.key, "err", err)
	}
}

func (d *deskWidget) mode() widgetMode {
	for _, m := range widgetModes {
		if m.mode == d.prefs.Mode {
			return m.mode
		}
	}
	return widgetDefaultMode
}

// wantSize is the size it was left at, or its own, never under its least
// nor under what it shows.
func (d *deskWidget) wantSize() fyne.Size {
	need := fyne.Size{}
	if d.body != nil {
		need = d.body.MinSize()
	}
	s := d.size
	if d.prefs.W > 0 && d.prefs.H > 0 {
		s = fyne.NewSize(d.prefs.W, d.prefs.H)
	}
	return s.Max(d.minSize).Max(need)
}

// leastSize is the smallest the grip can make it.
func (d *deskWidget) leastSize() fyne.Size {
	if d.body == nil {
		return d.minSize
	}
	return d.minSize.Max(d.body.MinSize())
}

// refit grows the window if what it shows has grown past it (a line
// added under Today, say).
func (d *deskWidget) refit() {
	if !d.shown || d.w == nil {
		return
	}
	cur := d.w.Canvas().Size()
	if want := cur.Max(d.leastSize()); want != cur {
		d.resize(want)
	}
}

// resize makes the window size s, and cuts it to its new shape.
func (d *deskWidget) resize(s fyne.Size) {
	d.w.Resize(s)
	d.shape()
}

// shape cuts the window to its panel's round corners (at the corner
// roundness chosen, in the screen's pixels) and makes it a little
// see-through.
func (d *deskWidget) shape() {
	d.native(func(hwnd uintptr) {
		platform.RoundWindow(hwnd, int(roundness(glassRadius)*d.w.Canvas().Scale()+0.5))
		if err := platform.SetOpacity(hwnd, widgetOpacity); err != nil && !d.set.warned {
			d.set.warned = true
			slog.Warn("widgets: can't be made see-through", "err", err)
		}
	})
}

// show puts the widget on the desktop: where it was left (pulled back
// onto a monitor if that one has gone), at the size it was left, in its
// mode.
func (d *deskWidget) show() {
	if d.shown {
		return
	}
	if d.w == nil {
		d.makeWindow()
	}
	d.shown, d.prefs.Shown = true, true
	d.save()
	d.set.refresh()
	d.showArranging()
	d.w.Resize(d.wantSize())
	d.w.Show()
	d.native(func(hwnd uintptr) {
		platform.SetWidgetStyle(hwnd, !d.typing)
		if d.prefs.Placed {
			platform.MoveWindow(hwnd, d.prefs.X, d.prefs.Y)
		}
		d.keepOnScreen()
		d.applyMode()
	})
	d.shape()
}

// refresh brings the widgets shown up to date with the service, as Home
// is (on its events, and each minute).
func (s *widgetSet) refresh() {
	if s.home == nil || !s.anyShown() {
		return
	}
	s.home.refresh()
	for _, d := range s.all {
		d.refit()
		d.shape() // the corner roundness may have changed
	}
}

// tick moves the widgets' clock and timer on, each second.
func (s *widgetSet) tick(now time.Time) {
	if s.home == nil || !s.anyShown() {
		return
	}
	s.home.tick(now)
	s.refit()
}

func (s *widgetSet) refit() {
	for _, d := range s.all {
		d.refit()
	}
}

// anyShown is whether a widget is on the desktop.
func (s *widgetSet) anyShown() bool {
	for _, d := range s.all {
		if d.shown {
			return true
		}
	}
	return false
}

// toggle shows the widget, or hides it.
func (d *deskWidget) toggle() {
	if d.shown {
		d.hide()
	} else {
		d.show()
	}
}

// hide takes the widget off the desktop, remembering where it was.
func (d *deskWidget) hide() {
	if !d.shown {
		return
	}
	d.notePlace()
	d.shown, d.prefs.Shown = false, false
	d.save()
	d.w.Hide()
}

// makeWindow makes the widget's window, with its part of Home in it.
func (d *deskWidget) makeWindow() {
	u := d.set.u
	if drv, ok := u.a.Driver().(desktop.Driver); ok {
		d.w = drv.CreateSplashWindow() // borderless
	} else {
		d.w = u.a.NewWindow("")
	}
	d.w.SetTitle("No-Game " + d.name)
	d.w.SetCloseIntercept(d.hide) // Alt+F4, when it has the focus
	d.w.SetFixedSize(true)        // resized by its grip, not its edges

	d.outline = canvas.NewRectangle(color.Transparent)
	d.outline.StrokeWidth = 2
	rounded(d.outline, glassRadius)
	d.drag = newWidgetDrag(d)
	d.grip = newWidgetGrip(d)
	d.body = container.NewStack()
	if d.part != nil {
		d.body = d.part(d.set.homeParts())
	}
	d.corner = container.NewBorder(nil, container.NewHBox(layout.NewSpacer(), d.grip), nil, nil)
	d.w.SetContent(container.NewStack(d.drag, d.body, d.outline, d.corner))
}

// showArranging shows the outline and the grip while arranging.
func (d *deskWidget) showArranging() {
	if d.w == nil {
		return
	}
	d.outline.StrokeColor = color.Transparent
	d.grip.Hide()
	if d.set.arranging {
		d.outline.StrokeColor = accent()
		d.grip.Show()
	}
	d.corner.Refresh()
	d.outline.Refresh()
}

// native runs f with the widget window's HWND, on Windows (and not at all
// elsewhere, or before the window has one).
func (d *deskWidget) native(f func(hwnd uintptr)) {
	if d.w == nil {
		return
	}
	nw, ok := d.w.(driver.NativeWindow)
	if !ok {
		return
	}
	nw.RunNative(func(ctx any) {
		if c, ok := ctx.(driver.WindowsWindowContext); ok && c.HWND != 0 {
			f(c.HWND)
		}
	})
}

// notePlace notes where the window is now, to open there next time.
func (d *deskWidget) notePlace() {
	d.native(func(hwnd uintptr) {
		if x, y, ok := platform.WindowPos(hwnd); ok {
			d.prefs.Placed, d.prefs.X, d.prefs.Y = true, x, y
		}
	})
}

// keepOnScreen pulls the window back onto a monitor if too little of it
// shows on any: one unplugged since it was left there, say.
func (d *deskWidget) keepOnScreen() {
	d.native(func(hwnd uintptr) {
		r, ok := platform.WindowRect(hwnd)
		if !ok {
			return
		}
		if to := platform.PullOnScreen(r, d.set.areas()); to != r {
			slog.Info("widgets: pulled back onto the screen", "widget", d.key, "from", r, "to", to)
			platform.MoveWindow(hwnd, to.X, to.Y)
		}
	})
}

// applyMode floats the window over the others, or puts it under them.
func (d *deskWidget) applyMode() {
	d.native(func(hwnd uintptr) {
		switch d.mode() {
		case widgetOnTop:
			platform.KeepOnTop(hwnd, true)
		default: // behind, and (until its watch is built) desktop-clear
			platform.SendToBack(hwnd)
		}
	})
}

func (d *deskWidget) setMode(m widgetMode) {
	if d.prefs.Mode == m {
		return
	}
	d.prefs.Mode = m
	d.save()
	if d.shown {
		d.applyMode()
	}
}

// resizeBy grows (or shrinks) the window by delta, not under its least.
func (d *deskWidget) resizeBy(delta fyne.Delta) {
	cur := d.w.Canvas().Size()
	to := fyne.NewSize(cur.Width+delta.DX, cur.Height+delta.DY).Max(d.leastSize())
	if to != cur {
		d.resize(to)
	}
}

// noteSize notes the size it was made, to open at it next time.
func (d *deskWidget) noteSize() {
	s := d.w.Canvas().Size()
	d.prefs.W, d.prefs.H = s.Width, s.Height
	d.save()
}

// menuChoice is one line of a widget's right-click menu.
type menuChoice struct {
	item platform.MenuItem
	do   func()
}

// menu is what a widget's right-click menu offers: its mode, arranging
// the widgets, the app, and hiding it.
func (d *deskWidget) menu() []menuChoice {
	s, u := d.set, d.set.u
	sep := menuChoice{item: platform.MenuItem{Separator: true}}
	c := []menuChoice{{item: platform.MenuItem{Label: d.name + " widget", Disabled: true}}}
	for _, m := range widgetModes {
		m := m
		c = append(c, menuChoice{item: platform.MenuItem{Label: m.name, Checked: d.mode() == m.mode},
			do: func() { d.setMode(m.mode) }})
	}
	arrange := "Arrange widgets"
	if s.arranging {
		arrange = "Done arranging"
	}
	c = append(c, sep,
		menuChoice{item: platform.MenuItem{Label: arrange, Checked: s.arranging}, do: func() { s.setArranging(!s.arranging) }},
		menuChoice{item: platform.MenuItem{Label: "Open No-Game"}, do: u.Show},
		sep,
		menuChoice{item: platform.MenuItem{Label: "Hide this widget"}, do: d.hide},
	)
	return c
}

// showMenu shows the right-click menu: Windows' own (a widget is too
// small to hold one drawn in it), or elsewhere Fyne's, at pos.
func (d *deskWidget) showMenu(pos fyne.Position) {
	choices := d.menu()
	items := make([]platform.MenuItem, len(choices))
	for i, c := range choices {
		items[i] = c.item
	}
	native := false
	d.native(func(hwnd uintptr) {
		native = true
		if i := d.set.menu(hwnd, items); i >= 0 && choices[i].do != nil {
			choices[i].do()
		}
	})
	if native {
		return
	}
	var fm []*fyne.MenuItem
	for _, c := range choices {
		switch {
		case c.item.Separator:
			fm = append(fm, fyne.NewMenuItemSeparator())
		default:
			it := fyne.NewMenuItem(c.item.Label, c.do)
			it.Checked, it.Disabled = c.item.Checked, c.item.Disabled
			fm = append(fm, it)
		}
	}
	widget.ShowPopUpMenuAtPosition(fyne.NewMenu("", fm...), d.w.Canvas(), pos)
}

// widgetDrag lies under a widget's body: pressing on it moves the window
// (on Windows), as a title bar would, and right-clicking it opens the
// widget's menu.
type widgetDrag struct {
	widget.BaseWidget
	d *deskWidget
}

func newWidgetDrag(d *deskWidget) *widgetDrag {
	g := &widgetDrag{d: d}
	g.ExtendBaseWidget(g)
	return g
}

func (g *widgetDrag) MouseDown(e *desktop.MouseEvent) {
	if e.Button != desktop.MouseButtonPrimary {
		return
	}
	moved := false
	g.d.native(func(hwnd uintptr) {
		moved = true
		platform.DragWindow(hwnd) // returns once the button is let go
	})
	if moved {
		g.d.notePlace()
		g.d.keepOnScreen()
		g.d.save()
	}
}
func (g *widgetDrag) MouseUp(*desktop.MouseEvent)        {}
func (g *widgetDrag) TappedSecondary(e *fyne.PointEvent) { g.d.showMenu(e.AbsolutePosition) }
func (g *widgetDrag) Cursor() desktop.Cursor             { return desktop.DefaultCursor }
func (g *widgetDrag) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

// widgetGrip, at a widget's bottom right while arranging, resizes it.
type widgetGrip struct {
	widget.BaseWidget
	d *deskWidget
}

func newWidgetGrip(d *deskWidget) *widgetGrip {
	g := &widgetGrip{d: d}
	g.ExtendBaseWidget(g)
	g.Hide()
	return g
}

func (g *widgetGrip) MinSize() fyne.Size        { return fyne.NewSquareSize(widgetGripD) }
func (g *widgetGrip) Dragged(e *fyne.DragEvent) { g.d.resizeBy(e.Dragged) }
func (g *widgetGrip) DragEnd()                  { g.d.noteSize() }
func (g *widgetGrip) Cursor() desktop.Cursor    { return desktop.NWSEResizeCursor }

// Three dots along the corner's diagonal, in the accent colour.
func (g *widgetGrip) CreateRenderer() fyne.WidgetRenderer {
	r := &widgetGripRenderer{}
	for i := 0; i < 3; i++ {
		r.dots = append(r.dots, canvas.NewCircle(accent()))
	}
	return r
}

type widgetGripRenderer struct{ dots []*canvas.Circle }

func (r *widgetGripRenderer) Layout(size fyne.Size) {
	const d, step = 3, 4.5
	for i, c := range r.dots {
		off := float32(i) * step
		c.Resize(fyne.NewSquareSize(d))
		c.Move(fyne.NewPos(size.Width-d-4-off, size.Height-d-4-float32(2-i)*step))
	}
}
func (r *widgetGripRenderer) MinSize() fyne.Size { return fyne.NewSquareSize(widgetGripD) }
func (r *widgetGripRenderer) Refresh() {
	for _, c := range r.dots {
		c.FillColor = accent()
		c.Refresh()
	}
}
func (r *widgetGripRenderer) Objects() []fyne.CanvasObject {
	o := make([]fyne.CanvasObject, len(r.dots))
	for i, c := range r.dots {
		o[i] = c
	}
	return o
}
func (r *widgetGripRenderer) Destroy() {}
