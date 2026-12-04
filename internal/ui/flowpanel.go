package ui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/focus"
	"nogame/internal/model"
)

// The Flow side of the timer panel: the same panel as Pomodoro (steppers
// while idle, the time and buttons while running, a bar at the bottom),
// with a tab to choose between them.

var timerTabs = []string{"Pomodoro", "Flow"}

// flowParts are the Flow side's widgets.
type flowParts struct {
	tabs        *segTabs
	settingTabs bool // tick is setting the tab: not a choice
	pomoIdle    *fyne.Container
	idle        *fyne.Container
	steppers    []*stepper
	focusCtl    *fyne.Container // PAUSE · BREAK · LONG BREAK · STOP
	breakCtl    *fyne.Container // PAUSE · FOCUS · STOP
	pause       *kbButton
	brk         *kbButton
	long        *waitButton // fills up toward the long break
	breakPause  *kbButton
	barKey      string     // what the bar shows, to redraw it only when that changes
	batch       *stepBatch // the Flow arrows' changes, asked about together
	// A timer for the arrows' rest (stepBatch), Pomodoro's too; tests
	// replace it.
	after func(time.Duration, func())
}

// stepQuiet is how long a timer's arrows rest before the changes made
// with them are asked about.
const stepQuiet = 2 * time.Second

// buildFlow makes the Flow side and the tabs. Called by buildPomodoro.
func (p *dashPage) buildFlow() {
	f := &p.flow
	f.after = func(d time.Duration, fn func()) { time.AfterFunc(d, func() { fyne.Do(fn) }) }
	f.tabs = newSegTabs(timerTabs, func(sel string) {
		if f.settingTabs {
			return
		}
		mode := model.TimerPomodoro
		if sel == timerTabs[1] {
			mode = model.TimerFlow
		}
		if err := p.u.svc.SetTimerMode(mode); err != nil {
			showErr(p.errWindow(), err)
			p.tick(time.Now()) // back to the timer that is on
		}
	})
	f.steppers = []*stepper{
		p.newStepper("Long break", "min", 5, 5, 120, func(s model.Settings) int { return s.FlowLongBreakMin }, func(s *model.Settings, v int) { s.FlowLongBreakMin = v }),
		p.newStepper("Long break after", "min focus", 10, 10, 600, func(s model.Settings) int { return s.FlowLongAfterMin }, func(s *model.Settings, v int) { s.FlowLongAfterMin = v }),
		p.newStepper("1 min break per", "min focus", model.FlowEarnStepSec, model.FlowEarnMinSec, model.FlowEarnMaxSec, func(s model.Settings) int { return s.FlowEarnEverySec }, func(s *model.Settings, v int) { s.FlowEarnEverySec = v }),
		p.newStepper("Break available after", "min", 5, 0, 120, func(s model.Settings) int { return s.FlowMinFocusMin }, func(s *model.Settings, v int) { s.FlowMinFocusMin = v }),
	}
	f.steppers[2].format = halfMin // in seconds, shown in minutes
	f.batch = &stepBatch{p: p, title: "Change the Flow timer", steppers: f.steppers}
	cols := make([]fyne.CanvasObject, len(f.steppers))
	for i, s := range f.steppers {
		s.batch = f.batch
		cols[i] = s.obj
	}
	// Each column as wide as its label needs, the room left shared out:
	// equal columns would all be as wide as "Break available after".
	f.idle = container.New(vstack{}, container.New(fitColumns{gap: theme.Padding()}, cols...))
	f.idle.Hide()

	svc := p.u.svc
	f.pause = newButtonWithIcon("PAUSE", theme.MediaPauseIcon(), p.u.trayFocusAction)
	f.brk = newButtonWithIcon("BREAK", iconBreak, func() { svc.FocusTakeBreak(false) })
	f.long = newWaitButton(p.u.tips, "LONG", iconStar, func() { svc.FocusTakeBreak(true) })
	stop := newButtonWithIcon("STOP", theme.MediaStopIcon(), p.inWindow(p.u.stopFocusDialog))
	f.focusCtl = container.NewGridWithColumns(4, f.pause, f.brk, f.long, stop)
	f.focusCtl.Hide()
	f.breakPause = newButtonWithIcon("PAUSE", theme.MediaPauseIcon(), p.u.trayFocusAction)
	back := newButtonWithIcon("FOCUS", theme.MediaPlayIcon(), svc.FocusEndBreak)
	stop2 := newButtonWithIcon("STOP", theme.MediaStopIcon(), p.inWindow(p.u.stopFocusDialog))
	f.breakCtl = container.NewGridWithColumns(3, f.breakPause, back, stop2)
	f.breakCtl.Hide()
}

// tickFlow shows the tabs, and the Flow side if flow (the timer on is
// Flow): its steppers or buttons, and its bar. now is the computer's time,
// at the app's (as dashPage.tick).
func (p *dashPage) tickFlow(fs focus.State, st model.Settings, flow bool, now, at time.Time) {
	f := &p.flow
	if sel := timerTabs[map[bool]int{false: 0, true: 1}[flow]]; f.tabs.Selected != sel {
		f.settingTabs = true
		f.tabs.SetSelected(sel)
		f.settingTabs = false
	}
	switch on := !fs.Active(); { // the timer can't be switched mid-phase
	case on && f.tabs.Disabled():
		f.tabs.Enable()
	case !on && !f.tabs.Disabled():
		f.tabs.Disable()
	}
	if !flow {
		f.idle.Hide()
		f.pomoIdle.Show()
		f.focusCtl.Hide()
		f.breakCtl.Hide()
		return
	}
	f.pomoIdle.Hide()
	f.idle.Show()
	v := p.u.svc.FocusFlow()
	f.focusCtl.Hide()
	f.breakCtl.Hide()
	if fs.Active() {
		p.controls.Hide()
		pause := f.pause
		if fs.Phase == model.PhaseFocus {
			f.focusCtl.Show()
			enable(f.brk, v.CanBreak)
			left := max(v.LongIn, v.BreakIn)
			f.long.set(longProgress(v, st), v.CanLong, fmt.Sprintf("Long break (%s) after %s more focus", mins(v.Long), mins(left)))
		} else {
			f.breakCtl.Show()
			pause = f.breakPause
		}
		if fs.Paused {
			pause.show("RESUME", theme.MediaPlayIcon())
		} else {
			pause.show("PAUSE", theme.MediaPauseIcon())
		}
	}

	fill, text, tip := flowBar(fs, v, st, now, at)
	if key := fmt.Sprintf("%d|%s|%s", int(fill*1000), text, tip); key != f.barKey || p.cycle.draw == nil {
		f.barKey = key
		p.cycleView = cycleKey{steps: -1} // so that Pomodoro's cycle is drawn again when it is back
		p.cycle.setDraw(flowDraw(fill, text, tip))
	}
}

// flowBar is what is under the Flow timer. Idle, a bar filling toward the
// long break, with the break time saved up; while a phase runs, only a line
// of text (fill < 0: no bar): the break time earned, or when the break
// ends. now is the computer's time, at the app's (as dashPage.tick).
func flowBar(fs focus.State, v focus.FlowView, st model.Settings, now, at time.Time) (fill float64, text, tip string) {
	toward := func() float64 { return focusShare(v.LongIn, st.FlowLongAfterMin) }
	longTip := fmt.Sprintf("Long break (%s) after %d min of focus", mins(v.Long), st.FlowLongAfterMin)
	longLine := func() string {
		if v.LongIn == 0 {
			return "long break ready"
		}
		return "long break in " + mins(v.LongIn)
	}
	switch {
	case fs.Active() && fs.Phase == model.PhaseFocus:
		fill, text = -1, "Break earned "+mmss(v.Break)
		tip = fmt.Sprintf("1 min of break per %s min of focus, up to %d min, once a session has run %d min · %s",
			halfMin(st.FlowEarnEverySec), st.FlowMaxBreakMin, st.FlowMinFocusMin, longTip)
	case fs.Active():
		fill, text = -1, "Back to focus at "+hhmm(now.Add(fs.Remaining(at)), st.Clock12h)
		if fs.Paused {
			text = mmss(fs.Remaining(at)) + " of break left"
		}
		tip = "End it early with Focus: what is left is kept for the next " + fs.Phase.Label()
	default:
		fill = toward()
		switch {
		case v.Break >= time.Second && !v.ExpiresAt.IsZero():
			text = fmt.Sprintf("%s of break saved · %s", mmss(v.Break), longLine())
			tip = fmt.Sprintf("%s of it is lost at %s if it isn't taken", mins(v.Expiring), hhmm(v.ExpiresAt.Add(now.Sub(at)), st.Clock12h))
		case v.LongIn == 0:
			text, tip = "Long break ready", longTip
		default:
			text = fmt.Sprintf("Focus earns 1 min of break per %s min of focus", halfMin(st.FlowEarnEverySec))
			tip = longTip
		}
	}
	return fill, text, tip
}

// longProgress is how near a Flow session is to its long break, 0..1: by
// the focus it still needs toward the long break, or in this session
// before any break, whichever is further off.
func longProgress(v focus.FlowView, st model.Settings) float64 {
	return min(focusShare(v.LongIn, st.FlowLongAfterMin), focusShare(v.BreakIn, min(st.FlowMinFocusMin, st.FlowMaxFocusMin)))
}

// focusShare is how much of wholeMin minutes of focus is done, 0..1, with
// left of it still to go.
func focusShare(left time.Duration, wholeMin int) float64 {
	if wholeMin <= 0 {
		return 1
	}
	return min(max(1-float64(left)/float64(time.Duration(wholeMin)*time.Minute), 0), 1)
}

// flowDraw draws the Flow bar: one tile filling up, with text on it; with
// fill < 0, the text alone.
func flowDraw(fill float64, text, tip string) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		w, h := size.Width, size.Height
		var objs []fyne.CanvasObject
		// On the panel itself, no box or outline: only the focus adding up
		// toward the long break fills in, in amber.
		if fill >= 0 {
			if f := progressFill(float32(fill), w, h, cFocus()); f != nil {
				objs = append(objs, f)
			}
		}
		ts := theme.CaptionTextSize() + 1
		if fill < 0 { // a line of its own: as the panel's other lines
			ts = theme.TextSize()
		}
		t := canvas.NewText(fitText(text, ts, true, w-16), cInk())
		t.TextSize, t.TextStyle.Bold = ts, fill < 0
		t.Alignment = fyne.TextAlignCenter
		th := t.MinSize().Height
		objs = append(objs, place(t, 8, (h-th)/2, w-16, th))
		return objs, []hit{{pos: fyne.Position{}, size: size, tip: tip}}
	}
}

// enable enables or disables a button, only touching it on a change.
func enable(b *kbButton, on bool) {
	if on && b.Disabled() {
		b.Enable()
	} else if !on && !b.Disabled() {
		b.Disable()
	}
}

// mmss is a short duration as 6:24.
func mmss(d time.Duration) string {
	s := int(max(d, 0).Round(time.Second).Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// halfMin is seconds as minutes, to the half minute: 210 is "3½".
func halfMin(sec int) string {
	half := (sec + 15) / 30
	if half%2 == 0 {
		return fmt.Sprint(half / 2)
	}
	return fmt.Sprintf("%d½", half/2)
}

// mins is a duration in whole minutes, rounded up: "53 min".
func mins(d time.Duration) string {
	return fmt.Sprintf("%d min", int((d+time.Minute-1)/time.Minute))
}

// segTabs is a slim row of choices, one always chosen (the timer's
// tabs): as tall as its text, so the panel stays compact.
type segTabs struct {
	widget.BaseWidget
	keyFocus
	options   []string
	Selected  string
	OnChanged func(string)
	disabled  bool
}

func newSegTabs(options []string, changed func(string)) *segTabs {
	t := &segTabs{options: options, Selected: options[0], OnChanged: changed}
	t.ExtendBaseWidget(t)
	return t
}

// SetSelected chooses opt, telling OnChanged if it is a change.
func (t *segTabs) SetSelected(opt string) {
	if opt == t.Selected {
		return
	}
	t.Selected = opt
	t.Refresh()
	if t.OnChanged != nil {
		t.OnChanged(opt)
	}
}

func (t *segTabs) Disable()       { t.disabled = true; t.Refresh() }
func (t *segTabs) Enable()        { t.disabled = false; t.Refresh() }
func (t *segTabs) Disabled() bool { return t.disabled }

func (t *segTabs) Tapped(e *fyne.PointEvent) {
	if t.disabled || len(t.options) == 0 {
		return
	}
	i := int(e.Position.X / (t.Size().Width / float32(len(t.options))))
	t.SetSelected(t.options[min(max(i, 0), len(t.options)-1)])
}

func (t *segTabs) Cursor() desktop.Cursor {
	if t.disabled {
		return desktop.DefaultCursor
	}
	return desktop.PointerCursor
}

func (t *segTabs) CreateRenderer() fyne.WidgetRenderer {
	t.focusable(t, func() string { return "Timer: " + t.Selected }, nil)
	t.keys = t.arrowKeys
	return focusRinged(&t.keyFocus, t.drawn(), 10)
}

func (t *segTabs) drawn() fyne.WidgetRenderer {
	r := &segRenderer{t: t, bg: canvas.NewRectangle(color.Transparent), pill: canvas.NewRectangle(accent())}
	for _, o := range t.options {
		txt := canvas.NewText(o, cInk())
		txt.TextSize = theme.CaptionTextSize() + 1
		txt.TextStyle.Bold = true
		txt.Alignment = fyne.TextAlignCenter
		r.texts = append(r.texts, txt)
	}
	r.Refresh()
	return r
}

type segRenderer struct {
	t        *segTabs
	bg, pill *canvas.Rectangle
	texts    []*canvas.Text
}

const segPadY, segWidth = 2, 92 // a tab: its text and this much room around

func (r *segRenderer) MinSize() fyne.Size {
	h := float32(0)
	for _, t := range r.texts {
		h = max(h, t.MinSize().Height)
	}
	return fyne.NewSize(segWidth*float32(len(r.texts)), h+2*segPadY)
}

func (r *segRenderer) Layout(size fyne.Size) {
	r.bg.Resize(size)
	r.bg.CornerRadius = roundness(size.Height / 2)
	w := size.Width / float32(len(r.texts))
	for i, t := range r.texts {
		t.Move(fyne.NewPos(w*float32(i), (size.Height-t.MinSize().Height)/2))
		t.Resize(fyne.NewSize(w, t.MinSize().Height))
		if r.t.options[i] == r.t.Selected {
			r.pill.Move(fyne.NewPos(w*float32(i), 0))
			r.pill.Resize(fyne.NewSize(w, size.Height))
		}
	}
	r.pill.CornerRadius = roundness(size.Height / 2)
}

func (r *segRenderer) Refresh() {
	r.bg.FillColor = tileFill()
	r.pill.FillColor = accent()
	if r.t.disabled {
		r.pill.FillColor = accentA(0x66)
	}
	for i, t := range r.texts {
		t.Color = cMuted()
		if r.t.options[i] == r.t.Selected {
			t.Color = theme.Color(theme.ColorNameForegroundOnPrimary) // dark on a light accent
		}
		t.Refresh()
	}
	r.Layout(r.t.Size())
	r.bg.Refresh()
	r.pill.Refresh()
}

func (r *segRenderer) Objects() []fyne.CanvasObject {
	objs := []fyne.CanvasObject{r.bg, r.pill}
	for _, t := range r.texts {
		objs = append(objs, t)
	}
	return objs
}

func (r *segRenderer) Destroy() {}

// stepBatch gathers the changes made with one timer's arrows (Pomodoro's
// or Flow's): each click only chooses a value, shown in the accent; once
// the arrows have rested for stepQuiet, all the changes are asked about
// together, so several can be made with one confirmation.
type stepBatch struct {
	p        *dashPage
	title    string // the question's: "Change the Pomodoro timer"
	steppers []*stepper
	gen      int // counts edits: only the last one's rest asks
}

// edited notes a change made with the arrows.
func (b *stepBatch) edited() {
	b.gen++
	gen := b.gen
	b.p.flow.after(stepQuiet, func() {
		if gen == b.gen {
			b.ask()
		}
	})
}

// ask makes the values chosen, together: at once, or, loosening the timer
// (longer breaks, shorter sessions…), once the timer's unlock is given.
// Not given, they are all put back.
func (b *stepBatch) ask() {
	u := b.p.u
	st := u.svc.Settings()
	var lines []string
	for _, s := range b.steppers {
		if s.pending != nil {
			lines = append(lines, fmt.Sprintf("%s: %s → %s %s", s.label, s.text(s.get(st)), s.text(*s.pending), s.unit))
		}
	}
	if len(lines) == 0 {
		return
	}
	if b.p.widget && !u.visible { // asked in the main window
		u.Show()
	}
	withUnlockWhat(u.w, u.svc, b.title, strings.Join(lines, "\n"), func(tok string) error {
		st := u.svc.Settings() // as it is now
		for _, s := range b.steppers {
			if s.pending != nil {
				s.set(&st, *s.pending)
			}
		}
		return u.svc.SaveSettings(st, tok)
	}, func() {
		for _, s := range b.steppers {
			s.pending = nil
		}
		b.p.refresh()
	})
}

// arrowKeys moves the choice left or right, as a click on that side would.
func (t *segTabs) arrowKeys(e *fyne.KeyEvent) bool {
	d := map[fyne.KeyName]int{fyne.KeyLeft: -1, fyne.KeyRight: 1}[e.Name]
	if d == 0 || t.disabled || len(t.options) == 0 {
		return d != 0
	}
	i := slices.Index(t.options, t.Selected) + d
	if i >= 0 && i < len(t.options) {
		t.SetSelected(t.options[i])
	}
	return true
}

// fitColumns lays its objects out in a row, each at least as wide as it
// needs and the room left over shared out equally, all as tall as the
// tallest.
type fitColumns struct{ gap float32 }

func (l fitColumns) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	if len(objs) == 0 {
		return
	}
	need := l.MinSize(objs).Width
	extra := max(size.Width-need, 0) / float32(len(objs))
	x := float32(0)
	for _, o := range objs {
		w := o.MinSize().Width + extra
		o.Move(fyne.NewPos(x, 0))
		o.Resize(fyne.NewSize(w, size.Height))
		x += w + l.gap
	}
}

func (l fitColumns) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var w, h float32
	for _, o := range objs {
		m := o.MinSize()
		w += m.Width
		h = max(h, m.Height)
	}
	if n := len(objs); n > 1 {
		w += l.gap * float32(n-1)
	}
	return fyne.NewSize(w, h)
}
