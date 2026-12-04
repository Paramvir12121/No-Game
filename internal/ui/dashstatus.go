package ui

import (
	"fmt"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
)

// The Today panel ends with how hard loosening is, the two restrictions
// (each opening its tab in Settings), and the changes waiting to take
// effect, if any (opening their list).

// guardLines are the Today panel's lines about the protection.
type guardLines struct {
	obj             *fyne.Container
	levels          *fyne.Container // the two restrictions, in a row
	timer, blocking *tapText
	waiting         *tapText
}

func (p *dashPage) buildGuard() fyne.CanvasObject {
	u := p.u
	g := &p.guard
	g.timer = newTapText(p.inWindow(func() { u.revealSetting(tabTimers, u.settings.timerStrip.obj) }))
	g.blocking = newTapText(p.inWindow(func() { u.revealSetting(tabBlocking, u.settings.restrict.obj) }))
	g.waiting = newTapText(p.inWindow(u.showWaiting))
	icon := canvas.NewImageFromResource(theme.NewColoredResource(iconLock, theme.ColorNamePlaceHolder))
	icon.SetMinSize(fyne.NewSize(12, 12))
	icon.FillMode = canvas.ImageFillContain
	g.levels = container.NewHBox(container.NewCenter(icon), g.timer, smallGrey("·"), g.blocking)
	g.obj = container.NewVBox(g.levels, g.waiting)
	return g.obj
}

// refreshGuard shows the restrictions' levels and what waits; it runs
// each minute too, as what waits comes nearer.
func (p *dashPage) refreshGuard() {
	g, svc := &p.guard, p.u.svc
	st := svc.Settings()
	g.timer.set("Timer: " + levelSaid(st.TimerLevel, int(st.TimerUnlockWait().Seconds())))
	g.blocking.set("Blocking: " + levelSaid(st.ProtectionLevel, int(st.UnlockWait().Seconds())))
	ps := svc.PendingChanges() // soonest first
	if len(ps) > 0 {
		left := ps[0].DueAt.Sub(svc.Now())
		g.waiting.set(fmt.Sprintf("%s waiting · the next in %s", plural(len(ps), "change"), spokenDur(max(left, time.Minute))))
	}
	setVisible(g.waiting, len(ps) > 0)
	g.obj.Refresh() // the texts' widths and the lines shown, laid out again
}

// levelSaid is a restriction's level for a status line: "Wait (30 s)".
func levelSaid(level string, waitSec int) string {
	l := app.LevelLabel(level)
	if level == model.LevelWait && waitSec > 0 {
		l += " (" + waitText(waitSec) + ")"
	}
	return l
}

// tapText is a line of small grey text that does something when tapped:
// it turns to ink under the pointer.
type tapText struct {
	widget.BaseWidget
	keyFocus
	text    *canvas.Text
	onTap   func()
	hovered bool
}

func newTapText(onTap func()) *tapText {
	t := &tapText{text: smallGrey(""), onTap: onTap}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tapText) set(s string) {
	if t.text.Text != s {
		t.text.Text = s
		t.Refresh()
	}
}

func (t *tapText) Tapped(*fyne.PointEvent) { t.onTap() }
func (t *tapText) Cursor() desktop.Cursor  { return desktop.PointerCursor }
func (t *tapText) MouseIn(*desktop.MouseEvent) {
	t.hovered = true
	t.Refresh()
}
func (t *tapText) MouseMoved(*desktop.MouseEvent) {}
func (t *tapText) MouseOut() {
	t.hovered = false
	t.Refresh()
}

func (t *tapText) CreateRenderer() fyne.WidgetRenderer {
	t.focusable(t, func() string { return t.text.Text }, func() { t.Tapped(nil) })
	return focusRinged(&t.keyFocus, t.drawn(), 4)
}

func (t *tapText) drawn() fyne.WidgetRenderer {
	return &tapTextRenderer{t: t}
}

type tapTextRenderer struct{ t *tapText }

func (r *tapTextRenderer) Layout(size fyne.Size) { r.t.text.Resize(size) }
func (r *tapTextRenderer) MinSize() fyne.Size    { return r.t.text.MinSize() }
func (r *tapTextRenderer) Refresh() {
	r.t.text.Color = cMuted()
	if r.t.hovered {
		r.t.text.Color = cInk()
	}
	r.t.text.Refresh()
}
func (r *tapTextRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.t.text} }
func (r *tapTextRenderer) Destroy()                     {}
