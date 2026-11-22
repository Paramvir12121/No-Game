package ui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"golang.org/x/image/draw"

	"nogame/internal/app"
	"nogame/internal/model"

	_ "image/jpeg"
)

// bgSettings is the background part of Settings > Appearance: image or
// video, the images used before (click one to show it again), the video,
// whether it plays on battery, and what it may take (its quality, the
// graphics card). It applies at once, like the rest of Appearance.
type bgSettings struct {
	u         *UI
	showRow   *fyne.Container
	show      *widget.RadioGroup
	setting   bool // refresh is setting show: not a choice
	recent    *fyne.Container
	videos    *fyne.Container // the videos used before
	videoRow  *fyne.Container
	videoName *widget.Label
	remove    *kbButton
	battery   *kbCheck
	quality   *widget.Select // the video's quality (videoQuality)
	hardware  *kbCheck       // decoded on the graphics card
	relayout  func()         // lays the page out again when rows change height

	// The Appearance form these rows are in (see attach), all its rows, and
	// the video's own rows: they show only once there is a video.
	form *widget.Form
	all  []*widget.FormItem
	opts []*widget.FormItem

	mu     sync.Mutex
	thumbs map[string]image.Image // small copies, made once
	later  func(func())           // runs off the UI thread (tests: at once)
}

const thumbW, thumbH = 96, 60

// thumbLater runs thumbnail making off the UI thread. Tests run it at once:
// their driver does fyne.Do on the calling goroutine.
var thumbLater = func(f func()) { go f() }

var showLabels = []string{"Image", "Video"}

func newBgSettings(u *UI) *bgSettings {
	b := &bgSettings{u: u, thumbs: map[string]image.Image{}, later: thumbLater}
	b.show = widget.NewRadioGroup(showLabels, func(sel string) {
		if b.setting || sel == "" {
			return
		}
		kind := model.BackgroundShowImage
		if sel == showLabels[1] {
			kind = model.BackgroundShowVideo
		}
		showErr(u.w, u.svc.ShowBackground(kind))
	})
	b.show.Horizontal, b.show.Required = true, true
	b.showRow = container.NewHBox(b.show)
	b.recent = container.NewHBox()
	b.videos = container.NewHBox()
	b.videoName = widget.NewLabel("")
	choose := newButtonWithIcon("Choose video…", theme.MediaVideoIcon(), u.chooseVideo)
	b.remove = newButtonWithIcon("Remove", theme.DeleteIcon(), func() {
		showConfirm("Remove the video", "Take the video off the background? The image (or the built-in gradient) shows again. "+
			"The video stays under Recent videos, to pick again.", func(ok bool) {
			if ok {
				showErr(u.w, u.svc.RemoveBackgroundVideo())
			}
		}, u.w)
	})
	b.videoRow = container.NewBorder(nil, nil, nil, container.NewHBox(choose, b.remove), b.videoName)
	b.battery = newCheck("Pause the video on battery", func(on bool) {
		if b.setting {
			return
		}
		st := u.svc.Settings()
		st.VideoOnBattery = !on
		showErr(u.w, u.svc.SaveSettings(st, ""))
	})
	b.quality = widget.NewSelect(qualityLabels, func(sel string) {
		if b.setting {
			return
		}
		for i, l := range qualityLabels {
			if l == sel {
				st := u.svc.Settings()
				st.VideoQuality = qualityKeys[i]
				showErr(u.w, u.svc.SaveSettings(st, ""))
			}
		}
	})
	b.hardware = newCheck("Decode on the graphics card (far less of the processor)", func(on bool) {
		if b.setting {
			return
		}
		st := u.svc.Settings()
		st.VideoHardware = on
		showErr(u.w, u.svc.SaveSettings(st, ""))
	})
	return b
}

// The video's qualities, as Settings offers them.
var (
	qualityKeys   = []string{model.VideoQualitySaver, model.VideoQualityBalanced, model.VideoQualityHigh}
	qualityLabels = []string{"Power saver (540p, 24 fps)", "Balanced (720p, 30 fps)", "High (1080p, 60 fps)"}
)

// items are the form rows, after the image's own row.
func (b *bgSettings) items() []*widget.FormItem {
	help := b.u.appearanceHelp("A video background shows pictures only, with no sound. It can be an MP4, MOV, WMV or WebM file (anything " +
		"Windows can play) or an animated GIF. To save power it pauses while No-Game is hidden or another app is full " +
		"screen, and also on battery and when Windows' animation effects are off, unless you press play next to the " +
		"music player. The timer can pause it too (Settings → Timers → Pomodoro).\n" +
		"Quality: Power saver uses the least power; High looks sharpest and smoothest but uses more. Decoding on the " +
		"graphics card takes far less of the processor; turn it off if the video looks wrong.")
	b.opts = []*widget.FormItem{
		widget.NewFormItem("", b.battery),
		widget.NewFormItem("Quality", container.NewGridWrap(fyne.NewSize(260, 36), b.quality)),
		widget.NewFormItem("", b.hardware),
		widget.NewFormItem("Show", b.showRow),
	}
	return append([]*widget.FormItem{
		widget.NewFormItem("Recent images", b.recent),
		widget.NewFormItem("Video", b.videoRow),
		widget.NewFormItem("Recent videos", b.videos),
	}, append(b.opts, widget.NewFormItem("", help))...)
}

// attach tells the rows which form they went into, so the video's own
// rows can leave it while there is no video. (A form keeps a row's label
// when its control is hidden, so hiding the control isn't enough.)
func (b *bgSettings) attach(f *widget.Form) {
	b.form, b.all = f, f.Items
	b.showVideoRows(b.u.svc.Settings().BackgroundVideo != "")
}

// showVideoRows puts the video's own rows in the form, or takes them out.
func (b *bgSettings) showVideoRows(on bool) {
	if b.form == nil {
		return
	}
	items := b.all
	if !on {
		items = nil
		for _, it := range b.all {
			if !slices.Contains(b.opts, it) {
				items = append(items, it)
			}
		}
	}
	if len(items) == len(b.form.Items) {
		return
	}
	b.form.Items = items
	b.form.Refresh()
}

// refresh shows the saved settings.
func (b *bgSettings) refresh() {
	st := b.u.svc.Settings()
	b.setting = true
	defer func() { b.setting = false }()
	b.battery.SetChecked(!st.VideoOnBattery)
	b.hardware.SetChecked(st.VideoHardware)
	for i, k := range qualityKeys {
		if k == st.VideoQuality {
			b.quality.SetSelected(qualityLabels[i])
		}
	}
	// With no video there is nothing to set about one: just Choose video.
	b.showVideoRows(st.BackgroundVideo != "")
	if st.BackgroundVideo == "" {
		b.showRow.Hide()
		b.videoName.SetText("No video")
		b.remove.Hide()
	} else {
		b.showRow.Show()
		sel := showLabels[0]
		if st.BackgroundShow == model.BackgroundShowVideo {
			sel = showLabels[1]
		}
		b.show.SetSelected(sel)
		b.videoName.SetText("Your video")
		b.remove.Show()
	}
	u := b.u
	var objs []fyne.CanvasObject
	for i, p := range st.RecentBackgrounds {
		current := p == st.BackgroundImage && st.BackgroundShow != model.BackgroundShowVideo
		objs = append(objs, b.recentThumb(p, p, fmt.Sprintf("image %d", i+1), current,
			func() { showErr(u.w, u.svc.ApplyRecentBackground(p)) },
			func() { showErr(u.w, u.svc.ForgetRecentBackground(p)) }))
	}
	fillThumbs(b.recent, objs, fmt.Sprintf("Images you use show here, to pick again (the last %d).", model.MaxRecentBackgrounds))
	objs = nil
	for i, p := range st.RecentVideos {
		current := p == st.BackgroundVideo && st.BackgroundShow == model.BackgroundShowVideo
		objs = append(objs, b.recentThumb(app.VideoPoster(p), p, fmt.Sprintf("video %d", i+1), current,
			func() { showErr(u.w, u.svc.ApplyRecentVideo(p)) },
			func() { b.forgetVideo(p) }))
	}
	fillThumbs(b.videos, objs, fmt.Sprintf("Videos you use show here, to pick again (the last %d).", model.MaxRecentVideos))
	b.pruneThumbs(st)
	if b.relayout != nil {
		b.relayout()
	}
}

// fillThumbs puts thumbnails in c, as many to a row as fit, or the text
// none while there are none.
func fillThumbs(c *fyne.Container, objs []fyne.CanvasObject, none string) {
	c.Layout = layout.NewGridWrapLayout(fyne.NewSize(thumbW, thumbH))
	if len(objs) == 0 {
		l := widget.NewLabel(none)
		l.Importance = widget.LowImportance
		objs = append(objs, l)
		c.Layout = layout.NewVBoxLayout()
	}
	c.Objects = objs
	c.Refresh()
}

// recentThumb is one of the images or videos used before, shown by the
// picture at thumb: click it to show it again (pick), × to forget it.
func (b *bgSettings) recentThumb(thumb, path, name string, current bool, pick, forget func()) fyne.CanvasObject {
	img := &canvas.Image{FillMode: canvas.ImageFillCover}
	img.SetMinSize(fyne.NewSize(thumbW, thumbH))
	img.CornerRadius = 6
	b.setThumb(img, thumb)
	ring := canvas.NewRectangle(color.Transparent)
	ring.CornerRadius = 7
	if current {
		ring.StrokeColor, ring.StrokeWidth = accent(), 3
	}
	// The × sits on a dark disc, so it reads on a bright picture too.
	disc := canvas.NewCircle(color.NRGBA{R: 0x10, G: 0x0c, B: 0x16, A: 0xb0})
	x := container.NewStack(disc, newMusicButton(theme.CancelIcon(), 20, forget).named("Forget "+name))
	corner := container.NewVBox(container.NewHBox(layout.NewSpacer(), x), layout.NewSpacer())
	tap := newTapArea(pick)
	tap.name = "Show " + name
	if current {
		tap.name = name + ", shown now"
	}
	return container.NewStack(img, ring, tap, container.New(layout.NewCustomPaddedLayout(3, 0, 0, 3), corner))
}

// forgetVideo deletes a recent video, asking first: unlike an image, it
// can be big to find and copy again.
func (b *bgSettings) forgetVideo(path string) {
	u := b.u
	showConfirm("Delete the video", "Delete this video from No-Game? The file you chose it from stays where it is.", func(ok bool) {
		if ok {
			showErr(u.w, u.svc.ForgetRecentVideo(path))
		}
	}, u.w)
}

// pruneThumbs drops the small copies of backgrounds no longer among the
// recent ones (forgotten, or pushed off the end), so they don't stay in
// memory until the app closes.
func (b *bgSettings) pruneThumbs(st model.Settings) {
	keep := map[string]bool{}
	for _, p := range st.RecentBackgrounds {
		keep[p] = true
	}
	for _, p := range st.RecentVideos {
		keep[app.VideoPoster(p)] = true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for p := range b.thumbs {
		if !keep[p] {
			delete(b.thumbs, p)
		}
	}
}

// setThumb shows a small copy of the image at path on img, made off the
// UI thread the first time.
func (b *bgSettings) setThumb(img *canvas.Image, path string) {
	b.mu.Lock()
	t, ok := b.thumbs[path]
	b.mu.Unlock()
	if ok {
		img.Image = t
		img.Refresh()
		return
	}
	b.later(func() {
		t := b.makeThumb(path)
		if t == nil {
			return
		}
		b.mu.Lock()
		b.thumbs[path] = t
		b.mu.Unlock()
		fyne.Do(func() {
			img.Image = t
			img.Refresh()
		})
	})
}

// makeThumb is a small copy (twice the size shown, for sharp screens) of
// one of our JPEGs. A photo No-Game comes with has one made already: its
// own is large (2560 px), and reading it takes a while.
func (b *bgSettings) makeThumb(path string) image.Image {
	if data, ok := b.u.svc.BuiltinBackgroundThumb(path); ok {
		if t, _, err := image.Decode(bytes.NewReader(data)); err == nil {
			return t
		}
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	sb := src.Bounds()
	scale := max(float64(2*thumbW)/float64(sb.Dx()), float64(2*thumbH)/float64(sb.Dy()))
	if scale >= 1 {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(sb.Dx())*scale)), max(1, int(float64(sb.Dy())*scale))))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, sb, draw.Src, nil)
	return dst
}

// tapArea is an invisible tappable area with a hand pointer.
type tapArea struct {
	widget.BaseWidget
	keyFocus
	onTap func()
	name  string // for screen readers
}

func newTapArea(onTap func()) *tapArea {
	t := &tapArea{onTap: onTap}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tapArea) Tapped(*fyne.PointEvent) { t.onTap() }
func (t *tapArea) Cursor() desktop.Cursor  { return desktop.PointerCursor }
func (t *tapArea) CreateRenderer() fyne.WidgetRenderer {
	t.focusable(t, func() string { return t.name }, func() { t.Tapped(nil) })
	return focusRinged(&t.keyFocus, t.drawn(), 7)
}

func (t *tapArea) drawn() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}
