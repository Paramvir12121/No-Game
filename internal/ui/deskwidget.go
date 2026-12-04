package ui

import (
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // wallpapers
	_ "image/png"
	"log/slog"
	"os"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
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
// same. Its window is cut to the panel's round corners. Windows won't
// show an OpenGL window's own transparency, nor blur what is behind it, so
// a widget frosts the desktop itself: it draws the part of the wallpaper
// under it, blurred, under Home's glass, as Home's glass frosts Home's
// backdrop (Settings › Widgets can turn that off, and make the widgets
// see-through as a whole instead, or as well).
//
// Show desktop (the corner of the taskbar, or Win+D) brings the desktop's
// own window up over every other: the widgets come up over it then, and go
// back as they were when a program comes to the front again.

// widgetMode is how a widget lives with the other windows.
type widgetMode string

const (
	widgetOnTop  widgetMode = "top"    // above every window
	widgetBehind widgetMode = "behind" // under every window, on the desktop
)

// widgetModes are the modes in the order menus offer them, with their
// names. (Only when the desktop is clear comes with its watch, later: a
// mode not offered, saved or not, is taken as the default.)
var widgetModes = []struct {
	mode widgetMode
	name string
}{
	{widgetOnTop, "Keep on top of windows"},
	{widgetBehind, "Behind windows"},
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
	widgetGripD       = 18 // the resize grip, at the bottom right, while arranging
	widgetEdgeD       = 6  // the room along the right and bottom edges that resizes a widget
	widgetCloseD      = 18 // the close button, at the top right
	// widgetResizeEvery is how often a resize follows the pointer: each
	// resize lays the panel out again and redraws it, and the frost.
	widgetResizeEvery = 30 * time.Millisecond
	// widgetGap is the room left round the widgets placed first, and
	// between them.
	widgetGap = 24
)

// widgetLook is how every widget looks (Settings › Widgets), kept as the
// pref "widgets.look".
type widgetLook struct {
	Frost   bool `json:"frost"`   // the wallpaper under it, blurred, behind the glass
	Opacity int  `json:"opacity"` // per cent: below 100, the desktop shows through it all
}

// The look a widget has until it is changed; the opacities Settings offers.
var defaultWidgetLook = widgetLook{Frost: true, Opacity: 100}

const (
	widgetLookPref     = "widgets.look"
	widgetOpacityLeast = 40
	widgetFrostBlur    = 24               // the frost's blur radius, as Home's glass blurs a little less
	widgetFrostScale   = 4                // the wallpaper is taken at a quarter of its size: it is blurred anyway
	widgetWallSide     = 1920             // the wallpaper is kept no bigger than this, each way
	widgetWallEvery    = 30 * time.Second // how often Windows is asked whether it has changed
)

// widgetSpec says what a widget is.
type widgetSpec struct {
	key, name string
	typing    bool      // takes the keyboard, so takes the focus when clicked
	size      fyne.Size // its size when first shown (at least what it shows)
	minSize   fyne.Size // the smallest it can be made (at least what it shows)
	maxSize   fyne.Size // the biggest (0: no bound)
	// tall: its height can be changed (the task list, which scrolls);
	// otherwise it is as tall as what it shows, only its width changes.
	tall bool
	// place is where it goes first on a monitor's work area (left or
	// right, then down by the room of those before it): see placeFirst.
	right bool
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

	body fyne.CanvasObject // what it shows; nil until its window is made
	// The frost: the wallpaper under it, blurred, behind the glass.
	frostImg  *canvas.Image
	frostBlur *canvas.Blur
	outline   *canvas.Rectangle // its edge while arranging
	grip      *widgetGrip       // the corner: dotted while arranging
	edges     []*widgetGrip     // the right edge, and the bottom one if tall: unseen, but the pointer changes
	closeBtn  *widgetClose
	corner    *fyne.Container // holds the grip
	drag      *widgetDrag
	// last is the window's place and size, as last shaped and frosted:
	// Windows may move or resize it itself (another monitor's scale, the
	// app's Scale), so each tick looks.
	last platform.Rect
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

	// after runs f on the UI thread after d; tests run it at once.
	after func(d time.Duration, f func())

	look widgetLook
	// The wallpaper, read once and again only when it changes (wallKey),
	// off the UI thread; nil until read, or with none.
	wall      image.Image
	wallOf    platform.Wallpaper
	wallKey   string
	wallAsked time.Time
	reading   bool
	// onChange is told when a widget is shown or hidden, or the mode or
	// look changes (Settings › Widgets shows them).
	onChange func()
}

func newWidgetSet(u *UI) *widgetSet {
	s := &widgetSet{u: u, areas: platform.WorkAreas, menu: platform.PopupMenu, look: defaultWidgetLook,
		after: func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }}
	u.svc.LoadPref(widgetLookPref, &s.look)
	s.look.Opacity = min(max(s.look.Opacity, widgetOpacityLeast), 100)
	return s
}

// changed tells Settings that something it shows changed.
func (s *widgetSet) changed() {
	if s.onChange != nil {
		s.onChange()
	}
}

// setLook gives every widget the look l.
func (s *widgetSet) setLook(l widgetLook) {
	l.Opacity = min(max(l.Opacity, widgetOpacityLeast), 100)
	if l == s.look {
		return
	}
	s.look = l
	if err := s.u.svc.SavePref(widgetLookPref, l); err != nil {
		slog.Warn("widgets: can't save the look", "err", err)
	}
	for _, d := range s.all {
		if d.shown {
			d.shape()
			d.frost()
		}
	}
	s.changed()
}

// desktopShown is told by Windows when the desktop comes to the front
// (Show desktop: on) and when a program does (off): the widgets come up
// over the desktop, and go back as they were.
func (s *widgetSet) desktopShown(on bool) {
	fyne.Do(func() {
		for _, d := range s.all {
			if !d.shown {
				continue
			}
			if on {
				d.native(func(hwnd uintptr) { platform.KeepOnTop(hwnd, true) })
			} else {
				d.applyMode()
			}
		}
	})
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
// goes back to its own size and its first place.
func (s *widgetSet) resetPlaces() {
	for _, d := range s.all { // in order: each is placed under those before it
		d.prefs.Placed, d.prefs.X, d.prefs.Y, d.prefs.W, d.prefs.H = false, 0, 0, 0, 0
		if d.shown && d.w != nil {
			d.resize(d.wantSize())
			d.placeFirst()
		}
		d.save()
	}
}

// placeFirst puts a widget never placed in its first place, on the main
// monitor's work area: at its left or right edge, under the widgets before
// it on that side (so the first ones shown don't all open in the middle,
// on top of each other), and notes it.
func (d *deskWidget) placeFirst() {
	areas := d.set.areas()
	if len(areas) == 0 {
		return
	}
	a := areas[0]
	for _, x := range areas { // the main monitor has the screen's origin
		if x.X <= 0 && x.Y <= 0 && x.X+x.W > 0 && x.Y+x.H > 0 {
			a = x
		}
	}
	d.native(func(hwnd uintptr) {
		r, ok := platform.WindowRect(hwnd)
		if !ok {
			return
		}
		gap := int(widgetGap * d.w.Canvas().Scale())
		x, y := a.X+gap, a.Y+gap
		if d.right {
			x = a.X + a.W - r.W - gap
		}
		for _, e := range d.set.all {
			if e == d {
				break
			}
			if e.shown && e.right == d.right && e.last.H > 0 {
				y += e.last.H + gap
			}
		}
		if y+r.H > a.Y+a.H { // no room left under them: at the top
			y = a.Y + gap
		}
		platform.MoveWindow(hwnd, x, y)
	})
	d.notePlace()
	d.shape()
	d.frost()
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
	s.changed()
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

// wantSize is the size it was left at, or its own, within its bounds.
func (d *deskWidget) wantSize() fyne.Size {
	s := d.size
	if d.prefs.W > 0 && d.prefs.H > 0 {
		s = fyne.NewSize(d.prefs.W, d.prefs.H)
	}
	return d.bound(s)
}

// bound is s within the widget's bounds: never under its least or under
// what it shows, never over its most, and, unless it is tall, exactly as
// tall as what it shows (it would only be empty room, or cut off).
func (d *deskWidget) bound(s fyne.Size) fyne.Size {
	need := fyne.Size{}
	if d.body != nil {
		need = d.body.MinSize()
	}
	least := d.minSize.Max(need)
	if d.maxSize.Width > 0 {
		s.Width = min(s.Width, max(d.maxSize.Width, least.Width))
	}
	if d.maxSize.Height > 0 {
		s.Height = min(s.Height, max(d.maxSize.Height, least.Height))
	}
	s = s.Max(least)
	if !d.tall {
		s.Height = need.Height
	}
	return s
}

// refit keeps the window in its bounds as what it shows changes (a line
// added under Today, a narrower Settings: what it needs changes).
func (d *deskWidget) refit() {
	if !d.shown || d.w == nil || d.resizing() {
		return
	}
	cur := d.w.Canvas().Size()
	if want := d.bound(cur); want != cur {
		d.resize(want)
	}
}

// lookAgain shapes and frosts the window again if Windows moved or
// resized it since it was last (another monitor's scale, say).
func (d *deskWidget) lookAgain() {
	if !d.shown {
		return
	}
	d.native(func(hwnd uintptr) {
		if r, ok := platform.WindowRect(hwnd); ok && r != d.last {
			d.shape()
			d.frost()
		}
	})
}

// resize makes the window size s, and cuts it to its new shape.
func (d *deskWidget) resize(s fyne.Size) {
	d.w.Resize(s)
	d.shape()
	d.frost()
}

// shape cuts the window to its panel's round corners (at the corner
// roundness chosen, in the screen's pixels) and makes it a little
// see-through.
func (d *deskWidget) shape() {
	d.native(func(hwnd uintptr) {
		d.last, _ = platform.WindowRect(hwnd)
		platform.RoundWindow(hwnd, int(roundness(glassRadius)*d.w.Canvas().Scale()+0.5))
		if err := platform.SetOpacity(hwnd, uint8(d.set.look.Opacity*255/100)); err != nil && !d.set.warned {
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
	})
	d.shape()
	if !d.prefs.Placed {
		d.placeFirst()
		d.save()
	}
	d.keepOnScreen()
	d.native(func(uintptr) {
		d.applyMode()
		platform.WatchDesktop(d.set.desktopShown)
	})
	d.shape()
	d.frost()
	d.set.changed()
}

// refresh brings the widgets shown up to date with the service, as Home
// is (on its events, and each minute).
func (s *widgetSet) refresh() {
	if s.home == nil || !s.anyShown() {
		return
	}
	s.home.refresh()
	for _, d := range s.all {
		if d.shown {
			d.refit()
			d.shape() // the corner roundness may have changed
		}
	}
	s.readWallpaper() // if it has changed
}

// tick moves the widgets' clock and timer on, each second.
func (s *widgetSet) tick(now time.Time) {
	if s.home == nil || !s.anyShown() {
		return
	}
	s.home.tick(now)
	for _, d := range s.all {
		d.refit()
		d.lookAgain()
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
	d.set.changed()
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
	d.w.SetCloseIntercept(d.hide) // Alt+F4 when it has the focus, or Windows asking it to close
	d.w.SetFixedSize(true)        // resized by its grips, not Windows' edges
	d.w.SetPadded(false)          // the panel to the window's edges, where the grips are

	d.outline = canvas.NewRectangle(color.Transparent)
	d.outline.StrokeWidth = 2
	rounded(d.outline, glassRadius)
	d.frostImg = canvas.NewImageFromImage(nil)
	d.frostImg.FillMode = canvas.ImageFillStretch
	d.frostImg.ScaleMode = canvas.ImageScaleSmooth
	d.frostImg.Hide()
	d.frostBlur = canvas.NewBlur(widgetFrostBlur)
	d.frostBlur.Hide()
	d.drag = newWidgetDrag(d)
	d.grip = newWidgetGrip(d, true, d.tall, true)
	d.edges = []*widgetGrip{newWidgetGrip(d, true, false, false)}
	if d.tall {
		d.edges = append(d.edges, newWidgetGrip(d, false, true, false))
	}
	d.closeBtn = newWidgetClose(d)
	d.body = container.NewStack()
	if d.part != nil {
		d.body = d.part(d.set.homeParts())
	}
	edges := []fyne.CanvasObject{}
	for _, e := range d.edges {
		edges = append(edges, e)
	}
	d.corner = container.NewStack(
		container.New(edgeLayout{}, edges...),
		container.New(layout.NewCustomPaddedLayout(4, 2, 0, 4), container.NewBorder(
			container.NewHBox(layout.NewSpacer(), d.closeBtn), container.NewHBox(layout.NewSpacer(), d.grip), nil, nil)))
	frost := container.New(frostLayout{}, d.frostImg) // reaches past the edges: the blur's are clean
	d.w.SetContent(container.NewStack(frost, d.frostBlur, d.drag, d.body, d.outline, d.corner))
}

// frost lays the part of the wallpaper under the widget, blurred, behind
// its glass, or takes it away with the frost off. The wallpaper is read
// first, if it hasn't been.
func (d *deskWidget) frost() {
	if d.w == nil || !d.shown {
		return
	}
	s := d.set
	if !s.look.Frost {
		d.frostImg.Hide()
		d.frostBlur.Hide()
		return
	}
	if s.wallKey == "" {
		s.readWallpaper() // frosts the widgets once read
		return
	}
	d.native(func(hwnd uintptr) {
		r, ok := platform.WindowRect(hwnd)
		mon, ok2 := platform.MonitorRect(hwnd)
		if !ok || !ok2 {
			return
		}
		m := int(widgetFrostBlur * d.w.Canvas().Scale()) // as frostLayout reaches past the edges, in pixels
		r = platform.Rect{X: r.X - m, Y: r.Y - m, W: r.W + 2*m, H: r.H + 2*m}
		d.frostImg.Image = platform.WallpaperUnder(s.wall, s.wallOf.Style, s.wallOf.Color, mon, r, widgetFrostScale)
		d.frostImg.Show()
		d.frostBlur.Show()
		d.frostImg.Refresh()
	})
}

// frostLayout lays the frost's picture past the window's edges by the
// blur's radius each way, so the blur near an edge blurs wallpaper, not
// the dark beyond it.
type frostLayout struct{}

func (frostLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	const m = widgetFrostBlur
	for _, o := range objs {
		o.Move(fyne.NewPos(-m, -m))
		o.Resize(fyne.NewSize(size.Width+2*m, size.Height+2*m))
	}
}

func (frostLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

// readWallpaper reads the desktop's wallpaper, if it has changed since it
// was last read (another picture, the picture changed, another layout or
// colour), off the UI thread, then frosts the widgets shown with it.
func (s *widgetSet) readWallpaper() {
	if s.reading || !s.look.Frost {
		return
	}
	// Asking Windows is quick, but this runs on every event: once in a
	// while is enough to see a new wallpaper.
	if s.wallKey != "" && time.Since(s.wallAsked) < widgetWallEvery {
		return
	}
	s.wallAsked = time.Now()
	w := platform.DesktopWallpaper()
	key := fmt.Sprintf("%s|%d|%v", w.Path, w.Style, w.Color)
	if fi, err := os.Stat(w.Path); err == nil {
		key += fmt.Sprintf("|%d|%d", fi.Size(), fi.ModTime().UnixNano())
	}
	if w.Path == "" && w.Color == (color.NRGBA{}) {
		return // nothing known (not Windows): no frost
	}
	if key == s.wallKey {
		return
	}
	s.reading = true
	go func() {
		var img image.Image
		if w.Path != "" {
			if f, err := os.Open(w.Path); err == nil {
				img, _, err = image.Decode(f)
				f.Close()
				if err != nil {
					slog.Warn("widgets: can't read the wallpaper", "path", w.Path, "err", err)
				} else {
					img = platform.Shrink(img, widgetWallSide) // it is only ever blurred: no need to keep 8K
				}
			}
		}
		fyne.Do(func() {
			s.reading = false
			s.wall, s.wallOf, s.wallKey = img, w, key
			for _, d := range s.all {
				d.frost()
			}
		})
	}()
}

// showArranging shows the outline while arranging, and the grip in the
// accent colour (muted, the rest of the time).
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
			d.prefs.Placed, d.prefs.X, d.prefs.Y = true, to.X, to.Y
			d.save()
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
	d.set.changed()
}

// resizeBy grows (or shrinks) the window by delta, not under its least.
func (d *deskWidget) resizeBy(delta fyne.Delta) {
	cur := d.w.Canvas().Size()
	to := d.bound(fyne.NewSize(cur.Width+delta.DX, cur.Height+delta.DY))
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
		g.d.frost()
	}
}
func (g *widgetDrag) MouseUp(*desktop.MouseEvent)        {}
func (g *widgetDrag) TappedSecondary(e *fyne.PointEvent) { g.d.showMenu(e.AbsolutePosition) }
func (g *widgetDrag) Cursor() desktop.Cursor             { return desktop.DefaultCursor }
func (g *widgetDrag) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

// widgetGrip resizes a widget, from its right edge, its bottom edge (one
// that is tall) or, while arranging, its dotted bottom right corner: the
// window's edge follows the pointer (where Windows says it is, so the window
// growing under it doesn't throw it off), at most every widgetResizeEvery,
// within the widget's bounds; one that isn't tall only gets wider or
// narrower.
type widgetGrip struct {
	widget.BaseWidget
	d          *deskWidget
	wide, high bool // which way it resizes
	dots       bool // the corner's dots show

	dragging     bool
	from         fyne.Size // the size as the drag began
	fromX, fromY int       // the pointer then, in screen pixels
	byPointer    bool      // Windows says where the pointer is (else: the drag's own steps)
	to           fyne.Size // the size asked for
	waiting      bool      // a resize is due
}

func newWidgetGrip(d *deskWidget, wide, high, dots bool) *widgetGrip {
	g := &widgetGrip{d: d, wide: wide, high: high, dots: dots}
	g.ExtendBaseWidget(g)
	if dots {
		g.Hide() // until arranging
	}
	return g
}

func (g *widgetGrip) MinSize() fyne.Size {
	if g.dots {
		return fyne.NewSquareSize(widgetGripD)
	}
	return fyne.NewSquareSize(widgetEdgeD)
}

func (g *widgetGrip) Dragged(e *fyne.DragEvent) {
	d := g.d
	if !g.dragging {
		g.dragging = true
		g.from = d.w.Canvas().Size()
		g.to = g.from
		g.fromX, g.fromY, g.byPointer = platform.CursorPos()
	}
	if x, y, ok := platform.CursorPos(); g.byPointer && ok {
		sc := d.w.Canvas().Scale()
		g.to = fyne.NewSize(g.from.Width+float32(x-g.fromX)/sc, g.from.Height+float32(y-g.fromY)/sc)
	} else {
		g.to = fyne.NewSize(g.to.Width+e.Dragged.DX, g.to.Height+e.Dragged.DY)
	}
	if !g.wide {
		g.to.Width = g.from.Width
	}
	if !g.high {
		g.to.Height = g.from.Height
	}
	if g.waiting {
		return
	}
	g.waiting = true
	d.set.after(widgetResizeEvery, func() {
		g.waiting = false
		g.apply()
	})
}

// apply resizes the window to the size asked for, within its bounds.
func (g *widgetGrip) apply() {
	d := g.d
	if !d.shown {
		return
	}
	if want := d.bound(g.to); want != d.w.Canvas().Size() {
		d.resize(want)
	}
}

func (g *widgetGrip) DragEnd() {
	g.apply()
	g.dragging = false
	g.d.noteSize()
	g.d.keepOnScreen()
}

func (g *widgetGrip) Cursor() desktop.Cursor {
	switch {
	case g.wide && g.high:
		return desktop.NWSEResizeCursor
	case g.high:
		return desktop.VResizeCursor
	}
	return desktop.HResizeCursor
}

// resizing is whether one of its grips is being dragged.
func (d *deskWidget) resizing() bool {
	if d.grip != nil && d.grip.dragging {
		return true
	}
	for _, e := range d.edges {
		if e.dragging {
			return true
		}
	}
	return false
}

// edgeLayout lays the edge grips along the right edge (the first) and the
// bottom (the second), widgetEdgeD deep, inside the panel's own padding.
type edgeLayout struct{}

func (edgeLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for i, o := range objs {
		if i == 0 {
			o.Move(fyne.NewPos(size.Width-widgetEdgeD, widgetCloseD+6)) // under the close button
			o.Resize(fyne.NewSize(widgetEdgeD, size.Height-widgetCloseD-6))
		} else {
			o.Move(fyne.NewPos(0, size.Height-widgetEdgeD))
			o.Resize(fyne.NewSize(size.Width-widgetEdgeD, widgetEdgeD))
		}
	}
}

func (edgeLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

// Three dots along the corner's diagonal: muted, or in the accent colour
// while arranging.
func (g *widgetGrip) CreateRenderer() fyne.WidgetRenderer {
	r := &widgetGripRenderer{g: g}
	if !g.dots { // an edge: nothing to see, the pointer says it
		return r
	}
	for i := 0; i < 3; i++ {
		r.dots = append(r.dots, canvas.NewCircle(r.ink()))
	}
	return r
}

type widgetGripRenderer struct {
	g    *widgetGrip
	dots []*canvas.Circle
}

func (r *widgetGripRenderer) ink() color.Color {
	if r.g.d.set.arranging {
		return accent()
	}
	return cMuted()
}

func (r *widgetGripRenderer) Layout(size fyne.Size) {
	const d, step = 3, 4.5
	for i, c := range r.dots {
		off := float32(i) * step
		c.Resize(fyne.NewSquareSize(d))
		c.Move(fyne.NewPos(size.Width-d-4-off, size.Height-d-4-float32(2-i)*step))
	}
}
func (r *widgetGripRenderer) MinSize() fyne.Size { return r.g.MinSize() }
func (r *widgetGripRenderer) Refresh() {
	for _, c := range r.dots {
		c.FillColor = r.ink()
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

// widgetClose, at a widget's top right, hides it (Home's Widgets button
// and Settings bring it back): a small round button, muted until the
// pointer is over it.
type widgetClose struct {
	widget.BaseWidget
	d   *deskWidget
	hot bool
}

func newWidgetClose(d *deskWidget) *widgetClose {
	c := &widgetClose{d: d}
	c.ExtendBaseWidget(c)
	return c
}

func (c *widgetClose) MinSize() fyne.Size             { return fyne.NewSquareSize(widgetCloseD) }
func (c *widgetClose) Tapped(*fyne.PointEvent)        { c.d.hide() }
func (c *widgetClose) Cursor() desktop.Cursor         { return desktop.PointerCursor }
func (c *widgetClose) MouseIn(*desktop.MouseEvent)    { c.hot = true; c.Refresh() }
func (c *widgetClose) MouseMoved(*desktop.MouseEvent) {}
func (c *widgetClose) MouseOut()                      { c.hot = false; c.Refresh() }
func (c *widgetClose) AccessibilityLabel() string     { return "Hide the " + c.d.name + " widget" }

func (c *widgetClose) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewCircle(color.Transparent)
	icon := canvas.NewImageFromResource(theme.NewColoredResource(theme.CancelIcon(), theme.ColorNamePlaceHolder))
	r := &widgetCloseRenderer{c: c, bg: bg, icon: icon}
	r.Refresh()
	return r
}

type widgetCloseRenderer struct {
	c    *widgetClose
	bg   *canvas.Circle
	icon *canvas.Image
}

func (r *widgetCloseRenderer) Layout(size fyne.Size) {
	r.bg.Resize(size)
	const pad = 3
	r.icon.Move(fyne.NewPos(pad, pad))
	r.icon.Resize(fyne.NewSize(size.Width-2*pad, size.Height-2*pad))
}
func (r *widgetCloseRenderer) MinSize() fyne.Size { return fyne.NewSquareSize(widgetCloseD) }
func (r *widgetCloseRenderer) Refresh() {
	name := theme.ColorNamePlaceHolder
	r.bg.FillColor = color.Transparent
	if r.c.hot {
		name = theme.ColorNameForeground
		r.bg.FillColor = withAlpha(theme.Color(theme.ColorNameForeground), 0x30)
	}
	r.icon.Resource = theme.NewColoredResource(theme.CancelIcon(), name)
	r.bg.Refresh()
	r.icon.Refresh()
}
func (r *widgetCloseRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.bg, r.icon} }
func (r *widgetCloseRenderer) Destroy()                     {}
