package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Block and Settings aren't pages you work in: they open over the page
// shown, in a solid panel in the middle of the page area over a dimmed
// backdrop, and the page stays where it is underneath. The rail stays as
// it is: its buttons close the panel, as ✕, Esc and a click beside the
// panel do, asking first about changes not saved (see showPage). The
// panel's own button closes it too (navTapped): Settings' tooltip says so
// while it is open.

// The panel is at most this big, and keeps this far from the page area's
// edges.
const (
	sheetMaxW, sheetMaxH = 1100, 800
	sheetMargin          = 24
)

// isSheet reports whether page i opens over the page shown.
func isSheet(i int) bool { return i == pageLists || i == pageSettings }

// sheetOpen reports whether a page shows over another now.
func (u *UI) sheetOpen() bool { return isSheet(u.current) }

// sheetLayer is the dimmed backdrop and the panel, over the page area. It
// is an overlay on the window, as a dialog is, so the keyboard stays in it:
// Tab can't reach the page under it, nor its keys move Home's panels. An
// overlay takes every click, so a clear strip over the rail hands the
// rail's clicks and pointing on to its buttons; and the Undo bar and the
// tooltips, drawn over the window's content, come up into it while it is
// open.
type sheetLayer struct {
	u      *UI
	obj    *fyne.Container // the overlay: rail strip, backdrop, panel, then the Undo bar and tooltips
	rail   *railPass
	scrim  *scrim
	panels map[int]fyne.CanvasObject // a page's panel, made the first time it opens
	on     bool                      // in the window's overlays
}

func newSheetLayer(u *UI) *sheetLayer {
	s := &sheetLayer{u: u, panels: map[int]fyne.CanvasObject{}}
	s.scrim = &scrim{rect: canvas.NewRectangle(color.NRGBA{A: 0x80}), onTap: u.closeSheet}
	s.scrim.ExtendBaseWidget(s.scrim)
	s.rail = &railPass{u: u}
	s.rail.ExtendBaseWidget(s.rail)
	s.obj = container.New(sheetLayout{u}, s.rail, s.scrim)
	return s
}

// show puts page i's panel up, its content on the ink ground (solid).
func (s *sheetLayer) show(i int, content fyne.CanvasObject) {
	p, ok := s.panels[i]
	if !ok {
		g := &sheetGuard{}
		g.ExtendBaseWidget(g)
		p = container.NewStack(g, inked(inkGround, inkLine, content, 0, 0, 0, 0))
		s.panels[i] = p
	}
	u := s.u
	s.obj.Objects = []fyne.CanvasObject{s.rail, s.scrim, p, u.toast.obj, u.tips.obj}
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
	s.rail.MouseOut()
	u.w.Canvas().Overlays().Remove(s.obj)
	s.obj.Objects = []fyne.CanvasObject{s.rail, s.scrim}
	// The Undo bar and the tooltips back over the window's content, under
	// the cursor shield on top. Laid out only, as show's Remove does: a
	// Refresh would refresh everything in the window, the background image
	// read from its file again and every frosted Home panel's blur redone, which
	// held up closing the panel.
	n := len(u.root.Objects)
	u.root.Objects = append(u.root.Objects[:n-1:n-1], u.toast.obj, u.tips.obj, u.root.Objects[n-1])
	u.root.Layout.Layout(u.root.Objects, u.root.Size())
	canvas.Refresh(u.root)
	s.on = false
}

// visible reports whether the panel is up.
func (s *sheetLayer) visible() bool { return s.on }

// sheetLayout lays the overlay out over the window: the rail strip over
// the rail, the backdrop over the page area with the panel in its middle
// (as big as it may be), and the Undo bar and tooltips over everything.
type sheetLayout struct{ u *UI }

func (l sheetLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	d := fyne.CurrentApp().Driver()
	at := d.AbsolutePositionForObject(l.u.pageArea).Subtract(d.AbsolutePositionForObject(objs[0]).Subtract(objs[0].Position()))
	area := l.u.pageArea.Size()
	objs[0].Move(fyne.Position{})
	objs[0].Resize(fyne.NewSize(at.X, size.Height))
	objs[1].Move(at)
	objs[1].Resize(area)
	if len(objs) < 3 {
		return
	}
	min := objs[2].MinSize()
	w := max(min.Width, fyne.Min(sheetMaxW, area.Width-2*sheetMargin))
	h := max(min.Height, fyne.Min(sheetMaxH, area.Height-2*sheetMargin))
	objs[2].Move(at.Add(fyne.NewPos((area.Width-w)/2, (area.Height-h)/2)))
	objs[2].Resize(fyne.NewSize(w, h))
	for _, o := range objs[3:] {
		o.Move(fyne.Position{})
		o.Resize(size)
	}
}

func (sheetLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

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

// railPass is the clear strip over the rail while a panel is open: the
// rail's buttons answer clicks and pointing as they do without it (a
// button closes the panel, see showPage).
type railPass struct {
	widget.BaseWidget
	u   *UI
	hot *navButton // the button pointed at
}

func (r *railPass) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

// navAt is the rail button at abs, a position in the window.
func (r *railPass) navAt(abs fyne.Position) *navButton {
	d := fyne.CurrentApp().Driver()
	for _, nb := range r.u.navs {
		p, s := d.AbsolutePositionForObject(nb), nb.Size()
		if abs.X >= p.X && abs.Y >= p.Y && abs.X < p.X+s.Width && abs.Y < p.Y+s.Height {
			return nb
		}
	}
	return nil
}

func (r *railPass) Tapped(e *fyne.PointEvent) {
	if nb := r.navAt(e.AbsolutePosition); nb != nil {
		nb.Tapped(e)
	}
}

func (r *railPass) MouseIn(e *desktop.MouseEvent) { r.MouseMoved(e) }

func (r *railPass) MouseMoved(e *desktop.MouseEvent) {
	nb := r.navAt(e.AbsolutePosition)
	if nb == r.hot {
		return
	}
	if r.hot != nil {
		r.hot.MouseOut()
	}
	if r.hot = nb; nb != nil {
		nb.MouseIn(e)
	}
}

func (r *railPass) MouseOut() {
	if r.hot != nil {
		r.hot.MouseOut()
		r.hot = nil
	}
}

func (r *railPass) Cursor() desktop.Cursor {
	if r.hot != nil {
		return desktop.PointerCursor
	}
	return desktop.DefaultCursor
}

// scrim dims the page under a panel and keeps the pointer off it: a click
// closes the panel; hovering, scrolling and dragging do nothing.
type scrim struct {
	widget.BaseWidget
	rect  *canvas.Rectangle
	onTap func()
}

func (s *scrim) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(s.rect) }
func (s *scrim) Tapped(*fyne.PointEvent)             { s.onTap() }
func (s *scrim) TappedSecondary(*fyne.PointEvent)    {}
func (s *scrim) MouseIn(*desktop.MouseEvent)         {}
func (s *scrim) MouseMoved(*desktop.MouseEvent)      {}
func (s *scrim) MouseOut()                           {}
func (s *scrim) Scrolled(*fyne.ScrollEvent)          {}
func (s *scrim) Dragged(*fyne.DragEvent)             {}
func (s *scrim) DragEnd()                            {}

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
	u.navs[u.current].setSelected(false)
	u.under, u.current = u.current, i
	u.navs[i].setSelected(true)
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
