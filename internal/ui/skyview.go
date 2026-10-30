package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/sky"
)

// The night sky focus builds (internal/sky): Home's Sky panel shows this
// month's part of it as a sky over a horizon, and opens the whole year,
// each month a slice of it with its constellation. The picture is painted
// off the UI thread; a shader over it makes the stars twinkle (where
// shaders can't run, the picture shows still). New stars light up one
// after another and their constellations draw in, when the sky is on
// screen to see it.

// skyTwinkleFPS is how often the twinkle moves on: slow light needs few
// frames.
const skyTwinkleFPS = 24

// skyData is the sky as the service's stars make it: each year's.
type skyData struct {
	years  map[int]*sky.Year
	latest time.Time // the last star's time (zero for none)
}

// loadSky builds the years' skies from the service's stars.
func (u *UI) loadSky() skyData {
	stars := u.svc.SkyStars()
	d := skyData{years: sky.Build(stars, time.Local)}
	for _, s := range stars {
		if s.At.After(d.latest) {
			d.latest = s.At
		}
	}
	return d
}

// skyNow is the year and month the sky is at: this month, or the month of
// the last star if that is later (stars added to try the sky out run
// ahead).
func (u *UI) skyNow(d skyData) (year int, month int) {
	t := u.svc.Now().In(time.Local)
	if d.latest.After(t) {
		t = d.latest.In(time.Local)
	}
	return t.Year(), int(t.Month()) - 1
}

// skyView shows a year's sky: the whole year (full) or a month as a sky
// over a horizon.
type skyView struct {
	widget.BaseWidget
	u     *UI
	full  bool
	yr    *sky.Year
	month int // the month in view (the panel) or at the top (the full view)
	onTap func()

	img    *canvas.Image
	shader *canvas.Shader
	labels []*canvas.Text // the full view's months, around the rim
	center *canvas.Text   // the full view's year, in the middle

	painter     sky.Painter
	busy, again bool // painting; asked to paint again meanwhile
	frame       sky.Frame
	forming     *fyne.Animation
	twinkle     *fyne.Animation
	twinkling   bool
	painted     fyne.Size // the size the picture was painted for
}

func newSkyView(u *UI, full bool) *skyView {
	v := &skyView{u: u, full: full, month: -1}
	v.img = canvas.NewImageFromImage(image.NewNRGBA(image.Rect(0, 0, 1, 1)))
	v.img.FillMode = canvas.ImageFillStretch
	v.img.ScaleMode = canvas.ImageScaleSmooth
	v.shader = canvas.NewShader("noGameSky", []byte("#version 110\n"+skyShader), []byte("#version 100\nprecision mediump float;\n"+skyShader))
	v.shader.Uniforms = map[string]float32{"time": 0, "radius": 0}
	v.shader.Hide() // until there is a picture to show through it
	if full {
		for m := 0; m < 12; m++ {
			t := canvas.NewText(strings.ToUpper(time.Month(m + 1).String()[:3]), cMuted())
			t.TextSize = theme.CaptionTextSize()
			t.TextStyle = headingStyle
			v.labels = append(v.labels, t)
		}
		v.center = canvas.NewText("", cMuted())
		v.center.TextSize = 15
		v.center.TextStyle = headingStyle
	}
	start := time.Now()
	last := time.Time{}
	v.twinkle = &fyne.Animation{Duration: time.Second, RepeatCount: fyne.AnimationRepeatForever, Tick: func(float32) {
		now := time.Now()
		if now.Sub(last) < time.Second/skyTwinkleFPS {
			return
		}
		last = now
		v.shader.Uniforms["time"] = float32(now.Sub(start).Seconds())
		v.shader.Refresh()
	}}
	v.ExtendBaseWidget(v)
	return v
}

// show shows yr with month in view: the stars seen before at once, those
// not seen yet lighting up in turn once the sky is on screen.
func (v *skyView) show(yr *sky.Year, month int) {
	if yr == nil {
		yr = &sky.Year{}
	}
	v.yr, v.month = yr, month
	v.stopForming()
	v.frame = v.still(v.unseenFrom())
	if v.center != nil {
		v.center.Text = fmt.Sprint(yr.Year)
		v.center.Refresh()
	}
	v.paint()
	v.updateMotion()
}

// unseenFrom is where the year's stars not seen yet begin (the newest come
// last).
func (v *skyView) unseenFrom() int {
	for i, s := range v.yr.Stars {
		if !v.u.skySeen[s.ID] {
			return i
		}
	}
	return len(v.yr.Stars)
}

// still is a frame with the first n stars and all their figures drawn.
func (v *skyView) still(n int) sky.Frame {
	f := sky.Frame{Upto: n, Ring: v.full, Focus: v.month}
	for m := range f.Lines {
		f.Lines[m] = 1
	}
	return f
}

// onScreen reports whether the sky can be seen now: the window showing,
// and the panel on Home with nothing over it (the full view: open).
func (v *skyView) onScreen() bool {
	u := v.u
	if !u.visible || !v.Visible() {
		return false
	}
	if v.full {
		return true
	}
	return u.current == pageDash && !u.sheetOpen() && !u.dialogOpen()
}

// updateMotion starts or stops the twinkle (not on battery, with Windows'
// animation effects off or another app full screen), and lights the stars
// not yet seen once the sky is on screen.
func (v *skyView) updateMotion() {
	svc := v.u.svc
	on := v.onScreen() && !svc.ReduceMotion() && !svc.OnBattery() && !svc.OtherFullScreen() && v.painted.Width > 0
	if on != v.twinkling {
		v.twinkling = on
		if on {
			v.twinkle.Start()
		} else {
			v.twinkle.Stop()
		}
	}
	if v.yr != nil && v.forming == nil && v.onScreen() {
		if from := v.unseenFrom(); from < len(v.yr.Stars) {
			v.form(from)
		}
	}
}

// form lights the stars from from on one after another, each flaring as
// it comes (and seen from then on), and draws their months' figures in as
// they fill.
func (v *skyView) form(from int) {
	to := len(v.yr.Stars)
	n := to - from
	months := map[int]bool{}
	for _, s := range v.yr.Stars[from:] {
		months[s.Month] = true
	}
	d := time.Duration(min(max(0.9+0.03*float64(n), 1.4), 6) * float64(time.Second))
	const flareFor = 0.12 // of the animation: how long a star flares
	v.forming = &fyne.Animation{Duration: d, Curve: fyne.AnimationLinear, Tick: func(t float32) {
		p := float64(t)
		lit := from + int(math.Round(float64(n)*min(p/0.85, 1)))
		f := v.still(lit)
		f.Flare = map[int]float64{}
		for i := from; i < lit; i++ {
			at := float64(i-from+1) / float64(n) * 0.85 // when star i lit
			if age := p - at; age < flareFor {
				f.Flare[i] = 1 - max(age, 0)/flareFor
			}
		}
		for m := range months {
			f.Lines[m] = smooth01((p - 0.25) / 0.75)
		}
		v.frame = f
		for _, s := range v.yr.Stars[from:lit] {
			v.u.skySeen[s.ID] = true
		}
		if t >= 1 {
			for _, s := range v.yr.Stars[from:to] {
				v.u.skySeen[s.ID] = true
			}
			v.frame, v.forming = v.still(to), nil
		}
		v.paint()
	}}
	v.forming.Start()
}

func (v *skyView) stopForming() {
	if v.forming != nil {
		v.forming.Stop()
		v.forming = nil
	}
}

func smooth01(x float64) float64 {
	x = min(max(x, 0), 1)
	return x * x * (3 - 2*x)
}

// stop stops the sky's animations (the view is gone).
func (v *skyView) stop() {
	v.stopForming()
	if v.twinkling {
		v.twinkle.Stop()
		v.twinkling = false
	}
}

// view is how the chart is seen at w×h pixels.
func (v *skyView) view(w, h float64) sky.View {
	if v.full {
		return sky.FullView(w, h, max(v.month, 0))
	}
	return sky.MonthView(w, h, max(v.month, 0))
}

// paint paints the picture for the size shown, off the UI thread; a paint
// asked for meanwhile follows when it is done (only the latest).
func (v *skyView) paint() {
	size := v.Size()
	if v.yr == nil || size.Width < 2 || size.Height < 2 {
		return
	}
	if v.busy {
		v.again = true
		return
	}
	v.busy = true
	scale := float64(v.u.w.Canvas().Scale())
	w, h := int(math.Round(float64(size.Width)*scale)), int(math.Round(float64(size.Height)*scale))
	yr, view, f := v.yr, v.view(float64(w), float64(h)), v.frame
	radius := 0.0
	if !v.full {
		radius = 8 * scale
	}
	v.u.background(func() {
		img, mask := v.painter.Paint(yr, view, w, h, scale, f)
		roundCorners(img, radius)
		fyne.Do(func() {
			v.busy = false
			v.img.Image = img
			v.img.Refresh()
			v.shader.Textures = map[string]image.Image{"sky": img, "twinkle": mask}
			v.shader.Uniforms["radius"] = float32(radius)
			v.shader.Show()
			v.shader.Refresh()
			v.painted = size
			if v.again {
				v.again = false
				v.paint()
			}
			v.updateMotion()
		})
	})
}

// roundCorners makes the picture's corners clear outside radius r, their
// edges smoothed.
func roundCorners(img *image.NRGBA, r float64) {
	if r <= 0 {
		return
	}
	b := img.Bounds()
	w, h := float64(b.Dx()), float64(b.Dy())
	n := int(math.Ceil(r))
	for y := 0; y < b.Dy(); y++ {
		if y >= n && y < b.Dy()-n {
			continue
		}
		for x := 0; x < b.Dx(); x++ {
			if x >= n && x < b.Dx()-n {
				continue
			}
			px, py := float64(x)+0.5, float64(y)+0.5
			qx := max(math.Abs(px-w/2)-(w/2-r), 0)
			qy := max(math.Abs(py-h/2)-(h/2-r), 0)
			d := math.Hypot(qx, qy) - r
			a := min(max(0.5-d, 0), 1)
			i := img.PixOffset(x, y)
			img.Pix[i+3] = uint8(float64(img.Pix[i+3]) * a)
		}
	}
}

func (v *skyView) Tapped(*fyne.PointEvent) {
	if v.onTap != nil {
		v.onTap()
	}
}

func (v *skyView) Resize(s fyne.Size) {
	if s == v.Size() {
		return
	}
	v.BaseWidget.Resize(s)
	v.paint()
}

func (v *skyView) CreateRenderer() fyne.WidgetRenderer {
	objs := []fyne.CanvasObject{v.img, v.shader}
	for _, l := range v.labels {
		objs = append(objs, l)
	}
	if v.center != nil {
		objs = append(objs, v.center)
	}
	return &skyRenderer{v: v, objs: objs}
}

type skyRenderer struct {
	v    *skyView
	objs []fyne.CanvasObject
}

func (r *skyRenderer) Layout(size fyne.Size) {
	v := r.v
	v.img.Resize(size)
	v.shader.Resize(size)
	if !v.full {
		return
	}
	view := v.view(float64(size.Width), float64(size.Height))
	for m, l := range v.labels {
		a := sky.MonthAngle(m)
		x, y := view.Project(1.075*math.Sin(a), -1.075*math.Cos(a))
		ms := l.MinSize()
		l.Move(fyne.NewPos(float32(x)-ms.Width/2, float32(y)-ms.Height/2))
		l.Resize(ms)
		l.Color = cMuted()
		if m == v.month {
			l.Color = cInk()
		}
	}
	cs := v.center.MinSize()
	v.center.Move(fyne.NewPos((size.Width-cs.Width)/2, (size.Height-cs.Height)/2))
	v.center.Resize(cs)
}

func (r *skyRenderer) MinSize() fyne.Size {
	if r.v.full {
		return fyne.NewSize(360, 360)
	}
	return fyne.NewSize(220, 140)
}

func (r *skyRenderer) Refresh() {
	r.Layout(r.v.Size())
	for _, o := range r.objs {
		o.Refresh()
	}
}

func (r *skyRenderer) Objects() []fyne.CanvasObject { return r.objs }
func (r *skyRenderer) Destroy()                     {}

// skyShader draws the picture with its stars twinkling: each star's light
// wavers slowly and on its own (the noise is finer than the stars are
// apart), and the corners are rounded as the picture's.
const skyShader = `
uniform vec2 frame;
uniform vec4 bounds;
uniform float time;
uniform float radius;
uniform sampler2D sky;
uniform sampler2D twinkle;

float hash(vec2 p) { return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453); }

float vnoise(vec2 p) {
	vec2 i = floor(p);
	vec2 f = fract(p);
	vec2 u = f * f * (3.0 - 2.0 * f);
	return mix(mix(hash(i), hash(i + vec2(1.0, 0.0)), u.x),
		mix(hash(i + vec2(0.0, 1.0)), hash(i + vec2(1.0, 1.0)), u.x), u.y);
}

void main() {
	vec2 size = vec2(bounds[2] - bounds[0], bounds[3] - bounds[1]);
	vec2 p = vec2(gl_FragCoord.x - bounds[0], frame.y - gl_FragCoord.y - bounds[1]);
	vec2 uv = p / size;
	vec3 c = texture2D(sky, uv).rgb;
	float m = texture2D(twinkle, uv).r;
	vec2 cell = p / 6.0;
	float n = vnoise(cell + vec2(time * 1.6, time * 1.1)) * 0.6 + vnoise(cell * 2.3 - vec2(time * 2.7, time * 0.6)) * 0.4;
	c *= 1.0 + m * (n - 0.5) * 0.7;
	vec2 q = abs(p - size * 0.5) - (size * 0.5 - vec2(radius));
	float d = length(max(q, 0.0)) - radius;
	float a = radius > 0.0 ? clamp(0.5 - d, 0.0, 1.0) : 1.0;
	gl_FragColor = vec4(c, a);
}
`

// ---------------------------------------------------------------- Home

// buildSky is Home's Sky panel: this month's part of the sky, its name
// and stars; a tap opens the whole year.
func (p *dashPage) buildSky() fyne.CanvasObject {
	u := p.u
	p.skyV = newSkyView(u, false)
	p.skyV.onTap = u.showSky
	p.skyCaption = smallGrey("")
	open := widget.NewButtonWithIcon("", theme.ZoomInIcon(), u.showSky)
	open.Importance = widget.LowImportance
	head := container.NewBorder(nil, nil, panelTitle("Sky"), open, container.NewCenter(p.skyCaption))
	room := canvas.NewRectangle(color.Transparent)
	room.SetMinSize(fyne.NewSize(300, 170))
	body := container.New(layout.NewCustomPaddedLayout(2, 0, 0, 0), container.NewStack(room, p.skyV))
	return glassTop(container.NewBorder(head, nil, nil, nil, body), titledPadTop)
}

// refreshSky shows the sky as the stars are now: Home's panel, and the
// full view if it is open.
func (u *UI) refreshSky() {
	d := u.loadSky()
	if u.skySeen == nil { // the stars there were when the app started: seen
		u.skySeen = map[int64]bool{}
		for _, yr := range d.years {
			for _, s := range yr.Stars {
				u.skySeen[s.ID] = true
			}
		}
	}
	year, month := u.skyNow(d)
	if p := u.dash; p != nil && p.skyV != nil {
		yr := d.years[year]
		p.skyV.show(yr, month)
		n := 0
		if yr != nil {
			for _, s := range yr.Stars {
				if s.Month == month {
					n++
				}
			}
		}
		p.skyCaption.Text = strings.ToUpper(time.Month(month+1).String()) + fmt.Sprintf(" %d · %s", year, plural(n, "star"))
		p.skyCaption.Refresh()
	}
	if f := u.skyFull; f != nil {
		f.load(d)
	}
}

// updateSkyMotion starts or stops the skies' animations as what is on
// screen changes.
func (u *UI) updateSkyMotion() {
	if u.dash != nil && u.dash.skyV != nil {
		u.dash.skyV.updateMotion()
	}
	if u.skyFull != nil {
		u.skyFull.v.updateMotion()
	}
}

// ---------------------------------------------------------------- full view

// skyFull is the open view of a whole year's sky, with the years to step
// through.
type skyFull struct {
	u       *UI
	v       *skyView
	year    int
	years   []int
	data    skyData
	title   *widget.Label
	summary *canvas.Text
	prev    *widget.Button
	next    *widget.Button
}

// showSky opens the whole year's sky.
func (u *UI) showSky() {
	f := &skyFull{u: u, v: newSkyView(u, true)}
	f.title = widget.NewLabelWithStyle("", fyne.TextAlignCenter, headingStyle)
	f.summary = smallGrey("")
	f.prev = widget.NewButtonWithIcon("", theme.NavigateBackIcon(), func() { f.step(-1) })
	f.next = widget.NewButtonWithIcon("", theme.NavigateNextIcon(), func() { f.step(1) })
	f.prev.Importance, f.next.Importance = widget.LowImportance, widget.LowImportance
	ws := u.w.Canvas().Size()
	side := max(min(ws.Width*0.7, ws.Height*0.72), 360)
	room := canvas.NewRectangle(color.Transparent)
	room.SetMinSize(fyne.NewSize(side, side*0.86))
	content := container.NewBorder(nil, container.NewCenter(f.summary), nil, nil, container.NewStack(room, f.v))
	m := newModal("Sky", "", "Close", content, func(bool) {
		f.v.stop()
		u.skyFull = nil
	}, u.w)
	m.headRight(container.NewHBox(f.prev, f.title, f.next))
	u.skyFull = f
	d := u.loadSky()
	f.year, _ = u.skyNow(d)
	f.load(d)
	m.Show()
	f.v.updateMotion()
}

// load shows the stars as they are now, in the year shown.
func (f *skyFull) load(d skyData) {
	f.data = d
	f.years = f.years[:0]
	for y := range d.years {
		f.years = append(f.years, y)
	}
	now, month := f.u.skyNow(d)
	if !slices.Contains(f.years, now) {
		f.years = append(f.years, now)
	}
	slices.Sort(f.years)
	if !slices.Contains(f.years, f.year) {
		f.year = now
	}
	if f.year != now {
		month = 0
	}
	yr := d.years[f.year]
	f.v.show(yr, month)
	stars, figures := 0, 0
	if yr != nil {
		stars = len(yr.Stars)
		for _, l := range yr.Lines {
			if len(l) > 0 {
				figures++
			}
		}
	}
	f.title.SetText(fmt.Sprint(f.year))
	f.summary.Text = plural(stars, "star") + " · " + plural(figures, "constellation")
	if stars == 0 {
		f.summary.Text = "No stars yet: each Pomodoro finished, and each Flow session of 10 minutes or more, lights one."
	}
	f.summary.Refresh()
	i := slices.Index(f.years, f.year)
	enableIf(f.prev, i > 0)
	enableIf(f.next, i < len(f.years)-1)
}

// step shows the year before (-1) or after (1) that has stars.
func (f *skyFull) step(d int) {
	if i := slices.Index(f.years, f.year) + d; i >= 0 && i < len(f.years) {
		f.year = f.years[i]
		f.load(f.data)
	}
}

// enableIf enables w, or disables it.
func enableIf(w fyne.Disableable, on bool) {
	if on {
		w.Enable()
	} else {
		w.Disable()
	}
}

// ---------------------------------------------------------------- testing

// buildSkyTest is Settings' card for trying the sky out, for now: it adds
// a month or a year of made-up focus, after the last month with stars, to
// watch the sky form (on Home's Sky panel, or the whole year).
func (p *settingsPage) buildSkyTest() fyne.CanvasObject {
	u := p.u
	count := widget.NewLabel("")
	count.Importance = widget.LowImportance
	count.Wrapping = fyne.TextWrapWord
	show := func() {
		test := u.svc.SkyTestStars()
		if len(test) == 0 {
			count.SetText("No test stars.")
			return
		}
		first, last := test[0].At, test[0].At
		for _, s := range test {
			if s.At.Before(first) {
				first = s.At
			}
			if s.At.After(last) {
				last = s.At
			}
		}
		count.SetText(fmt.Sprintf("%s, %s to %s.", plural(len(test), "test star"),
			first.In(time.Local).Format("Jan 2006"), last.In(time.Local).Format("Jan 2006")))
	}
	add := func(months int) func() {
		return func() {
			if err := u.svc.AddSkyTestMonths(months); err != nil {
				showErrAt(u.w, "Add test stars", err)
				return
			}
			show()
			u.toast.note("Added: Home's Sky panel lights them as you look (or open the whole year).")
		}
	}
	month := widget.NewButtonWithIcon("Add a month of stars", iconStar, add(1))
	year := widget.NewButtonWithIcon("Add a year of stars", iconStar, add(12))
	clear := widget.NewButtonWithIcon("Clear test stars", theme.DeleteIcon(), func() {
		showErr(u.w, u.svc.ClearSkyTest())
		show()
	})
	show()
	return settingsCard("Sky (testing)", container.NewVBox(
		p.help("Temporary, to see how the sky forms: each button adds made-up focus after the last month with stars. "+
			"Test stars are kept apart from your history: Stats don't count them."),
		container.NewHBox(month, year, clear), count))
}
