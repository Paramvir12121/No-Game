package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

// What the desktop widgets show (deskwidget.go is their frame): Home's
// own parts (its Today, timer and task panels), made again by the
// same code for the widgets, so each looks and works just as it does on
// Home, and kept up to date by the same events.

// addHomeWidgets makes Home's parts known as desktop widgets.
func (s *widgetSet) addHomeWidgets() {
	part := func(key string) func(*dashPage) fyne.CanvasObject {
		return func(h *dashPage) fyne.CanvasObject { return h.widgetParts[key] }
	}
	// Today and the timer are as tall as what they show: only their width
	// changes, within what reads well (wider, the tiles and buttons would
	// only stretch). The task list scrolls, so it can be made taller too.
	s.add(widgetSpec{key: "today", name: "Today", size: fyne.NewSize(460, 0),
		minSize: fyne.NewSize(340, 0), maxSize: fyne.NewSize(640, 0), part: part("today")})
	s.add(widgetSpec{key: "timer", name: "Timer", right: true, size: fyne.NewSize(dashRightW, 0),
		minSize: fyne.NewSize(dashRightW, 0), maxSize: fyne.NewSize(520, 0), part: part("timer")})
	// Tasks take typing (its field adds a task), so it takes the focus.
	s.add(widgetSpec{key: "tasks", name: "Tasks", typing: true, tall: true, right: true,
		size: fyne.NewSize(dashRightW, 420), minSize: fyne.NewSize(300, 260), maxSize: fyne.NewSize(600, 1000),
		part: part("tasks")})
}

// homeParts is the widgets' own copy of Home's parts, made with the first
// widget shown: a Home with no board, dock or backdrop, its Today, timer
// and task panels each put in a widget. (Its clock is made too, as Home's
// tick sets it, but isn't a widget.) Its glass has no blur (no
// backdrop to blur), and its tooltips are left out: a widget is too small
// a window to show them in, and Home's are drawn in the main window.
func (s *widgetSet) homeParts() *dashPage {
	if s.home != nil {
		return s.home
	}
	u := s.u
	p := &dashPage{u: u, widget: true}
	tips := u.tips
	u.tips = newTipLayer() // not on any window
	blurs := len(glassBlurs)
	p.widgetParts = map[string]fyne.CanvasObject{
		"clock": p.buildClock(),
		"today": p.buildStatus(),
		"timer": p.buildPomodoro(),
		"tasks": p.buildChecklist(),
	}
	for _, b := range glassBlurs[blurs:] {
		b.Hide()
	}
	glassBlurs = glassBlurs[:blurs] // kept off when Home's blur is turned on
	u.tips = tips
	s.home = p
	p.refresh()
	return p
}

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
