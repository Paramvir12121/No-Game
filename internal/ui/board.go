package ui

import (
	"image/color"
	"math"
	"sort"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// board is the dashboard's free-form surface. Panels can be dragged by
// their background (or the grip dots on top), resized from any corner,
// and moved with the arrow keys once clicked. Panels never overlap:
// a dragged panel slides along the others or jumps to the nearest free
// space, and a resize stops at its neighbours.
//
// Positions are kept relative to the nearest window edges, so a panel
// dropped in the bottom-right corner stays there when the window is
// resized. Panels that touch share their edges, so they move together. Each layout places panels in priority order (the most recently
// moved first); a panel whose spot is taken, say after the window shrank,
// moves to the nearest free spot and returns when there is room again.

// boardGap is the smallest distance between two panels.
const boardGap = 8

// snapDist is how close (px) an edge must come to another edge to snap.
const snapDist = 10

// anchor is a saved panel position: offsets from the left or right edge and
// from the top or bottom edge, plus the size if the panel was resized.
type anchor struct {
	Right  bool    `json:"right"`
	Bottom bool    `json:"bottom"`
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	W      float32 `json:"w,omitempty"`
	H      float32 `json:"h,omitempty"`
	Seq    int     `json:"seq,omitempty"` // priority: higher keeps its place
}

type rect struct{ x, y, w, h float32 }

func (r rect) pos() fyne.Position { return fyne.NewPos(r.x, r.y) }
func (r rect) size() fyne.Size    { return fyne.NewSize(r.w, r.h) }

// overlaps reports whether two panels are closer than boardGap.
func (r rect) overlaps(o rect) bool {
	const eps = 0.5
	return r.x < o.x+o.w+boardGap-eps && o.x < r.x+r.w+boardGap-eps &&
		r.y < o.y+o.h+boardGap-eps && o.y < r.y+r.h+boardGap-eps
}

func collides(r rect, others []rect) (rect, bool) {
	for _, o := range others {
		if r.overlaps(o) {
			return o, true
		}
	}
	return rect{}, false
}

type boardItem struct {
	key     string
	obj     *fyne.Container // surface, content, focus ring, grip, resize handles
	content fyne.CanvasObject
	surface *dragSurface
	grip    *gripDots
	handles []*resizeHandle // one per corner; none when the panel can't be resized
	ring    *canvas.Rectangle
	width   func(boardW, minW float32) float32

	fill             bool    // until it is moved, the height reaches the bottom of the board
	fillMin          float32 // smallest height of a fill item
	resizeW, resizeH bool
	fixedW, fixedH   float32 // size after a move or resize (0 = automatic)
	seq              int
	saved            *anchor
	lastMin          fyne.Size // content size at the last refit
}

type board struct {
	obj     *fyne.Container
	catcher *hoverCatcher // put behind the board: hovering empty space hides the grips
	items   []*boardItem
	hot     *boardItem // the panel under the pointer
	active  *boardItem // the panel being dragged or resized
	locked  bool
	size    fyne.Size
	place   func(b *board, it *boardItem, w, h float32) fyne.Position // default spot
	minSize func() fyne.Size                                          // room the default arrangement needs
	onMoved func(map[string]anchor)
	onKey   func(*fyne.KeyEvent) // keys a selected panel doesn't use
	// laying: the panels are being placed; again: a refit was asked
	// meanwhile, so they are placed once more.
	laying, again bool

	// defaults is set while laying out the default arrangement because the
	// saved one doesn't fit the window; fallback while it is shown.
	defaults, fallback bool
}

func newBoard() *board {
	b := &board{}
	b.obj = container.New(&boardLayout{b: b})
	b.catcher = &hoverCatcher{b: b}
	b.catcher.ExtendBaseWidget(b.catcher)
	return b
}

// add puts a panel on the board. Earlier panels win when space is short
// and nothing was moved yet.
func (b *board) add(key string, content fyne.CanvasObject, width func(boardW, minW float32) float32) *boardItem {
	it := &boardItem{key: key, content: content, width: width, grip: newGripDots()}
	it.surface = &dragSurface{b: b, it: it}
	it.surface.ExtendBaseWidget(it.surface)
	it.ring = canvas.NewRectangle(color.Transparent)
	it.ring.StrokeWidth = 2
	it.ring.CornerRadius = glassRadius
	it.ring.Hide()
	it.obj = container.NewStack(it.surface, content, it.ring, container.New(&gripLayout{}, it.grip))
	b.items = append(b.items, it)
	b.obj.Add(it.obj)
	return it
}

// resizable adds a resize handle in each corner.
func (it *boardItem) resizable(b *board, w, h bool) {
	it.resizeW, it.resizeH = w, h
	for _, c := range corners {
		h := newResizeHandle(b, it, c)
		it.handles = append(it.handles, h)
		it.obj.Add(container.New(handleLayout{c: c}, h))
	}
}

func (b *board) item(key string) *boardItem {
	for _, it := range b.items {
		if it.key == key {
			return it
		}
	}
	return nil
}

// restore applies saved positions (unknown keys are ignored); nil resets.
func (b *board) restore(saved map[string]anchor) {
	for _, it := range b.items {
		it.fixedW, it.fixedH, it.seq, it.saved = 0, 0, 0, nil
		if a, ok := saved[it.key]; ok {
			a := a
			it.saved, it.seq = &a, a.Seq
			if it.resizeW {
				it.fixedW = a.W
			}
			if it.resizeH || it.fill {
				it.fixedH = a.H
			}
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

// refit lays the board out again if any visible panel's minimum size
// changed since the last call (text grew, a view switched).
func (b *board) refit() {
	if b.laying { // asked by a panel the layout is placing: once it is done
		b.again = true
		return
	}
	changed := false
	for _, it := range b.items {
		if !it.obj.Visible() {
			continue
		}
		if m := it.content.MinSize(); m != it.lastMin {
			it.lastMin, changed = m, true
		}
	}
	if changed {
		b.relayout()
	}
}

// relayout places the panels again without refreshing their contents.
func (b *board) relayout() {
	if b.size.IsZero() {
		return
	}
	b.obj.Layout.Layout(b.obj.Objects, b.size)
}

// priority lists the panels, the one that keeps its place first.
func (b *board) priority() []*boardItem {
	order := append([]*boardItem(nil), b.items...)
	sort.SliceStable(order, func(i, j int) bool { return order[i].seq > order[j].seq })
	return order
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

func (it *boardItem) rect() rect {
	p, s := it.obj.Position(), it.obj.Size()
	return rect{p.X, p.Y, s.Width, s.Height}
}

// sizeOf is the size a panel gets with its top edge at y.
func (b *board) sizeOf(it *boardItem, y float32) fyne.Size {
	m := it.content.MinSize()
	w := it.fixedW
	if w == 0 {
		w = it.width(b.size.Width, m.Width)
	}
	w = min(max(w, m.Width), b.size.Width)
	h := m.Height
	switch {
	case it.fixedH > 0:
		h = max(m.Height, it.fixedH)
	case it.fill:
		h = max(m.Height, it.fillMin, b.size.Height-y)
	}
	return fyne.NewSize(w, min(h, b.size.Height))
}

// at is the panel's rectangle with its top-left corner at x, y, kept on
// the board.
func (b *board) at(it *boardItem, x, y float32) rect {
	if it.stretching() {
		fm := min(max(it.content.MinSize().Height, it.fillMin), b.size.Height)
		y = min(y, b.size.Height-fm)
	}
	y = max(y, 0)
	s := b.sizeOf(it, y)
	x = max(min(x, b.size.Width-s.Width), 0)
	y = max(min(y, b.size.Height-s.Height), 0)
	s = b.sizeOf(it, y)
	return rect{x, y, s.Width, s.Height}
}

// wanted is where the panel would like to be: its saved spot or default.
func (b *board) wanted(it *boardItem) rect {
	W, H := b.size.Width, b.size.Height
	if a := it.saved; a != nil {
		y := a.Y
		if a.Bottom {
			y = H - b.sizeOf(it, a.Y).Height - a.Y
		}
		x := a.X
		if a.Right {
			x = W - b.sizeOf(it, y).Width - a.X
		}
		return b.at(it, x, y)
	}
	s := b.sizeOf(it, 0)
	p := b.place(b, it, s.Width, it.content.MinSize().Height)
	return b.at(it, p.X, p.Y)
}

// free returns the spot closest to want that doesn't touch any of the
// others. Candidates are want itself, the board edges and the positions
// just beside each other panel. If nothing fits (a tiny window) the panel
// stays at want.
func (b *board) free(it *boardItem, want rect, others []rect) rect {
	if _, hit := collides(want, others); !hit {
		return want
	}
	xs := []float32{want.x, 0, b.size.Width - want.w}
	ys := []float32{want.y, 0, b.size.Height - want.h}
	for _, o := range others {
		xs = append(xs, o.x-boardGap-want.w, o.x+o.w+boardGap, o.x)
		ys = append(ys, o.y-boardGap-want.h, o.y+o.h+boardGap, o.y)
	}
	best, bestD := want, float32(math.MaxFloat32)
	for _, x := range xs {
		for _, y := range ys {
			r := b.at(it, x, y)
			if _, hit := collides(r, others); hit {
				continue
			}
			dx, dy := r.x-want.x, r.y-want.y
			if d := dx*dx + dy*dy; d < bestD {
				best, bestD = r, d
			}
		}
	}
	return best
}

// freeSpot is the spot closest to want (same size) that is on the board
// and clear of others, for things that aren't panels (the Undo bar).
func (b *board) freeSpot(want rect, others []rect) (rect, bool) {
	xs := []float32{want.x, 0, b.size.Width - want.w}
	ys := []float32{want.y, 0, b.size.Height - want.h}
	for _, o := range others {
		xs = append(xs, o.x-boardGap-want.w, o.x+o.w+boardGap, o.x, o.x+o.w-want.w)
		ys = append(ys, o.y-boardGap-want.h, o.y+o.h+boardGap, o.y, o.y+o.h-want.h)
	}
	best, bestD, found := want, float32(math.MaxFloat32), false
	for _, x := range xs {
		for _, y := range ys {
			r := rect{x, y, want.w, want.h}
			if x < 0 || y < 0 || x+r.w > b.size.Width || y+r.h > b.size.Height {
				continue
			}
			if _, hit := collides(r, others); hit {
				continue
			}
			dx, dy := x-want.x, y-want.y
			if d := dx*dx + dy*dy; d < bestD {
				best, bestD, found = r, d, true
			}
		}
	}
	return best, found
}

// snap lines a free spot up with the board edges and the other panels'
// edges when it is within snapDist of them.
func (b *board) snap(it *boardItem, r rect, others []rect) rect {
	xs := []float32{0, b.size.Width - r.w}
	ys := []float32{0, b.size.Height - r.h}
	for _, o := range others {
		xs = append(xs, o.x, o.x+o.w-r.w, o.x-boardGap-r.w, o.x+o.w+boardGap)
		ys = append(ys, o.y, o.y+o.h-r.h, o.y-boardGap-r.h, o.y+o.h+boardGap)
	}
	closest := func(v float32, cands []float32) float32 {
		best, bd := v, float32(snapDist)
		for _, c := range cands {
			if d := float32(math.Abs(float64(c - v))); d < bd {
				best, bd = c, d
			}
		}
		return best
	}
	sx, sy := closest(r.x, xs), closest(r.y, ys)
	for _, c := range []rect{b.at(it, sx, sy), b.at(it, sx, r.y), b.at(it, r.x, sy)} {
		if _, hit := collides(c, others); !hit {
			return c
		}
	}
	return r
}

// others are the rectangles of the visible panels other than it.
func (b *board) others(it *boardItem) []rect {
	var out []rect
	for _, o := range b.items {
		if o != it && o.obj.Visible() {
			out = append(out, o.rect())
		}
	}
	return out
}

func (b *board) put(it *boardItem, r rect) {
	if it.obj.Position() != r.pos() {
		it.obj.Move(r.pos())
	}
	if it.obj.Size() != r.size() {
		it.obj.Resize(r.size())
	}
}

// commit saves every visible panel where it is now, with it on top of the
// priority list, so moving one panel never makes another jump. While the
// default arrangement stands in for the saved one (the window is too small
// for it), only it is saved: the others' default spots would replace the
// saved arrangement for good.
func (b *board) commit(it *boardItem) {
	order := b.priority()
	if it != nil {
		for i, o := range order {
			if o == it {
				order = append(append([]*boardItem{it}, order[:i]...), order[i+1:]...)
				break
			}
		}
	}
	for i, o := range order {
		o.seq = len(order) - i
		if o.saved != nil {
			o.saved.Seq = o.seq
		}
		if o.obj.Visible() && (!b.fallback || o == it) {
			o.fix()
			a := b.anchorFor(o)
			o.saved = &a
		}
	}
	if b.onMoved != nil {
		b.onMoved(b.positions())
	}
}

// yield gives a panel the lowest priority, e.g. when the dock shows it
// again: it then takes the nearest free spot instead of pushing others.
func (b *board) yield(it *boardItem) {
	lowest := 0
	for _, o := range b.items {
		if o != it {
			lowest = min(lowest, o.seq)
		}
	}
	it.seq = lowest - 1
	if it.saved != nil {
		it.saved.Seq = it.seq
		if b.onMoved != nil {
			b.onMoved(b.positions())
		}
	}
}

// anchorFor stores a position relative to the edges closest to the
// panel's group, so panels that touch stay together when the window
// grows or shrinks (going full screen and back).
func (b *board) anchorFor(it *boardItem) anchor {
	r, g := it.rect(), b.group(it)
	a := anchor{X: r.x, Y: r.y, Seq: it.seq}
	if it.resizeW {
		a.W = it.fixedW
	}
	if it.resizeH || it.fill {
		a.H = it.fixedH
	}
	if g.x+g.w/2 > b.size.Width/2 {
		a.Right, a.X = true, b.size.Width-r.x-r.w
	}
	if !it.stretching() && g.y+g.h/2 > b.size.Height/2 {
		a.Bottom, a.Y = true, b.size.Height-r.y-r.h
	}
	return a
}

// joinDist is how close two panels must be to belong to the same group:
// panels snapped or pushed against each other are boardGap apart.
const joinDist = boardGap + 4

// touches reports whether two panels are within joinDist of each other.
func (r rect) touches(o rect) bool {
	return r.x < o.x+o.w+joinDist && o.x < r.x+r.w+joinDist &&
		r.y < o.y+o.h+joinDist && o.y < r.y+r.h+joinDist
}

func (r rect) union(o rect) rect {
	x, y := min(r.x, o.x), min(r.y, o.y)
	return rect{x, y, max(r.x+r.w, o.x+o.w) - x, max(r.y+r.h, o.y+o.h) - y}
}

// group is the box around the panel and the visible panels joined to it:
// those touching it, those touching them, and so on.
func (b *board) group(it *boardItem) rect {
	box := it.rect()
	in := map[*boardItem]bool{it: true}
	for queue := []*boardItem{it}; len(queue) > 0; queue = queue[1:] {
		r := queue[0].rect()
		for _, o := range b.items {
			if !in[o] && o.obj.Visible() && r.touches(o.rect()) {
				in[o] = true
				queue = append(queue, o)
				box = box.union(o.rect())
			}
		}
	}
	return box
}

// setLocked turns dragging, resizing and the grips off or on.
func (b *board) setLocked(on bool) {
	b.locked = on
	b.setHot(nil)
}

// setHot shows the grip of the panel under the pointer (nil: none).
//
// A panel's surface hears MouseOut whenever the pointer moves onto a button
// or entry inside it, so leaving is detected the other way round: by the
// pointer reaching empty space (the catcher) or another panel.
func (b *board) setHot(it *boardItem) {
	if b.locked {
		it = nil
	}
	if b.hot == it {
		return
	}
	if b.hot != nil {
		b.hot.showHandles(false)
	}
	b.hot = it
	if it != nil {
		it.showHandles(true)
	}
}

func (it *boardItem) showHandles(on bool) {
	it.grip.setHot(on)
	for _, h := range it.handles {
		h.setHot(on)
	}
}

// clearHot hides the grip when the pointer has left the panels.
func (b *board) clearHot() {
	if b.active == nil {
		b.setHot(nil)
	}
}

type boardLayout struct{ b *board }

// Layout places the saved arrangement. If the window is too small for it
// to fit without overlaps, the default arrangement (which the board's
// minimum size guarantees room for) is shown instead, without forgetting
// the saved one.
func (l *boardLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	b := l.b
	b.laying = true
	l.place(size)
	// A panel placed may have found it needs another height (one whose
	// height follows its width): place them all again, once.
	if b.again {
		b.again = false
		for _, it := range b.items {
			it.lastMin = it.content.MinSize()
		}
		l.place(size)
	}
	b.again, b.laying = false, false
}

func (l *boardLayout) place(size fyne.Size) {
	b := l.b
	b.size = size
	rects, ok := b.pass(false)
	useDefaults := !ok
	if b.active != nil { // no switching between the two under a drag
		useDefaults = b.fallback
	}
	b.fallback = false
	if useDefaults {
		if def, ok := b.pass(true); ok {
			rects, b.fallback = def, true
		}
	}
	for it, r := range rects {
		b.put(it, r)
	}
}

// pass computes every visible panel's rectangle: the saved arrangement, or
// with defaults the default one at default sizes. ok is false if some
// panel found no free spot.
func (b *board) pass(defaults bool) (map[*boardItem]rect, bool) {
	out := map[*boardItem]rect{}
	var placed []rect
	ok := true
	if a := b.active; a != nil && a.obj.Visible() { // being dragged: stays put
		r := b.at(a, a.obj.Position().X, a.obj.Position().Y)
		out[a] = r
		placed = append(placed, r)
	}
	order := b.priority()
	if defaults {
		b.defaults = true
		order = b.items
		defer func() { b.defaults = false }()
	}
	for _, it := range order {
		if !it.obj.Visible() || it == b.active {
			continue
		}
		var want rect
		if defaults {
			fw, fh, saved := it.fixedW, it.fixedH, it.saved
			it.fixedW, it.fixedH, it.saved = 0, 0, nil
			want = b.wanted(it)
			it.fixedW, it.fixedH, it.saved = fw, fh, saved
		} else {
			want = b.wanted(it)
		}
		r := b.free(it, want, placed)
		if _, hit := collides(r, placed); hit {
			ok = false
		}
		out[it] = r
		placed = append(placed, r)
	}
	return out, ok
}

func (l *boardLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	if l.b.minSize != nil {
		return l.b.minSize()
	}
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
// Clicking the background selects the panel for the arrow keys.
type dragSurface struct {
	widget.BaseWidget
	b       *board
	it      *boardItem
	want    fyne.Position // where the pointer would put the panel
	focused bool
}

func (s *dragSurface) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

func (s *dragSurface) Dragged(e *fyne.DragEvent) {
	b, it := s.b, s.it
	if b.locked {
		return
	}
	if b.active != it {
		holdStart()
		b.active = it
		it.fix()
		s.want = it.obj.Position()
		b.setHot(it)
	}
	s.want = s.want.Add(e.Dragged)
	others := b.others(it)
	r := b.free(it, b.at(it, s.want.X, s.want.Y), others)
	b.put(it, b.snap(it, r, others))
}

func (s *dragSurface) DragEnd() {
	holdEnd()
	if s.b.active != s.it {
		return
	}
	s.b.active = nil
	s.b.commit(s.it)
}

func (s *dragSurface) Tapped(*fyne.PointEvent) {
	if c := fyne.CurrentApp().Driver().CanvasForObject(s); c != nil && !s.b.locked {
		c.Focus(s)
	}
}

func (s *dragSurface) FocusGained() {
	s.focused = true
	s.it.ring.StrokeColor = accent()
	s.it.ring.Show()
	s.it.ring.Refresh()
	s.b.setHot(s.it)
}

func (s *dragSurface) FocusLost() {
	s.focused = false
	s.it.ring.Hide()
}

func (s *dragSurface) TypedRune(rune) {}

// TypedKey moves the selected panel 10px per arrow key press.
func (s *dragSurface) TypedKey(e *fyne.KeyEvent) {
	var dx, dy float32
	switch e.Name {
	case fyne.KeyLeft:
		dx = -10
	case fyne.KeyRight:
		dx = 10
	case fyne.KeyUp:
		dy = -10
	case fyne.KeyDown:
		dy = 10
	case fyne.KeyEscape: // deselect, and leave full screen too
		if c := fyne.CurrentApp().Driver().CanvasForObject(s); c != nil {
			c.Unfocus()
		}
		if s.b.onKey != nil {
			s.b.onKey(e)
		}
		return
	default:
		if s.b.onKey != nil { // window keys such as F11 still work
			s.b.onKey(e)
		}
		return
	}
	b, it := s.b, s.it
	if b.locked {
		return
	}
	it.fix()
	p := it.obj.Position()
	b.put(it, b.free(it, b.at(it, p.X+dx, p.Y+dy), b.others(it)))
	b.commit(it)
}

// Cursor keeps the closed hand while a panel or task is being dragged.
func (s *dragSurface) Cursor() desktop.Cursor {
	if heldCursor != nil {
		return heldCursor
	}
	return desktop.DefaultCursor
}

func (s *dragSurface) MouseIn(*desktop.MouseEvent) { s.hover() }
func (s *dragSurface) MouseMoved(*desktop.MouseEvent) {
	s.hover()
}
func (s *dragSurface) MouseOut() {}

func (s *dragSurface) hover() {
	if s.b.active == nil {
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

func (c *hoverCatcher) Cursor() desktop.Cursor {
	if heldCursor != nil {
		return heldCursor
	}
	return desktop.DefaultCursor
}

func (c *hoverCatcher) MouseIn(*desktop.MouseEvent) { c.b.clearHot() }
func (c *hoverCatcher) MouseMoved(*desktop.MouseEvent) {
	c.b.clearHot()
}
func (c *hoverCatcher) MouseOut() {}

// ---------------------------------------------------------------- resizing

// corner is where a resize handle sits; dragging it moves the edges that
// meet there while the opposite corner stays put.
type corner struct{ left, top bool }

var corners = []corner{{left: true, top: true}, {top: true}, {left: true}, {}}

// resizeHandle is one corner a panel is resized from. It stops at the
// panel's minimum size, the board edge and the neighbouring panels, and
// snaps to their edges.
type resizeHandle struct {
	widget.BaseWidget
	b      *board
	it     *boardItem
	c      corner
	hot    bool
	dots   []*canvas.Circle
	start  rect       // the panel when the drag began
	moved  fyne.Delta // how far the pointer has gone since
	follow []follower // neighbours whose facing edge moves with this one
}

const handleSize = 16

func newResizeHandle(b *board, it *boardItem, c corner) *resizeHandle {
	h := &resizeHandle{b: b, it: it, c: c}
	for i := 0; i < 3; i++ {
		d := canvas.NewCircle(color.Transparent)
		d.Hide()
		h.dots = append(h.dots, d)
	}
	h.ExtendBaseWidget(h)
	return h
}

func (h *resizeHandle) setHot(on bool) {
	if h.hot != on {
		h.hot = on
		h.Refresh()
	}
}

func (h *resizeHandle) Cursor() desktop.Cursor {
	switch {
	case h.it.resizeW && h.it.resizeH && h.c.left == h.c.top:
		return desktop.NWSEResizeCursor
	case h.it.resizeW && h.it.resizeH:
		return desktop.NESWResizeCursor
	case h.it.resizeW:
		return desktop.HResizeCursor
	}
	return desktop.VResizeCursor
}

func (h *resizeHandle) MouseIn(*desktop.MouseEvent) {
	if h.b.active == nil {
		h.b.setHot(h.it)
	}
}
func (h *resizeHandle) MouseMoved(*desktop.MouseEvent) {}
func (h *resizeHandle) MouseOut()                      {}

func (h *resizeHandle) Dragged(e *fyne.DragEvent) {
	b, it := h.b, h.it
	if b.locked {
		return
	}
	if b.active != it {
		b.active = it
		it.fix()
		h.start, h.moved = it.rect(), fyne.Delta{}
		h.follow = b.followers(it, h.c, h.start)
		b.setHot(it)
	}
	h.moved = fyne.NewDelta(h.moved.DX+e.Dragged.DX, h.moved.DY+e.Dragged.DY)
	r := b.resizeFrom(it, h.c, h.start, h.moved, h.follow...)
	if it.resizeW {
		it.fixedW = r.w
	}
	if it.resizeH {
		it.fixedH = r.h
	}
	b.put(it, b.at(it, r.x, r.y))
	for _, f := range h.follow {
		b.moveFollower(it, f, r)
	}
}

func (h *resizeHandle) DragEnd() {
	if h.b.active != h.it {
		return
	}
	h.b.active = nil
	h.b.commit(h.it)
}

// resizeFrom is the rectangle closest to start with corner c moved by d
// that fits: at least the minimum size, inside the board and clear of the
// other panels. Only the edges meeting at c move.
func (b *board) resizeFrom(it *boardItem, c corner, start rect, d fyne.Delta, follow ...follower) rect {
	m := it.content.MinSize()
	W, H := b.size.Width, b.size.Height
	l, t, r, bt := start.x, start.y, start.x+start.w, start.y+start.h
	var others []rect
	for _, o := range b.items {
		if o != it && o.obj.Visible() && !following(follow, o) {
			others = append(others, o.rect())
		}
	}
	// snap returns the candidate within snapDist of v, if any.
	snap := func(v float32, cands ...float32) float32 {
		for _, c := range cands {
			if math.Abs(float64(c-v)) < snapDist {
				return c
			}
		}
		return v
	}
	var ls, rs, ts, bs []float32
	ls, rs, ts, bs = append(ls, 0), append(rs, W), append(ts, 0), append(bs, H)
	for _, o := range others {
		ls = append(ls, o.x+o.w+boardGap, o.x)
		rs = append(rs, o.x-boardGap, o.x+o.w)
		ts = append(ts, o.y+o.h+boardGap, o.y)
		bs = append(bs, o.y-boardGap, o.y+o.h)
	}
	if it.resizeW {
		if c.left {
			l = min(max(snap(l+d.DX, ls...), 0), r-m.Width)
		} else {
			r = max(min(snap(r+d.DX, rs...), W), l+m.Width)
		}
	}
	if it.resizeH {
		if c.top {
			t = min(max(snap(t+d.DY, ts...), 0), bt-m.Height)
		} else {
			bt = max(min(snap(bt+d.DY, bs...), H), t+m.Height)
		}
	}
	// Neighbours that follow give way down to their own minimum size.
	for _, f := range follow {
		fm := f.it.minSize()
		switch f.edge {
		case edgeTop:
			bt = max(min(bt, f.start.y+f.start.h-fm.Height-boardGap), t+m.Height)
		case edgeBottom:
			t = min(max(t, f.start.y+fm.Height+boardGap), bt-m.Height)
		case edgeLeft:
			r = max(min(r, f.start.x+f.start.w-fm.Width-boardGap), l+m.Width)
		case edgeRight:
			l = min(max(l, f.start.x+fm.Width+boardGap), r-m.Width)
		}
	}
	// Stop at neighbours. The panel was clear at the start, so anything it
	// now touches lies beyond one of the edges being moved.
	const eps = 1
	for range len(others) + 1 {
		o, hit := collides(rect{l, t, r - l, bt - t}, others)
		if !hit {
			break
		}
		switch {
		case it.resizeW && !c.left && o.x >= start.x+start.w+boardGap-eps:
			r = o.x - boardGap
		case it.resizeW && c.left && o.x+o.w+boardGap <= start.x+eps:
			l = o.x + o.w + boardGap
		case it.resizeH && !c.top && o.y >= start.y+start.h+boardGap-eps:
			bt = o.y - boardGap
		case it.resizeH && c.top && o.y+o.h+boardGap <= start.y+eps:
			t = o.y + o.h + boardGap
		default:
			return start
		}
	}
	out := rect{l, t, r - l, bt - t}
	if _, hit := collides(out, others); hit || out.w < m.Width || out.h < m.Height {
		return start
	}
	return out
}

func (h *resizeHandle) CreateRenderer() fyne.WidgetRenderer {
	objs := make([]fyne.CanvasObject, len(h.dots))
	for i, d := range h.dots {
		objs[i] = d
	}
	r := &handleRenderer{h: h, objs: objs}
	r.Refresh()
	return r
}

type handleRenderer struct {
	h    *resizeHandle
	objs []fyne.CanvasObject
}

// Layout draws three dots forming a small triangle that points into the
// corner.
func (r *handleRenderer) Layout(fyne.Size) {
	for i, p := range [][2]float32{{10, 4}, {10, 10}, {4, 10}} { // bottom-right
		x, y := p[0], p[1]
		if r.h.c.left {
			x = handleSize - gripDot - x
		}
		if r.h.c.top {
			y = handleSize - gripDot - y
		}
		r.h.dots[i].Move(fyne.NewPos(x, y))
		r.h.dots[i].Resize(fyne.NewSize(gripDot, gripDot))
	}
}

func (r *handleRenderer) MinSize() fyne.Size { return fyne.NewSize(handleSize, handleSize) }

func (r *handleRenderer) Refresh() {
	for _, d := range r.h.dots {
		d.FillColor = gripColor()
		if r.h.hot {
			d.Show()
		} else {
			d.Hide()
		}
		d.Refresh()
	}
}

func (r *handleRenderer) Objects() []fyne.CanvasObject { return r.objs }
func (r *handleRenderer) Destroy()                     {}

// handleLayout puts a resize handle in its corner of the panel.
type handleLayout struct{ c corner }

func (l handleLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	x, y := size.Width-handleSize-2, size.Height-handleSize-2
	if l.c.left {
		x = 2
	}
	if l.c.top {
		y = 2
	}
	for _, o := range objs {
		o.Resize(fyne.NewSize(handleSize, handleSize))
		o.Move(fyne.NewPos(x, y))
	}
}

func (handleLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

// ---------------------------------------------------------------- grip

// gripDots is the drag handle centred on a panel's top edge: two rows of
// five dots, shown only while the pointer is over the panel.
type gripDots struct {
	widget.BaseWidget
	hot  bool
	dots []*canvas.Circle
}

const (
	gripDot  = 2.5
	gripGap  = 3
	gripCols = 5
	gripW    = gripCols*gripDot + (gripCols-1)*gripGap
	gripH    = 2*gripDot + gripGap
	gripTop  = 7

	// boardPadTop is the top padding of a board panel: the grip plus a gap.
	boardPadTop = gripTop + gripH + 6
	// titledPadTop is a titled panel's (Tasks, Notes, Sounds): a smaller
	// gap, as its title row has room above the text.
	titledPadTop = gripTop + gripH + 3
)

func gripColor() color.Color {
	return tint(color.NRGBA{R: 0xf4, G: 0xf0, B: 0xfa, A: 0xc8})
}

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
	c := gripColor()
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

// ---------------------------------------------------------------- splitters

// follower is a panel touching the edge being resized: its facing edge
// moves along, like a splitter, so growing one panel takes room from its
// neighbour (down to the neighbour's minimum) and shrinking gives it back.
type follower struct {
	it    *boardItem
	start rect
	edge  int // the follower's edge that moves
}

const (
	edgeTop = iota
	edgeBottom
	edgeLeft
	edgeRight
)

// followers are the resizable panels whose facing edge sits one gap from
// the edge(s) of start moved from corner c.
func (b *board) followers(it *boardItem, c corner, start rect) []follower {
	const eps = 1.5
	near := func(a, b float32) bool { return a-b < eps && b-a < eps }
	var out []follower
	for _, o := range b.items {
		if o == it || !o.obj.Visible() {
			continue
		}
		r := o.rect()
		across := r.x < start.x+start.w && start.x < r.x+r.w // overlap left to right
		along := r.y < start.y+start.h && start.y < r.y+r.h  // overlap top to bottom
		canH, canW := o.resizeH || o.fill, o.resizeW
		switch {
		case it.resizeH && !c.top && canH && across && near(r.y, start.y+start.h+boardGap):
			out = append(out, follower{o, r, edgeTop})
		case it.resizeH && c.top && canH && across && near(r.y+r.h+boardGap, start.y):
			out = append(out, follower{o, r, edgeBottom})
		case it.resizeW && !c.left && canW && along && near(r.x, start.x+start.w+boardGap):
			out = append(out, follower{o, r, edgeLeft})
		case it.resizeW && c.left && canW && along && near(r.x+r.w+boardGap, start.x):
			out = append(out, follower{o, r, edgeRight})
		}
	}
	return out
}

func following(follow []follower, it *boardItem) bool {
	for _, f := range follow {
		if f.it == it {
			return true
		}
	}
	return false
}

// minSize is the smallest a panel may be.
func (it *boardItem) minSize() fyne.Size {
	m := it.content.MinSize()
	if it.fill {
		m.Height = max(m.Height, it.fillMin)
	}
	return m
}

// moveFollower moves f's facing edge to sit one gap from r, the resized
// panel. If the room it would grow into is taken, it stays put.
func (b *board) moveFollower(it *boardItem, f follower, r rect) {
	s := f.start
	var n rect
	switch f.edge {
	case edgeTop:
		y := r.y + r.h + boardGap
		n = rect{s.x, y, s.w, s.y + s.h - y}
	case edgeBottom:
		n = rect{s.x, s.y, s.w, r.y - boardGap - s.y}
	case edgeLeft:
		x := r.x + r.w + boardGap
		n = rect{x, s.y, s.x + s.w - x, s.h}
	case edgeRight:
		n = rect{s.x, s.y, r.x - boardGap - s.x, s.h}
	}
	var others []rect
	for _, o := range b.items {
		if o != it && o != f.it && o.obj.Visible() {
			others = append(others, o.rect())
		}
	}
	if _, hit := collides(n, others); hit {
		return
	}
	if f.edge == edgeTop || f.edge == edgeBottom {
		f.it.fixedH = n.h
	} else {
		f.it.fixedW = n.w
	}
	b.put(f.it, n)
}
