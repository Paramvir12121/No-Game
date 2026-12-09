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

// The mini timer's own parts: its round main button, in the step's
// colour; the task line, which opens the task list; the small tabs (the
// timer's mode, the list's Daily and To-dos); and a thin bar.

// staticIcon is an icon drawn in its own colour (a themed icon takes the
// text colour): the main button's, dark on amber or sage.
func staticIcon(name, fill, body string) fyne.Resource {
	return fyne.NewStaticResource(name, []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><g fill="`+fill+`">`+body+`</g></svg>`))
}

const (
	svgPlay  = `<path d="M8 5l11 7-11 7z"/>`
	svgPause = `<rect x="6" y="5" width="4" height="14" rx="1"/><rect x="14" y="5" width="4" height="14" rx="1"/>`
)

// The main button's icons: white on the accent, dark on the step's colour.
var (
	miniPlayLight  = staticIcon("mini-play-light.svg", "#ffffff", svgPlay)
	miniPauseDark  = staticIcon("mini-pause-dark.svg", "#22180a", svgPause)
	miniPauseBreak = staticIcon("mini-pause-break.svg", "#0f2a1d", svgPause)
)

// miniRoundD is the main button's size.
const miniRoundD = 36

// miniRound is the mini timer's main button: a filled circle (the accent
// to start, the step's colour to pause) with its icon, lit under the
// pointer like the other buttons.
type miniRound struct {
	widget.BaseWidget
	m        *miniTimer
	name     string // what it does, as said to screen readers and tests
	OnTapped func()
	fill     *canvas.Circle
	glow     *canvas.Circle // over the fill: lighter under the pointer
	img      *canvas.Image
}

func newMiniRound(m *miniTimer, tapped func()) *miniRound {
	b := &miniRound{m: m, OnTapped: tapped}
	b.fill = canvas.NewCircle(accent())
	b.glow = canvas.NewCircle(color.NRGBA{})
	b.img = canvas.NewImageFromResource(miniPlayLight)
	b.img.FillMode = canvas.ImageFillContain
	b.ExtendBaseWidget(b)
	return b
}

// set shows what the button does now: its name, fill and icon.
func (b *miniRound) set(name string, fill color.Color, icon fyne.Resource) {
	if b.name == name && b.fill.FillColor == fill && b.img.Resource == icon {
		return
	}
	b.name = name
	b.fill.FillColor = fill
	b.img.Resource = icon
	b.fill.Refresh()
	b.img.Refresh()
}

func (b *miniRound) AccessibilityLabel() string { return b.name }

func (b *miniRound) Tapped(*fyne.PointEvent) {
	if b.OnTapped != nil {
		b.OnTapped()
	}
}

func (b *miniRound) setGlow(alpha uint8) {
	c := color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: alpha}
	if alpha == 0 {
		c = color.NRGBA{}
	}
	if b.glow.FillColor != c {
		b.glow.FillColor = c
		b.glow.Refresh()
	}
}

func (b *miniRound) MouseIn(*desktop.MouseEvent) {
	b.setGlow(miniGlowOver)
	b.m.pointerIn("the pointer over a button")
}
func (b *miniRound) MouseMoved(*desktop.MouseEvent) {}
func (b *miniRound) MouseOut() {
	b.setGlow(0)
	b.m.pointerOut()
}
func (b *miniRound) MouseDown(*desktop.MouseEvent) { b.setGlow(miniGlowPressed) }
func (b *miniRound) MouseUp(*desktop.MouseEvent) {
	if b.hovered() {
		b.setGlow(miniGlowOver)
	}
}
func (b *miniRound) Cursor() desktop.Cursor { return desktop.PointerCursor }

// hovered is whether the glow shows (the pointer is over the button).
func (b *miniRound) hovered() bool { return b.glow.FillColor != color.NRGBA{} }

func (b *miniRound) MinSize() fyne.Size { return fyne.NewSquareSize(miniRoundD) }

func (b *miniRound) CreateRenderer() fyne.WidgetRenderer {
	return &miniRoundRenderer{b: b}
}

type miniRoundRenderer struct{ b *miniRound }

func (r *miniRoundRenderer) Layout(size fyne.Size) {
	d := min(size.Width, size.Height)
	at := fyne.NewPos((size.Width-d)/2, (size.Height-d)/2)
	for _, c := range []*canvas.Circle{r.b.fill, r.b.glow} {
		c.Move(at)
		c.Resize(fyne.NewSquareSize(d))
	}
	icon := d * 0.45
	r.b.img.Move(fyne.NewPos((size.Width-icon)/2, (size.Height-icon)/2))
	r.b.img.Resize(fyne.NewSquareSize(icon))
}
func (r *miniRoundRenderer) MinSize() fyne.Size { return r.b.MinSize() }
func (r *miniRoundRenderer) Refresh() {
	r.b.fill.Refresh()
	r.b.glow.Refresh()
	r.b.img.Refresh()
}
func (r *miniRoundRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.b.fill, r.b.glow, r.b.img}
}
func (r *miniRoundRenderer) Destroy() {}

// miniTaskLine is the line under the time: the current task (or what
// comes next, or an invitation to pick one), its sub-tasks done, and a
// chevron; a click opens or closes the task list.
type miniTaskLine struct {
	widget.BaseWidget
	m        *miniTimer
	OnTapped func()
	bg       *canvas.Rectangle
	dot      *canvas.Circle
	lead     *canvas.Text // "Next", before the title, on a break
	title    *canvas.Text
	note     *canvas.Text // "1/3", "paused 2 min"
	chev     *widget.Icon
	open     bool // the list is open: the line is lit, its chevron up
	over     bool
	content  *fyne.Container
}

func newMiniTaskLine(m *miniTimer, tapped func()) *miniTaskLine {
	l := &miniTaskLine{m: m, OnTapped: tapped}
	l.bg = canvas.NewRectangle(color.Transparent)
	rounded(l.bg, 7)
	l.dot = canvas.NewCircle(cMuted())
	l.lead = canvas.NewText("", cMuted())
	l.title = canvas.NewText("", cInk())
	l.note = canvas.NewText("", cMuted())
	size := theme.CaptionTextSize() + 1.5
	l.lead.TextSize, l.title.TextSize, l.note.TextSize = size, size, size-1
	l.chev = widget.NewIcon(iconChevDown)
	dot := container.New(layout.NewCustomPaddedLayout(0, 0, 0, 0), container.NewGridWrap(fyne.NewSquareSize(7), l.dot))
	chev := container.NewGridWrap(fyne.NewSquareSize(16), l.chev)
	l.content = container.New(layout.NewCustomPaddedLayout(0, 0, 6, 4),
		container.NewBorder(nil, nil, container.NewHBox(container.NewCenter(dot), l.lead), container.NewHBox(container.NewCenter(l.note), container.NewCenter(chev)),
			container.New(miniClipLeft{}, l.title)))
	l.ExtendBaseWidget(l)
	return l
}

// set shows the line: dot colour (nil: no dot), lead word, title, note.
func (l *miniTaskLine) set(dot color.Color, lead, title, note string, titleInk color.Color) {
	if dot == nil {
		l.dot.Hide()
	} else {
		l.dot.Show()
		l.dot.FillColor = dot
	}
	if lead == "" {
		l.lead.Hide()
	} else {
		l.lead.Show()
	}
	l.lead.Text, l.title.Text, l.note.Text, l.title.Color = lead, title, note, titleInk
	l.Refresh()
}

// setOpen shows whether the list is open.
func (l *miniTaskLine) setOpen(open bool) {
	l.open = open
	icon := iconChevDown
	if open {
		icon = iconChevUp
	}
	l.chev.SetResource(icon)
	l.paint()
}

func (l *miniTaskLine) paint() {
	c := color.Color(color.Transparent)
	switch {
	case l.over:
		c = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1c}
	case l.open:
		c = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x12}
	}
	l.bg.FillColor = c
	l.bg.Refresh()
}

func (l *miniTaskLine) AccessibilityLabel() string {
	if l.open {
		return "Hide tasks"
	}
	return "Show tasks"
}

func (l *miniTaskLine) Tapped(*fyne.PointEvent) {
	if l.OnTapped != nil {
		l.OnTapped()
	}
}
func (l *miniTaskLine) MouseIn(*desktop.MouseEvent) {
	l.over = true
	l.paint()
	l.m.pointerIn("the pointer over the task line")
}
func (l *miniTaskLine) MouseMoved(*desktop.MouseEvent) {}
func (l *miniTaskLine) MouseOut() {
	l.over = false
	l.paint()
	l.m.pointerOut()
}
func (l *miniTaskLine) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (l *miniTaskLine) MinSize() fyne.Size {
	return fyne.NewSize(40, max(22, l.content.MinSize().Height))
}

func (l *miniTaskLine) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(l.bg, l.content))
}

// miniClipLeft lays out one text from the left, cut to the room it has
// (with an ellipsis), so a long title never pushes the note away.
type miniClipLeft struct{}

func (miniClipLeft) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		if t, ok := o.(*canvas.Text); ok {
			full := t.Text
			if s := ellipsizeTo(full, size.Width, t.TextSize, t.TextStyle); s != full {
				t.Text = s
			}
			h := t.MinSize().Height
			t.Move(fyne.NewPos(0, (size.Height-h)/2))
			t.Resize(fyne.NewSize(size.Width, h))
		}
	}
}

func (miniClipLeft) MinSize(objs []fyne.CanvasObject) fyne.Size {
	h := float32(0)
	for _, o := range objs {
		h = max(h, o.MinSize().Height)
	}
	return fyne.NewSize(10, h)
}

// miniChip is a small tab: one of the timer's modes, or of the list's
// lists. The chosen one is filled.
type miniChip struct {
	widget.BaseWidget
	m        *miniTimer
	label    *canvas.Text
	bg       *canvas.Rectangle
	on, over bool
	fillOn   color.Color // the chosen one's fill
	OnTapped func()
}

func newMiniChip(m *miniTimer, text string, fillOn color.Color, tapped func()) *miniChip {
	c := &miniChip{m: m, OnTapped: tapped, fillOn: fillOn}
	c.label = canvas.NewText(text, cMuted())
	c.label.TextSize = theme.CaptionTextSize()
	c.label.TextStyle.Bold = true
	c.bg = canvas.NewRectangle(color.Transparent)
	rounded(c.bg, 6)
	c.ExtendBaseWidget(c)
	return c
}

func (c *miniChip) setOn(on bool) {
	if c.on == on && c.label.Color != nil {
		return
	}
	c.on = on
	c.paint()
}

func (c *miniChip) paint() {
	c.label.Color = cMuted()
	c.bg.FillColor = color.Transparent
	if c.over {
		c.bg.FillColor = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x14}
	}
	if c.on {
		c.label.Color = color.White
		c.bg.FillColor = c.fillOn
	}
	c.label.Refresh()
	c.bg.Refresh()
}

func (c *miniChip) AccessibilityLabel() string { return c.label.Text }
func (c *miniChip) Tapped(*fyne.PointEvent) {
	if c.OnTapped != nil {
		c.OnTapped()
	}
}
func (c *miniChip) MouseIn(*desktop.MouseEvent) {
	c.over = true
	c.paint()
	c.m.pointerIn("the pointer over a tab")
}
func (c *miniChip) MouseMoved(*desktop.MouseEvent) {}
func (c *miniChip) MouseOut() {
	c.over = false
	c.paint()
	c.m.pointerOut()
}
func (c *miniChip) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (c *miniChip) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(c.bg,
		container.New(layout.NewCustomPaddedLayout(1, 1, 7, 7), container.NewCenter(c.label))))
}

// miniSeg holds chips side by side on a faint ground, as one control.
func miniSeg(chips ...*miniChip) fyne.CanvasObject {
	ground := canvas.NewRectangle(color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x0f})
	ground.StrokeColor, ground.StrokeWidth = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x14}, 1
	rounded(ground, 7)
	row := container.New(&layout.CustomPaddedLayout{TopPadding: 1, BottomPadding: 1, LeftPadding: 1, RightPadding: 1}, container.New(miniRow{}, func() []fyne.CanvasObject {
		o := make([]fyne.CanvasObject, len(chips))
		for i, c := range chips {
			o[i] = c
		}
		return o
	}()...))
	return container.NewStack(ground, row)
}

// miniRow lays its objects out side by side with no gap, each at its own
// width, all as tall as the tallest.
type miniRow struct{}

func (miniRow) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	x := float32(0)
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		w := o.MinSize().Width
		o.Move(fyne.NewPos(x, 0))
		o.Resize(fyne.NewSize(w, size.Height))
		x += w
	}
}

func (miniRow) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		m := o.MinSize()
		s.Width += m.Width
		s.Height = max(s.Height, m.Height)
	}
	return s
}

// miniBar is a thin bar filled to a fraction: the step's progress along
// the mini timer's foot, today's focus against the goal in the list's.
type miniBar struct {
	ground, fill *canvas.Rectangle
	frac         float32
	obj          *fyne.Container
}

func newMiniBar(h float32, ground color.Color) *miniBar {
	b := &miniBar{ground: canvas.NewRectangle(ground), fill: canvas.NewRectangle(color.Transparent)}
	rounded(b.ground, h/2)
	rounded(b.fill, h/2)
	b.obj = container.New(&miniBarLayout{b: b, h: h}, b.ground, b.fill)
	return b
}

// set fills the bar to frac (0 to 1) in c.
func (b *miniBar) set(frac float32, c color.Color) {
	frac = min(max(frac, 0), 1)
	if b.frac == frac && b.fill.FillColor == c {
		return
	}
	b.frac, b.fill.FillColor = frac, c
	b.fill.Refresh()
	b.obj.Refresh()
}

type miniBarLayout struct {
	b *miniBar
	h float32
}

func (l *miniBarLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	y := (size.Height - l.h) / 2
	l.b.ground.Move(fyne.NewPos(0, y))
	l.b.ground.Resize(fyne.NewSize(size.Width, l.h))
	l.b.fill.Move(fyne.NewPos(0, y))
	l.b.fill.Resize(fyne.NewSize(size.Width*l.b.frac, l.h))
}

func (l *miniBarLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(20, l.h) }

// miniEdgeBar is the step's progress along the mini timer's lower edge: a
// strip 3 high that runs into the panel's rounded corners and thins out
// up them, its curves drawn smooth (not left to the window's cut). Made
// of rounded corner pieces, a straight middle and its fill, under a cover
// in the panel's colour that leaves only the strip showing. Its height is
// 2·r + 4 (Fyne rounds a corner by at most half a side); the pieces
// start miniEdgeTuck below the cover's top, so its soft top edge never
// lets them show through as a line.
type miniEdgeBar struct {
	left, right, mid, fill, cover *canvas.Rectangle
	frac                          float32
	ink                           color.Color
	r                             float32 // the corners' radius: the panel's, or 0 where the strip isn't at its foot
	obj                           *fyne.Container
}

// miniEdgeH is the strip's height; miniEdgeTuck how far under the cover
// the pieces start.
const (
	miniEdgeH    = 3
	miniEdgeTuck = 2
)

func newMiniEdgeBar() *miniEdgeBar {
	track := edgeTrack()
	b := &miniEdgeBar{left: canvas.NewRectangle(track), right: canvas.NewRectangle(track), mid: canvas.NewRectangle(track),
		fill: canvas.NewRectangle(color.Transparent), cover: canvas.NewRectangle(widgetFill()), ink: color.Transparent}
	b.obj = container.New(&miniEdgeLayout{b: b}, b.left, b.right, b.mid, b.fill, b.cover)
	return b
}

// edgeTrack is the strip where it isn't filled: the panel's colour, a
// little lighter, as its edge line is.
func edgeTrack() color.Color {
	c := color.NRGBAModel.Convert(widgetFill()).(color.NRGBA)
	lift := func(v uint8) uint8 { return uint8(int(v) + (255-int(v))*0x16/0xff) }
	return color.NRGBA{R: lift(c.R), G: lift(c.G), B: lift(c.B), A: 0xff}
}

// height is the bar's height for corners of radius r.
func (b *miniEdgeBar) height(r float32) float32 { return max(2*r+2, miniEdgeH+1) + miniEdgeTuck }

// set fills the bar to frac (0 to 1) in c: the left corner once it has
// begun, the middle as it goes, the right corner once it's done.
func (b *miniEdgeBar) set(frac float32, c color.Color) {
	frac = min(max(frac, 0), 1)
	if b.frac == frac && b.ink == c {
		return
	}
	b.frac, b.ink = frac, c
	track := edgeTrack()
	b.left.FillColor, b.right.FillColor, b.fill.FillColor = track, track, c
	if frac > 0 {
		b.left.FillColor = c
	}
	if frac >= 1 {
		b.right.FillColor = c
	}
	b.fill.Hidden = frac == 0
	for _, o := range b.obj.Objects {
		o.Refresh()
	}
	b.obj.Refresh()
}

type miniEdgeLayout struct{ b *miniEdgeBar }

func (l *miniEdgeLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	b := l.b
	w, h := size.Width, size.Height
	top := float32(miniEdgeTuck) // the pieces' top, under the cover
	ph := h - top
	r := max(min(b.r, (ph-2)/2, w/4), 0)
	place := func(o *canvas.Rectangle, x, y, ow, oh float32) {
		o.Move(fyne.NewPos(x, y))
		o.Resize(fyne.NewSize(max(ow, 0), max(oh, 0)))
	}
	place(b.left, 0, top, 2*r, ph)
	b.left.BottomLeftCornerRadius = r
	place(b.right, w-2*r, top, 2*r, ph)
	b.right.BottomRightCornerRadius = r
	place(b.mid, r, top, w-2*r, ph)
	place(b.fill, r, top, (w-2*r)*b.frac, ph)
	place(b.cover, 0, 0, w, h-miniEdgeH)
	cr := max(r-miniEdgeH, 0)
	b.cover.BottomLeftCornerRadius, b.cover.BottomRightCornerRadius = cr, cr
	if r == 0 { // GetCornerRadius: 0 falls back on CornerRadius, which is 0
		b.cover.BottomLeftCornerRadius, b.cover.BottomRightCornerRadius = 0, 0
	}
}

func (l *miniEdgeLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(20, miniEdgeH) }
