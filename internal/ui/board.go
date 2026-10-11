package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// board is the dashboard's free-form surface: every panel can be dragged
// anywhere by its background (or the grip dots on top). Positions are kept
// relative to the nearest window edges, so a panel dropped in the
// bottom-right corner stays there when the window is resized. Panels that
// were never moved use the default arrangement.

// anchor is a saved panel position: offsets from the left or right edge and
// from the top or bottom edge.
type anchor struct {
	Right  bool    `json:"right"`
	Bottom bool    `json:"bottom"`
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	H      float32 `json:"h,omitempty"` // height of a stretching panel once moved
}

type boardItem struct {
	key     string
	obj     *fyne.Container // surface, content, grip
	content fyne.CanvasObject
	grip    *gripDots
	width   func(boardW, minW float32) float32
	fill    bool    // until it is moved, the height reaches the bottom of the board
	fillMin float32 // smallest height of a fill item
	fixedH  float32 // height of a fill item that was moved (0 = still stretching)
	saved   *anchor
}

type board struct {
	obj      *fyne.Container
	catcher  *hoverCatcher // put behind the board: hovering empty space hides the grips
	items    []*boardItem
	hot      *boardItem // the panel under the pointer
	dragging bool
	size     fyne.Size
	place    func(b *board, it *boardItem, w, h float32) fyne.Position // default spot
	onMoved  func(map[string]anchor)
}

func newBoard() *board {
	b := &board{}
	b.obj = container.New(&boardLayout{b: b})
	b.catcher = &hoverCatcher{b: b}
	b.catcher.ExtendBaseWidget(b.catcher)
	return b
}

// add puts a panel on the board.
func (b *board) add(key string, content fyne.CanvasObject, width func(boardW, minW float32) float32) *boardItem {
	it := &boardItem{key: key, content: content, width: width, grip: newGripDots()}
	s := &dragSurface{b: b, it: it}
	s.ExtendBaseWidget(s)
	it.obj = container.NewStack(s, content, container.New(&gripLayout{}, it.grip))
	b.items = append(b.items, it)
	b.obj.Add(it.obj)
	return it
}

func (b *board) item(key string) *boardItem {
	for _, it := range b.items {
		if it.key == key {
			return it
		}
	}
	return nil
}

// restore applies saved positions (unknown keys are ignored).
func (b *board) restore(saved map[string]anchor) {
	for _, it := range b.items {
		it.fixedH = 0
		if a, ok := saved[it.key]; ok {
			a := a
			it.saved = &a
			if it.fill {
				it.fixedH = a.H
			}
		} else {
			it.saved = nil
		}
	}
	b.relayout()
}

func (b *board) positions() map[string]anchor {
	out := map[string]anchor{}
	for _, it := range b.items {
		if it.saved != nil {
			out[it.key] = *it.saved
		}
	}
	return out
}

// relayout places the panels again without refreshing their contents.
func (b *board) relayout() {
	if b.size.IsZero() {
		return
	}
	b.obj.Layout.Layout(b.obj.Objects, b.size)
}

// sizeOf is the size a panel gets at a given top edge.
func (b *board) sizeOf(it *boardItem, y float32) fyne.Size {
	min := it.content.MinSize()
	w := it.width(b.size.Width, min.Width)
	if w < min.Width {
		w = min.Width
	}
	if w > b.size.Width {
		w = b.size.Width
	}
	h := min.Height
	switch {
	case it.fixedH > 0:
		h = max(min.Height, it.fixedH)
	case it.fill:
		h = max(min.Height, it.fillMin, b.size.Height-y)
	}
	if h > b.size.Height {
		h = b.size.Height
	}
	return fyne.NewSize(w, h)
}

// clamp keeps a panel fully on the board.
func (b *board) clamp(it *boardItem, pos fyne.Position) (fyne.Position, fyne.Size) {
	if it.stretching() {
		fm := min(max(it.content.MinSize().Height, it.fillMin), b.size.Height)
		pos.Y = min(pos.Y, b.size.Height-fm)
	}
	pos.Y = max(pos.Y, 0)
	sz := b.sizeOf(it, pos.Y)
	pos.X = max(min(pos.X, b.size.Width-sz.Width), 0)
	pos.Y = max(min(pos.Y, b.size.Height-sz.Height), 0)
	return pos, sz
}

// anchorFor stores a position relative to the closest edges.
func (b *board) anchorFor(it *boardItem) anchor {
	p, s := it.obj.Position(), it.obj.Size()
	a := anchor{X: p.X, Y: p.Y, H: it.fixedH}
	if p.X+s.Width/2 > b.size.Width/2 {
		a.Right, a.X = true, b.size.Width-p.X-s.Width
	}
	if !it.stretching() && p.Y+s.Height/2 > b.size.Height/2 {
		a.Bottom, a.Y = true, b.size.Height-p.Y-s.Height
	}
	return a
}

// stretching reports whether the panel's bottom follows the board's.
func (it *boardItem) stretching() bool { return it.fill && it.fixedH == 0 }

// fix stops a stretching panel from following the board's bottom edge, so
// it keeps its height when moved.
func (it *boardItem) fix() {
	if it.stretching() {
		it.fixedH = it.obj.Size().Height
	}
}

// setHot shows the grip of the panel under the pointer (nil: none).
//
// A panel's surface hears MouseOut whenever the pointer moves onto a button
// or entry inside it, so leaving is detected the other way round: by the
// pointer reaching empty space (the catcher) or another panel.
func (b *board) setHot(it *boardItem) {
	if b.hot == it {
		return
	}
	if b.hot != nil {
		b.hot.grip.setHot(false)
	}
	b.hot = it
	if it != nil {
		it.grip.setHot(true)
	}
}

func (b *board) raise(it *boardItem) {
	objs := b.obj.Objects
	for i, o := range objs {
		if o == it.obj && i != len(objs)-1 {
			copy(objs[i:], objs[i+1:])
			objs[len(objs)-1] = o
			b.obj.Refresh()
			return
		}
	}
}

type boardLayout struct{ b *board }

func (l *boardLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	b := l.b
	b.size = size
	for _, it := range b.items {
		if !it.obj.Visible() {
			continue
		}
		var pos fyne.Position
		if a := it.saved; a != nil {
			pos = fyne.NewPos(a.X, a.Y)
			sz := b.sizeOf(it, pos.Y)
			if a.Right {
				pos.X = size.Width - sz.Width - a.X
			}
			if a.Bottom {
				pos.Y = size.Height - sz.Height - a.Y
			}
		} else {
			min := it.content.MinSize()
			pos = b.place(b, it, it.width(size.Width, min.Width), min.Height)
		}
		pos, sz := b.clamp(it, pos)
		it.obj.Move(pos)
		it.obj.Resize(sz)
	}
}

func (l *boardLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for _, it := range l.b.items {
		if it.obj.Visible() {
			s = s.Max(it.content.MinSize())
		}
	}
	return s
}

// ---------------------------------------------------------------- dragging

// dragSurface sits under a panel's content and moves the panel when its
// background is dragged. Buttons, entries and lists on top keep working.
type dragSurface struct {
	widget.BaseWidget
	b        *board
	it       *boardItem
	dragging bool
}

func (s *dragSurface) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (s *dragSurface) Dragged(e *fyne.DragEvent) {
	b, it := s.b, s.it
	if !s.dragging {
		s.dragging, b.dragging = true, true
		it.fix()
		b.raise(it)
		b.setHot(it)
	}
	pos, sz := b.clamp(it, it.obj.Position().Add(e.Dragged))
	it.obj.Move(pos)
	if sz != it.obj.Size() {
		it.obj.Resize(sz)
	}
}

func (s *dragSurface) DragEnd() {
	s.dragging, s.b.dragging = false, false
	// Pin every visible panel where it is now, so moving one never makes
	// another jump to a new default spot.
	for _, it := range s.b.items {
		if it == s.it || (it.saved == nil && it.obj.Visible()) {
			it.fix()
			a := s.b.anchorFor(it)
			it.saved = &a
		}
	}
	if s.b.onMoved != nil {
		s.b.onMoved(s.b.positions())
	}
}

func (s *dragSurface) MouseIn(*desktop.MouseEvent) { s.hover() }
func (s *dragSurface) MouseMoved(*desktop.MouseEvent) {
	s.hover()
}
func (s *dragSurface) MouseOut() {}

func (s *dragSurface) hover() {
	if !s.b.dragging {
		s.b.setHot(s.it)
	}
}

// hoverCatcher covers the empty space around the panels.
type hoverCatcher struct {
	widget.BaseWidget
	b *board
}

func (c *hoverCatcher) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (c *hoverCatcher) MouseIn(*desktop.MouseEvent) { c.clear() }
func (c *hoverCatcher) MouseMoved(*desktop.MouseEvent) {
	c.clear()
}
func (c *hoverCatcher) MouseOut() {}

func (c *hoverCatcher) clear() { c.b.clearHot() }

// clearHot hides the grip when the pointer has left the panels.
func (b *board) clearHot() {
	if !b.dragging {
		b.setHot(nil)
	}
}

// gripDots is the drag handle centred on a panel's top edge: two rows of
// five dots, shown only while the pointer is over the panel.
type gripDots struct {
	widget.BaseWidget
	hot  bool
	dots []*canvas.Circle
}

const (
	gripDot  = 3
	gripGap  = 3
	gripCols = 5
	gripW    = gripCols*gripDot + (gripCols-1)*gripGap
	gripH    = 2*gripDot + gripGap
	gripTop  = 5

	// boardPadTop is the top padding of a board panel: the grip plus a gap.
	boardPadTop = gripTop + gripH + 6
)

func newGripDots() *gripDots {
	g := &gripDots{}
	for i := 0; i < 2*gripCols; i++ {
		d := canvas.NewCircle(color.Transparent)
		d.Hide()
		g.dots = append(g.dots, d)
	}
	g.ExtendBaseWidget(g)
	return g
}

func (g *gripDots) setHot(on bool) {
	if g.hot != on {
		g.hot = on
		g.Refresh()
	}
}

func (g *gripDots) CreateRenderer() fyne.WidgetRenderer {
	objs := make([]fyne.CanvasObject, len(g.dots))
	for i, d := range g.dots {
		objs[i] = d
	}
	r := &gripRenderer{g: g, objs: objs}
	r.Refresh()
	return r
}

type gripRenderer struct {
	g    *gripDots
	objs []fyne.CanvasObject
}

func (r *gripRenderer) Layout(fyne.Size) {
	for i, d := range r.g.dots {
		d.Move(fyne.NewPos(float32(i%gripCols)*(gripDot+gripGap), float32(i/gripCols)*(gripDot+gripGap)))
		d.Resize(fyne.NewSize(gripDot, gripDot))
	}
}

func (r *gripRenderer) MinSize() fyne.Size { return fyne.NewSize(gripW, gripH) }

func (r *gripRenderer) Refresh() {
	c := pick(variant(), color.NRGBA{R: 0x3a, G: 0x2c, B: 0x52, A: 0xc0}, color.NRGBA{R: 0xf4, G: 0xf0, B: 0xfa, A: 0xc8})
	for _, d := range r.g.dots {
		d.FillColor = c
		if r.g.hot {
			d.Show()
		} else {
			d.Hide()
		}
		d.Refresh()
	}
}

func (r *gripRenderer) Objects() []fyne.CanvasObject { return r.objs }
func (r *gripRenderer) Destroy()                     {}

// gripLayout centres the grip on the top edge of the panel.
type gripLayout struct{}

func (gripLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Resize(fyne.NewSize(gripW, gripH))
		o.Move(fyne.NewPos((size.Width-gripW)/2, gripTop))
	}
}

func (gripLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }
