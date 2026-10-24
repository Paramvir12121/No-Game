package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/sound"
)

// soundPlayer plays the ambient sounds and the timer's cues (sound.Player;
// tests use a fake).
type soundPlayer interface {
	Set(id string, v float64) error
	StopAll()
	Cue(sound.Cue) error
	SetLevels(master, chimes, music, sounds float64)
}

const (
	soundDefaultVol = 0.6
	soundTileW      = 58
	soundTileH      = 86
)

// soundsPanel is the dashboard's ambient sound mixer: a round button per
// sound that turns it on and off, and a volume slider under it. Several
// sounds can play at once. Volumes are remembered; sounds don't start by
// themselves when the app does.
type soundsPanel struct {
	u     *UI
	obj   fyne.CanvasObject
	tiles []*soundTile
	stop  *widget.Button
}

type soundTile struct {
	info   sound.Info
	btn    *soundButton
	slider *widget.Slider
	vol    float64
}

func (p *dashPage) buildSounds() fyne.CanvasObject {
	sp := &soundsPanel{u: p.u}
	p.sounds = sp
	vols := map[string]float64{}
	p.u.svc.LoadPref("sounds.volume", &vols)

	grid := container.NewGridWrap(fyne.NewSize(soundTileW, soundTileH))
	for _, info := range sound.Catalog {
		t := &soundTile{info: info, vol: soundDefaultVol}
		if v, ok := vols[info.ID]; ok {
			t.vol = v
		}
		t.btn = newSoundButton(info.ID, func() { sp.toggle(t) })
		name := canvas.NewText(info.Name, cInk())
		name.TextSize = theme.CaptionTextSize()
		name.TextStyle.Bold = true
		name.Alignment = fyne.TextAlignCenter
		t.btn.name = name
		t.slider = widget.NewSlider(0, 1)
		t.slider.Step = 0.01
		t.slider.Value = t.vol
		t.slider.OnChanged = func(v float64) { sp.setVolume(t, v) }
		t.slider.OnChangeEnded = func(float64) { sp.save() }
		sp.tiles = append(sp.tiles, t)
		grid.Add(container.New(vstack{gap: 1}, container.NewCenter(t.btn), name, t.slider))
	}

	title := panelTitle("Sounds")
	sp.stop = widget.NewButtonWithIcon("Stop all", theme.MediaStopIcon(), sp.stopAll)
	sp.stop.Importance = widget.LowImportance
	sp.stop.Disable()
	// One row of sounds is the least it shows; it scrolls to the rest.
	minRows := canvas.NewRectangle(color.Transparent)
	minRows.SetMinSize(fyne.NewSize(2*soundTileW, soundTileH))
	body := container.NewStack(minRows, container.NewVScroll(grid))
	sp.obj = glassTop(container.NewBorder(container.NewBorder(nil, nil, nil, sp.stop, title), nil, nil, nil, body), boardPadTop)
	return sp.obj
}

// toggle turns a sound on at its volume, or off.
func (sp *soundsPanel) toggle(t *soundTile) {
	if t.btn.on {
		sp.play(t, false)
		return
	}
	if t.vol < 0.05 { // a sound turned all the way down comes back audible
		t.vol = soundDefaultVol
		t.slider.SetValue(t.vol)
	}
	sp.play(t, true)
}

// setVolume follows the slider; moving it up starts the sound, and all the
// way down stops it.
func (sp *soundsPanel) setVolume(t *soundTile, v float64) {
	t.vol = v
	switch {
	case v == 0 && t.btn.on:
		sp.play(t, false)
	case v > 0 && !t.btn.on:
		sp.play(t, true)
	case t.btn.on:
		showErr(sp.u.w, sp.u.sound.Set(t.info.ID, v))
	}
}

func (sp *soundsPanel) play(t *soundTile, on bool) {
	v := 0.0
	if on {
		v = t.vol
	}
	if err := sp.u.sound.Set(t.info.ID, v); err != nil {
		showErr(sp.u.w, err)
		on = false
	}
	t.btn.setOn(on)
	sp.updateStop()
}

func (sp *soundsPanel) stopAll() {
	sp.u.sound.StopAll()
	for _, t := range sp.tiles {
		t.btn.setOn(false)
	}
	sp.updateStop()
}

func (sp *soundsPanel) updateStop() {
	for _, t := range sp.tiles {
		if t.btn.on {
			sp.stop.Enable()
			return
		}
	}
	sp.stop.Disable()
}

func (sp *soundsPanel) save() {
	vols := map[string]float64{}
	for _, t := range sp.tiles {
		vols[t.info.ID] = t.vol
	}
	showErr(sp.u.w, sp.u.svc.SavePref("sounds.volume", vols))
}

// refreshTheme redraws icons and names in the current theme's colours.
func (sp *soundsPanel) refreshTheme() {
	for _, t := range sp.tiles {
		if t.btn.name.Color == cInk() {
			return
		}
		t.btn.name.Color = cInk()
		t.btn.name.Refresh()
		t.btn.Refresh()
	}
}

// ---------------------------------------------------------------- button

// soundButton is a sound's round icon button: glass when off, filled with
// the accent and ringed with a glow when on.
type soundButton struct {
	widget.BaseWidget
	id      string
	name    *canvas.Text
	on      bool
	hovered bool
	onTap   func()
}

const soundBtnD = 34

func newSoundButton(id string, onTap func()) *soundButton {
	b := &soundButton{id: id, onTap: onTap}
	b.ExtendBaseWidget(b)
	return b
}

func (b *soundButton) setOn(on bool) {
	if b.on != on {
		b.on = on
		b.Refresh()
	}
}

func (b *soundButton) Tapped(*fyne.PointEvent)        { b.onTap() }
func (b *soundButton) Cursor() desktop.Cursor         { return desktop.PointerCursor }
func (b *soundButton) MouseMoved(*desktop.MouseEvent) {}
func (b *soundButton) MouseIn(*desktop.MouseEvent) {
	b.hovered = true
	b.Refresh()
}
func (b *soundButton) MouseOut() {
	b.hovered = false
	b.Refresh()
}

func (b *soundButton) CreateRenderer() fyne.WidgetRenderer {
	glow := canvas.NewCircle(color.Transparent)
	glow.StrokeWidth = 2
	circle := canvas.NewCircle(panelFill())
	circle.StrokeWidth = 1
	img := canvas.NewImageFromResource(nil)
	img.FillMode = canvas.ImageFillContain
	r := &soundButtonRenderer{b: b, glow: glow, circle: circle, img: img}
	r.Refresh()
	return r
}

type soundButtonRenderer struct {
	b      *soundButton
	glow   *canvas.Circle
	circle *canvas.Circle
	img    *canvas.Image
	color  color.Color // the icon's colour, to rebuild it only on change
}

func (r *soundButtonRenderer) Layout(size fyne.Size) {
	d := float32(soundBtnD)
	x, y := (size.Width-d)/2, (size.Height-d)/2
	r.glow.Move(fyne.NewPos(x-2, y-2))
	r.glow.Resize(fyne.NewSize(d+4, d+4))
	r.circle.Move(fyne.NewPos(x, y))
	r.circle.Resize(fyne.NewSize(d, d))
	pad := d * 0.24
	r.img.Move(fyne.NewPos(x+pad, y+pad))
	r.img.Resize(fyne.NewSize(d-2*pad, d-2*pad))
}

func (r *soundButtonRenderer) MinSize() fyne.Size { return fyne.NewSize(soundBtnD+6, soundBtnD+6) }

func (r *soundButtonRenderer) Refresh() {
	r.Layout(r.b.Size()) // a remade renderer is never laid out (see rowsRenderer)
	ink := cInk()
	switch {
	case r.b.on:
		r.circle.FillColor = theme.Color(theme.ColorNamePrimary)
		r.circle.StrokeColor = color.NRGBA{R: 255, G: 255, B: 255, A: 0x66}
		r.glow.StrokeColor = tint(color.NRGBA{R: 0xb4, G: 0x8c, B: 0xff, A: 0xb0})
		ink = theme.Color(theme.ColorNameForegroundOnPrimary)
	case r.b.hovered:
		r.circle.FillColor = pick(variant(), color.NRGBA{R: 255, G: 255, B: 255, A: 0xe8}, tint(color.NRGBA{R: 60, G: 44, B: 82, A: 0xd8}))
		r.circle.StrokeColor = panelStroke()
		r.glow.StrokeColor = color.Transparent
	default:
		r.circle.FillColor = tileFill()
		r.circle.StrokeColor = panelStroke()
		r.glow.StrokeColor = color.Transparent
	}
	if r.color != ink {
		r.color = ink
		r.img.Resource = soundIcon(r.b.id, ink)
		r.img.Refresh()
	}
	r.glow.Refresh()
	r.circle.Refresh()
}

func (r *soundButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.glow, r.circle, r.img}
}
func (r *soundButtonRenderer) Destroy() {}
