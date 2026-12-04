package ui

import (
	"fmt"
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// What the desktop widgets show (deskwidget.go is their frame): each its
// own copy of a part of Home, kept up to date by the same events.

// addHomeWidgets makes Home's parts known as desktop widgets.
func (s *widgetSet) addHomeWidgets() {
	s.add(widgetSpec{key: "clock", name: "Clock", size: fyne.NewSize(clockWidgetW, clockWidgetH),
		minSize: fyne.NewSize(160, 70), make: newClockBody})
	s.add(widgetSpec{key: "today", name: "Today", panel: true, size: fyne.NewSize(340, 150),
		minSize: fyne.NewSize(280, 140), make: newTodayBody})
}

// ---------------------------------------------------------------- Clock

// The clock's size when first shown; its text grows and shrinks with it.
const (
	clockWidgetW, clockWidgetH = 380, 150
	clockTimeSize              = 88
	clockDateSize              = 18
)

// clockBody is the time and the date, standing on the wallpaper with a
// shadow as Home's clock does.
type clockBody struct {
	u              *UI
	timeFg, timeSh *canvas.Text
	ampmFg, ampmSh *canvas.Text
	dateFg, dateSh *canvas.Text
	ampm           fyne.CanvasObject
	obj            fyne.CanvasObject
	scale          float32
}

func newClockBody(d *deskWidget) widgetBody {
	c := &clockBody{u: d.set.u, scale: 1}
	var t, dt fyne.CanvasObject
	c.timeFg, c.timeSh, t = shadowText("", clockTimeSize, headingStyle)
	c.ampmFg, c.ampmSh, c.ampm = shadowText("", clockTimeSize*24/76, headingStyle)
	c.dateFg, c.dateSh, dt = shadowText("", clockDateSize, fyne.TextStyle{})
	row := container.NewHBox(t, container.NewVBox(layout.NewSpacer(), c.ampm, layout.NewSpacer()))
	c.obj = container.New(&clockFit{c: c}, container.NewVBox(row, dt))
	c.tick(time.Now())
	return c
}

func (c *clockBody) object() fyne.CanvasObject { return c.obj }
func (c *clockBody) refresh()                  { c.tick(time.Now()) }

func (c *clockBody) tick(now time.Time) {
	if c.u.svc.Settings().Clock12h {
		setShadowText(c.timeFg, c.timeSh, now.Format("3:04"))
		setShadowText(c.ampmFg, c.ampmSh, now.Format("PM"))
		c.ampm.Show()
	} else {
		setShadowText(c.timeFg, c.timeSh, now.Format("15:04"))
		c.ampm.Hide()
	}
	setShadowText(c.dateFg, c.dateSh, now.Format(clockDate))
}

// setScale sizes the text for the widget's size (1: as first shown).
func (c *clockBody) setScale(s float32) {
	if s == c.scale {
		return
	}
	c.scale = s
	for _, x := range []struct {
		t    []*canvas.Text
		size float32
	}{{[]*canvas.Text{c.timeFg, c.timeSh}, clockTimeSize}, {[]*canvas.Text{c.ampmFg, c.ampmSh}, clockTimeSize * 24 / 76},
		{[]*canvas.Text{c.dateFg, c.dateSh}, clockDateSize}} {
		for _, t := range x.t {
			t.TextSize = x.size * s
			t.Refresh()
		}
	}
}

// clockFit scales the clock's text to the widget, and puts it at its top
// left with a little room for the shadow.
type clockFit struct{ c *clockBody }

func (l *clockFit) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	l.c.setScale(max(min(size.Width/clockWidgetW, size.Height/clockWidgetH), 0.3))
	for _, o := range objs {
		o.Move(fyne.NewPos(12, 8))
		o.Resize(o.MinSize())
	}
}

func (l *clockFit) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

// ---------------------------------------------------------------- Today

// todayBody is today's numbers: focus time, sessions and blocks, with a
// bar toward the daily goal.
type todayBody struct {
	u     *UI
	goal  *canvas.Text
	stats [3]*todayStat
	bar   *goalBar
	obj   fyne.CanvasObject
}

// todayStat is one of Today's numbers over what it counts.
type todayStat struct{ value, label *canvas.Text }

func newTodayStat(label string) *todayStat {
	s := &todayStat{value: canvas.NewText("–", theme.Color(theme.ColorNameForeground)), label: canvas.NewText(label, cMuted())}
	s.value.TextSize, s.value.TextStyle = 26, headingStyle
	s.label.TextSize = theme.CaptionTextSize() + 1
	return s
}

func (s *todayStat) set(v, label string, ink color.Color) {
	if s.value.Text != v || s.value.Color != ink {
		s.value.Text, s.value.Color = v, ink
		s.value.Refresh()
	}
	if s.label.Text != label {
		s.label.Text = label
		s.label.Refresh()
	}
}

func newTodayBody(d *deskWidget) widgetBody {
	b := &todayBody{u: d.set.u, bar: newGoalBar()}
	title := canvas.NewText("Today", theme.Color(theme.ColorNameForeground))
	title.TextSize, title.TextStyle = 15, fyne.TextStyle{Bold: true}
	b.goal = canvas.NewText("", cMuted())
	b.goal.TextSize = theme.CaptionTextSize() + 1
	head := container.NewBorder(nil, nil, title, b.goal)
	cols := container.NewGridWithColumns(3)
	for i, l := range []string{"focused", "sessions", "blocked"} {
		b.stats[i] = newTodayStat(l)
		cols.Add(container.NewVBox(b.stats[i].value, b.stats[i].label))
	}
	b.obj = container.New(layout.NewCustomPaddedLayout(16, 14, 20, 20),
		container.NewVBox(head, cols, layout.NewSpacer(), b.bar.obj))
	return b
}

func (b *todayBody) object() fyne.CanvasObject { return b.obj }
func (b *todayBody) tick(time.Time)            {}

func (b *todayBody) refresh() {
	t, err := b.u.svc.Today()
	if err != nil {
		return
	}
	fg, muted := theme.Color(theme.ColorNameForeground), cMuted()
	ink := func(n int) color.Color {
		if n == 0 {
			return muted
		}
		return fg
	}
	b.stats[0].set(shortDur(t.FocusSec), "focused", ink(t.FocusSec))
	b.stats[1].set(fmt.Sprint(t.Sessions), plainPlural(t.Sessions, "session"), ink(t.Sessions))
	b.stats[2].set(fmt.Sprint(t.Blocks), "blocked", ink(t.Blocks))
	goal := ""
	if t.GoalSec > 0 {
		goal = "goal " + shortDur(t.GoalSec)
		if t.FocusSec >= t.GoalSec {
			goal = "goal reached"
		}
		b.bar.set(float32(t.FocusSec) / float32(t.GoalSec))
		b.bar.obj.Show()
	} else {
		b.bar.obj.Hide()
	}
	if b.goal.Text != goal {
		b.goal.Text = goal
		b.goal.Refresh()
	}
}

// plainPlural is word, with an s unless n is 1 (no number: it stands
// under one).
func plainPlural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// goalBar is a thin bar filled toward the daily goal, in the focus colour.
type goalBar struct {
	bg, fill *canvas.Rectangle
	frac     float32
	obj      *fyne.Container
}

const goalBarH = 6

func newGoalBar() *goalBar {
	g := &goalBar{bg: canvas.NewRectangle(tileFill()), fill: canvas.NewRectangle(cFocus())}
	rounded(g.bg, goalBarH/2)
	rounded(g.fill, goalBarH/2)
	g.obj = container.New(&goalBarLayout{g}, g.bg, g.fill)
	return g
}

func (g *goalBar) set(frac float32) {
	frac = min(max(frac, 0), 1)
	if frac != g.frac || g.fill.FillColor != cFocus() {
		g.frac = frac
		g.fill.FillColor = cFocus()
		g.obj.Refresh()
	}
}

type goalBarLayout struct{ g *goalBar }

func (l *goalBarLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	l.g.bg.Move(fyne.NewPos(0, 0))
	l.g.bg.Resize(fyne.NewSize(size.Width, goalBarH))
	l.g.fill.Move(fyne.NewPos(0, 0))
	l.g.fill.Resize(fyne.NewSize(size.Width*l.g.frac, goalBarH))
	l.g.fill.Hidden = l.g.frac == 0
}

func (l *goalBarLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, goalBarH) }

// ---------------------------------------------------------------- Home's dock

// showWidgetsMenu is Home's Widgets button: its menu (widgetsMenuItems),
// above the button.
func (p *dashPage) showWidgetsMenu(at fyne.CanvasObject) {
	m := widget.NewPopUpMenu(fyne.NewMenu("", p.u.widgets.menuItems()...), p.u.w.Canvas())
	// Above the button, as the dock sits at the bottom of the window.
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(at)
	pos.Y -= m.MinSize().Height
	m.ShowAtPosition(fyne.NewPos(max(pos.X, 0), max(pos.Y, 0)))
	p.widgetsMenu = m
}

// menuItems is the Widgets menu: a tick by each widget on the desktop
// (choosing one shows or hides it), then arranging them and putting them
// back where they first open.
func (s *widgetSet) menuItems() []*fyne.MenuItem {
	var items []*fyne.MenuItem
	for _, d := range s.all {
		it := fyne.NewMenuItem(d.name, d.toggle)
		it.Checked = d.shown
		items = append(items, it)
	}
	arrange := fyne.NewMenuItem("Arrange widgets", func() { s.setArranging(!s.arranging) })
	arrange.Checked = s.arranging
	arrange.Disabled = !s.anyShown()
	return append(items, fyne.NewMenuItemSeparator(), arrange, fyne.NewMenuItem("Reset places", s.resetPlaces))
}
