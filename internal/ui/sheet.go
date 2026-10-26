package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Block and Settings aren't pages you work in: they open over the page
// shown, in a frosted panel in the middle of the page area over a dimmed
// backdrop, and the page stays where it is underneath. The rail stays as
// it is: its buttons close the panel, as ✕, Esc and a click beside the
// panel do, asking first about changes not saved (see showPage).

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

// sheetLayer is the dimmed backdrop and the panel, over the page area.
type sheetLayer struct {
	obj    *fyne.Container
	panels map[int]fyne.CanvasObject // a page's panel, made the first time it opens
}

func newSheetLayer(onScrim func()) *sheetLayer {
	s := &sheetLayer{panels: map[int]fyne.CanvasObject{}}
	sc := &scrim{rect: canvas.NewRectangle(color.NRGBA{A: 0x80}), onTap: onScrim}
	sc.ExtendBaseWidget(sc)
	s.obj = container.New(sheetLayout{}, sc)
	s.obj.Hide()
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
	s.obj.Objects = []fyne.CanvasObject{s.obj.Objects[0], p}
	s.obj.Show()
	s.obj.Refresh()
}

func (s *sheetLayer) hide() {
	s.obj.Objects = s.obj.Objects[:1]
	s.obj.Hide()
	s.obj.Refresh()
}

// sheetLayout spreads the backdrop over the page area and centres the
// panel in it, as big as it may be.
type sheetLayout struct{}

func (sheetLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	objs[0].Move(fyne.Position{})
	objs[0].Resize(size)
	if len(objs) < 2 {
		return
	}
	min := objs[1].MinSize()
	w := max(min.Width, fyne.Min(sheetMaxW, size.Width-2*sheetMargin))
	h := max(min.Height, fyne.Min(sheetMaxH, size.Height-2*sheetMargin))
	objs[1].Move(fyne.NewPos((size.Width-w)/2, (size.Height-h)/2))
	objs[1].Resize(fyne.NewSize(w, h))
}

func (sheetLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	if len(objs) < 2 {
		return fyne.Size{}
	}
	return objs[1].MinSize().AddWidthHeight(2*sheetMargin, 2*sheetMargin)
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
