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

// Block and Settings aren't pages you work in: they open over the window,
// in a frosted panel in its middle, over a backdrop that dims all of it,
// the rail too; the page stays where it is underneath. ✕, Esc and a click
// anywhere beside the panel close it and show that page again, asking
// first about changes not saved (see showPage); so does the panel's own
// shortcut again (Ctrl+B, Ctrl+, : navTapped).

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
	s.scrim = &scrim{rect: canvas.NewRectangle(color.NRGBA{A: 0x80}), onTap: u.closeSheet}
	s.scrim.ExtendBaseWidget(s.scrim)
	s.obj = container.New(sheetLayout{}, s.scrim)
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

// visible reports whether the panel is up.
func (s *sheetLayer) visible() bool { return s.on }

// sheetLayout lays the overlay out over the window: the backdrop over all
// of it, the panel in its middle (as big as it may be), and the Undo bar
// and tooltips over everything.
type sheetLayout struct{}

func (sheetLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	objs[0].Move(fyne.Position{})
	objs[0].Resize(size)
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

// scrim dims the window under a panel and keeps the pointer off it: a
// click closes the panel; hovering, scrolling and dragging do nothing.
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
	u.sheet.hide()
	u.pages[u.current].refresh()
}
