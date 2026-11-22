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
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
)

// Each restriction is a strip at the top of its tab: the timer's on
// Timers (stopping or skipping a focus session, loosening the timer) and
// blocking's on Blocking (pausing, weakening blocks and lists, Focus now,
// quitting, restoring, the protection). It is a slider of three stops
// that applies as it is let go, with no Save. What it weighs shows
// without a dialog: a line under it says what the level asks and, while
// the handle is on another stop, what moving there costs; and the track
// is grey, amber or the accent (with a lock) by the level. A change is
// made at once: lowering the level only asks for its unlock first.

// levelStops is how many stops a strip's slider has.
const levelStops = 3

// waitSteps are the countdowns the Wait slider stops at, in seconds.
var waitSteps = []int{5, 10, 15, 20, 30, 45, 60, 90, 120, 180, 240, 300}

// levelColor is the track's colour at stop i: grey, amber, the accent.
func levelColor(i int) color.Color {
	switch i {
	case 1:
		return hex(0xeda100)
	case 2:
		return accent()
	}
	return mutedInk
}

// restrictionKind is what a strip sets: the timer's restriction (never the
// password, no Custom) or blocking's.
type restrictionKind struct {
	timer  bool
	title  string
	levels []string // the slider's stops, in order
}

var (
	timerKind    = restrictionKind{timer: true, title: "Timer restriction", levels: []string{model.LevelNone, model.LevelWait, model.LevelStrict}}
	blockingKind = restrictionKind{title: "Blocking restriction", levels: []string{model.LevelPassword, model.LevelWait, model.LevelStrict}}
)

func (k restrictionKind) level(st model.Settings) string {
	if k.timer {
		return st.TimerLevel
	}
	return st.ProtectionLevel
}

func (k restrictionKind) setLevel(st *model.Settings, l string) {
	if k.timer {
		st.TimerLevel = l
	} else {
		st.ProtectionLevel = l
	}
}

func (k restrictionKind) waitSec(st model.Settings) int {
	if k.timer {
		return st.TimerWaitSec
	}
	return st.WaitSec
}

func (k restrictionKind) setWaitSec(st *model.Settings, sec int) {
	if k.timer {
		st.TimerWaitSec = sec
	} else {
		st.WaitSec = sec
	}
}

// needsPassword reports whether level l asks for the password (so needs
// one set): blocking's Password only and Strict.
func (k restrictionKind) needsPassword(l string) bool {
	return !k.timer && (l == model.LevelPassword || l == model.LevelStrict)
}

// stop is the stop st's level is at, and whether that is only the nearest
// (blocking's Custom): the characters to type are Strict's, a countdown
// Wait's, the password alone Password only's.
func (k restrictionKind) stop(st model.Settings) (stop int, custom bool) {
	for i, l := range k.levels {
		if k.level(st) == l {
			return i, false
		}
	}
	switch {
	case st.ChallengeLen > 0:
		return 2, true
	case st.UnlockWait() > 0:
		return 1, true
	}
	return 0, true
}

// asks says what the restriction at st asks for.
func (k restrictionKind) asks(st model.Settings) string {
	if k.timer {
		const what = "Stopping or skipping a focus session, or loosening the timer"
		switch st.TimerLevel {
		case model.LevelWait:
			return what + ": confirm after " + waitText(st.TimerWaitSec) + "."
		case model.LevelStrict:
			return fmt.Sprintf("%s: type %d or more characters (at most %d).", what, model.TimerChallengeLen, model.TimerChallengeMaxLen)
		}
		return "Nothing is asked: stopping or skipping a focus session, or loosening the timer, happens at once."
	}
	const what = "Pausing, stopping Focus now, weakening a block or quitting"
	switch st.ProtectionLevel {
	case model.LevelPassword:
		return what + ": the password."
	case model.LevelWait:
		s := what + ": confirm after " + waitText(st.WaitSec)
		if st.RequirePassword && st.Password != "" {
			s += ", with the password"
		}
		return s + "."
	case model.LevelStrict:
		return fmt.Sprintf("%s: type %d or more characters and the password.", what, st.ChallengeLen)
	}
	return "Custom: set one by one under Protection → Advanced, below."
}

// unlockAsks says what an unlock of the restriction at st asks for, as
// "needs …".
func (k restrictionKind) unlockAsks(st model.Settings) string {
	switch l := k.level(st); {
	case l == model.LevelWait:
		s := "the " + waitText(k.waitSec(st)) + " countdown"
		if !k.timer && st.RequirePassword && st.Password != "" {
			s += " and the password"
		}
		return s
	case l == model.LevelStrict && k.timer:
		return "the characters"
	case l == model.LevelStrict:
		return "the characters and the password"
	case l == model.LevelPassword:
		return "the password"
	}
	return "an unlock"
}

// restriction is a strip: the slider and the stops' names, the line saying
// what it means, Wait's countdown (and blocking's password tick), and a
// password to set for a level asking for it.
type restriction struct {
	p       *settingsPage
	kind    restrictionKind
	obj     fyne.CanvasObject
	slider  *levelSlider
	names   []*canvas.Text
	tag     *widget.Label // "Custom"
	say     *widget.Label
	waitRow *fyne.Container
	wait    *widget.Slider // an index into waitSteps
	waitLbl *widget.Label
	askPw   *kbCheck
	pwRow   *fyne.Container
	pw      *noPasteEntry
	pwFor   string          // the level a password is being set for (Password only, Strict, or Wait's tick)
	rows    *fyne.Container // all of it, in the frosted panel
	asking  bool            // a change is being made (an unlock asked for): the handle stays where it was let go
	loading bool
	held    bool // refresh under way: the line under the slider lays nothing out, refresh does once
	// relayout lays the page out again as the strip changes height (rows
	// shown and hidden, the line wrapping); tests may leave it nil.
	relayout func()
	height   float32 // the strip's height when last laid out
}

func newRestriction(p *settingsPage, kind restrictionKind) *restriction {
	r := &restriction{p: p, kind: kind}
	r.slider = newLevelSlider()
	r.slider.onMove = r.moved
	r.slider.onPick = r.picked
	for _, l := range kind.levels {
		t := canvas.NewText(app.LevelLabel(l), cMuted())
		t.TextSize = theme.TextSize() * 0.95
		r.names = append(r.names, t)
	}
	r.tag = widget.NewLabelWithStyle("Custom", fyne.TextAlignTrailing, fyne.TextStyle{Italic: true})
	r.tag.Importance = widget.LowImportance
	r.say = widget.NewLabel("")
	r.say.Wrapping = fyne.TextWrapWord
	r.wait = widget.NewSlider(0, float64(len(waitSteps)-1))
	r.wait.Step = 1
	r.waitLbl = widget.NewLabel("")
	r.wait.OnChanged = func(v float64) {
		if r.loading {
			return
		}
		r.waitLbl.SetText(waitText(waitSteps[int(v)]))
		r.showSay(r.waitSays(waitSteps[int(v)]))
	}
	r.wait.OnChangeEnded = func(v float64) {
		// Let go where it showed the countdown (which Advanced may have
		// set between the steps), it changes nothing.
		if cur := kind.waitSec(r.svcSettings()); r.loading || waitSteps[int(v)] == cur || int(v) == nearestStep(cur) {
			r.waitLbl.SetText(waitText(cur))
			r.showSay(r.levelSays(model.LevelWait))
			return
		}
		sec := waitSteps[int(v)]
		r.save("Change the countdown", func(st *model.Settings) { kind.setWaitSec(st, sec) })
	}
	r.askPw = newCheck("Also ask for the password", func(on bool) {
		if r.loading {
			return
		}
		st := r.svcSettings()
		if on && st.Password == "" {
			r.askPassword(model.LevelWait)
			return
		}
		r.save("Ask for the password", func(st *model.Settings) { st.RequirePassword = on })
	})
	r.pw = newNoPastePassword()
	r.pw.SetPlaceHolder("A password to unlock with")
	r.pw.OnSubmitted = func(string) { r.setPassword() }
	use := newButtonWithIcon("Use it", theme.ConfirmIcon(), r.setPassword)
	use.Importance = widget.HighImportance
	notNow := newButton("Not now", func() {
		r.pwFor = ""
		r.pw.SetText("")
		r.refresh()
	})
	r.pwRow = container.NewBorder(nil, nil, widget.NewLabel("Password"), container.NewHBox(notNow, use), r.pw)
	right := []fyne.CanvasObject{container.NewGridWrap(fyne.NewSize(80, 36), r.waitLbl)}
	if !kind.timer {
		right = append(right, r.askPw)
	}
	r.waitRow = container.NewBorder(nil, nil, widget.NewLabel("Countdown"), container.NewHBox(right...), r.wait)

	heading := widget.NewLabelWithStyle(kind.title, fyne.TextAlignLeading, headingStyle)
	heading.SizeName = theme.SizeNameSubHeadingText // as every Settings card's title
	names := container.New(stopNames{}, r.names[0], r.names[1], r.names[2])
	r.rows = container.NewVBox(
		container.NewBorder(nil, nil, nil, r.tag, container.NewHBox(heading, p.u.whatsThis("restrictions"))),
		r.slider, names, r.say, r.waitRow, r.pwRow)
	if kind.timer {
		help := widget.NewLabel("If a focus session is also blocking apps, stopping it asks for whichever is stricter: this restriction or the Blocking restriction.")
		help.Wrapping = fyne.TextWrapWord
		help.Importance = widget.LowImportance
		r.rows.Add(help)
	}
	r.obj = glassPad(r.rows, 8, 8, settingsPad, settingsPad) // a Settings card
	return r
}

func (r *restriction) svcSettings() model.Settings { return r.p.u.svc.Settings() }

// pickedForPassword reports whether the handle waits on a level picked
// until a password is set for it.
func (r *restriction) pickedForPassword() bool { return r.pwFor != "" && r.pwFor != model.LevelWait }

// refresh shows the level as it is.
func (r *restriction) refresh() {
	st := r.svcSettings()
	k := r.kind
	stop, custom := k.stop(st)
	if !r.asking && !r.pickedForPassword() {
		r.slider.set(stop, custom)
	}
	if custom {
		r.tag.Show()
	} else {
		r.tag.Hide()
	}
	shown := r.slider.stop
	for i, t := range r.names {
		t.Color, t.TextStyle = cMuted(), fyne.TextStyle{}
		if i == shown {
			t.Color, t.TextStyle = cInk(), fyne.TextStyle{Bold: true}
		}
		t.Refresh()
	}
	r.loading = true
	r.wait.SetValue(float64(nearestStep(k.waitSec(st))))
	r.waitLbl.SetText(waitText(k.waitSec(st)))
	r.askPw.SetChecked(st.RequirePassword && st.Password != "")
	r.loading = false
	if k.level(st) == model.LevelWait && !r.pickedForPassword() {
		r.waitRow.Show()
	} else {
		r.waitRow.Hide()
	}
	if r.pwFor != "" {
		r.pwRow.Show()
	} else {
		r.pwRow.Hide()
	}
	r.held = true
	r.moved(shown)
	if custom && !r.asking && r.pwFor == "" {
		r.showSay(k.asks(st)) // what Custom is, not a move to the stop nearest
	}
	r.held = false
	r.fit()
}

// fit lays the strip out again (rows shown and hidden), and the page if
// the strip's height changed.
func (r *restriction) fit() {
	if h := r.obj.MinSize().Height; h != r.height && r.relayout != nil {
		r.height = h
		r.relayout()
		return
	}
	r.rows.Refresh()
}

// moved says what stop i means, or costs, as the handle comes to it.
func (r *restriction) moved(i int) {
	for j, t := range r.names {
		on := j == i
		if on != t.TextStyle.Bold {
			t.Color, t.TextStyle = cMuted(), fyne.TextStyle{}
			if on {
				t.Color, t.TextStyle = cInk(), fyne.TextStyle{Bold: true}
			}
			t.Refresh()
		}
	}
	r.showSay(r.levelSays(r.kind.levels[i]))
}

func (r *restriction) showSay(s string) {
	if r.say.Text != s {
		r.say.SetText(s)
		if !r.held {
			r.fit() // it may wrap onto more lines, or fewer
		}
	}
}

// picked makes the level at stop i, as the handle is let go there.
func (r *restriction) picked(i int) {
	st := r.svcSettings()
	k := r.kind
	l := k.levels[i]
	r.pwFor = ""
	if l == k.level(st) {
		r.refresh()
		return
	}
	if k.needsPassword(l) && st.Password == "" {
		r.askPassword(l)
		return
	}
	r.save("Change the "+strings.ToLower(k.title)+" to "+app.LevelLabel(l), func(st *model.Settings) { k.setLevel(st, l) })
}

// askPassword shows the row a password is set in, for level l.
func (r *restriction) askPassword(l string) {
	r.pwFor = l
	r.pw.SetText("")
	r.refresh()
	r.p.u.w.Canvas().Focus(r.pw)
}

// setPassword sets the password typed, asked for from now on, and the
// level it was for.
func (r *restriction) setPassword() {
	pw, l := r.pw.Text, r.pwFor
	if pw == "" {
		showErr(r.p.u.w, errors.New("type a password first"))
		return
	}
	r.save("Set the password", func(st *model.Settings) {
		st.Password, st.RequirePassword = pw, true
		if r.kind.needsPassword(l) {
			r.kind.setLevel(st, l)
		}
	})
}

// save makes a change to the restriction, with the unlock it needs, and
// says "Saved".
func (r *restriction) save(title string, change func(*model.Settings)) {
	u := r.p.u
	r.asking = true
	made := false
	withUnlockThen(u.w, u.svc, title, func(tok string) error {
		st := u.svc.Settings() // as they are on each try
		change(&st)
		err := u.svc.SaveSettings(st, tok)
		if err == nil {
			made = true
			r.p.saved.show()
		}
		return err
	}, func() {
		r.asking = false
		if made {
			r.pwFor = ""
			r.pw.SetText("")
		}
		r.refresh()
	})
}

// levelSays is the line under the slider for level l: what it asks, and
// what moving to it costs when it isn't the level now.
func (r *restriction) levelSays(l string) string {
	cur := r.svcSettings()
	k := r.kind
	st := cur
	k.setLevel(&st, l)
	st.Sanitize()
	asks := k.asks(st)
	if l == k.level(cur) {
		return asks
	}
	if r.pwFor == l && k.needsPassword(l) {
		return app.LevelLabel(l) + " asks for the password: set one to use it."
	}
	return r.costSays(cur, st, "Raising it to", "Lowering it to "+app.LevelLabel(l)) + " " + asks
}

// waitSays is the line under the slider for a countdown of sec.
func (r *restriction) waitSays(sec int) string {
	cur := r.svcSettings()
	k := r.kind
	st := cur
	k.setWaitSec(&st, sec)
	if sec >= k.waitSec(cur) {
		return k.asks(st)
	}
	return r.costSays(cur, st, "", "A shorter countdown") + " " + k.asks(st)
}

// costSays says what saving st costs from cur, all of it made at once:
// down (its subject) needs cur's unlock first; up needs nothing (said
// only with up set).
func (r *restriction) costSays(cur, st model.Settings, up, down string) string {
	c := r.p.u.svc.CostOf(st)
	switch {
	case errors.Is(c.Err, app.ErrStrict):
		return "It can't be lowered while a strict block is on or about to start."
	case errors.Is(c.Err, app.ErrNeedPassword):
		return app.LevelLabel(r.kind.level(st)) + " asks for the password: set one to use it."
	case !c.Looser:
		if up == "" {
			return ""
		}
		return up + " " + app.LevelLabel(r.kind.level(st)) + " is made at once."
	case !c.Unlock: // the level now asks nothing
		return down + " is made at once."
	}
	return down + " needs " + r.kind.unlockAsks(cur) + ", then is made at once."
}

// waitText is a countdown of sec seconds, for people.
func waitText(sec int) string {
	switch {
	case sec < 60:
		return fmt.Sprintf("%d s", sec)
	case sec%60 == 0:
		return fmt.Sprintf("%d min", sec/60)
	}
	return fmt.Sprintf("%d min %d s", sec/60, sec%60)
}

// nearestStep is the Wait slider's step nearest sec.
func nearestStep(sec int) int {
	best := 0
	for i, s := range waitSteps {
		if abs(s-sec) < abs(waitSteps[best]-sec) {
			best = i
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// stopNames lays the stops' names out under them: the first at the left,
// the middle one centred, the last at the right.
type stopNames struct{}

func (stopNames) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for _, o := range objs {
		m := o.MinSize()
		s.Width += m.Width + 2*theme.Padding()
		s.Height = max(s.Height, m.Height)
	}
	return s
}

func (stopNames) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for i, o := range objs {
		m := o.MinSize()
		x := float32(0)
		switch i {
		case 1:
			x = (size.Width - m.Width) / 2
		case 2:
			x = size.Width - m.Width
		}
		o.Move(fyne.NewPos(x, 0))
		o.Resize(m)
	}
}

// ---------------------------------------------------------------- the slider

// The slider's handle, and the room kept round it for the focus ring.
const (
	handleR   = 11
	stopR     = 7 // a stop's dot
	sliderPad = 15
)

// levelSlider is the restriction level's slider: three stops on a track
// in the level's colour up to the handle, and the handle on the level's
// stop (hollow for Custom, on the stop nearest), with a lock at Strict.
// Dragged, clicked, or
// moved with the arrow keys, it says where it is let go (onPick), and
// which stop it is nearest as it is dragged (onMove).
type levelSlider struct {
	widget.BaseWidget
	stop    int
	custom  bool
	drag    float32 // the handle's place while dragged, 0–1; -1 not dragged
	near    int     // the stop nearest it then
	focused bool
	onMove  func(stop int)
	onPick  func(stop int)
}

var (
	_ fyne.Draggable     = (*levelSlider)(nil)
	_ fyne.Tappable      = (*levelSlider)(nil)
	_ fyne.Focusable     = (*levelSlider)(nil)
	_ desktop.Cursorable = (*levelSlider)(nil)
)

func newLevelSlider() *levelSlider {
	s := &levelSlider{drag: -1}
	s.ExtendBaseWidget(s)
	return s
}

// set shows the level at stop (Custom: only the nearest).
func (s *levelSlider) set(stop int, custom bool) {
	s.stop, s.custom, s.drag, s.near = stop, custom, -1, stop
	s.Refresh()
}

// place is the handle's place on the track, 0–1.
func (s *levelSlider) place() float32 {
	if s.drag >= 0 {
		return s.drag
	}
	return float32(s.stop) / float32(levelStops-1)
}

// shown is the stop the handle shows: the nearest while dragged.
func (s *levelSlider) shown() int {
	if s.drag >= 0 {
		return s.near
	}
	return s.stop
}

func (s *levelSlider) placeAt(x float32) float32 {
	w := s.Size().Width - 2*sliderPad
	if w <= 0 {
		return 0
	}
	return float32(math.Max(0, math.Min(1, float64((x-sliderPad)/w))))
}

func nearestStop(f float32) int { return int(math.Round(float64(f) * float64(levelStops-1))) }

func (s *levelSlider) Tapped(e *fyne.PointEvent) {
	s.pick(nearestStop(s.placeAt(e.Position.X)))
}

func (s *levelSlider) Dragged(e *fyne.DragEvent) {
	s.drag = s.placeAt(e.Position.X)
	if n := nearestStop(s.drag); n != s.near || s.Size().Width == 0 {
		s.near = n
		if s.onMove != nil {
			s.onMove(n)
		}
	}
	s.Refresh()
}

func (s *levelSlider) DragEnd() {
	if s.drag < 0 {
		return
	}
	s.pick(nearestStop(s.drag))
}

// pick puts the handle on stop i and says so.
func (s *levelSlider) pick(i int) {
	s.stop, s.drag, s.near = i, -1, i
	s.Refresh()
	if s.onMove != nil {
		s.onMove(i)
	}
	if s.onPick != nil {
		s.onPick(i)
	}
}

func (s *levelSlider) FocusGained()   { s.focused = true; s.Refresh() }
func (s *levelSlider) FocusLost()     { s.focused = false; s.Refresh() }
func (s *levelSlider) TypedRune(rune) {}

func (s *levelSlider) TypedKey(k *fyne.KeyEvent) {
	switch k.Name {
	case fyne.KeyLeft, fyne.KeyDown:
		if s.stop > 0 {
			s.pick(s.stop - 1)
		}
	case fyne.KeyRight, fyne.KeyUp:
		if s.stop < levelStops-1 {
			s.pick(s.stop + 1)
		}
	case fyne.KeyHome:
		s.pick(0)
	case fyne.KeyEnd:
		s.pick(levelStops - 1)
	default:
		passWindowKey(s, k)
	}
}

func (s *levelSlider) Cursor() desktop.Cursor { return desktop.PointerCursor }

func (s *levelSlider) CreateRenderer() fyne.WidgetRenderer {
	r := &levelSliderRenderer{s: s,
		track: canvas.NewRectangle(color.Transparent), fill: canvas.NewRectangle(color.Transparent),
		ring:   canvas.NewCircle(color.Transparent),
		handle: canvas.NewCircle(color.Transparent),
		lock:   canvas.NewImageFromResource(theme.NewColoredResource(iconLock, theme.ColorNameForegroundOnPrimary))}
	r.track.CornerRadius, r.fill.CornerRadius = 3, 3
	r.lock.FillMode = canvas.ImageFillContain
	for range levelStops {
		r.dots = append(r.dots, canvas.NewCircle(color.Transparent))
	}
	r.objs = []fyne.CanvasObject{r.track, r.fill}
	for _, d := range r.dots {
		r.objs = append(r.objs, d)
	}
	r.objs = append(r.objs, r.ring, r.handle, r.lock)
	return r
}

type levelSliderRenderer struct {
	s            *levelSlider
	track, fill  *canvas.Rectangle
	dots         []*canvas.Circle
	ring, handle *canvas.Circle
	lock         *canvas.Image
	objs         []fyne.CanvasObject
}

func (r *levelSliderRenderer) MinSize() fyne.Size           { return fyne.NewSize(200, 2*sliderPad) }
func (r *levelSliderRenderer) Objects() []fyne.CanvasObject { return r.objs }
func (r *levelSliderRenderer) Destroy()                     {}

func (r *levelSliderRenderer) Layout(size fyne.Size) {
	w := size.Width - 2*sliderPad
	mid := size.Height / 2
	x := func(f float32) float32 { return sliderPad + f*w }
	circle := func(c *canvas.Circle, cx, rad float32) {
		c.Move(fyne.NewPos(cx-rad, mid-rad))
		c.Resize(fyne.NewSize(2*rad, 2*rad))
	}
	r.track.Move(fyne.NewPos(sliderPad, mid-3))
	r.track.Resize(fyne.NewSize(w, 6))
	at := x(r.s.place())
	r.fill.Move(fyne.NewPos(sliderPad, mid-3))
	r.fill.Resize(fyne.NewSize(at-sliderPad, 6))
	for i, d := range r.dots {
		circle(d, x(float32(i)/float32(levelStops-1)), stopR)
	}
	circle(r.ring, at, sliderPad)
	circle(r.handle, at, handleR)
	r.lock.Move(fyne.NewPos(at-6, mid-6))
	r.lock.Resize(fyne.NewSize(12, 12))
}

func (r *levelSliderRenderer) Refresh() {
	s := r.s
	shown := s.shown()
	c := levelColor(shown)
	r.track.FillColor = color.NRGBA{R: 255, G: 255, B: 255, A: 0x24}
	r.fill.FillColor = c
	for i, d := range r.dots {
		// A dark rim keeps a stop apart from the track, coloured or not.
		d.StrokeColor, d.StrokeWidth = surface, 2
		d.FillColor = color.NRGBA{R: 255, G: 255, B: 255, A: 0x50}
		if float32(i) <= s.place()*float32(levelStops-1)+0.01 {
			d.FillColor = c
		}
		d.Refresh()
	}
	r.handle.StrokeWidth, r.handle.StrokeColor = 0, color.Transparent
	r.handle.FillColor = c
	if s.custom && s.drag < 0 {
		r.handle.FillColor = surface
		r.handle.StrokeColor, r.handle.StrokeWidth = c, 2.5
	}
	r.ring.Hidden = !s.focused
	r.ring.FillColor = color.Transparent
	r.ring.StrokeColor, r.ring.StrokeWidth = accentA(0x90), 2
	r.lock.Hidden = shown != levelStops-1 || (s.custom && s.drag < 0)
	r.Layout(s.Size())
	canvas.Refresh(s)
}
