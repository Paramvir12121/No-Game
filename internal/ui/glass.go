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

func panelFill() color.Color {
	return pick(variant(), color.NRGBA{R: 250, G: 248, B: 252, A: 0xc8}, color.NRGBA{R: 26, G: 18, B: 36, A: 0xbc})
}

func panelStroke() color.Color {
	return pick(variant(), color.NRGBA{A: 0x1a}, color.NRGBA{R: 255, G: 255, B: 255, A: 0x1e})
}

func tileFill() color.Color {
	return pick(variant(), color.NRGBA{R: 60, G: 40, B: 90, A: 0x10}, color.NRGBA{R: 255, G: 255, B: 255, A: 0x0e})
}

// glass wraps content in a frosted panel.
func glass(content fyne.CanvasObject) fyne.CanvasObject {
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
	return container.NewStack(blur, bg, container.New(layout.NewCustomPaddedLayout(8, 8, 10, 10), content))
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
	path     string
}

func newBackdrop() *backdrop {
	b := &backdrop{
		gradient: canvas.NewLinearGradient(hex(0x2a1b3f), hex(0x0f0b18), 160),
		glow:     canvas.NewRadialGradient(color.NRGBA{R: 0x9b, G: 0x6b, B: 0xd4, A: 0x55}, color.NRGBA{}),
		img:      &canvas.Image{FillMode: canvas.ImageFillCover, ScaleMode: canvas.ImageScaleSmooth},
		dim:      canvas.NewRectangle(color.NRGBA{A: 0x40}),
	}
	b.glow.CenterOffsetX, b.glow.CenterOffsetY = -0.25, 0.3
	b.img.Hide()
	b.obj = container.NewStack(b.gradient, b.glow, b.img, b.dim)
	return b
}

// apply shows the configured image, falling back to the gradient when the
// file is missing or unreadable.
func (b *backdrop) apply(st model.Settings) {
	b.dim.FillColor = color.NRGBA{A: uint8(st.BackgroundDim * 255 / 100)}
	b.dim.Refresh()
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
func shadowText(s string, size float32, bold bool) (*canvas.Text, *canvas.Text, fyne.CanvasObject) {
	fg := canvas.NewText(s, color.NRGBA{R: 0xfa, G: 0xf8, B: 0xff, A: 0xff})
	sh := canvas.NewText(s, color.NRGBA{A: 0x99})
	for _, t := range []*canvas.Text{fg, sh} {
		t.TextSize = size
		t.TextStyle.Bold = bold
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
}

func newNavButton(icon fyne.Resource, label string, onTap func()) *navButton {
	b := &navButton{icon: icon, label: label, onTap: onTap, d: navD}
	b.ExtendBaseWidget(b)
	return b
}

func (b *navButton) Tapped(*fyne.PointEvent) { b.onTap() }
func (b *navButton) MouseIn(*desktop.MouseEvent) {
	b.hovered = true
	b.Refresh()
}
func (b *navButton) MouseMoved(*desktop.MouseEvent) {}
func (b *navButton) MouseOut() {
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

func (r *navRenderer) Layout(size fyne.Size) {
	d := r.b.d
	x := (size.Width - d) / 2
	pad := d * 0.27
	r.circle.Move(fyne.NewPos(x, 2))
	r.circle.Resize(fyne.NewSize(d, d))
	r.img.Move(fyne.NewPos(x+pad, 2+pad))
	r.img.Resize(fyne.NewSize(d-2*pad, d-2*pad))
	r.lbl.Move(fyne.NewPos(0, d+4))
	r.lbl.Resize(fyne.NewSize(size.Width, r.lbl.TextSize+2))
}

func (r *navRenderer) MinSize() fyne.Size {
	if r.b.label == "" { // dock buttons have no caption
		return fyne.NewSize(r.b.d+8, r.b.d+4)
	}
	return fyne.NewSize(64, r.b.d+r.lbl.TextSize+8)
}

func (r *navRenderer) Refresh() {
	switch {
	case r.b.selected:
		r.circle.FillColor = theme.Color(theme.ColorNamePrimary)
		r.circle.StrokeColor = color.NRGBA{R: 255, G: 255, B: 255, A: 0x55}
		r.img.Resource = theme.NewColoredResource(r.b.icon, theme.ColorNameForegroundOnPrimary)
	case r.b.hovered:
		r.circle.FillColor = pick(variant(), color.NRGBA{R: 255, G: 255, B: 255, A: 0xe8}, color.NRGBA{R: 60, G: 44, B: 82, A: 0xd8})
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

// ---------------------------------------------------------------- layouts

// rightColumnLayout gives the second object a fixed width on the right and
// the first object the rest.
type rightColumnLayout struct{ width, gap float32 }

func (l rightColumnLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	if !objs[1].Visible() { // right column hidden: left gets everything
		objs[0].Move(fyne.NewPos(0, 0))
		objs[0].Resize(size)
		return
	}
	w := l.width
	if w > size.Width*0.6 {
		w = size.Width * 0.6
	}
	objs[0].Move(fyne.NewPos(0, 0))
	objs[0].Resize(fyne.NewSize(size.Width-w-l.gap, size.Height))
	objs[1].Move(fyne.NewPos(size.Width-w, 0))
	objs[1].Resize(fyne.NewSize(w, size.Height))
}

func (l rightColumnLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	a, b := objs[0].MinSize(), objs[1].MinSize()
	h := a.Height
	if b.Height > h {
		h = b.Height
	}
	return fyne.NewSize(a.Width+l.width+l.gap, h)
}
