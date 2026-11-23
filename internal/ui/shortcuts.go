package ui

import (
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
)

// The window's keyboard shortcuts, listed in Settings → Instructions. They
// work wherever the focus is, a text field too (the app's fields pass them
// on), but not while a dialog is open.

// keyHelp is a shortcut as Instructions lists it.
type keyHelp struct{ keys, does string }

// shortcutHelp lists the shortcuts, the window's keys included.
var shortcutHelp = []keyHelp{
	{"Space", "Start, pause or resume the timer (when no field has the focus)"},
	{"Ctrl+N", "A new to-do: the Tasks page, its field ready to type in"},
	{"Ctrl+1 … Ctrl+5", "Home, Tasks, Notes, Calendar, Stats"},
	{"Ctrl+B", "Block lists (again: close them)"},
	{"Ctrl+,", "Settings (again: close it)"},
	{"Ctrl+Shift+F", "Focus now…: block a list for a while"},
	{"Ctrl+M", "The mini timer: a small window with only the timer, kept on top"},
	{"F1", "Help for the page shown"},
	{"F11", "Full screen, on and off"},
	{"Esc", "Close a dialog, Block lists or Settings; leave full screen"},
	{"Enter", "Confirm a dialog"},
	{"Ctrl+S", "Save a note now (notes save as you type anyway)"},
}

// appShortcut is one of the window's shortcuts: its key and modifiers.
type appShortcut struct {
	key fyne.KeyName
	mod fyne.KeyModifier
}

// shortcutsOf finds a window's shortcuts by its canvas, for the text
// fields that pass them on.
var shortcutsOf sync.Map // fyne.Canvas → func(fyne.Shortcut) bool

// addShortcuts sets up the window's shortcuts.
func (u *UI) addShortcuts() {
	ctrl := fyne.KeyModifierShortcutDefault
	pages := []fyne.KeyName{fyne.Key1, fyne.Key2, fyne.Key3, fyne.Key4, fyne.Key5}
	order := []int{pageDash, pageTasks, pageNotes, pageSched, pageStats}
	u.shortcuts = map[appShortcut]func(){
		{fyne.KeyN, ctrl}:                         u.newTodo,
		{fyne.KeyB, ctrl}:                         func() { u.navTapped(pageLists) },
		{fyne.KeyComma, ctrl}:                     func() { u.navTapped(pageSettings) },
		{fyne.KeyF, ctrl | fyne.KeyModifierShift}: u.focusNowDialog,
		{fyne.KeyM, ctrl}:                         u.openMini,
	}
	for i, k := range pages {
		pg := order[i]
		u.shortcuts[appShortcut{k, ctrl}] = func() { u.showPage(pg) }
	}
	c := u.w.Canvas()
	for s, f := range u.shortcuts {
		f := f
		c.AddShortcut(&desktop.CustomShortcut{KeyName: s.key, Modifier: s.mod}, func(fyne.Shortcut) {
			if !u.dialogOpen() {
				f()
			}
		})
	}
	shortcutsOf.Store(c, u.onShortcut)
}

// onShortcut does the shortcut s, if it is one of the window's (and no
// dialog is open), and reports whether it was.
func (u *UI) onShortcut(s fyne.Shortcut) bool {
	cs, ok := s.(*desktop.CustomShortcut)
	if !ok {
		return false
	}
	f := u.shortcuts[appShortcut{cs.KeyName, cs.Modifier}]
	if f == nil {
		return false
	}
	if !u.dialogOpen() {
		f()
	}
	return true
}

// passShortcut gives the window's shortcut s, typed in the text field o,
// to the window, and reports whether it was one.
func passShortcut(o fyne.CanvasObject, s fyne.Shortcut) bool {
	c := fyne.CurrentApp().Driver().CanvasForObject(o)
	if c == nil {
		return false
	}
	f, ok := shortcutsOf.Load(c)
	return ok && f.(func(fyne.Shortcut) bool)(s)
}

// dialogOpen reports whether a dialog (or a menu) is open over the window:
// the shortcuts wait for it.
func (u *UI) dialogOpen() bool {
	top := u.w.Canvas().Overlays().Top()
	return top != nil && top != u.sheet.obj
}

// newTodo opens the Tasks page's To-dos with the field to add one ready.
func (u *UI) newTodo() {
	u.showPage(pageTasks)
	if u.current != pageTasks {
		return // the page shown has changes to save first: it asks
	}
	u.tasks.view.SetSelected(viewTodos)
	u.w.Canvas().Focus(u.tasks.quick)
}

// showInstructions opens Settings → Instructions.
func (u *UI) showInstructions() {
	if u.current != pageSettings {
		u.showPage(pageSettings)
	}
	if u.current == pageSettings {
		u.settings.tabs.SelectIndex(tabInstructions)
	}
}
