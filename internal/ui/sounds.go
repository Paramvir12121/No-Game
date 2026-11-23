package ui

import (
	"errors"
	"fmt"
	"image/color"
	"math"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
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
	soundCols       = 4  // tiles to a row
	soundTileH      = 28 // a tile's height
	soundNameW      = 96 // a mixer line's name and icon
	soundPctW       = 34 // a mixer line's percentage
	soundMixGap     = 10 // between the mixes and the sounds
)

// soundsPanel is the dashboard's ambient sound mixer. Each sound is a
// tile, four to a row, that turns it on and off and glows while on; each
// sound on gets a volume slider under the tiles (the width of the panel,
// or half of it, two to a line, once three or more play, so the panel
// stays short), above the level of all of them (Settings' Sounds volume). The mixes over the tiles,
// the app's and the ones saved, play several sounds at once. Volumes and
// saved mixes are remembered; sounds don't start by themselves when the
// app does.
type soundsPanel struct {
	u        *UI
	obj      fyne.CanvasObject
	tiles    []*soundTile
	stop     *kbButton
	saveMix  *kbButton       // on while sounds play
	mixer    *fyne.Container // the sliders of the sounds playing
	chips    *fyne.Container
	mixChips []*mixChip
	mixes    []sound.Mix // the app's and the user's, in their order
	level    *widget.Slider
	levelPct *canvas.Text
}

type soundTile struct {
	info    sound.Info
	btn     *soundButton
	row     *fyne.Container // its line under the tiles, shown while it plays
	rowIcon *canvas.Image
	rowName *canvas.Text
	rowEnd  *iconLine // the icon and name: the icon alone two to a line
	slider  *widget.Slider
	pct     *canvas.Text
	vol     float64
}

// mixChip is a mix on the row of mixes (chip is what is shown).
type mixChip struct {
	chip *listChip
	mix  sound.Mix
}

func (p *dashPage) buildSounds() fyne.CanvasObject {
	sp := &soundsPanel{u: p.u}
	p.sounds = sp
	vols := map[string]float64{}
	p.u.svc.LoadPref("sounds.volume", &vols)
	sp.loadMixes()

	var tiles, rows []fyne.CanvasObject
	sp.mixer = container.New(&mixerLayout{})
	for _, info := range sound.Catalog {
		t := &soundTile{info: info, vol: soundDefaultVol}
		if v, ok := vols[info.ID]; ok {
			t.vol = v
		}
		t.btn = newSoundButton(info.ID, info.Name, func() { sp.toggle(t) })
		t.slider = widget.NewSlider(0, 1)
		t.slider.Step = 0.01
		t.slider.Value = t.vol
		t.slider.OnChanged = func(v float64) { sp.setVolume(t, v) }
		t.slider.OnChangeEnded = func(float64) { sp.save() }
		t.pct = mixerText(pctOf(t.vol), fyne.TextAlignTrailing)
		t.rowIcon = canvas.NewImageFromResource(soundIcon(info.ID, cMuted()))
		t.row, t.rowName, t.rowEnd = mixerRow(t.rowIcon, info.Name, t.slider, t.pct)
		t.row.Hide()
		sp.tiles = append(sp.tiles, t)
		tiles = append(tiles, t.btn)
		sp.mixer.Add(t.row)
	}

	// All sounds: Settings → Volume's Sounds, heard as it moves and saved
	// when it is let go.
	sp.level = widget.NewSlider(0, 100)
	sp.level.Step = 5
	sp.levelPct = mixerText("", fyne.TextAlignTrailing)
	sp.level.OnChanged = func(x float64) {
		sp.showLevel(int(x))
		st := sp.u.svc.Settings()
		st.VolumeSounds = int(x)
		sp.u.applyVolume(st)
	}
	sp.level.OnChangeEnded = func(x float64) {
		st := sp.u.svc.Settings()
		if st.VolumeSounds == int(x) {
			return
		}
		st.VolumeSounds = int(x)
		showErr(sp.u.w, sp.u.svc.SaveSettings(st, ""))
	}
	allIcon := canvas.NewImageFromResource(theme.VolumeUpIcon())
	all, _, _ := mixerRow(allIcon, "All sounds", sp.level, sp.levelPct)
	rows = append(rows, sp.mixer, all)
	sp.refreshLevel()

	sp.chips = container.NewHBox()
	sp.buildChips()

	title := panelTitle("Sounds")
	sp.stop = newButtonWithIcon("Stop all", theme.MediaStopIcon(), sp.stopAll)
	sp.stop.Importance = widget.LowImportance
	sp.stop.Disable()
	sp.saveMix = newButtonWithIcon("Save mix", theme.ContentAddIcon(), sp.askSaveMix)
	sp.saveMix.Importance = widget.LowImportance
	sp.saveMix.Disable()
	sp.chips.Layout = &wrapLayout{gap: 5, changed: sp.refit}
	grid := container.New(&soundGrid{}, tiles...)
	pad := theme.InnerPadding() // the tiles' edges under the title's text
	body := container.New(layout.NewCustomPaddedLayout(2, 4, pad-4, pad-4),
		container.New(vstack{gap: soundMixGap, top: true}, sp.chips,
			container.New(vstack{gap: 6, top: true}, grid, container.New(vstack{gap: 0}, rows...))))
	head := container.NewBorder(nil, nil, nil, container.NewHBox(sp.saveMix, sp.stop), title)
	sp.obj = glassTop(container.NewBorder(head, nil, nil, nil, body), titledPadTop)
	return sp.obj
}

// mixerRow is a line under the tiles: an icon and a name, a slider and
// its percentage. It returns the name and the end that holds it, to show
// the icon alone.
func mixerRow(icon *canvas.Image, name string, s *widget.Slider, pct *canvas.Text) (*fyne.Container, *canvas.Text, *iconLine) {
	icon.FillMode = canvas.ImageFillContain
	icon.SetMinSize(fyne.NewSize(14, 14))
	label := mixerText(name, fyne.TextAlignLeading)
	h := s.MinSize().Height
	end := &iconLine{w: soundNameW, h: h}
	left := container.New(end, icon, label)
	right := container.New(&iconLine{w: soundPctW, h: h}, pct)
	return container.NewBorder(nil, nil, left, right, s), label, end
}

// iconLine lays out a mixer line's end, w wide and h tall: an icon then
// text (or the text alone), centred on the line. Short, it is the icon's
// width and shows no text.
type iconLine struct {
	w, h  float32
	short bool
}

func (l *iconLine) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	x := float32(0)
	for _, o := range objs {
		m := o.MinSize()
		w := m.Width
		if _, text := o.(*canvas.Text); text {
			w = max(size.Width-x, 0)
		}
		o.Move(fyne.NewPos(x, (size.Height-m.Height)/2))
		o.Resize(fyne.NewSize(w, m.Height))
		x += m.Width + 8
	}
}

func (l *iconLine) MinSize(objs []fyne.CanvasObject) fyne.Size {
	if l.short && len(objs) > 0 {
		return fyne.NewSize(objs[0].MinSize().Width+4, l.h)
	}
	return fyne.NewSize(l.w, l.h)
}

// mixerLayout stacks the sliders of the sounds playing, one to a line, or
// two to a line once there are three or more.
type mixerLayout struct{}

const mixerGap = 12 // between two sliders on a line

func mixerShown(objs []fyne.CanvasObject) []fyne.CanvasObject {
	var on []fyne.CanvasObject
	for _, o := range objs {
		if o.Visible() {
			on = append(on, o)
		}
	}
	return on
}

func mixerCols(n int) int {
	if n > 2 {
		return 2
	}
	return 1
}

func (mixerLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	on := mixerShown(objs)
	cols := mixerCols(len(on))
	w := (size.Width - mixerGap*float32(cols-1)) / float32(cols)
	y := float32(0)
	for i, o := range on {
		h := o.MinSize().Height
		o.Move(fyne.NewPos(float32(i%cols)*(w+mixerGap), y))
		o.Resize(fyne.NewSize(w, h))
		if i%cols == cols-1 {
			y += h
		}
	}
}

func (mixerLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	on := mixerShown(objs)
	if len(on) == 0 {
		return fyne.Size{}
	}
	cols := mixerCols(len(on))
	m := on[0].MinSize()
	rows := (len(on) + cols - 1) / cols
	return fyne.NewSize(m.Width*float32(cols)+mixerGap*float32(cols-1), m.Height*float32(rows))
}

func mixerText(text string, align fyne.TextAlign) *canvas.Text {
	t := canvas.NewText(text, cMuted())
	t.TextSize = theme.CaptionTextSize() + 1
	t.Alignment = align
	return t
}

func pctOf(v float64) string { return fmt.Sprintf("%d%%", int(math.Round(v*100))) }

// toggle turns a sound on at its volume, or off.
func (sp *soundsPanel) toggle(t *soundTile) {
	if t.btn.on {
		sp.play(t, false)
		return
	}
	if t.vol < 0.05 { // a sound turned all the way down comes back audible
		sp.setSlider(t, soundDefaultVol)
	}
	sp.play(t, true)
}

// setSlider shows v on t's slider without acting on it.
func (sp *soundsPanel) setSlider(t *soundTile, v float64) {
	t.vol = v
	t.slider.Value = v
	t.slider.Refresh()
	t.pct.Text = pctOf(v)
	t.pct.Refresh()
}

// setVolume follows a slider; all the way down stops the sound.
func (sp *soundsPanel) setVolume(t *soundTile, v float64) {
	t.vol = v
	t.pct.Text = pctOf(v)
	t.pct.Refresh()
	switch {
	case v == 0 && t.btn.on:
		sp.play(t, false)
	case v > 0 && !t.btn.on:
		sp.play(t, true)
	case t.btn.on:
		showErr(sp.u.w, sp.u.sound.Set(t.info.ID, v))
	}
	sp.markMix()
}

// play turns t on at its volume, or off; it reports whether it is on.
func (sp *soundsPanel) play(t *soundTile, on bool) bool {
	v := 0.0
	if on {
		v = t.vol
	}
	if err := sp.u.sound.Set(t.info.ID, v); err != nil {
		showErr(sp.u.w, err)
		on = false
	}
	t.btn.setOn(on)
	sp.showRow(t, on)
	sp.updateStop()
	sp.markMix()
	return on
}

// showRow shows or hides t's line under the tiles; the panel takes its
// new height.
func (sp *soundsPanel) showRow(t *soundTile, on bool) {
	if t.row.Visible() == on {
		return
	}
	if on {
		t.row.Show()
	} else {
		t.row.Hide()
	}
	// Two to a line, the names go: the icons say which is which.
	short := len(mixerShown(sp.mixer.Objects)) > 2
	for _, t := range sp.tiles {
		if t.rowEnd.short != short {
			t.rowEnd.short = short
			if short {
				t.rowName.Hide()
			} else {
				t.rowName.Show()
			}
			t.row.Refresh()
		}
	}
	sp.obj.Refresh()
	sp.refit()
}

// refit lets the board give the panel the height it now needs.
func (sp *soundsPanel) refit() {
	if d := sp.u.dash; d != nil && d.board != nil {
		d.board.refit()
	}
}

func (sp *soundsPanel) stopAll() {
	sp.u.sound.StopAll()
	for _, t := range sp.tiles {
		t.btn.setOn(false)
		sp.showRow(t, false)
	}
	sp.updateStop()
	sp.markMix()
}

// updateStop enables Stop all and Save mix while sounds play.
func (sp *soundsPanel) updateStop() {
	on := len(sp.playing()) > 0
	enable(sp.stop, on)
	enable(sp.saveMix, on)
}

func (sp *soundsPanel) save() {
	vols := map[string]float64{}
	for _, t := range sp.tiles {
		vols[t.info.ID] = t.vol
	}
	showErr(sp.u.w, sp.u.svc.SavePref("sounds.volume", vols))
}

// refreshLevel shows Settings' Sounds volume on All sounds.
func (sp *soundsPanel) refreshLevel() {
	n := sp.u.svc.Settings().VolumeSounds
	if sp.level.Value != float64(n) {
		sp.level.Value = float64(n)
		sp.level.Refresh()
	}
	sp.showLevel(n)
}

func (sp *soundsPanel) showLevel(n int) {
	if t := fmt.Sprintf("%d%%", n); sp.levelPct.Text != t {
		sp.levelPct.Text = t
		sp.levelPct.Refresh()
	}
}

// refresh follows the settings: the theme's colours and the level of all
// sounds.
func (sp *soundsPanel) refresh() {
	sp.refreshLevel()
	for _, t := range sp.tiles {
		if t.pct.Color == cMuted() {
			break
		}
		t.pct.Color = cMuted()
		t.rowIcon.Resource = soundIcon(t.info.ID, cMuted())
		t.rowIcon.Refresh()
		t.btn.Refresh()
	}
}

// ---------------------------------------------------------------- mixes

// buildChips lays out the mixes, as many to a row as fit. Each one's
// menu (a right click) deletes it, and brings back the app's own mixes
// once some are gone; with none left, a button does.
func (sp *soundsPanel) buildChips() {
	sp.mixChips = nil
	var objs []fyne.CanvasObject
	for _, m := range sp.mixes {
		c := &mixChip{chip: newListChip(nil, m.Name, -1, func() { sp.playMix(m) }), mix: m}
		c.chip.slim = true
		c.chip.tips, c.chip.tip = sp.u.tips, "Right-click to delete"
		c.chip.menu = func() *fyne.Menu {
			items := []*fyne.MenuItem{fyne.NewMenuItem("Delete mix", func() { sp.deleteMix(m.Name) })}
			if len(sp.missingMixes()) > 0 {
				items = append(items, fyne.NewMenuItem("Bring back the mixes that come with No-Game", sp.restoreMixes))
			}
			return fyne.NewMenu("", items...)
		}
		sp.mixChips = append(sp.mixChips, c)
		objs = append(objs, c.chip)
	}
	if len(sp.mixes) == 0 {
		back := newListChip(theme.ContentUndoIcon(), "Bring back the mixes", -1, sp.restoreMixes)
		back.slim = true
		objs = append(objs, back)
	}
	sp.chips.Objects = objs
	sp.chips.Refresh()
	sp.markMix()
}

// loadMixes reads the mixes: as kept, or at first the app's (after them
// any saved before the app's could be deleted).
func (sp *soundsPanel) loadMixes() {
	if sp.u.svc.LoadPref(mixesPref, &sp.mixes) {
		return
	}
	sp.mixes = append([]sound.Mix(nil), sound.Mixes...)
	var old []sound.Mix
	sp.u.svc.LoadPref("sounds.mixes", &old)
	for _, m := range old {
		if sp.mixIndex(m.Name) < 0 {
			sp.mixes = append(sp.mixes, m)
		}
	}
}

// mixesPref keeps every mix, the app's and the user's, in their order.
const mixesPref = "sounds.mixlist"

// missingMixes are the app's own mixes deleted.
func (sp *soundsPanel) missingMixes() []sound.Mix {
	var out []sound.Mix
	for _, m := range sound.Mixes {
		if sp.mixIndex(m.Name) < 0 {
			out = append(out, m)
		}
	}
	return out
}

// restoreMixes brings back the app's mixes deleted, each where it came in
// the app's order.
func (sp *soundsPanel) restoreMixes() {
	mixes := append([]sound.Mix(nil), sp.mixes...)
	for i, m := range sound.Mixes {
		if sp.mixIndex(m.Name) < 0 {
			at := min(i, len(mixes))
			mixes = append(mixes[:at], append([]sound.Mix{m}, mixes[at:]...)...)
		}
	}
	sp.setMixes(mixes)
}

// playing is the sounds on, at their volumes.
func (sp *soundsPanel) playing() map[string]float64 {
	on := map[string]float64{}
	for _, t := range sp.tiles {
		if t.btn.on {
			on[t.info.ID] = t.vol
		}
	}
	return on
}

// sameMix reports whether a and b are the same sounds at the same volumes.
func sameMix(a, b map[string]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for id, v := range a {
		w, ok := b[id]
		if !ok || math.Abs(v-w) > 0.005 {
			return false
		}
	}
	return true
}

// markMix fills in the chip of the mix playing, if one is.
func (sp *soundsPanel) markMix() {
	on := sp.playing()
	for _, c := range sp.mixChips {
		if sel := len(on) > 0 && sameMix(on, c.mix.Vols); sel != c.chip.selected {
			c.chip.selected = sel
			c.chip.Refresh()
		}
	}
}

// playMix plays m's sounds at its volumes, and only them.
func (sp *soundsPanel) playMix(m sound.Mix) {
	for _, t := range sp.tiles {
		if _, in := m.Vols[t.info.ID]; !in && t.btn.on {
			sp.play(t, false)
		}
	}
	for _, t := range sp.tiles {
		v, in := m.Vols[t.info.ID]
		if !in {
			continue
		}
		sp.setSlider(t, v)
		if t.btn.on {
			showErr(sp.u.w, sp.u.sound.Set(t.info.ID, v))
		} else if !sp.play(t, true) {
			break // no sound to be had: one error is enough
		}
	}
	sp.save()
	sp.markMix()
}

// askSaveMix saves the sounds playing as a mix, under a name asked for,
// last in the list. A mix of the same name is replaced where it is.
func (sp *soundsPanel) askSaveMix() {
	on := sp.playing()
	if len(on) == 0 {
		showInfo("Save mix", "Turn on the sounds for the mix first, at the volumes you like, then save them.", sp.u.w)
		return
	}
	e := newEntry()
	e.SetPlaceHolder("Late night, Study room…")
	m := newForm("Save mix", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Name", e)}, nil, sp.u.w)
	m.check = func() error {
		name := strings.TrimSpace(e.Text)
		if name == "" {
			return errors.New("give the mix a name")
		}
		mix := sound.Mix{Name: name, Vols: on}
		mixes := append([]sound.Mix(nil), sp.mixes...)
		if i := sp.mixIndex(name); i >= 0 {
			mixes[i] = mix
		} else {
			mixes = append(mixes, mix)
		}
		if err := sp.u.svc.SavePref(mixesPref, mixes); err != nil {
			return err
		}
		sp.mixes = mixes
		sp.buildChips()
		return nil
	}
	m.Show()
}

func (sp *soundsPanel) mixIndex(name string) int {
	for i, m := range sp.mixes {
		if strings.EqualFold(m.Name, name) {
			return i
		}
	}
	return -1
}

// deleteMix deletes the mix name (one of the app's too), with Undo.
func (sp *soundsPanel) deleteMix(name string) {
	i := sp.mixIndex(name)
	if i < 0 {
		return
	}
	m := sp.mixes[i]
	sp.setMixes(append(append([]sound.Mix(nil), sp.mixes[:i]...), sp.mixes[i+1:]...))
	sp.u.toast.offer(undoAction{noun: "mix", verb: "Deleted", id: int64(i), title: m.Name, undo: func() {
		if sp.mixIndex(m.Name) >= 0 {
			return // saved or brought back since
		}
		at := min(i, len(sp.mixes))
		sp.setMixes(append(append(append([]sound.Mix(nil), sp.mixes[:at]...), m), sp.mixes[at:]...))
	}}, nil)
}

func (sp *soundsPanel) setMixes(mixes []sound.Mix) {
	if err := sp.u.svc.SavePref(mixesPref, mixes); err != nil {
		showErr(sp.u.w, err)
		return
	}
	sp.mixes = mixes
	sp.buildChips()
}

// ---------------------------------------------------------------- tiles

// soundGrid lays the tiles out soundCols to a row, as wide as there is
// room for.
type soundGrid struct{}

const soundGap = 5

func (soundGrid) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	w := (size.Width - soundGap*(soundCols-1)) / soundCols
	for i, o := range objs {
		col, row := i%soundCols, i/soundCols
		o.Move(fyne.NewPos(float32(col)*(w+soundGap), float32(row)*(soundTileH+soundGap)))
		o.Resize(fyne.NewSize(w, soundTileH))
	}
}

func (soundGrid) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var w float32
	for _, o := range objs {
		w = max(w, o.MinSize().Width)
	}
	rows := (len(objs) + soundCols - 1) / soundCols
	return fyne.NewSize(w*soundCols+soundGap*(soundCols-1), float32(rows)*soundTileH+soundGap*float32(max(rows-1, 0)))
}

// soundButton is a sound's tile: its icon and name on glass when off;
// filled with the accent and glowing when on.
type soundButton struct {
	widget.BaseWidget
	keyFocus
	id, name string
	on       bool
	hovered  bool
	onTap    func()
}

func newSoundButton(id, name string, onTap func()) *soundButton {
	b := &soundButton{id: id, name: name, onTap: onTap}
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
	b.focusable(b, func() string { return b.name }, func() { b.Tapped(nil) })
	return focusRinged(&b.keyFocus, b.drawn(), 8)
}

func (b *soundButton) drawn() fyne.WidgetRenderer {
	glow := canvas.NewRectangle(color.Transparent)
	glow.StrokeWidth = 3
	bg := canvas.NewRectangle(tileFill())
	bg.StrokeWidth = 1
	img := canvas.NewImageFromResource(nil)
	img.FillMode = canvas.ImageFillContain
	name := canvas.NewText(b.name, cInk())
	name.TextSize = theme.CaptionTextSize() + 0.5
	name.TextStyle.Bold = true
	r := &soundButtonRenderer{b: b, glow: glow, bg: bg, img: img, name: name}
	r.Refresh()
	return r
}

type soundButtonRenderer struct {
	b     *soundButton
	glow  *canvas.Rectangle // a soft ring around a tile that plays
	bg    *canvas.Rectangle
	img   *canvas.Image
	name  *canvas.Text
	color color.Color // the icon's colour, to rebuild it only on change
}

const (
	soundIconD = 16
	soundPadX  = 9
)

func (r *soundButtonRenderer) Layout(size fyne.Size) {
	r.glow.Move(fyne.NewPos(-2, -2))
	r.glow.Resize(size.AddWidthHeight(4, 4))
	r.glow.CornerRadius = roundness((size.Height + 4) / 2)
	r.bg.Resize(size)
	r.bg.CornerRadius = roundness(size.Height / 2)
	r.img.Move(fyne.NewPos(soundPadX, (size.Height-soundIconD)/2))
	r.img.Resize(fyne.NewSize(soundIconD, soundIconD))
	x := float32(soundPadX + soundIconD + 6)
	nh := r.name.MinSize().Height
	r.name.Text = fitText(r.b.name, r.name.TextSize, true, size.Width-x-soundPadX+2)
	r.name.Move(fyne.NewPos(x, (size.Height-nh)/2))
	r.name.Resize(fyne.NewSize(size.Width-x-soundPadX, nh))
}

func (r *soundButtonRenderer) MinSize() fyne.Size {
	return fyne.NewSize(2*soundPadX+soundIconD+6+40, soundTileH)
}

func (r *soundButtonRenderer) Refresh() {
	ink := cInk()
	r.glow.StrokeColor = color.Transparent
	switch {
	case r.b.on:
		r.bg.FillColor = accentA(0xc8)
		r.bg.StrokeColor = color.NRGBA{R: 255, G: 255, B: 255, A: 0x5c}
		r.glow.StrokeColor = accentA(0x70)
		ink = theme.Color(theme.ColorNameForegroundOnPrimary)
	case r.b.hovered:
		r.bg.FillColor = color.NRGBA{R: 255, G: 255, B: 255, A: 0x1c}
		r.bg.StrokeColor = accentA(0x90)
	default:
		r.bg.FillColor = tileFill()
		r.bg.StrokeColor = panelStroke()
	}
	if r.color != ink {
		r.color = ink
		r.img.Resource = soundIcon(r.b.id, ink)
		r.img.Refresh()
	}
	r.name.Color = ink
	r.Layout(r.b.Size()) // a remade renderer is never laid out (see rowsRenderer)
	r.glow.Refresh()
	r.bg.Refresh()
	r.name.Refresh()
}

func (r *soundButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.glow, r.bg, r.img, r.name}
}
func (r *soundButtonRenderer) Destroy() {}
