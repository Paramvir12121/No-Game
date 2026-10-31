package ui

import (
	"image/color"
	"os"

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

// The window is a backdrop (background image or gradient, plus a dim layer).
// Home's panels float on it as frosted glass, a window onto the scene; they
// are registered so a theme or appearance change can recolor them in place.
// Everything else is solid: pages, their cards, sheets, dialogs and popups
// sit on the "blue hour" ink below, so that a page reads the same whatever
// the background, and the scene belongs to Home.

const glassRadius = 12

// The ink: fixed, not tinted by the accent (they are the night the scene
// is seen from).
var (
	inkGround  = hex(0x141821)                                   // a page's ground: Block and Settings' panel, the veil over the scene
	inkSurface = hex(0x1c2230)                                   // a page's panels and cards
	inkRaised  = hex(0x252c3c)                                   // what floats over them: dialogs, menus, the Undo bar
	inkButton  = hex(0x30384c)                                   // a button, above any of them
	inkField   = hex(0x161b26)                                   // a field, set into them
	inkLine    = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x0c} // the edge of what floats (a card's step from the ground is edge enough)
)

// solid is a page's panel or card: the ink surface, nothing blurred.
func solid(content fyne.CanvasObject) fyne.CanvasObject { return solidPad(content, 8, 8, 10, 10) }

// solidPad is solid with chosen inner padding (top, bottom, left, right).
func solidPad(content fyne.CanvasObject, top, bottom, left, right float32) fyne.CanvasObject {
	return inked(inkSurface, nil, content, top, bottom, left, right)
}

// raisedPad is a panel floating over the others (a menu, the Undo bar),
// with chosen inner padding.
func raisedPad(content fyne.CanvasObject, top, bottom, left, right float32) fyne.CanvasObject {
	return inked(inkRaised, inkLine, content, top, bottom, left, right)
}

// inked is content on a rounded panel of fill, edged with edge (nil: none).
func inked(fill, edge color.Color, content fyne.CanvasObject, top, bottom, left, right float32) fyne.CanvasObject {
	bg := canvas.NewRectangle(fill)
	bg.CornerRadius = glassRadius
	if edge != nil {
		bg.StrokeColor, bg.StrokeWidth = edge, 1
	}
	return container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(top, bottom, left, right), content))
}

var (
	glassFills []*canvas.Rectangle
	glassBlurs []*canvas.Blur
	tileFills  []*canvas.Rectangle
	blurOn     = true
)

func panelFill() color.Color {
	return tint(color.NRGBA{R: 26, G: 18, B: 36, A: 0xbc})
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
	blur.CornerRadius = glassRadius
	if !blurOn {
		blur.Hide()
	}
	bg := canvas.NewRectangle(panelFill())
	bg.CornerRadius = glassRadius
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
	bg.CornerRadius = 8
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
	veil     *canvas.Rectangle // the ink over the scene on every page but Home (veiled)
	path     string
	player   *videoPlayer // a background video, on img (videobg.go)
	video    string       // the video loaded
}

func newBackdrop() *backdrop {
	b := &backdrop{
		gradient: canvas.NewLinearGradient(nil, nil, 160),
		glow:     canvas.NewRadialGradient(nil, color.NRGBA{}),
		img:      &canvas.Image{FillMode: canvas.ImageFillCover, ScaleMode: canvas.ImageScaleSmooth},
		dim:      canvas.NewRectangle(color.NRGBA{A: 0x40}),
		veil:     canvas.NewRectangle(withAlpha(inkGround, 0xd6)),
	}
	b.veil.Hide()
	b.glow.CenterOffsetX, b.glow.CenterOffsetY = -0.25, 0.3
	b.recolor()
	b.img.Hide()
	b.player = newVideoPlayer(b.img)
	b.obj = container.NewStack(b.gradient, b.glow, b.img, b.dim, b.veil)
	return b
}

// veiled draws the ink almost over the scene behind a page, where it would
// only compete with the page's work, or takes it away (Home: the scene is
// its own).
func (b *backdrop) veiled(on bool) {
	if on == b.veil.Visible() {
		return
	}
	if on {
		b.veil.Show()
	} else {
		b.veil.Hide()
	}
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
	fg := canvas.NewText(s, color.NRGBA{R: 0xfa, G: 0xf8, B: 0xff, A: 0xff})
	sh := canvas.NewText(s, color.NRGBA{A: 0x99})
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
	if fg.Text == s {
		return
	}
	fg.Text, sh.Text = s, s
	fg.Refresh()
	sh.Refresh()
}

// ---------------------------------------------------------------- nav rail

// navButton is a round glass icon button in the left rail.
type navButton struct {
	widget.BaseWidget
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
}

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
	circle := canvas.NewCircle(panelFill())
	circle.StrokeWidth = 1
	img := canvas.NewImageFromResource(b.icon)
	img.FillMode = canvas.ImageFillContain
	lbl := canvas.NewText(b.label, color.NRGBA{R: 0xf0, G: 0xec, B: 0xf8, A: 0xd0})
	lbl.TextSize = theme.CaptionTextSize()
	lbl.Alignment = fyne.TextAlignCenter
	r := &navRenderer{b: b, circle: circle, img: img, lbl: lbl}
	r.Refresh()
	return r
}

type navRenderer struct {
	b      *navButton
	circle *canvas.Circle
	img    *canvas.Image
	lbl    *canvas.Text
}

const navD = 40

// railLayout stacks the page buttons from the top, as a VBox does, and
// puts the last feet of them apart at the foot: Block and Settings, which
// aren't pages you work in. The last one's middle is footMid() above the
// bottom, level with the dock buttons on Home; the others stack above it.
type railLayout struct {
	feet    int
	footMid func() float32
}

func (l railLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	if len(objs) == 0 {
		return
	}
	feet := min(l.feet, len(objs))
	top, foot := objs[:len(objs)-feet], objs[len(objs)-feet:]
	y := float32(0)
	for _, o := range top {
		h := o.MinSize().Height
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, h))
		y += h + theme.Padding()
	}
	// From the last one up; on a short window they keep below the pages.
	at := make([]float32, len(foot))
	bottom := size.Height - l.footMid()
	for i := len(foot) - 1; i >= 0; i-- {
		h := foot[i].MinSize().Height
		if i == len(foot)-1 {
			at[i] = bottom - h/2
		} else {
			at[i] = at[i+1] - theme.Padding() - h
		}
	}
	shift := max(y-at[0], 0)
	for i, o := range foot {
		o.Move(fyne.NewPos(0, at[i]+shift))
		o.Resize(fyne.NewSize(size.Width, o.MinSize().Height))
	}
}

func (l railLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for i, o := range objs {
		m := o.MinSize()
		s.Width = max(s.Width, m.Width)
		s.Height += m.Height
		if i > 0 {
			s.Height += theme.Padding()
		}
	}
	return s
}

func (r *navRenderer) Layout(size fyne.Size) {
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
	return max((h-b.MinSize().Height)/2, 0) + 2 + b.d/2
}

func (r *navRenderer) Refresh() {
	r.Layout(r.b.Size()) // a remade renderer is never laid out (see rowsRenderer)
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
	return []fyne.CanvasObject{r.circle, r.img, r.lbl}
}
func (r *navRenderer) Destroy() {}
