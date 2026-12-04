package ui

import (
	"image/color"
	"math"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The dock's More slides a column of round buttons up out of it, like the
// dock's own, on a glass panel: the lock that keeps the panels in place,
// full screen, the panels put back where they started, Home's help, and,
// nearest the dock, the Notes panel's button (shown filled while Notes
// shows), to leave the dock room for the mini timer and the widgets.
// The lock and full screen are filled while on, as a shown panel's button
// is. The column stays open as its buttons are used; a tap beside it or on
// More again, Esc, or another page slides it back in.

// moreSlide is how long the column takes to slide all the way out; it
// slides back in a little quicker.
const moreSlide = 160 * time.Millisecond

// buildMore makes the More column, kept for each time it opens.
func (p *dashPage) buildMore() {
	u := p.u
	btn := func(icon fyne.Resource, label string, do func()) *navButton {
		b := newNavButton(icon, label, func() {
			do()
			p.syncMore()
		})
		b.d, b.fit = p.more.d, true
		return b
	}
	p.moreBtns = []*navButton{ // top to bottom
		btn(iconUnlock, "Lock", p.toggleLock),
		btn(theme.ViewFullScreenIcon(), "Full screen", u.toggleFullScreen),
		btn(theme.ViewRefreshIcon(), "Reset", p.resetLayout),
		btn(theme.QuestionIcon(), "Help", func() { u.showHelp("home") }),
	}
	if p.notesBtn != nil {
		p.notesBtn.d = p.more.d
		p.moreBtns = append(p.moreBtns, p.notesBtn)
	}
	col := container.NewVBox()
	for _, b := range p.moreBtns {
		col.Add(b)
	}
	away := &tapAway{onTap: p.closeMore}
	away.ExtendBaseWidget(away)
	p.moreLayer = container.New(moreLayout{p}, away, glassPad(newClipTop(col), 6, 6, 4, 4))
}

// syncMore shows the lock and full screen as they are.
func (p *dashPage) syncMore() {
	lock := p.moreBtns[0]
	lock.icon = iconUnlock
	if p.board.locked {
		lock.icon = iconLock
	}
	lock.selected = p.board.locked
	lock.Refresh()
	p.moreBtns[1].setSelected(p.u.w.FullScreen())
}

// showMore opens the More column, or closes it if it is open.
func (p *dashPage) showMore() {
	if p.moreOpen {
		p.closeMore()
		return
	}
	p.syncMore()
	p.moreOpen = true
	p.more.setSelected(true)
	if !p.moreUp { // else still sliding in: it turns back
		p.moreUp = true
		p.u.w.Canvas().Overlays().Add(p.moreLayer)
	}
	p.slideMore(1)
}

// closeMore slides the More column back in, if it is open.
func (p *dashPage) closeMore() {
	if !p.moreOpen {
		return
	}
	p.moreOpen = false
	p.more.setSelected(false)
	for _, b := range p.moreBtns { // the pointer leaves with the column
		if b.hovered {
			b.MouseOut()
		}
	}
	p.slideMore(0)
}

// dropMore closes the More column at once, with no slide: Home is being
// left.
func (p *dashPage) dropMore() {
	p.closeMore()
	if p.moreAnim != nil {
		p.moreAnim.Stop()
	}
	if p.moreUp {
		p.moreShown, p.moreUp = 0, false
		removeOverlay(p.u.w.Canvas(), p.moreLayer)
	}
}

// slideMore slides the column from where it is to shown (1 all out, 0 all
// in, when it is taken off the window).
func (p *dashPage) slideMore(shown float32) {
	if p.moreAnim != nil {
		p.moreAnim.Stop()
	}
	from := p.moreShown
	d, curve := moreSlide, fyne.AnimationEaseOut
	if shown == 0 {
		d, curve = moreSlide*3/4, fyne.AnimationEaseIn
	}
	d = time.Duration(float64(d) * math.Abs(float64(shown-from))) // from part of the way, part of the time
	p.moreAnim = fyne.NewAnimation(max(d, time.Millisecond), func(f float32) {
		p.moreShown = from + (shown-from)*f
		p.placeMore()
		if f == 1 && shown == 0 && p.moreUp {
			p.moreUp = false
			removeOverlay(p.u.w.Canvas(), p.moreLayer)
		}
	})
	p.moreAnim.Curve = curve
	p.moreAnim.Start()
}

// placeMore lays the column out again, as far out as it is, over the More
// button where that is now. Home calls it after its own layout: a window
// resized lays its overlays out before its content.
func (p *dashPage) placeMore() {
	if p.moreUp {
		p.moreLayer.Layout.Layout(p.moreLayer.Objects, p.moreLayer.Size())
		canvas.Refresh(p.moreLayer)
	}
}

// removeOverlay takes o off c's overlays, and nothing over it: Fyne's
// Remove takes off those above too, a dialog opened from the column.
func removeOverlay(c fyne.Canvas, o fyne.CanvasObject) {
	list := c.Overlays().List()
	var above []fyne.CanvasObject
	for i, x := range list {
		if x == o {
			above = append(above, list[i+1:]...) // a copy: Remove clears them
			break
		}
	}
	c.Overlays().Remove(o)
	for _, x := range above {
		c.Overlays().Add(x)
	}
}

// moreLayout spreads the tap-away layer over the window and stands the
// column on the More button, its middle over the button's. As it slides,
// its panel grows up from its foot, the buttons riding up with its top.
type moreLayout struct{ p *dashPage }

func (l moreLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	objs[0].Move(fyne.NewPos(0, 0))
	objs[0].Resize(size)
	more, glass := l.p.more, objs[1]
	s := glass.MinSize()
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(more)
	x := at.X + (more.Size().Width-s.Width)/2
	foot := at.Y - theme.Padding()
	h := float32(math.Round(float64(s.Height * l.p.moreShown)))
	glass.Move(fyne.NewPos(max(min(x, size.Width-s.Width), 0), max(foot-h, 0)))
	glass.Resize(fyne.NewSize(s.Width, h))
	if shown := h >= 1; shown != glass.Visible() { // not even its edge before it starts
		setVisible(glass, shown)
	}
}

func (l moreLayout) MinSize(objs []fyne.CanvasObject) fyne.Size { return objs[1].MinSize() }

// stackThen lays out as a Stack does, then calls then.
type stackThen struct{ then func() }

func (l stackThen) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	layout.NewStackLayout().Layout(objs, size)
	l.then()
}

func (l stackThen) MinSize(objs []fyne.CanvasObject) fyne.Size {
	return layout.NewStackLayout().MinSize(objs)
}

// tapAway is a clear layer that does onTap when tapped, with either
// button: under a popup, a tap beside it closes it.
type tapAway struct {
	widget.BaseWidget
	onTap func()
}

func (t *tapAway) Tapped(*fyne.PointEvent)          { t.onTap() }
func (t *tapAway) TappedSecondary(*fyne.PointEvent) { t.onTap() }

func (t *tapAway) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

// clipTop shows its content from the top, as much as its height has room
// for, and cuts off the rest. (Fyne's painters clip to a widget whose
// renderer has IsClip.)
type clipTop struct {
	widget.BaseWidget
	content fyne.CanvasObject
}

func newClipTop(content fyne.CanvasObject) *clipTop {
	c := &clipTop{content: content}
	c.ExtendBaseWidget(c)
	return c
}

// Resize never takes it below nothing: a panel slid nearly all the way in
// has less room than its padding.
func (c *clipTop) Resize(s fyne.Size) {
	c.BaseWidget.Resize(fyne.NewSize(max(s.Width, 0), max(s.Height, 0)))
}

func (c *clipTop) CreateRenderer() fyne.WidgetRenderer { return clipTopRenderer{c} }

type clipTopRenderer struct{ c *clipTop }

func (r clipTopRenderer) Layout(s fyne.Size) {
	r.c.content.Move(fyne.NewPos(0, 0))
	r.c.content.Resize(fyne.NewSize(s.Width, r.c.content.MinSize().Height))
}

func (r clipTopRenderer) MinSize() fyne.Size           { return r.c.content.MinSize() }
func (r clipTopRenderer) Refresh()                     { r.c.content.Refresh() }
func (r clipTopRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.c.content} }
func (r clipTopRenderer) Destroy()                     {}
func (r clipTopRenderer) IsClip()                      {}
