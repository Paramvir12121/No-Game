package ui

import (
	"image/color"
	"log/slog"
	"runtime"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/platform"
)

// The mini timer is No-Game made small: a little borderless, slightly
// see-through window with
// only the timer (what it is doing, the time, and Start or Pause, Stop and
// a way back), kept above other windows and dragged by its body, so it can
// sit in a corner while you work. On Windows it opens where it was left.
// It opens from Home's More, the tray or Ctrl+M, or at start with Settings
// → Appearance → Open as the mini timer. The main window hides meanwhile.

const (
	miniPosPref   = "mini.pos"   // [x, y] in screen pixels, where it was left
	miniStartPref = "mini.start" // open as the mini timer
)

// miniOpacity is how opaque the mini timer is (of 255): the desktop shows
// through it a little, the time still easy to read. With the mouse over
// it, it is solid (miniSolid).
const (
	miniOpacity = 204 // 80 %
	miniSolid   = 255
)

// miniHoverEvery is how often the mini timer looks whether the mouse is
// over it (Windows tells a window's controls, not the window, when the
// pointer comes and goes, so it asks where the pointer is).
const miniHoverEvery = 100 * time.Millisecond

// miniCornerD is the size of the buttons at its top right.
const miniCornerD = 22

// miniW, miniH are the mini timer's size.
const miniW, miniH = 310, 96

type miniTimer struct {
	u       *UI
	w       fyne.Window
	shown   bool
	frame   *canvas.Rectangle // its edge, in the session's colour
	phase   *canvas.Text
	time    *canvas.Text
	toggle  *miniButton // Start, Pause or Resume
	music   *miniButton // plays and pauses the music; hidden with none
	stop    *miniButton
	brk     *miniButton     // Flow: take a break; shown during Flow's focus
	row     *fyne.Container // the body; laid out again as a button shows or hides
	buttons *fyne.Container // the button row

	// Solid while the mouse is over it. Fyne says when the pointer comes
	// and goes, over the body (miniDrag) and over each button, which count
	// the pointer in and out (inside); a short wait before turning
	// see-through again lets the pointer move from one to the next without
	// a flicker. Windows can also say when the pointer has gone (Fyne may
	// not hear it leave a window it isn't focused on), so a goroutine asks
	// it every miniHoverEvery while the mini timer shows (watchHover). The
	// opacity is set on the UI thread.
	solid     bool
	inside    int                         // the parts the pointer is over (0 or 1, but counted)
	after     func(time.Duration, func()) // runs f on the UI thread after d; tests replace it
	stopHover chan struct{}
	minimized bool                                  // put away with its Minimize (until brought back or closed)
	over      func(hwnd uintptr) bool               // platform.CursorOver; tests replace it
	opacity   func(hwnd uintptr, alpha uint8) error // platform.SetOpacity; tests replace it
	warned    bool                                  // a failed opacity change is logged once
	logged    int                                   // opacity changes logged since it opened (the first few)
}

// openMini shows the mini timer in place of the main window, or brings
// it back if it was minimized.
func (u *UI) openMini() {
	if u.mini == nil {
		u.mini = newMiniTimer(u)
	}
	m := u.mini
	if m.shown {
		m.restore()
		return
	}
	if u.visible {
		u.hide()
	}
	m.shown, m.inside = true, 0
	m.update()
	m.w.Show()
	m.place()
	m.native(func(hwnd uintptr) {
		platform.KeepOnTop(hwnd, true)
		m.solid, m.logged = true, 0 // so setSolid makes it see-through
		m.setSolid(false, "opening")
		m.watchHover(hwnd)
	})
}

// minimize puts the mini timer away: on Windows to the taskbar, elsewhere
// (no minimize there) hidden. The tray's Mini timer brings it back.
func (m *miniTimer) minimize() {
	done := false
	m.native(func(hwnd uintptr) {
		done = true
		platform.MinimizeWindow(hwnd)
	})
	if !done {
		m.w.Hide()
	}
	m.minimized = true
}

// restore brings the mini timer back from minimized.
func (m *miniTimer) restore() {
	if !m.minimized {
		m.w.RequestFocus()
		return
	}
	m.minimized = false
	done := false
	m.native(func(hwnd uintptr) {
		done = true
		platform.RestoreWindow(hwnd)
	})
	if !done {
		m.w.Show()
	}
	m.update()
}

// closeMini hides the mini timer, remembering where it was.
func (u *UI) closeMini() {
	m := u.mini
	if m == nil || !m.shown {
		return
	}
	m.native(func(hwnd uintptr) {
		if x, y, ok := platform.WindowPos(hwnd); ok {
			u.svc.SavePref(miniPosPref, [2]int{x, y})
		}
	})
	m.shown, m.minimized = false, false
	if m.stopHover != nil {
		close(m.stopHover)
		m.stopHover = nil
	}
	m.w.Hide()
}

// setSolid makes the mini timer solid (on) or see-through, if it isn't
// already. On the UI thread.
// why says what asked (for the log: the first few changes each time it
// opens are logged, to tell where hovering goes wrong if it does).
func (m *miniTimer) setSolid(on bool, why string) {
	if on == m.solid || !m.shown {
		return
	}
	m.solid = on
	alpha := uint8(miniOpacity)
	if on {
		alpha = miniSolid
	}
	done := false
	m.native(func(hwnd uintptr) {
		done = true
		err := m.opacity(hwnd, alpha)
		if m.logged < 6 {
			m.logged++
			slog.Info("mini timer: opacity", "solid", on, "alpha", alpha, "asked by", why, "err", err)
		}
		if err != nil && !m.warned {
			m.warned = true
			slog.Warn("mini timer: its opacity can't be changed", "err", err)
		}
	})
	if !done && m.logged < 6 && runtime.GOOS == "windows" {
		m.logged++
		slog.Warn("mini timer: no window handle to change its opacity", "solid", on, "asked by", why)
	}
}

// watchHover asks Windows, while the mini timer shows, whether the mouse is
// over the window hwnd, and has the UI thread make it solid or see-through
// as that changes. The goroutine keeps its own state: one left from a mini
// timer closed and opened again at once shares nothing with the next.
func (m *miniTimer) watchHover(hwnd uintptr) {
	if m.stopHover != nil {
		return
	}
	stop := make(chan struct{})
	m.stopHover = stop
	over := m.over
	if r := platform.CursorReport(hwnd); r != "" {
		slog.Info("mini timer: watching the pointer", "where", r, "over", over(hwnd))
	}
	go func() {
		t := time.NewTicker(miniHoverEvery)
		defer t.Stop()
		was := false
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if now := over(hwnd); now != was {
					was = now
					slog.Debug("mini timer: pointer", "over", now)
					fyne.Do(func() { m.setSolid(now, "the pointer check") })
				}
			}
		}
	}()
}

// relayout closes the gap a hidden button leaves (and opens room for one
// shown): a container hidden or shown doesn't lay its row out again.
func (m *miniTimer) relayout() {
	if m.row != nil {
		m.row.Refresh() // down to the buttons' row
	}
}

// miniLeaveWait is how long the mini timer stays solid after the pointer
// leaves a part of it: long enough for the pointer to come over the next.
const miniLeaveWait = 120 * time.Millisecond

// pointerIn is the pointer coming over a part of the mini timer.
func (m *miniTimer) pointerIn(why string) {
	m.inside++
	m.setSolid(true, why)
}

// pointerOut is the pointer leaving a part: see-through again, unless it
// has come over another part meanwhile.
func (m *miniTimer) pointerOut() {
	if m.inside > 0 {
		m.inside--
	}
	m.after(miniLeaveWait, func() {
		if m.inside == 0 {
			m.setSolid(false, "the pointer going out")
		}
	})
}

// miniButton is a mini timer button that answers the pointer at once: a
// round light behind it while the pointer is over it, brighter while
// pressed, and a hand cursor. It also counts towards the window's hover.
type miniButton struct {
	namedButton
	m    *miniTimer
	glow *canvas.Rectangle // behind the button
	box  *fyne.Container   // the glow and the button, for the button row
}

// Its glow: none, over, pressed (of the foreground colour, of 255).
const (
	miniGlowOver    = 0x30
	miniGlowPressed = 0x58
)

func newMiniButton(m *miniTimer, name string, icon fyne.Resource, tapped func()) *miniButton {
	b := &miniButton{m: m, glow: canvas.NewRectangle(color.NRGBA{})}
	b.name, b.Icon, b.OnTapped = name, icon, tapped
	b.Importance = widget.LowImportance
	rounded(b.glow, 18) // a pill at 100 %: round at the ends
	b.ExtendBaseWidget(b)
	b.box = container.NewStack(b.glow, b)
	return b
}

// Show and Hide show and hide the glow with the button, so a hidden
// button takes no room in the row.
func (b *miniButton) Show() {
	if b.box.Visible() {
		return
	}
	b.namedButton.Show()
	b.box.Show()
	b.m.relayout()
}

func (b *miniButton) Hide() {
	if !b.box.Visible() {
		return
	}
	b.namedButton.Hide()
	b.box.Hide()
	b.setGlow(0)
	b.m.relayout()
}

func (b *miniButton) setGlow(alpha uint8) {
	c := color.NRGBAModel.Convert(theme.Color(theme.ColorNameForeground)).(color.NRGBA)
	c.A = alpha
	if alpha == 0 {
		c = color.NRGBA{}
	}
	if b.glow.FillColor != c {
		b.glow.FillColor = c
		b.glow.Refresh()
	}
}

func (b *miniButton) MouseIn(e *desktop.MouseEvent) {
	b.namedButton.MouseIn(e)
	if !b.Disabled() {
		b.setGlow(miniGlowOver)
	}
	b.m.pointerIn("the pointer over a button")
}

func (b *miniButton) MouseOut() {
	b.namedButton.MouseOut()
	b.setGlow(0)
	b.m.pointerOut()
}

func (b *miniButton) MouseDown(*desktop.MouseEvent) {
	if !b.Disabled() {
		b.setGlow(miniGlowPressed)
	}
}
func (b *miniButton) MouseUp(*desktop.MouseEvent) {
	if b.hovered() {
		b.setGlow(miniGlowOver)
	} else {
		b.setGlow(0)
	}
}
func (b *miniButton) Cursor() desktop.Cursor { return desktop.PointerCursor }

// hovered is whether the glow shows (the pointer is over the button).
func (b *miniButton) hovered() bool { return b.glow.FillColor != color.NRGBA{} }

// fromMini goes back to the full window.
func (u *UI) fromMini() {
	u.closeMini()
	u.Show()
}

// toggleMini opens the mini timer, or goes back from it.
func (u *UI) toggleMini() {
	if u.mini != nil && u.mini.shown {
		u.fromMini()
	} else {
		u.openMini()
	}
}

func newMiniTimer(u *UI) *miniTimer {
	m := &miniTimer{u: u, over: platform.CursorOver, opacity: platform.SetOpacity,
		after: func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }}
	if d, ok := u.a.Driver().(desktop.Driver); ok {
		m.w = d.CreateSplashWindow() // borderless
	} else {
		m.w = u.a.NewWindow("No-Game timer")
	}
	m.w.SetTitle("No-Game timer")
	m.w.SetCloseIntercept(u.fromMini) // Alt+F4: back to the full window

	bg := canvas.NewRectangle(panelFill())
	m.frame = canvas.NewRectangle(color.Transparent)
	m.frame.StrokeWidth, m.frame.StrokeColor = sessionFrameW, panelStroke()
	m.phase = canvas.NewText("", cMuted())
	m.phase.TextSize, m.phase.TextStyle = theme.CaptionTextSize()+1, headingStyle
	m.time = canvas.NewText("25:00", theme.Color(theme.ColorNameForeground))
	m.time.TextSize, m.time.TextStyle = miniTimeSize, headingStyle

	btn := func(name string, icon fyne.Resource, tap func()) *miniButton {
		return newMiniButton(m, name, icon, tap)
	}
	m.toggle = btn("Start", theme.MediaPlayIcon(), func() {
		u.trayFocusAction()
		m.update()
	})
	m.stop = btn("Stop", theme.MediaStopIcon(), func() {
		// Stopping may ask for the unlock: that is asked in the full window.
		u.fromMini()
		u.stopFocusDialog()
	})
	// The music's own button, apart from the timer's play and pause: a note
	// while it plays, a crossed-out note while it doesn't, as the speaker
	// shows the sound.
	m.brk = btn("Take a break", iconBreak, func() {
		u.svc.FocusTakeBreak(false)
		m.update()
	})
	m.music = btn("Play music", iconMusicOff, func() {
		u.music.toggle()
		m.update()
	})
	u.music.onChange(m.update)
	// Top right, small, as a window's own buttons: minimize, and back to
	// the full No-Game window.
	minimize := btn("Minimize", theme.WindowMinimizeIcon(), m.minimize)
	back := btn("Open No-Game", theme.ViewFullScreenIcon(), u.fromMini)
	small := func(b *miniButton) fyne.CanvasObject {
		rounded(b.glow, miniCornerD/2)
		return container.NewGridWrap(fyne.NewSize(miniCornerD, miniCornerD), b.box)
	}
	corner := container.New(layout.NewCustomPaddedLayout(4, 0, 0, 4),
		container.NewBorder(container.NewHBox(layout.NewSpacer(), small(minimize), small(back)), nil, nil, nil))
	// Keys, for when the mini timer has the keyboard: Space starts or
	// pauses, M plays or pauses the music, Esc brings No-Game back.
	m.w.Canvas().SetOnTypedKey(func(e *fyne.KeyEvent) {
		switch e.Name {
		case fyne.KeySpace:
			m.toggle.OnTapped()
		case fyne.KeyM:
			if !u.music.empty() {
				m.music.OnTapped()
			}
		case fyne.KeyEscape:
			u.fromMini()
		}
	})
	m.buttons = container.NewHBox(m.toggle.box, m.brk.box, m.stop.box, m.music.box)

	// The step and time on the left, the buttons on the right, both
	// halfway down.
	text := container.NewVBox(layout.NewSpacer(), m.phase, m.time, layout.NewSpacer())
	body := container.New(layout.NewCustomPaddedLayout(6, 6, 16, 8),
		container.NewBorder(nil, nil, nil, container.NewCenter(m.buttons), text))
	m.row = body
	drag := newMiniDrag(m)
	m.w.SetContent(container.NewStack(bg, drag, body, corner, m.frame))
	m.w.SetFixedSize(true)
	m.w.Resize(fyne.NewSize(miniW, miniH))
	return m
}

// native runs f with the window's HWND, on Windows (and not at all
// elsewhere, or before the window has one).
func (m *miniTimer) native(f func(hwnd uintptr)) {
	nw, ok := m.w.(driver.NativeWindow)
	if !ok {
		return
	}
	nw.RunNative(func(ctx any) {
		if c, ok := ctx.(driver.WindowsWindowContext); ok && c.HWND != 0 {
			f(c.HWND)
		}
	})
}

// place puts the window where it was last left, if it was.
func (m *miniTimer) place() {
	var pos [2]int
	if !m.u.svc.LoadPref(miniPosPref, &pos) {
		return // centred, as it opens
	}
	m.native(func(hwnd uintptr) { platform.MoveWindow(hwnd, pos[0], pos[1]) })
}

// update shows what the timer is doing now: its step and time, in the
// session's colour, and the buttons that fit.
func (m *miniTimer) update() {
	if !m.shown {
		return
	}
	svc := m.u.svc
	fs, st, at := svc.Focus(), svc.Settings(), svc.Now()
	phase, t, ink := miniFace(fs, st, at)
	m.u.dash.showFrameOn(m.frame, fs, at)
	if m.phase.Text != phase || m.phase.Color != ink {
		m.phase.Text, m.phase.Color = phase, ink
		m.phase.Refresh()
	}
	// No step line: the time alone, centred.
	if phase == "" && m.phase.Visible() {
		m.phase.Hide()
		m.relayout()
	} else if phase != "" && !m.phase.Visible() {
		m.phase.Show()
		m.relayout()
	}
	if m.time.Text != t {
		m.time.Text = t
		m.time.Refresh()
	}
	name, icon := "Start", theme.MediaPlayIcon()
	switch {
	case fs.Running():
		name, icon = "Pause", theme.MediaPauseIcon()
	case fs.Active():
		name, icon = "Resume", theme.MediaPlayIcon()
	}
	if m.toggle.name != name {
		m.toggle.name = name
		m.toggle.SetIcon(icon)
	}
	if fs.Active() {
		m.stop.Show()
	} else {
		m.stop.Hide()
	}
	m.updateBreak(fs)
	m.updateMusic()
	m.fitTime()
}

// miniTimeSize is the time's size, as long as it fits beside the buttons.
const miniTimeSize = 38

// fitTime makes the time smaller when it wouldn't fit beside the buttons
// shown: past an hour ("1:12:00") with Flow's five buttons, say.
func (m *miniTimer) fitTime() {
	room := miniW - 16 - 8 - theme.Padding() - m.buttons.MinSize().Width - 4
	size := float32(miniTimeSize)
	if w := fyne.MeasureText(m.time.Text, size, m.time.TextStyle).Width; w > room {
		size = max(float32(int(size*room/w)), 18)
	}
	if m.time.TextSize != size {
		m.time.TextSize = size
		m.time.Refresh()
		m.relayout()
	}
}

// updateBreak shows Flow's break button during its focus: on once a
// break can be taken, and named with its length or the focus still
// needed, as the tray says it.
func (m *miniTimer) updateBreak(fs focus.State) {
	if fs.Mode != focus.ModeFlow || fs.Phase != model.PhaseFocus || !fs.Active() {
		m.brk.Hide()
		return
	}
	m.brk.Show()
	v := m.u.svc.FocusFlow()
	name := "Take a break (" + mins(v.Break) + ")"
	switch {
	case v.BreakIn > 0:
		name = "Take a break (after " + mins(v.BreakIn) + " more focus)"
	case v.Break < time.Minute:
		name = "Take a break (under a minute)"
	}
	m.brk.name = name
	if v.CanBreak && m.brk.Disabled() {
		m.brk.Enable()
	} else if !v.CanBreak && !m.brk.Disabled() {
		m.brk.Disable()
		m.brk.setGlow(0)
	}
}

// updateMusic shows whether the music plays, and hides its button when
// there is no music to play.
func (m *miniTimer) updateMusic() {
	c := m.u.music
	if c.empty() {
		m.music.Hide()
		return
	}
	m.music.Show()
	name, icon := "Play music", iconMusicOff
	if c.playing {
		name, icon = "Pause music", theme.MediaMusicIcon()
	}
	if t, ok := c.track(); ok {
		name += " (" + ellipsize(t.Title, 32) + ")"
	}
	if m.music.name != name {
		m.music.name = name
		m.music.SetIcon(icon)
	}
}

// miniFace is what the mini timer shows for fs: the step ("FOCUS · 2 OF
// 4", "SHORT BREAK", "BREAK OVER"; nothing while no timer runs, to keep
// it to the time), the time (left, or counted up in Flow's focus and
// after a break; when idle, the next step's length), and the step's
// colour.
func miniFace(fs focus.State, st model.Settings, at time.Time) (phase, t string, ink color.Color) {
	flow := fs.Mode == focus.ModeFlow
	switch {
	case fs.Active():
		phase = strings.ToUpper(fs.Phase.Label())
		if !fs.Phase.IsBreak() && !flow {
			phase += " · " + itoa(min(fs.Cycle+1, max(st.LongBreakEvery, 1))) + " OF " + itoa(max(st.LongBreakEvery, 1))
		}
		t, ink = clock(fs.Remaining(at)), breakInk
		if flow && fs.Phase == model.PhaseFocus {
			t = clock(fs.Elapsed(at))
		}
		if !fs.Phase.IsBreak() {
			ink = focusInk
		}
		if fs.Paused {
			phase += " · PAUSED"
			ink = cMuted()
		}
	case fs.Wait.On():
		since := at.Sub(fs.Wait.EndedAt)
		return "BREAK OVER", clock(since), driftInk(since)
	default:
		next := fs.Next
		if next == "" {
			next = model.PhaseFocus
		}
		ink = cMuted()
		mins := st.FocusMin
		switch {
		case flow:
			mins = 0 // Flow's focus counts up
		case next == model.PhaseShortBreak:
			mins = st.ShortBreakMin
		case next == model.PhaseLongBreak:
			mins = st.LongBreakMin
		}
		t = clock(time.Duration(mins) * time.Minute)
	}
	return phase, t, ink
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// miniDrag lies under the mini timer's text: pressing on it moves the
// window (on Windows), as a title bar would.
type miniDrag struct {
	widget.BaseWidget
	m *miniTimer
}

func newMiniDrag(m *miniTimer) *miniDrag {
	d := &miniDrag{m: m}
	d.ExtendBaseWidget(d)
	return d
}

func (d *miniDrag) MouseDown(e *desktop.MouseEvent) {
	if e.Button == desktop.MouseButtonPrimary {
		d.m.native(platform.DragWindow)
	}
}
func (d *miniDrag) MouseUp(*desktop.MouseEvent) {}

// Over the body, the window is solid, as over its buttons.
func (d *miniDrag) MouseIn(*desktop.MouseEvent)    { d.m.pointerIn("the pointer coming in") }
func (d *miniDrag) MouseMoved(*desktop.MouseEvent) {}
func (d *miniDrag) MouseOut()                      { d.m.pointerOut() }
func (d *miniDrag) Cursor() desktop.Cursor         { return desktop.DefaultCursor }

func (d *miniDrag) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}
