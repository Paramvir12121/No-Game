package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The dock's More opens a column of round buttons above it, like the
// dock's own, on a glass panel: the lock that keeps the panels in place,
// full screen, the panels put back where they started, and Home's help.
// The lock and full screen are filled while on, as a shown panel's button
// is. A tap on one, anywhere else, or Esc closes the column.

// buildMore makes the More column, kept for each time it opens.
func (p *dashPage) buildMore() {
	u := p.u
	btn := func(icon fyne.Resource, label string, do func()) *navButton {
		b := newNavButton(icon, label, func() {
			p.closeMore()
			do()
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
	col := container.NewVBox()
	for _, b := range p.moreBtns {
		col.Add(b)
	}
	away := &tapAway{onTap: p.closeMore}
	away.ExtendBaseWidget(away)
	p.moreLayer = container.New(moreLayout{at: p.more}, away, glassPad(col, 6, 6, 4, 4))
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
	p.u.w.Canvas().Overlays().Add(p.moreLayer)
}

// closeMore closes the More column, if it is open.
func (p *dashPage) closeMore() {
	if !p.moreOpen {
		return
	}
	p.u.w.Canvas().Overlays().Remove(p.moreLayer)
	p.moreOpen = false
	p.more.setSelected(false)
	for _, b := range p.moreBtns { // the one tapped saw the pointer go nowhere
		if b.hovered {
			b.MouseOut()
		}
	}
}

// moreLayout spreads the tap-away layer over the window and puts the
// column just above the More button, its middle over the button's.
type moreLayout struct{ at fyne.CanvasObject }

func (l moreLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	objs[0].Move(fyne.NewPos(0, 0))
	objs[0].Resize(size)
	col := objs[1]
	s := col.MinSize()
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(l.at)
	x := at.X + (l.at.Size().Width-s.Width)/2
	y := at.Y - s.Height - theme.Padding()
	col.Move(fyne.NewPos(max(min(x, size.Width-s.Width), 0), max(y, 0)))
	col.Resize(s)
}

func (l moreLayout) MinSize(objs []fyne.CanvasObject) fyne.Size { return objs[1].MinSize() }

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
