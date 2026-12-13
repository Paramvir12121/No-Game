package ui

import (
	"cmp"
	"image/color"
	"os"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
)

// The window is a backdrop (background image or gradient, plus a dim layer)
// with frosted-glass panels floating on it. Panels are registered so a theme
// or appearance change can recolor them in place.

const glassRadius = 12

var (
	glassFills []*canvas.Rectangle
	glassBlurs []*canvas.Blur
	tileFills  []*canvas.Rectangle
	blurOn     = true
)

// panelFill is the glass's tint: enough of it (82%) that small text reads
// on it over any part of a busy background, while the scene still shows
// through.
func panelFill() color.Color {
	return tint(color.NRGBA{R: 26, G: 18, B: 36, A: 0xd0})
}

func panelStroke() color.Color {
	return color.NRGBA{R: 255, G: 255, B: 255, A: 0x1e}
}

func tileFill() color.Color {
	return color.NRGBA{R: 255, G: 255, B: 255, A: 0x0e}
}

// glass wraps content in a frosted panel.
func glass(content fyne.CanvasObject) fyne.CanvasObject { return glassTop(content, 8) }

// glassTop is glass with a chosen top padding (dashboard panels leave room
// for their drag grip).
func glassTop(content fyne.CanvasObject, top float32) fyne.CanvasObject {
	return glassPad(content, top, 8, 10, 10)
}

// glassPad is a frosted panel with chosen inner padding (top, bottom,
// left, right), e.g. for the slim page header and footer.
func glassPad(content fyne.CanvasObject, top, bottom, left, right float32) fyne.CanvasObject {
	blur := canvas.NewBlur(16)
	roundedBlur(blur, glassRadius)
	if !blurOn {
		blur.Hide()
	}
	bg := canvas.NewRectangle(panelFill())
	rounded(bg, glassRadius)
	bg.StrokeColor = panelStroke()
	bg.StrokeWidth = 1
	glassBlurs = append(glassBlurs, blur)
	glassFills = append(glassFills, bg)
	// Fixed inner padding so text never touches the rounded edge.
	return container.NewStack(blur, bg, container.New(layout.NewCustomPaddedLayout(top, bottom, left, right), content))
}

// tile is a slightly lighter rounded area inside a panel.
func tile(content fyne.CanvasObject) fyne.CanvasObject {
	bg := canvas.NewRectangle(tileFill())
	rounded(bg, 8)
	tileFills = append(tileFills, bg)
	return container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(5, 5, 7, 7), content))
}

// restyleGlass recolors every panel after a theme change and applies the
// blur setting.
func restyleGlass(blur bool) {
	blurOn = blur
	for _, r := range glassFills {
		r.FillColor, r.StrokeColor = panelFill(), panelStroke()
		r.Refresh()
	}
	for _, r := range tileFills {
		r.FillColor = tileFill()
		r.Refresh()
	}
	for _, b := range glassBlurs {
		if blur {
			b.Show()
		} else {
			b.Hide()
		}
	}
}

// ---------------------------------------------------------------- backdrop

// backdrop is the full-window background: a user image (cover-fit) or the
// built-in dusk gradient, under a dark veil for legibility.
type backdrop struct {
	obj      *fyne.Container
	gradient *canvas.LinearGradient
	glow     *canvas.RadialGradient
	img      *canvas.Image
	dim      *canvas.Rectangle
	mood     *canvas.Rectangle // the session's light over the scene (setMood)
	moodNow  mood
	moodAnim *fyne.Animation
	path     string
	player   *videoPlayer // a background video, on img (videobg.go)
	video    string       // the video loaded
}

// mood is the scene's light, which follows the session as a lamp would:
// in focus the scene dims a little and warms, on a break it cools, and
// otherwise it is as chosen.
type mood int

const (
	moodIdle mood = iota
	moodFocus
	moodBreak
	moodDrift // waiting after a break: cool and a little dimmer
)

// light is what mood lays over the scene.
func (m mood) light() color.NRGBA {
	switch m {
	case moodFocus:
		return color.NRGBA{R: 0x3a, G: 0x20, B: 0x04, A: 0x3c} // warmer, a little darker
	case moodBreak:
		return color.NRGBA{R: 0x06, G: 0x2c, B: 0x30, A: 0x30} // cooler
	case moodDrift:
		return color.NRGBA{R: 0x0a, G: 0x12, B: 0x24, A: 0x48} // cool and dim: the lamp off
	}
	return color.NRGBA{R: 0x3a, G: 0x20, B: 0x04} // none (the focus light, faded out)
}

// setMood turns the scene's light to m: over a moment, or at once if
// instant (Windows' animation effects off). Only a change does anything.
func (b *backdrop) setMood(m mood, instant bool) {
	if m == b.moodNow {
		return
	}
	b.moodNow = m
	if b.moodAnim != nil {
		b.moodAnim.Stop()
		b.moodAnim = nil
	}
	to := m.light()
	if instant {
		b.mood.FillColor = to
		b.mood.Refresh()
		return
	}
	b.moodAnim = canvas.NewColorRGBAAnimation(b.mood.FillColor, to, 1500*time.Millisecond, func(c color.Color) {
		b.mood.FillColor = c
		b.mood.Refresh()
	})
	b.moodAnim.Curve = fyne.AnimationEaseInOut
	b.moodAnim.Start()
}

func newBackdrop() *backdrop {
	b := &backdrop{
		gradient: canvas.NewLinearGradient(nil, nil, 160),
		glow:     canvas.NewRadialGradient(nil, color.NRGBA{}),
		img:      &canvas.Image{FillMode: canvas.ImageFillCover, ScaleMode: canvas.ImageScaleSmooth},
		dim:      canvas.NewRectangle(color.NRGBA{A: 0x40}),
		mood:     canvas.NewRectangle(moodIdle.light()),
	}
	b.glow.CenterOffsetX, b.glow.CenterOffsetY = -0.25, 0.3
	b.recolor()
	b.img.Hide()
	b.player = newVideoPlayer(b.img)
	b.obj = container.NewStack(b.gradient, b.glow, b.img, b.dim, b.mood)
	return b
}

// recolor gives the built-in dusk gradient and its glow the accent's hue.
func (b *backdrop) recolor() {
	b.gradient.StartColor, b.gradient.EndColor = tint(hex(0x2a1b3f)), tint(hex(0x0f0b18))
	b.glow.StartColor = tint(color.NRGBA{R: 0x9b, G: 0x6b, B: 0xd4, A: 0x55})
	b.gradient.Refresh()
	b.glow.Refresh()
}

// apply shows the configured image, falling back to the gradient when the
// file is missing or unreadable.
func (b *backdrop) apply(st model.Settings) {
	b.dim.FillColor = color.NRGBA{A: uint8(st.BackgroundDim * 255 / 100)}
	b.dim.Refresh()
	// A video shows its still until it plays (videoCtl decides when).
	if v := st.BackgroundVideo; st.BackgroundShow == model.BackgroundShowVideo && v != "" {
		if _, err := os.Stat(v); err == nil {
			if v != b.video {
				b.video, b.path = v, "\x00" // the image is shown again when back
				b.player.load(v)
				b.img.Image, b.img.Resource, b.img.File = nil, nil, app.VideoPoster(v)
				b.img.Show()
				b.img.Refresh()
			}
			return
		}
	}
	if b.video != "" {
		b.video = ""
		b.player.load("")
		b.img.Image = nil
	}
	if st.BackgroundImage == b.path {
		return
	}
	b.path = st.BackgroundImage
	if b.path != "" {
		if _, err := os.Stat(b.path); err == nil {
			b.img.File = b.path
			b.img.Resource = nil
			b.img.Show()
			b.img.Refresh()
			return
		}
	}
	b.img.Hide()
}

// ---------------------------------------------------------------- shadowed text

// shadowText is text drawn straight on the backdrop: always light, with a
// soft shadow so it reads on any image.
func shadowText(s string, size float32, style fyne.TextStyle) (*canvas.Text, *canvas.Text, fyne.CanvasObject) {
	fg := canvas.NewText(s, lightInk(0xff))
	sh := canvas.NewText(s, shadowInk(0x99))
	for _, t := range []*canvas.Text{fg, sh} {
		t.TextSize = size
		t.TextStyle = style
	}
	return fg, sh, container.New(&shadowLayout{}, sh, fg)
}

// shadowLayout offsets the first object (the shadow) by 1.5px.
type shadowLayout struct{}

func (shadowLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for i, o := range objs {
		off := float32(0)
		if i == 0 {
			off = 1.5
		}
		o.Move(fyne.NewPos(off, off))
		o.Resize(size)
	}
}

func (shadowLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	if len(objs) == 0 {
		return fyne.Size{}
	}
	return objs[len(objs)-1].MinSize().Add(fyne.NewSize(2, 2))
}

func setShadowText(fg, sh *canvas.Text, s string) {
	if fg.Text == s && sh.Color == color.Color(shadowInk(0x99)) {
		return
	}
	fg.Text, sh.Text = s, s
	sh.Color = shadowInk(0x99) // the accent may have changed
	if c, ok := fg.Color.(color.NRGBA); ok {
		fg.Color = lightInk(c.A)
	}
	fg.Refresh()
	sh.Refresh()
}

// ---------------------------------------------------------------- nav rail

// navButton is a round glass icon button: a switch in Home's docks and
// More's column. Flat, it is one of the rail's pages instead, on the
// rail's strips of glass: an icon over its name with no circle of its
// own, a dot under the icon while it is the page shown.
type navButton struct {
	widget.BaseWidget
	keyFocus
	icon     fyne.Resource
	label    string
	d        float32 // circle diameter
	selected bool
	hovered  bool
	onTap    func()
	onHover  func()    // optional, called when the pointer enters
	tips     *tipLayer // optional, with tip: a tooltip for a button with no caption
	tip      string
	fit      bool // as wide as its circle or caption (the dock's), not the rail's width
	flat     bool // a switch in a strip (see above)
	dimOff   bool // flat and off: dimmed, as the rail's pages but the one shown are
}

// A flat button's icon, and the room above it (the dot is under it).
const flatIcon, flatTop = 22, 6

func newNavButton(icon fyne.Resource, label string, onTap func()) *navButton {
	b := &navButton{icon: icon, label: label, onTap: onTap, d: navD}
	b.ExtendBaseWidget(b)
	return b
}

func (b *navButton) Tapped(*fyne.PointEvent) {
	if b.tips != nil {
		b.tips.hide(b)
	}
	b.onTap()
}
func (b *navButton) MouseIn(*desktop.MouseEvent) {
	if b.onHover != nil {
		b.onHover()
	}
	if b.tips != nil {
		b.tips.showFor(b, b.tip)
	}
	b.hovered = true
	b.Refresh()
}
func (b *navButton) MouseMoved(*desktop.MouseEvent) {}
func (b *navButton) MouseOut() {
	if b.tips != nil {
		b.tips.hide(b)
	}
	b.hovered = false
	b.Refresh()
}
func (b *navButton) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (b *navButton) setSelected(on bool) {
	if b.selected != on {
		b.selected = on
		b.Refresh()
	}
}

func (b *navButton) CreateRenderer() fyne.WidgetRenderer {
	b.focusable(b, func() string { return cmp.Or(b.label, b.tip) }, func() { b.Tapped(nil) })
	return focusRinged(&b.keyFocus, b.drawn(), 12)
}

func (b *navButton) drawn() fyne.WidgetRenderer {
	circle := canvas.NewCircle(panelFill())
	circle.StrokeWidth = 1
	img := canvas.NewImageFromResource(b.icon)
	img.FillMode = canvas.ImageFillContain
	lbl := canvas.NewText(b.label, withAlpha(tint(hex(0xf0ecf8)), 0xd0))
	lbl.TextSize = theme.CaptionTextSize()
	lbl.Alignment = fyne.TextAlignCenter
	r := &navRenderer{b: b, circle: circle, img: img, lbl: lbl, glow: canvas.NewRectangle(color.Transparent), dot: canvas.NewCircle(color.Transparent)}
	rounded(r.glow, 8)
	r.Refresh()
	return r
}

type navRenderer struct {
	b      *navButton
	circle *canvas.Circle
	img    *canvas.Image
	lbl    *canvas.Text
	glow   *canvas.Rectangle // flat: behind it all while pointed at
	dot    *canvas.Circle    // flat: under the icon while on
}

const navD = 40

// railStrips lays out the rail: the pages' strip at the top, and the
// strip of Block and Settings (not pages you work in) apart at the foot,
// placed so that Settings' icon is footMid() above the bottom, level with
// the dock buttons on Home. On a short window the foot keeps below the
// pages.
type railStrips struct {
	settings *navButton // in the foot strip, its last
	footTop  float32    // the foot strip's padding above its buttons
	footMid  func() float32
	moved    func() // after the strips are placed, if set
}

func (l railStrips) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	top, foot := objs[0], objs[1]
	top.Move(fyne.NewPos(0, 0))
	top.Resize(fyne.NewSize(size.Width, top.MinSize().Height))
	h := foot.MinSize().Height
	foot.Resize(fyne.NewSize(size.Width, h)) // lays its buttons out
	s := l.settings
	mid := l.footTop + s.Position().Y + s.circleMid(s.Size().Height)
	y := max(size.Height-l.footMid()-mid, top.MinSize().Height+theme.Padding())
	foot.Move(fyne.NewPos(0, y))
	if l.moved != nil {
		l.moved()
	}
}

func (l railStrips) MinSize(objs []fyne.CanvasObject) fyne.Size {
	a, b := objs[0].MinSize(), objs[1].MinSize()
	return fyne.NewSize(max(a.Width, b.Width), a.Height+theme.Padding()+b.Height)
}

func (r *navRenderer) Layout(size fyne.Size) {
	if r.b.flat {
		y := max((size.Height-r.MinSize().Height)/2, 0)
		x := (size.Width - flatIcon) / 2
		r.glow.Move(fyne.NewPos(1, y))
		r.glow.Resize(fyne.NewSize(size.Width-2, r.MinSize().Height))
		r.img.Move(fyne.NewPos(x, y+flatTop))
		r.img.Resize(fyne.NewSize(flatIcon, flatIcon))
		r.dot.Move(fyne.NewPos((size.Width-4)/2, y+flatTop+flatIcon+3))
		r.dot.Resize(fyne.NewSize(4, 4))
		r.lbl.Move(fyne.NewPos(0, y+flatTop+flatIcon+9))
		r.lbl.Resize(fyne.NewSize(size.Width, r.lbl.TextSize+2))
		return
	}
	d := r.b.d
	x := (size.Width - d) / 2
	y := max((size.Height-r.MinSize().Height)/2, 0) // taller than it needs (a dock row): in the middle
	pad := d * 0.27
	r.circle.Move(fyne.NewPos(x, y+2))
	r.circle.Resize(fyne.NewSize(d, d))
	r.img.Move(fyne.NewPos(x+pad, y+2+pad))
	r.img.Resize(fyne.NewSize(d-2*pad, d-2*pad))
	r.lbl.Move(fyne.NewPos(0, y+d+4))
	r.lbl.Resize(fyne.NewSize(size.Width, r.lbl.TextSize+2))
}

func (r *navRenderer) MinSize() fyne.Size {
	if r.b.flat {
		return fyne.NewSize(max(flatIcon+20, r.lbl.MinSize().Width+14), flatTop+flatIcon+9+r.lbl.TextSize+2+flatTop)
	}
	if r.b.label == "" { // named by a tooltip
		return fyne.NewSize(r.b.d+8, r.b.d+4)
	}
	w := float32(64)
	if r.b.fit {
		w = max(r.b.d+8, r.lbl.MinSize().Width+8)
	}
	return fyne.NewSize(w, r.b.d+r.lbl.TextSize+8)
}

// circleMid is how far below the button's top its circle's middle is,
// laid out h high.
func (b *navButton) circleMid(h float32) float32 {
	if b.flat { // its icon's middle
		return max((h-b.MinSize().Height)/2, 0) + flatTop + flatIcon/2
	}
	return max((h-b.MinSize().Height)/2, 0) + 2 + b.d/2
}

func (r *navRenderer) Refresh() {
	r.Layout(r.b.Size()) // a remade renderer is never laid out (see rowsRenderer)
	if r.b.flat {
		r.circle.Hide()
		r.glow.Show()
		r.dot.Show()
		r.glow.FillColor = color.Transparent
		if r.b.hovered {
			r.glow.FillColor = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x14}
		}
		r.dot.FillColor = color.Transparent
		if r.b.selected {
			r.dot.FillColor = theme.Color(theme.ColorNamePrimary)
		}
		r.img.Resource, r.lbl.Color = r.b.icon, withAlpha(tint(hex(0xf0ecf8)), 0xe8)
		if r.b.dimOff && !r.b.selected {
			r.img.Resource, r.lbl.Color = theme.NewDisabledResource(r.b.icon), cMuted()
		}
		r.glow.Refresh()
		r.dot.Refresh()
		r.img.Refresh()
		r.lbl.Refresh()
		return
	}
	r.glow.Hide()
	r.dot.Hide()
	switch {
	case r.b.selected:
		r.circle.FillColor = theme.Color(theme.ColorNamePrimary)
		r.circle.StrokeColor = color.NRGBA{R: 255, G: 255, B: 255, A: 0x55}
		r.img.Resource = theme.NewColoredResource(r.b.icon, theme.ColorNameForegroundOnPrimary)
	case r.b.hovered:
		r.circle.FillColor = tint(color.NRGBA{R: 60, G: 44, B: 82, A: 0xd8})
		r.circle.StrokeColor = panelStroke()
		r.img.Resource = r.b.icon
	default:
		r.circle.FillColor = panelFill()
		r.circle.StrokeColor = panelStroke()
		r.img.Resource = r.b.icon
	}
	r.circle.Refresh()
	r.img.Refresh()
	r.lbl.Refresh()
}

func (r *navRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.glow, r.circle, r.img, r.dot, r.lbl}
}
func (r *navRenderer) Destroy() {}
