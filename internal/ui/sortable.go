package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// sortable is a scrolling list of rows that can be reordered by dragging,
// used by the dashboard checklist and the Tasks page. Press anywhere on a
// row's background (the pointer is an open hand), drag it (a closed hand;
// the row lifts) and the other rows make room as it passes them. The list
// scrolls when the pointer nears its top or bottom. Letting go calls
// onDrop with the new position.
//
// Rows are identified by a key (the task ID). Pages build row content and
// can keep unchanged rows between refreshes (see rowCache).
type sortable struct {
	rows    *rowsBody // the rows, stacked
	scroll  *container.Scroll
	keys    []int64 // keys in display order, as last set
	enabled func() bool
	onDrop  func(keys []int64, key int64, to int)
	drag    *sortDrag
	// limit, if set, is the first and last place the row key may be put,
	// for a list shown in groups whatever the saved order.
	limit func(key int64) (first, last int)
	// tap, if set, is called when a row's background is clicked (the
	// song list plays the song).
	tap func(key int64)
}

// sortDrag is the row being held.
type sortDrag struct {
	s       *sortSurface
	y       float32 // pointer position in the rows container
	pending func()  // a refresh that arrived during the drag
}

func newSortable(enabled func() bool, onDrop func(keys []int64, key int64, to int)) *sortable {
	l := &sortable{rows: newRowsBody(), enabled: enabled, onDrop: onDrop}
	room := &scrollRoom{}
	l.scroll = container.NewVScroll(container.New(room, l.rows))
	room.scroll = l.scroll
	return l
}

// scrollRoom lays the rows out with room on their right for the scroll
// bar, which Fyne draws over the content, while there is more to scroll
// to than shows; with nothing to scroll there is no bar, and no room is
// kept. Without it the bar covers the end of a row: a selected row's
// outline and its button.
type scrollRoom struct{ scroll *container.Scroll }

func (l *scrollRoom) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	w := size.Width
	if l.scroll != nil && objs[0].MinSize().Height > l.scroll.Size().Height {
		w -= scrollGap
	}
	objs[0].Move(fyne.NewPos(0, 0))
	objs[0].Resize(fyne.NewSize(max(w, 0), size.Height))
}

func (l *scrollRoom) MinSize(objs []fyne.CanvasObject) fyne.Size { return objs[0].MinSize() }

// deferRefresh holds back a refresh while a row is held, so the rows are
// not rebuilt under the pointer; it runs after the drop. It reports
// whether the refresh was deferred.
func (l *sortable) deferRefresh(refresh func()) bool {
	if l.drag == nil {
		return false
	}
	l.drag.pending = refresh
	return true
}

// set shows rows (built with row) for keys, in order. Extra objects
// without a key (an empty-list message) may follow.
func (l *sortable) set(keys []int64, objs []fyne.CanvasObject) {
	l.keys = keys
	l.rows.Objects = objs
	l.rows.Refresh()
}

// row wraps a row's content with its background and the surface that
// picks it up. held is called when the row is picked up and put down so
// the page can restyle it.
func (l *sortable) row(key int64, bg *canvas.Rectangle, held func(bool), content fyne.CanvasObject) fyne.CanvasObject {
	s := &sortSurface{l: l, key: key, held: held}
	s.ExtendBaseWidget(s)
	s.box = container.NewStack(bg, s, content)
	return s.box
}

// litRow is row for a row that also lights while the pointer is over it
// (see rowHover); its controls are made with hov too.
func (l *sortable) litRow(hov *rowHover, bg *canvas.Rectangle, held func(bool), content fyne.CanvasObject) fyne.CanvasObject {
	s := &litSurface{hov: hov}
	s.l, s.key, s.held = l, hov.key, held
	s.ExtendBaseWidget(s)
	s.box = container.NewStack(bg, s, content)
	return s.box
}

// hover makes the pointer tracking for row key; on lights it and puts it out.
func (l *sortable) hover(key int64, on func(bool)) *rowHover {
	return &rowHover{l: l, key: key, on: on}
}

// rowHover lights a row while the pointer is over it: over its background
// or over one of its controls, which take the pointer from the background
// (hoverButton, hoverCheck tell the row). While a row is held the others
// stay unlit as it passes over them.
type rowHover struct {
	l     *sortable
	key   int64
	n     int // the row's parts the pointer is over
	shown bool
	on    func(bool)
}

func (h *rowHover) in()  { h.n++; h.apply() }
func (h *rowHover) out() { h.n = max(h.n-1, 0); h.apply() }

func (h *rowHover) apply() {
	want := h.n > 0 && (h.l.drag == nil || h.l.drag.s.key == h.key)
	if want != h.shown {
		h.shown = want
		h.on(want)
	}
}

// litSurface is a sortSurface that lights its row while the pointer is
// over it. Moving over the row again after a drag lights it again.
type litSurface struct {
	sortSurface
	hov *rowHover
}

func (s *litSurface) MouseIn(*desktop.MouseEvent)    { s.hov.in() }
func (s *litSurface) MouseMoved(*desktop.MouseEvent) { s.hov.apply() }
func (s *litSurface) MouseOut()                      { s.hov.out() }

// hoverButton is a button on a lit row, which stays lit while the
// pointer is over the button.
type hoverButton struct {
	widget.Button
	hov  *rowHover
	name string // for screen readers (an icon only)
}

func (b *hoverButton) AccessibilityLabel() string { return b.name }

func newHoverButton(hov *rowHover, icon fyne.Resource, tap func()) *hoverButton {
	b := &hoverButton{hov: hov}
	b.Icon, b.OnTapped = icon, tap
	b.ExtendBaseWidget(b)
	return b
}

func (b *hoverButton) MouseIn(e *desktop.MouseEvent) { b.Button.MouseIn(e); b.hov.in() }
func (b *hoverButton) MouseOut()                     { b.Button.MouseOut(); b.hov.out() }

// hoverCheck is a tick box on a lit row (see hoverButton).
type hoverCheck struct {
	widget.Check
	hov *rowHover
}

func newHoverCheck(hov *rowHover) *hoverCheck {
	c := &hoverCheck{hov: hov}
	c.ExtendBaseWidget(c)
	return c
}

func (c *hoverCheck) MouseIn(e *desktop.MouseEvent) { c.Check.MouseIn(e); c.hov.in() }
func (c *hoverCheck) MouseOut()                     { c.Check.MouseOut(); c.hov.out() }

// sortSurface lies under a row's controls and picks the row up when its
// background is dragged. Tick boxes, buttons and fields on top still work.
type sortSurface struct {
	widget.BaseWidget
	l    *sortable
	key  int64
	box  fyne.CanvasObject // the whole row, as placed in the list
	held func(bool)
}

func (s *sortSurface) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

// Tapped passes a click on the row's background to the list's tap.
func (s *sortSurface) Tapped(*fyne.PointEvent) {
	if s.l.tap != nil && s.l.drag == nil {
		s.l.tap(s.key)
	}
}

func (s *sortSurface) Cursor() desktop.Cursor {
	switch {
	case heldCursor != nil:
		return heldCursor
	case s.l.enabled():
		return grabCursor
	}
	return desktop.DefaultCursor
}

func (s *sortSurface) Dragged(e *fyne.DragEvent) {
	l := s.l
	if !l.enabled() {
		return
	}
	if l.drag == nil {
		l.drag = &sortDrag{s: s, y: s.box.Position().Y + e.Position.Y}
		holdStart()
		if s.held != nil {
			s.held(true)
		}
	} else {
		l.drag.y += e.Dragged.DY
	}
	l.autoScroll()
	l.moveHeld()
}

func (s *sortSurface) DragEnd() {
	l := s.l
	d := l.drag
	if d == nil {
		return
	}
	l.drag = nil
	holdEnd()
	if s.held != nil {
		s.held(false)
	}
	to, from := -1, -1
	for k, o := range l.rows.Objects {
		if o == s.box {
			to = k
		}
	}
	for k, key := range l.keys {
		if key == s.key {
			from = k
		}
	}
	switch {
	case to >= 0 && to != from:
		l.onDrop(l.keys, s.key, to) // the page saves and refreshes
	case d.pending != nil:
		d.pending()
	}
}

// moveHeld puts the held row where the pointer is: after every other row
// whose middle is above the pointer.
func (l *sortable) moveHeld() {
	held := l.drag.s.box
	objs := l.rows.Objects
	cur, target := -1, 0
	for k, o := range objs {
		if o == held {
			cur = k
			continue
		}
		if o.Position().Y+o.Size().Height/2 < l.drag.y {
			target++
		}
	}
	if l.limit != nil {
		first, last := l.limit(l.drag.s.key)
		target = max(min(target, last), first)
	}
	if cur < 0 || target == cur {
		return
	}
	rest := append(append([]fyne.CanvasObject{}, objs[:cur]...), objs[cur+1:]...)
	l.rows.Objects = append(rest[:target], append([]fyne.CanvasObject{held}, rest[target:]...)...)
	l.rows.Refresh()
}

// autoScroll scrolls the list while the held row is near its edges.
func (l *sortable) autoScroll() {
	const edge, step = 28, 12
	sc := l.scroll
	off, view := sc.Offset.Y, sc.Size().Height
	maxOff := max(l.rows.MinSize().Height-view, 0)
	y := l.drag.y - off // pointer within the visible part
	d := float32(0)
	switch {
	case y < edge && off > 0:
		d = -min(step, off)
	case y > view-edge && off < maxOff:
		d = min(step, maxOff-off)
	}
	if d != 0 {
		sc.Offset.Y += d
		l.drag.y += d // the pointer stays put while the rows move under it
		sc.Refresh()
	}
}

// rowsBody stacks rows like a VBox, but refreshing it only lays the rows
// out again and repaints them. A container refresh would also refresh
// every row, which with hundreds of reused rows costs ~100 ms each time.
type rowsBody struct {
	widget.BaseWidget
	Objects []fyne.CanvasObject
}

func newRowsBody() *rowsBody {
	b := &rowsBody{}
	b.ExtendBaseWidget(b)
	return b
}

func (b *rowsBody) CreateRenderer() fyne.WidgetRenderer {
	return &rowsRenderer{b: b, layout: layout.NewVBoxLayout()}
}

// The renderer keeps no size of its own: Fyne drops the renderers of
// widgets not drawn for a minute (the window hidden, another page) and
// makes new ones, which would lay the rows out at width 0 until the list
// changed size.
type rowsRenderer struct {
	b      *rowsBody
	layout fyne.Layout
}

func (r *rowsRenderer) Layout(size fyne.Size) {
	r.layout.Layout(r.b.Objects, size)
}
func (r *rowsRenderer) MinSize() fyne.Size           { return r.layout.MinSize(r.b.Objects) }
func (r *rowsRenderer) Objects() []fyne.CanvasObject { return r.b.Objects }
func (r *rowsRenderer) Destroy()                     {}
func (r *rowsRenderer) Refresh() {
	r.layout.Layout(r.b.Objects, r.b.Size())
	canvas.Refresh(r.b)
}

// ---------------------------------------------------------------- row reuse

// rowCache keeps built rows between refreshes. A row is rebuilt only when
// its signature (everything it shows) changes, so a refresh of a long
// list doesn't recreate hundreds of widgets.
type rowCache struct {
	rows map[int64]cachedRow
	seen map[int64]bool
}

type cachedRow struct {
	sig string
	obj fyne.CanvasObject
}

func newRowCache() *rowCache { return &rowCache{rows: map[int64]cachedRow{}} }

// begin starts a refresh; end drops rows that were not used.
func (c *rowCache) begin() { c.seen = map[int64]bool{} }

// get returns the cached row for key if its signature is unchanged, or
// builds and caches a new one.
func (c *rowCache) get(key int64, sig string, build func() fyne.CanvasObject) fyne.CanvasObject {
	c.seen[key] = true
	if r, ok := c.rows[key]; ok && r.sig == sig {
		return r.obj
	}
	obj := build()
	c.rows[key] = cachedRow{sig: sig, obj: obj}
	return obj
}

func (c *rowCache) end() {
	for k := range c.rows {
		if !c.seen[k] {
			delete(c.rows, k)
		}
	}
}

// forget drops one row so it is rebuilt next time.
func (c *rowCache) forget(key int64) { delete(c.rows, key) }

// ---------------------------------------------------------------- grip

// rowGrip is the six dots on the left of a row that hint it can be
// dragged; they turn the accent colour while the row is held.
type rowGrip struct {
	widget.BaseWidget
	held bool
	dots []*canvas.Circle
}

func newRowGrip() *rowGrip {
	g := &rowGrip{}
	for range 6 {
		g.dots = append(g.dots, canvas.NewCircle(cMuted()))
	}
	g.ExtendBaseWidget(g)
	return g
}

func (g *rowGrip) setHeld(on bool) {
	g.held = on
	g.Refresh()
}

func (g *rowGrip) CreateRenderer() fyne.WidgetRenderer {
	objs := make([]fyne.CanvasObject, len(g.dots))
	for i, d := range g.dots {
		objs[i] = d
	}
	r := &rowGripRenderer{g: g, objs: objs}
	r.Refresh()
	return r
}

type rowGripRenderer struct {
	g    *rowGrip
	objs []fyne.CanvasObject
}

func (r *rowGripRenderer) Layout(size fyne.Size) {
	const d, gap = 3, 3
	x0 := (size.Width - 2*d - gap) / 2
	y0 := (size.Height - 3*d - 2*gap) / 2
	for i, c := range r.g.dots {
		c.Move(fyne.NewPos(x0+float32(i%2)*(d+gap), y0+float32(i/2)*(d+gap)))
		c.Resize(fyne.NewSize(d, d))
	}
}

func (r *rowGripRenderer) MinSize() fyne.Size { return fyne.NewSize(14, 24) }
func (r *rowGripRenderer) Refresh() {
	c := cMuted()
	if r.g.held {
		c = accent()
	}
	for _, d := range r.g.dots {
		d.FillColor = c
		d.Refresh()
	}
}
func (r *rowGripRenderer) Objects() []fyne.CanvasObject { return r.objs }
func (r *rowGripRenderer) Destroy()                     {}
