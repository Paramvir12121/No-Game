package ui

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// Block and Settings open over the page shown, in a panel in the middle of
// the window over a backdrop that dims all of it: ✕, Esc and a click
// anywhere beside the panel close it, and the page under it shows again.
// A click on the panel itself doesn't.
func TestBlockAndSettingsOpenOverThePage(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1400, 950))
	u.showPage(pageTasks)

	open := func(i int) {
		t.Helper()
		u.showPage(i)
		if u.current != i || u.under != pageTasks || !u.sheet.visible() || u.pageArea.Objects[0] != u.tasks.content() {
			t.Fatalf("page %d over Tasks: current %d, under %d, shown %v", i, u.current, u.under, u.sheet.visible())
		}
		if !u.navs[i].selected || u.navs[pageTasks].selected {
			t.Fatal("the rail marks the panel's button")
		}
	}
	closed := func(how string) {
		t.Helper()
		if u.current != pageTasks || u.sheet.visible() || !u.navs[pageTasks].selected || u.navs[pageSettings].selected {
			t.Fatalf("%s: current %d, panel shown %v", how, u.current, u.sheet.visible())
		}
	}

	open(pageSettings)
	panel, win := u.sheet.obj.Objects[1], u.w.Canvas().Size()
	if b := u.sheet.obj.Objects[0]; b != u.sheet.scrim || b.Position() != (fyne.Position{}) || b.Size() != win {
		t.Fatalf("the backdrop is %v at %v in a window of %v", b.Size(), b.Position(), win)
	}
	if s, p := panel.Size(), panel.Position(); s.Width != sheetMaxW || s.Height != sheetMaxH ||
		p.X != (win.Width-s.Width)/2 || p.Y != (win.Height-s.Height)/2 {
		t.Fatalf("panel %v at %v in a window of %v", s, p, win)
	}
	test.Tap(deepFind[*sheetGuard](panel)[0]) // the panel's own background
	if !u.sheet.visible() {
		t.Fatal("a click on the panel closes it")
	}
	u.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	closed("Esc")

	open(pageLists)
	test.Tap(u.sheet.scrim) // beside the panel
	closed("a click beside it")

	open(pageLists)
	var x *tipButton
	for _, b := range deepFind[*tipButton](u.lists.content()) {
		if b.Tip == "Close (Esc)" {
			x = b
		}
	}
	if x == nil {
		t.Fatal("no ✕ on the Block panel")
	}
	test.Tap(x)
	closed("✕")

	// Settings while Block is open (Ctrl+,): one swaps for the other;
	// another page (Ctrl+3) closes the panel and shows it.
	open(pageLists)
	u.showPage(pageSettings)
	if u.current != pageSettings || u.under != pageTasks || u.sheet.obj.Objects[1] != u.sheet.panels[pageSettings] {
		t.Fatal("Settings in place of Block, over Tasks")
	}
	u.showPage(pageNotes)
	if u.current != pageNotes || u.sheet.visible() || u.pageArea.Objects[0] != u.notes.content() {
		t.Fatal("a page on the rail closes the panel and shows")
	}

	// Changes not saved: closing asks first, and the panel stays.
	u.showPage(pageTasks)
	open(pageSettings)
	u.settings.tabs.SelectIndex(tabTimers)
	u.settings.focus.SetText("50")
	u.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if u.current != pageSettings || dialogShown(u) == nil {
		t.Fatal("closing with a change not saved asks first")
	}
	test.Tap(dialogButton(t, u, "Discard"))
	closed("Discard")
}

// The keyboard stays in the panel: Tab goes round its fields, never to
// the page under it (Home's panels would take the arrow keys). The pages'
// rail is under the backdrop with the rest of the window: a click on it
// goes back to the page under the panel, not to the rail's page. The
// strip of Block and Settings stays clear, and its buttons switch from one
// panel to the other. The Undo bar and tooltips show over the panel while
// it is open.
func TestPanelKeepsTheKeyboardAndCoversTheRail(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1400, 950))
	u.showPage(pageSettings)
	c := u.w.Canvas()
	inPanel := func(o fyne.CanvasObject) bool {
		for _, x := range deepFind[fyne.Focusable](u.settings.content()) {
			if x.(fyne.CanvasObject) == o {
				return true
			}
		}
		return false
	}
	for i := 0; i < 40; i++ {
		c.FocusNext()
		if f := c.Focused(); f == nil || !inPanel(f.(fyne.CanvasObject)) {
			t.Fatalf("Tab %d went to %T, out of the panel", i+1, f)
		}
	}
	c.FocusPrevious()
	if f := c.Focused(); f == nil || !inPanel(f.(fyne.CanvasObject)) {
		t.Fatal("Shift+Tab went out of the panel")
	}
	if !holds(u.sheet.obj.Objects, u.tips.obj) || !holds(u.sheet.obj.Objects, u.toast.obj) || holds(u.root.Objects, u.tips.obj) {
		t.Fatal("the tooltips and the Undo bar are over the panel while it is open")
	}

	// The clear strip is the rail's foot strip; the pages' buttons are
	// shaded, Block and Settings clear.
	d := fyne.CurrentApp().Driver()
	b := u.sheet.scrim
	if at := d.AbsolutePositionForObject(u.railFoot).Subtract(d.AbsolutePositionForObject(b)); at != b.holeAt || u.railFoot.Size() != b.holeSize {
		t.Fatalf("clear strip %v (%v), the foot strip at %v (%v)", b.holeAt, b.holeSize, at, u.railFoot.Size())
	}
	click := func(nb *navButton) {
		t.Helper()
		abs := d.AbsolutePositionForObject(nb).AddXY(5, 5)
		e := &fyne.PointEvent{AbsolutePosition: abs, Position: abs.Subtract(d.AbsolutePositionForObject(b))}
		b.MouseMoved(&desktop.MouseEvent{PointEvent: *e})
		b.Tapped(e)
	}
	for i, nb := range u.navs {
		abs := d.AbsolutePositionForObject(nb).AddXY(5, 5)
		if clear := b.inHole(abs.Subtract(d.AbsolutePositionForObject(b))); clear != (i == pageLists || i == pageSettings) {
			t.Fatalf("rail button %d clear %v", i, clear)
		}
	}
	// Block from the strip, in place of Settings, over the same page; then
	// pointing lights it.
	click(u.navs[pageLists])
	abs := d.AbsolutePositionForObject(u.navs[pageLists]).AddXY(6, 6)
	b.MouseMoved(&desktop.MouseEvent{PointEvent: fyne.PointEvent{AbsolutePosition: abs, Position: abs.Subtract(d.AbsolutePositionForObject(b))}})
	if u.current != pageLists || u.under != pageDash || !u.sheet.visible() || b.hot != u.navs[pageLists] || b.Cursor() != desktop.PointerCursor {
		t.Fatalf("Block from the strip: page %d over %d, lit %v", u.current, u.under, b.hot == u.navs[pageLists])
	}
	click(u.navs[pageSettings])
	if u.current != pageSettings || u.under != pageDash || !u.sheet.visible() {
		t.Fatalf("and back to Settings: page %d over %d", u.current, u.under)
	}
	// A page's button, shaded: back to the page under the panel (Home).
	click(u.navs[pageTasks])
	if u.current != pageDash || u.sheet.visible() || c.Overlays().Top() != nil {
		t.Fatalf("a click over the pages' rail: page %d, panel %v", u.current, u.sheet.visible())
	}
	if !holds(u.root.Objects, u.tips.obj) || !holds(u.root.Objects, u.toast.obj) || u.root.Objects[len(u.root.Objects)-1] != shield {
		t.Fatal("the tooltips and the Undo bar are back over the window, under the cursor shield")
	}
}

// dialogShown is the dialog on top of the window, if one is (not Block or
// Settings' panel, an overlay too).
func dialogShown(u *UI) fyne.CanvasObject {
	if top := u.w.Canvas().Overlays().Top(); top != u.sheet.obj {
		return top
	}
	return nil
}

// holds reports whether objs has o.
func holds(objs []fyne.CanvasObject, o fyne.CanvasObject) bool {
	for _, x := range objs {
		if x == o {
			return true
		}
	}
	return false
}

// A panel's own shortcut (Ctrl+B, Ctrl+,) closes it again, as ✕ does,
// asking first about changes not saved.
func TestPanelsOwnShortcutClosesIt(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1400, 950))
	u.showPage(pageTasks)
	for _, i := range []int{pageLists, pageSettings} {
		u.navTapped(i)
		if u.current != i || !u.sheet.visible() {
			t.Fatalf("page %d didn't open", i)
		}
		u.navTapped(i)
		if u.current != pageTasks || u.sheet.visible() {
			t.Fatalf("page %d's shortcut again: page %d, panel %v", i, u.current, u.sheet.visible())
		}
	}
	u.navTapped(pageSettings)
	u.settings.tabs.SelectIndex(tabTimers)
	u.settings.focus.SetText("50")
	u.navTapped(pageSettings)
	if u.current != pageSettings || dialogShown(u) == nil {
		t.Fatal("closing with a change not saved asks first")
	}
	test.Tap(dialogButton(t, u, "Discard"))
	if u.current != pageTasks || u.sheet.visible() {
		t.Fatal("Discard closes it")
	}
}

// refreshCount counts its refreshes.
type refreshCount struct {
	widget.BaseWidget
	n int
}

func (r *refreshCount) Refresh() { r.n++; r.BaseWidget.Refresh() }
func (r *refreshCount) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

// Closing a panel is instant: the window is only laid out again, nothing
// in it refreshed (a refresh of everything read the background image
// from its file again and redid every frosted panel's blur). The Undo bar
// and the tooltips are back over the whole window.
func TestClosingAPanelRefreshesNothing(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1400, 950))
	probe := &refreshCount{}
	probe.ExtendBaseWidget(probe)
	u.bg.obj.Add(probe) // in the backdrop, with the background image
	for _, i := range []int{pageLists, pageSettings} {
		u.showPage(i)
		before := probe.n
		u.closeSheet()
		if u.sheet.visible() {
			t.Fatalf("page %d stayed open", i)
		}
		if probe.n != before {
			t.Fatalf("closing page %d refreshed the backdrop %d times", i, probe.n-before)
		}
		if u.tips.obj.Size() != u.root.Size() || u.toast.obj.Size() != u.root.Size() {
			t.Fatalf("tooltips %v, Undo bar %v in a window of %v", u.tips.obj.Size(), u.toast.obj.Size(), u.root.Size())
		}
	}
}

// The panel follows the window as it is resized while open: it stays in
// the window's middle, as big as it may be there, the backdrop over all of
// the window.
func TestPanelFollowsAResize(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1400, 950))
	u.showPage(pageSettings)
	panel := u.sheet.obj.Objects[1]
	for _, size := range []fyne.Size{fyne.NewSize(1000, 720), fyne.NewSize(1400, 950)} {
		u.w.Resize(size)
		d := fyne.CurrentApp().Driver()
		win := u.w.Canvas().Size()
		p, s := d.AbsolutePositionForObject(panel), panel.Size()
		want := fyne.NewSize(min(sheetMaxW, win.Width-2*sheetSide), min(sheetMaxH, win.Height-2*sheetMargin))
		if s != want || p.X != (win.Width-s.Width)/2 || p.Y != (win.Height-s.Height)/2 || u.sheet.scrim.Size() != win {
			t.Fatalf("window %v: panel %v at %v, want %v in its middle; backdrop %v", size, s, p, want, u.sheet.scrim.Size())
		}
	}
}
