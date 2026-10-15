package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// pageMargin is the space between a page and the window edges (the rail
// already keeps its own distance on the left).
const (
	pageMargin     = 16
	pageMarginLeft = 6
	pageGap        = 10 // between the header, the page and the footer
)

// pageFrame frames every page but Home: a frosted header with the page's
// title and buttons, the page itself, and a slim frosted footer with a
// line about the page on the left and what is being blocked on the right.
type pageFrame struct {
	obj   fyne.CanvasObject
	info  *canvas.Text
	block *canvas.Text
	dot   *canvas.Circle
}

// newPageFrame builds the frame; actions (may be nil) go on the right of
// the header. The frame is registered so the blocking status stays current.
func (u *UI) newPageFrame(title, subtitle string, actions, body fyne.CanvasObject) *pageFrame {
	f := &pageFrame{}
	t := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, headingStyle)
	t.SizeName = theme.SizeNameSubHeadingText
	heading := fyne.CanvasObject(t)
	if subtitle != "" {
		s := widget.NewLabel(subtitle)
		s.Wrapping = fyne.TextWrapWord
		s.Importance = widget.LowImportance
		s.SizeName = theme.SizeNameCaptionText
		// The two labels' own padding would leave a gap between them.
		heading = container.New(vstack{gap: -2 * theme.InnerPadding()}, t, s)
	}
	if actions == nil {
		actions = layout.NewSpacer()
	}
	header := glassPad(container.NewBorder(nil, nil, nil, container.NewCenter(actions), heading), 4, 4, 6, 8)

	f.info = canvas.NewText("", cMuted())
	f.info.TextSize = theme.CaptionTextSize()
	f.block = canvas.NewText("", cMuted())
	f.block.TextSize = theme.CaptionTextSize()
	f.dot = canvas.NewCircle(cMuted())
	dot := container.New(layout.NewGridWrapLayout(fyne.NewSize(7, 7)), f.dot)
	status := container.NewHBox(container.NewCenter(dot), f.block)
	footer := glassPad(container.NewBorder(nil, nil, f.info, status), 3, 3, 12, 12)

	f.obj = container.New(layout.NewCustomPaddedLayout(pageMargin, pageMargin, pageMarginLeft, pageMargin),
		container.New(&frameLayout{}, header, body, footer))
	u.frames = append(u.frames, f)
	u.updateStatus()
	return f
}

// setInfo sets the footer's line about the page.
func (f *pageFrame) setInfo(s string) {
	if f.info.Text != s {
		f.info.Text = s
		f.info.Refresh()
	}
}

// setBlocking shows what is being blocked; on lights the dot.
func (f *pageFrame) setBlocking(s string, on bool) {
	c := cMuted()
	if on {
		c = cDistracting()
	}
	if f.block.Text == s && f.dot.FillColor == c {
		return
	}
	f.block.Text, f.dot.FillColor = s, c
	f.block.Refresh()
	f.dot.Refresh()
}

// frameLayout stacks header, body and footer: the header and footer at
// their natural height, the body taking the rest, pageGap apart.
type frameLayout struct{}

func (frameLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	head, body, foot := objs[0], objs[1], objs[2]
	hh, fh := head.MinSize().Height, foot.MinSize().Height
	head.Move(fyne.NewPos(0, 0))
	head.Resize(fyne.NewSize(size.Width, hh))
	foot.Move(fyne.NewPos(0, size.Height-fh))
	foot.Resize(fyne.NewSize(size.Width, fh))
	body.Move(fyne.NewPos(0, hh+pageGap))
	body.Resize(fyne.NewSize(size.Width, max(0, size.Height-hh-fh-2*pageGap)))
}

func (frameLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	w := float32(0)
	h := 2 * float32(pageGap)
	for _, o := range objs {
		m := o.MinSize()
		w, h = max(w, m.Width), h+m.Height
	}
	return fyne.NewSize(w, h)
}

// blockingStatus is a short line about what is blocked right now.
func (u *UI) blockingStatus() (string, bool) {
	pol := u.svc.Policy()
	switch {
	case len(pol.Active) > 1:
		return "Blocking: " + plural(len(pol.Active), "source"), true
	case len(pol.Active) == 1:
		src := pol.Active[0]
		return "Blocking: " + src.Title + " until " + src.Until.Format("15:04"), true
	case len(pol.Overridden) > 0:
		return "Blocking paused", false
	}
	return "Nothing blocked", false
}

// updateStatus shows the blocking status in every page's footer.
func (u *UI) updateStatus() {
	s, on := u.blockingStatus()
	for _, f := range u.frames {
		f.setBlocking(s, on)
	}
}
