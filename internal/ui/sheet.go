package ui

import (
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Block and Settings aren't pages you work in: they open over the window,
// in a frosted panel in its middle, over a backdrop that dims all of it
// but their own strip at the foot of the rail; the page stays where it is
// underneath. Block's and Settings' buttons there switch between the two
// (and the open one's closes it). ✕, Esc and a click anywhere else beside
// the panel close it and show that page again, asking first about changes
// not saved (see showPage); so does the panel's own shortcut again
// (Ctrl+B, Ctrl+, : navTapped).

// The panel is at most this big, keeps at least sheetSide from the
// window's left and right and sheetMargin from its top and bottom.
const (
	sheetMaxW, sheetMaxH = 960, 800
	sheetSide            = 120
	sheetMargin          = 24
)

// isSheet reports whether page i opens over the page shown.
func isSheet(i int) bool { return i == pageLists || i == pageSettings }

// sheetOpen reports whether a page shows over another now.
func (u *UI) sheetOpen() bool { return isSheet(u.current) }

// sheetLayer is the dimmed backdrop and the panel, over the window. It is
// an overlay on the window, as a dialog is, so the keyboard stays in it:
// Tab can't reach the page under it, nor its keys move Home's panels. The
// Undo bar and the tooltips, drawn over the window's content, come up into
// it while it is open.
type sheetLayer struct {
	u      *UI
	obj    *fyne.Container // the overlay: backdrop, panel, then the Undo bar and tooltips
	scrim  *scrim
	panels map[int]fyne.CanvasObject // a page's panel, made the first time it opens
	on     bool                      // in the window's overlays
}

func newSheetLayer(u *UI) *sheetLayer {
	s := &sheetLayer{u: u, panels: map[int]fyne.CanvasObject{}}
	s.scrim = &scrim{u: u, onTap: u.closeSheet}
	s.scrim.ExtendBaseWidget(s.scrim)
	s.obj = container.New(sheetLayout{u}, s.scrim)
	return s
}

// show puts page i's panel up, its content in a frosted panel.
func (s *sheetLayer) show(i int, content fyne.CanvasObject) {
	p, ok := s.panels[i]
	if !ok {
		g := &sheetGuard{}
		g.ExtendBaseWidget(g)
		p = container.NewStack(g, glassPad(content, 0, 0, 0, 0))
		s.panels[i] = p
	}
	u := s.u
	s.obj.Objects = []fyne.CanvasObject{s.scrim, p, u.toast.obj, u.tips.obj}
	if !s.on {
		u.root.Remove(u.toast.obj)
		u.root.Remove(u.tips.obj)
		u.w.Canvas().Overlays().Add(s.obj)
		s.on = true
	}
	s.obj.Refresh()
}

func (s *sheetLayer) hide() {
	if !s.on {
		return
	}
	u := s.u
	s.scrim.MouseOut()
	u.w.Canvas().Overlays().Remove(s.obj)
	s.obj.Objects = []fyne.CanvasObject{s.scrim}
	// The Undo bar and the tooltips back over the window's content, under
	// the cursor shield on top. Laid out only, as show's Remove does: a
	// Refresh would refresh everything in the window, the background image
	// read from its file again and every frosted panel's blur redone, which
	// held up closing the panel.
	n := len(u.root.Objects)
	u.root.Objects = append(u.root.Objects[:n-1:n-1], u.toast.obj, u.tips.obj, u.root.Objects[n-1])
	u.root.Layout.Layout(u.root.Objects, u.root.Size())
	canvas.Refresh(u.root)
	s.on = false
}

// relayout places the backdrop's clear strip and the panel again (the
// rail's foot strip moved).
func (s *sheetLayer) relayout() { s.obj.Layout.Layout(s.obj.Objects, s.obj.Size()) }

// sheetLayout lays the overlay out over the window: the backdrop over all
// of it, clear over the rail, the panel in its middle (as big
// as it may be), and the Undo bar and tooltips over everything.
type sheetLayout struct{ u *UI }

func (l sheetLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	objs[0].Move(fyne.Position{})
	objs[0].Resize(size)
	if sc, ok := objs[0].(*scrim); ok && l.u.rail != nil {
		d := fyne.CurrentApp().Driver()
		origin := d.AbsolutePositionForObject(objs[0])
		sc.setHole(d.AbsolutePositionForObject(l.u.rail).Subtract(origin), l.u.rail.Size())
	}
	if len(objs) < 2 {
		return
	}
	min := objs[1].MinSize()
	w := max(min.Width, fyne.Min(sheetMaxW, size.Width-2*sheetSide))
	h := max(min.Height, fyne.Min(sheetMaxH, size.Height-2*sheetMargin))
	objs[1].Move(fyne.NewPos((size.Width-w)/2, (size.Height-h)/2))
	objs[1].Resize(fyne.NewSize(w, h))
	for _, o := range objs[2:] {
		o.Move(fyne.Position{})
		o.Resize(size)
	}
}

func (l sheetLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

// pageLayout lays the page out over the whole page area, then the panel
// open over it: as the window is resized it lays its overlays out before
// its content, so the panel, placed by the page area, would keep the old
// one's size and place.
type pageLayout struct{ u *UI }

func (l pageLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	layout.NewStackLayout().Layout(objs, size)
	if s := l.u.sheet; s != nil && s.on {
		s.obj.Layout.Layout(s.obj.Objects, s.obj.Size())
	}
}

func (pageLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	return layout.NewStackLayout().MinSize(objs)
}

// scrim dims the window under a panel and keeps the pointer off the page:
// a click closes the panel; hovering, scrolling and dragging do nothing.
// It leaves the rail clear (its hole, with the glass's rounded corners),
// and there clicks and pointing go on to its buttons: Block and Settings
// switch from one panel to the other, a page's button closes the panel
// and shows that page.
type scrim struct {
	widget.BaseWidget
	u        *UI
	holeAt   fyne.Position // in the scrim
	holeSize fyne.Size
	onTap    func()
	hot      *navButton // the button pointed at in the hole
}

// scrimShade is the backdrop's dimming: the darkest of its hue, not black.
func scrimShade() color.NRGBA { return shadowInk(0x80) }

// setHole sets the clear strip.
func (s *scrim) setHole(at fyne.Position, size fyne.Size) {
	if at == s.holeAt && size == s.holeSize {
		return
	}
	s.holeAt, s.holeSize = at, size
	s.Refresh()
}

// inHole reports whether p, a position in the scrim, is in the clear strip.
func (s *scrim) inHole(p fyne.Position) bool {
	a, z := s.holeAt, s.holeSize
	return p.X >= a.X && p.Y >= a.Y && p.X < a.X+z.Width && p.Y < a.Y+z.Height
}

// navAt is the rail's button at abs, a position in the window.
func (s *scrim) navAt(abs fyne.Position) *navButton {
	d := fyne.CurrentApp().Driver()
	for _, i := range append(railOrder, pageSettings) {
		nb := s.u.navs[i]
		p, z := d.AbsolutePositionForObject(nb), nb.Size()
		if abs.X >= p.X && abs.Y >= p.Y && abs.X < p.X+z.Width && abs.Y < p.Y+z.Height {
			return nb
		}
	}
	return nil
}

func (s *scrim) Tapped(e *fyne.PointEvent) {
	if !s.inHole(e.Position) {
		s.onTap()
		return
	}
	if nb := s.navAt(e.AbsolutePosition); nb != nil {
		nb.Tapped(e)
	}
}

func (s *scrim) TappedSecondary(*fyne.PointEvent) {}
func (s *scrim) MouseIn(e *desktop.MouseEvent)    { s.MouseMoved(e) }

func (s *scrim) MouseMoved(e *desktop.MouseEvent) {
	var nb *navButton
	if s.inHole(e.Position) {
		nb = s.navAt(e.AbsolutePosition)
	}
	if nb == s.hot {
		return
	}
	if s.hot != nil {
		s.hot.MouseOut()
	}
	if s.hot = nb; nb != nil {
		nb.MouseIn(e)
	}
}

func (s *scrim) MouseOut() {
	if s.hot != nil {
		s.hot.MouseOut()
		s.hot = nil
	}
}

func (s *scrim) Cursor() desktop.Cursor {
	if s.hot != nil {
		return desktop.PointerCursor
	}
	return desktop.DefaultCursor
}

func (s *scrim) Scrolled(*fyne.ScrollEvent) {}
func (s *scrim) Dragged(*fyne.DragEvent)    {}
func (s *scrim) DragEnd()                   {}

func (s *scrim) CreateRenderer() fyne.WidgetRenderer {
	r := &scrimRenderer{s: s}
	for i := range r.bands {
		r.bands[i] = canvas.NewRectangle(scrimShade())
	}
	for i := range r.corners {
		r.corners[i] = canvas.NewRasterWithPixels(cornerShade(i))
	}
	return r
}

// scrimRenderer shades the scrim around its hole: four bands, and in the
// hole's corners the shade outside its rounding.
type scrimRenderer struct {
	s       *scrim
	bands   [4]*canvas.Rectangle // above, below, left of and right of the hole
	corners [4]*canvas.Raster    // top left, top right, bottom left, bottom right
}

func (r *scrimRenderer) Layout(size fyne.Size) {
	a, z := r.s.holeAt, r.s.holeSize
	if z.Width <= 0 || z.Height <= 0 { // no hole: shade it all
		a, z = fyne.Position{}, fyne.Size{}
	}
	place := func(o fyne.CanvasObject, x, y, w, h float32) {
		o.Move(fyne.NewPos(x, y))
		o.Resize(fyne.NewSize(max(w, 0), max(h, 0)))
	}
	place(r.bands[0], 0, 0, size.Width, a.Y)
	place(r.bands[1], 0, a.Y+z.Height, size.Width, size.Height-a.Y-z.Height)
	place(r.bands[2], 0, a.Y, a.X, z.Height)
	place(r.bands[3], a.X+z.Width, a.Y, size.Width-a.X-z.Width, z.Height)
	if z.Width <= 0 {
		place(r.bands[0], 0, 0, size.Width, size.Height)
	}
	c := min(roundness(glassRadius), z.Width/2, z.Height/2)
	place(r.corners[0], a.X, a.Y, c, c)
	place(r.corners[1], a.X+z.Width-c, a.Y, c, c)
	place(r.corners[2], a.X, a.Y+z.Height-c, c, c)
	place(r.corners[3], a.X+z.Width-c, a.Y+z.Height-c, c, c)
}

func (r *scrimRenderer) MinSize() fyne.Size { return fyne.Size{} }

func (r *scrimRenderer) Refresh() {
	r.Layout(r.s.Size())
	for _, b := range r.bands {
		b.Refresh()
	}
	for _, c := range r.corners {
		c.Refresh()
	}
}

func (r *scrimRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bands[0], r.bands[1], r.bands[2], r.bands[3],
		r.corners[0], r.corners[1], r.corners[2], r.corners[3]}
}

func (r *scrimRenderer) Destroy() {}

// cornerShade shades corner i of the hole (top left, top right, bottom
// left, bottom right) outside a quarter circle as wide as the corner, its
// edge smoothed, so the clear strip has the glass's rounded corners.
func cornerShade(i int) func(x, y, w, h int) color.Color {
	return func(x, y, w, h int) color.Color {
		cx, cy := float64(w), float64(h) // the circle's middle: the corner's inner one
		if i == 1 || i == 3 {
			cx = 0
		}
		if i == 2 || i == 3 {
			cy = 0
		}
		dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
		out := math.Sqrt(dx*dx+dy*dy) - float64(w) + 0.5 // how far outside the circle, in pixels
		cover := math.Min(math.Max(out, 0), 1)
		return shadowInk(uint8(float64(scrimShade().A) * cover))
	}
}

// sheetGuard is under a panel's content: a click on the panel where there
// is nothing to press stays there, and doesn't reach the backdrop (which
// would close it).
type sheetGuard struct{ widget.BaseWidget }

func (g *sheetGuard) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}
func (g *sheetGuard) Tapped(*fyne.PointEvent)          {}
func (g *sheetGuard) TappedSecondary(*fyne.PointEvent) {}
func (g *sheetGuard) Scrolled(*fyne.ScrollEvent)       {}
func (g *sheetGuard) Dragged(*fyne.DragEvent)          {}
func (g *sheetGuard) DragEnd()                         {}

// closeButton is the ✕ at the right of a panel's header.
func (u *UI) closeButton() fyne.CanvasObject {
	return newTipButton(u.tips, theme.CancelIcon(), "Close (Esc)", u.closeSheet)
}

// openSheet shows page i over the page shown. Caller: showPage.
func (u *UI) openSheet(i int) {
	u.w.Canvas().Unfocus()
	u.tips.hideAll()
	u.toast.flush()
	if i != pageLists { // Block lists have no rail button: the page under them stays lit
		u.navs[u.current].setSelected(false)
		u.navs[i].setSelected(true)
	}
	u.under, u.current = u.current, i
	u.navs[pageSettings].tip = "Settings"
	if i == pageSettings {
		u.navs[i].tip = "Close Settings"
	}
	u.sheet.show(i, u.pages[i].content())
	if u.pageLook[i] != currentLook() {
		u.a.Settings().SetTheme(appTheme{})
		u.pageLook[i] = currentLook()
	}
	u.pages[i].refresh()
}

// closeSheet closes the panel open (asking first about changes not saved).
func (u *UI) closeSheet() {
	if u.sheetOpen() {
		u.showPage(u.under)
	}
}

// dropSheet takes the panel away, the page under it shown again and
// brought up to date (it heard no events meanwhile). Caller: showPage,
// once the panel may be left.
func (u *UI) dropSheet() {
	u.w.Canvas().Unfocus()
	u.tips.hideAll()
	u.navs[u.current].setSelected(false)
	u.current = u.under
	u.navs[u.current].setSelected(true)
	u.navs[pageSettings].tip = "Settings"
	u.sheet.hide()
	u.pages[u.current].refresh()
}
