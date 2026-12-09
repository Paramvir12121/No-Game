package ui

import (
	"fmt"
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/music"
)

// Icons the theme doesn't have (Material Design shapes, as Fyne's own).
var (
	iconShuffle = svgIcon("shuffle.svg",
		`<path fill="#000000" d="M10.59 9.17L5.41 4 4 5.41l5.17 5.17 1.42-1.41zM14.5 4l2.04 2.04L4 18.59 5.41 20 17.96 7.46 20 9.5V4h-5.5zm.33 9.41l-1.41 1.41 3.13 3.13L14.5 20H20v-5.5l-2.04 2.04-3.13-3.13z"/>`)
	iconRepeat = svgIcon("repeat.svg",
		`<path fill="#000000" d="M7 7h10v3l4-4-4-4v3H5v6h2V7zm10 10H7v-3l-4 4 4 4v-3h12v-6h-2v4z"/>`)
	iconFavourite = svgIcon("favourite.svg",
		`<path fill="#000000" d="M22 9.24l-7.19-.62L12 2 9.19 8.63 2 9.24l5.46 4.73L5.82 21 12 17.27 18.18 21l-1.63-7.03L22 9.24zM12 15.4l-3.76 2.27 1-4.28-3.32-2.88 4.38-.38L12 6.1l1.71 4.04 4.38.38-3.32 2.88 1 4.28L12 15.4z"/>`)
	iconFavouriteOn = svgIcon("favourite-on.svg",
		`<path fill="#000000" d="M12 17.27L18.18 21l-1.64-7.03L22 9.24l-7.19-.61L12 2 9.19 8.63 2 9.24l5.46 4.73L5.82 21z"/>`)
	iconMusicOff = svgIcon("music-off.svg",
		`<path fill="#000000" d="M4.27 3L3 4.27l9 9v.28c-.59-.34-1.27-.55-2-.55-2.21 0-4 1.79-4 4s1.79 4 4 4 4-1.79 4-4v-1.73L19.73 21 21 19.73 4.27 3zM14 7h4V3h-6v5.18l2 2z"/>`)
	iconPlaylist = svgIcon("playlist.svg",
		`<path fill="#000000" d="M15 6H3v2h12V6zm0 4H3v2h12v-2zM3 16h8v-2H3v2zM17 6v8.18c-.31-.11-.65-.18-1-.18-1.66 0-3 1.34-3 3s1.34 3 3 3 3-1.34 3-3V8h3V6h-5z"/>`)
)

// ---------------------------------------------------------------- buttons

// musicButton is a bare icon on the bar, with a soft circle on hover.
type musicButton struct {
	widget.BaseWidget
	keyFocus
	icon     fyne.Resource
	d        float32 // its size
	ring     bool    // drawn in a circle (Play)
	lit      bool    // on, drawn in the accent colour (shuffle, repeat, a starred song)
	badge    string  // a small mark at the bottom right ("1" for repeat one)
	name     string  // for screen readers (see named)
	disabled bool
	hovered  bool
	onTap    func()
}

func newMusicButton(icon fyne.Resource, d float32, onTap func()) *musicButton {
	b := &musicButton{icon: icon, d: d, onTap: onTap}
	b.ExtendBaseWidget(b)
	return b
}

// named gives the button its name for screen readers.
func (b *musicButton) named(name string) *musicButton {
	b.name = name
	return b
}

func (b *musicButton) Tapped(*fyne.PointEvent) {
	if !b.disabled && b.onTap != nil {
		b.onTap()
	}
}
func (b *musicButton) MouseIn(*desktop.MouseEvent)    { b.hovered = true; b.Refresh() }
func (b *musicButton) MouseMoved(*desktop.MouseEvent) {}
func (b *musicButton) MouseOut()                      { b.hovered = false; b.Refresh() }
func (b *musicButton) Cursor() desktop.Cursor {
	if b.disabled {
		return desktop.DefaultCursor
	}
	return desktop.PointerCursor
}

// set changes the icon and whether it is lit, redrawing only on a change.
func (b *musicButton) set(icon fyne.Resource, lit bool, badge string, disabled bool) {
	if b.icon == icon && b.lit == lit && b.badge == badge && b.disabled == disabled {
		return
	}
	b.icon, b.lit, b.badge, b.disabled = icon, lit, badge, disabled
	b.Refresh()
}

func (b *musicButton) CreateRenderer() fyne.WidgetRenderer {
	b.focusable(b, func() string { return b.name }, func() { b.Tapped(nil) })
	return focusRingedRound(&b.keyFocus, b.drawn(), b.d/2)
}

func (b *musicButton) drawn() fyne.WidgetRenderer {
	r := &musicButtonRenderer{b: b, hover: canvas.NewCircle(color.Transparent), ring: canvas.NewCircle(color.Transparent),
		img: canvas.NewImageFromResource(b.icon), badge: canvas.NewText("", theme.Color(theme.ColorNamePrimary))}
	r.img.FillMode = canvas.ImageFillContain
	r.badge.TextSize = 9
	r.badge.TextStyle.Bold = true
	r.Refresh()
	return r
}

type musicButtonRenderer struct {
	b           *musicButton
	hover, ring *canvas.Circle
	img         *canvas.Image
	badge       *canvas.Text
}

func (r *musicButtonRenderer) Layout(size fyne.Size) {
	d := r.b.d
	x, y := (size.Width-d)/2, (size.Height-d)/2
	r.hover.Move(fyne.NewPos(x, y))
	r.hover.Resize(fyne.NewSize(d, d))
	r.ring.Move(fyne.NewPos(x+1, y+1))
	r.ring.Resize(fyne.NewSize(d-2, d-2))
	pad := d * 0.2
	if r.b.ring {
		pad = d * 0.24
	}
	r.img.Move(fyne.NewPos(x+pad, y+pad))
	r.img.Resize(fyne.NewSize(d-2*pad, d-2*pad))
	r.badge.Move(fyne.NewPos(x+d*0.62, y+d*0.52))
	r.badge.Resize(fyne.NewSize(10, 10))
}

func (r *musicButtonRenderer) MinSize() fyne.Size { return fyne.NewSize(r.b.d, r.b.d) }

func (r *musicButtonRenderer) Refresh() {
	r.Layout(r.b.Size()) // a remade renderer is never laid out (see rowsRenderer)
	b := r.b
	ink := theme.ColorNameForeground
	switch {
	case b.disabled:
		ink = theme.ColorNameDisabled
	case b.lit:
		ink = theme.ColorNamePrimary
	}
	r.img.Resource = theme.NewColoredResource(b.icon, ink)
	r.hover.FillColor = color.Transparent
	if b.hovered && !b.disabled {
		r.hover.FillColor = color.NRGBA{R: 255, G: 255, B: 255, A: 0x18}
	}
	r.ring.StrokeColor = color.Transparent
	if b.ring {
		r.ring.StrokeColor = theme.Color(ink)
		r.ring.StrokeWidth = 1.6
	}
	r.badge.Text = b.badge
	r.badge.Color = theme.Color(theme.ColorNamePrimary)
	r.hover.Refresh()
	r.ring.Refresh()
	r.img.Refresh()
	r.badge.Refresh()
}

func (r *musicButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.hover, r.ring, r.img, r.badge}
}
func (r *musicButtonRenderer) Destroy() {}

// songTime is 3:07, or 1:02:03 past an hour.
func songTime(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// ---------------------------------------------------------------- the bar

// musicBar is the music player on Home, in the row of dock buttons at the
// bottom: the song (cover, title, artist and album), the controls in the
// middle, and the star, volume and song list on the right. On a narrow
// window it gives up the
// volume slider (the speaker then opens one), then shuffle and repeat,
// then the song's name.
type musicBar struct {
	c   *musicCtl
	obj fyne.CanvasObject
	box *fyne.Container

	coverBg *canvas.Rectangle
	cover   *canvas.Image
	note    *canvas.Image
	title   *canvas.Text
	sub     *canvas.Text

	shuffle, prev, play, next, repeat *musicButton
	star, speaker, list               *musicButton
	vol                               *widget.Slider

	// The volume popup the speaker opens on a narrow bar, made the first
	// time (each glass panel is kept for restyling, so it isn't made anew).
	pop     *widget.PopUp
	popVol  *widget.Slider
	popMute *musicButton

	titleText, subText string
	coverPath          string
	setting            bool // the slider is being set from the player, not by hand
	sliderShown        bool // decided by the layout
}

const (
	musicBarH     = 40 // inside the glass
	musicBarMaxW  = 760
	musicBtnD     = 30
	musicPlayD    = 38
	musicSliderW  = 96
	musicTextMinW = 78 // the name, shortened with "…" to fit; less, and shuffle and repeat go first
	musicGap      = 6
)

func newMusicBar(c *musicCtl) *musicBar {
	b := &musicBar{c: c}
	b.coverBg = canvas.NewRectangle(theme.Color(theme.ColorNamePrimary))
	rounded(b.coverBg, 7)
	b.note = canvas.NewImageFromResource(theme.NewColoredResource(theme.MediaMusicIcon(), theme.ColorNameForegroundOnPrimary))
	b.note.FillMode = canvas.ImageFillContain
	b.cover = canvas.NewImageFromResource(nil)
	b.cover.FillMode = canvas.ImageFillContain
	roundedImage(b.cover, 7)
	b.cover.Hide()
	b.title = canvas.NewText("", cInk())
	b.title.TextStyle.Bold = true
	b.title.TextSize = theme.TextSize()
	b.sub = canvas.NewText("", cMuted())
	b.sub.TextSize = theme.CaptionTextSize()

	b.shuffle = newMusicButton(iconShuffle, musicBtnD, func() { c.setShuffle(!c.q.Shuffle()) }).named("Shuffle")
	b.prev = newMusicButton(theme.MediaSkipPreviousIcon(), musicBtnD, c.prev).named("Previous song")
	b.play = newMusicButton(theme.MediaPlayIcon(), musicPlayD, c.toggle).named("Play or pause")
	b.play.ring = true
	b.next = newMusicButton(theme.MediaSkipNextIcon(), musicBtnD, c.next).named("Next song")
	b.repeat = newMusicButton(iconRepeat, musicBtnD, c.cycleRepeat).named("Repeat")
	b.star = newMusicButton(iconFavourite, musicBtnD, func() { c.toggleFavourite(c.cur) }).named("Favourite")
	b.speaker = newMusicButton(theme.VolumeUpIcon(), musicBtnD, b.speakerTapped).named("Volume")
	b.list = newMusicButton(iconPlaylist, musicBtnD, func() { c.u.showMusicList() }).named("Songs and playlists")
	b.vol = b.newVolumeSlider()

	b.box = container.New(&musicBarLayout{b}, b.coverBg, b.note, b.cover, b.title, b.sub,
		b.shuffle, b.prev, b.play, b.next, b.repeat, b.star, b.speaker, b.vol, b.list)
	b.obj = glassPad(b.box, 6, 6, 10, 10)
	c.onChange(b.update)
	b.update()
	return b
}

// newVolumeSlider is a volume slider for the bar or its popup. Set from
// the player (in update) it changes nothing.
func (b *musicBar) newVolumeSlider() *widget.Slider {
	s := widget.NewSlider(0, 1)
	s.Step = 0.01
	s.OnChanged = func(v float64) {
		if !b.setting {
			b.c.setVolume(v)
		}
	}
	s.OnChangeEnded = func(float64) {
		if !b.setting {
			b.c.saveVolume()
		}
	}
	return s
}

// speakerTapped mutes, or opens a volume slider when the bar has no room
// for one.
func (b *musicBar) speakerTapped() {
	if b.sliderShown {
		b.c.toggleMute()
		return
	}
	if b.pop == nil {
		b.popVol = b.newVolumeSlider()
		b.popMute = newMusicButton(theme.VolumeMuteIcon(), musicBtnD, b.c.toggleMute).named("Mute")
		content := container.NewBorder(nil, nil, b.popMute, nil, b.popVol)
		b.pop = widget.NewPopUp(glassPad(content, 4, 4, 6, 10), b.c.u.w.Canvas())
		b.update()
	}
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(b.speaker)
	b.pop.Resize(fyne.NewSize(180, 44))
	b.pop.ShowAtPosition(fyne.NewPos(at.X-70, at.Y-50))
}

// update shows the player's state.
// recolor gives the cover shown with no song's own the accent colour.
func (b *musicBar) recolor() {
	b.coverBg.FillColor = theme.Color(theme.ColorNamePrimary)
	b.coverBg.Refresh()
	b.note.Refresh()
}

func (b *musicBar) update() {
	c := b.c
	t, ok := c.track()
	empty := c.empty()
	switch {
	case empty:
		b.titleText, b.subText = "No music yet", "Drop songs on the window, or add them from the list"
	case !ok:
		b.titleText, b.subText = "", ""
	default:
		b.titleText = t.Title
		b.subText = t.Artist
		if t.Album != "" {
			if b.subText != "" {
				b.subText += " · "
			}
			b.subText += t.Album
		}
	}
	cover := ""
	if ok {
		cover = c.u.svc.MusicCoverPath(t)
	}
	if cover != b.coverPath {
		b.coverPath = cover
		if cover == "" {
			b.cover.Hide()
		} else {
			b.cover.File, b.cover.Resource = cover, nil
			b.cover.Show()
			b.cover.Refresh()
		}
	}
	playIcon := theme.MediaPlayIcon()
	if c.playing {
		playIcon = theme.MediaPauseIcon()
	}
	b.play.set(playIcon, false, "", empty)
	b.prev.set(theme.MediaSkipPreviousIcon(), false, "", empty)
	b.next.set(theme.MediaSkipNextIcon(), false, "", empty)
	b.shuffle.set(iconShuffle, c.q.Shuffle(), "", empty)
	badge := ""
	if c.q.Repeat == music.RepeatOne {
		badge = "1"
	}
	b.repeat.set(iconRepeat, c.q.Repeat != music.RepeatOff, badge, empty)
	star := iconFavourite
	if ok && t.Favourite {
		star = iconFavouriteOn
	}
	b.star.set(star, ok && t.Favourite, "", !ok)
	speaker := theme.VolumeUpIcon()
	if c.silent() {
		speaker = theme.VolumeMuteIcon()
	}
	b.speaker.set(speaker, false, "", false)
	v := c.vol
	if c.muted {
		v = 0
	}
	sliders := []*widget.Slider{b.vol}
	if b.pop != nil {
		b.popMute.set(speaker, c.silent(), "", false)
		sliders = append(sliders, b.popVol)
	}
	for _, s := range sliders {
		if s.Value != v {
			b.setting = true
			s.SetValue(v)
			b.setting = false
		}
	}
	b.box.Refresh() // texts are shortened to the room they get
}

// musicBarLayout places the bar's parts. The controls are centred when
// there is room; on a narrow bar the slider goes first, then shuffle and
// repeat, then the song's name, then previous and next (Home in a 900 px
// window).
type musicBarLayout struct{ b *musicBar }

// musicLevel is how much the bar shows: 0 everything, 1 no slider, 2 no
// shuffle or repeat either, 3 no song name either, 4 no previous or next
// either.
const musicLevelLeast = 4

func musicBarWidths(level int) (ctrl, right float32) {
	ctrl = musicPlayD
	if level < 4 {
		ctrl += 2 * (musicBtnD + musicGap)
	}
	if level < 2 {
		ctrl += 2 * (musicBtnD + musicGap)
	}
	right = 3*musicBtnD + 2*musicGap
	if level < 1 {
		right += musicSliderW + musicGap
	}
	return ctrl, right
}

func musicBarNeed(level int) float32 {
	ctrl, right := musicBarWidths(level)
	w := musicBarH + 2*musicGap + ctrl + 2*musicGap + right
	if level < 3 {
		w += musicTextMinW
	}
	return w
}

func (l *musicBarLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(musicBarNeed(musicLevelLeast), musicBarH)
}

func (l *musicBarLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	b := l.b
	W, H := size.Width, size.Height
	level := 0
	for level < musicLevelLeast && W < musicBarNeed(level) {
		level++
	}
	ctrlW, rightW := musicBarWidths(level)

	// The cover, or a music note on a tile.
	cs := H
	for _, o := range []fyne.CanvasObject{b.coverBg, b.cover} {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(fyne.NewSize(cs, cs))
	}
	b.note.Move(fyne.NewPos(cs*0.22, cs*0.22))
	b.note.Resize(fyne.NewSize(cs*0.56, cs*0.56))
	textX := cs + 2*musicGap

	// The controls, centred unless that crowds the name or the right.
	rightX := W - rightW
	ctrlX := (W - ctrlW) / 2
	minX := textX
	if level < 3 {
		minX += musicTextMinW
	}
	ctrlX = max(ctrlX, minX+musicGap)
	ctrlX = min(ctrlX, rightX-musicGap-ctrlW)

	x := ctrlX
	put := func(o fyne.CanvasObject, w float32, show bool) {
		if !show {
			o.Hide()
			return
		}
		o.Show()
		o.Move(fyne.NewPos(x, (H-w)/2))
		o.Resize(fyne.NewSize(w, w))
		x += w + musicGap
	}
	put(b.shuffle, musicBtnD, level < 2)
	put(b.prev, musicBtnD, level < 4)
	put(b.play, musicPlayD, true)
	put(b.next, musicBtnD, level < 4)
	put(b.repeat, musicBtnD, level < 2)

	x = rightX
	put(b.star, musicBtnD, true)
	put(b.speaker, musicBtnD, true)
	b.sliderShown = level < 1
	if b.sliderShown {
		b.vol.Show()
		sh := b.vol.MinSize().Height
		b.vol.Move(fyne.NewPos(x, (H-sh)/2))
		b.vol.Resize(fyne.NewSize(musicSliderW, sh))
		x += musicSliderW + musicGap
	} else {
		b.vol.Hide()
	}
	put(b.list, musicBtnD, true)

	// The name, shortened to the room left.
	textW := ctrlX - musicGap - textX
	if level >= 3 || textW < 20 {
		b.title.Hide()
		b.sub.Hide()
		return
	}
	b.title.Show()
	b.sub.Show()
	b.title.Text = ellipsizeTo(b.titleText, textW, b.title.TextSize, b.title.TextStyle)
	b.sub.Text = ellipsizeTo(b.subText, textW, b.sub.TextSize, b.sub.TextStyle)
	b.title.Color, b.sub.Color = cInk(), cMuted()
	th := b.title.MinSize().Height
	sh := b.sub.MinSize().Height
	top := (H - th - sh) / 2
	if b.subText == "" {
		top = (H - th) / 2
	}
	b.title.Move(fyne.NewPos(textX, top))
	b.title.Resize(fyne.NewSize(textW, th))
	b.sub.Move(fyne.NewPos(textX, top+th))
	b.sub.Resize(fyne.NewSize(textW, sh))
	b.title.Refresh()
	b.sub.Refresh()
}
