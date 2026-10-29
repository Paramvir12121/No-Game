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
// the page area: ✕, Esc, a click beside the panel and the rail close it,
// and the page under it shows again. A click on the panel itself doesn't.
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
	panel := u.sheet.obj.Objects[2]
	at, area := u.sheet.obj.Objects[1].Position(), u.pageArea.Size() // the backdrop, over the page area
	if s, p := panel.Size(), panel.Position(); s.Width != sheetMaxW || s.Height != sheetMaxH ||
		p.X != at.X+(area.Width-s.Width)/2 || p.Y != at.Y+(area.Height-s.Height)/2 || u.sheet.obj.Objects[1].Size() != area {
		t.Fatalf("panel %v at %v in %v at %v", s, p, area, at)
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

	// Settings while Block is open: one swaps for the other; another page
	// on the rail closes the panel and shows it.
	open(pageLists)
	u.showPage(pageSettings)
	if u.current != pageSettings || u.under != pageTasks || u.sheet.obj.Objects[2] != u.sheet.panels[pageSettings] {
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
// the page under it (Home's panels would take the arrow keys). The rail
// still answers clicks and pointing through it, and the Undo bar and
// tooltips show over it while it is open.
func TestPanelKeepsTheKeyboardAndLetsTheRailThrough(t *testing.T) {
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

	// Pointing at a rail button through the strip lights it; a click goes.
	tasks := u.navs[pageTasks]
	at := fyne.CurrentApp().Driver().AbsolutePositionForObject(tasks).AddXY(5, 5)
	u.sheet.rail.MouseMoved(&desktop.MouseEvent{PointEvent: fyne.PointEvent{AbsolutePosition: at}})
	if u.sheet.rail.hot != tasks || u.sheet.rail.Cursor() != desktop.PointerCursor {
		t.Fatal("the rail button pointed at isn't lit")
	}
	u.sheet.rail.Tapped(&fyne.PointEvent{AbsolutePosition: at})
	if u.current != pageTasks || u.sheet.visible() || c.Overlays().Top() != nil {
		t.Fatalf("a rail click through the strip: page %d, panel %v", u.current, u.sheet.visible())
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

// A panel's own button on the rail closes it, as ✕ does (asking first
// about changes not saved); Settings' tooltip says so while it is open.
func TestPanelsOwnButtonClosesIt(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1400, 950))
	u.showPage(pageTasks)
	click := func(i int) { // through the strip over the rail, as a click goes
		t.Helper()
		at := fyne.CurrentApp().Driver().AbsolutePositionForObject(u.navs[i]).AddXY(5, 5)
		if u.sheet.visible() {
			u.sheet.rail.Tapped(&fyne.PointEvent{AbsolutePosition: at})
		} else {
			test.Tap(u.navs[i])
		}
	}
	for _, i := range []int{pageLists, pageSettings} {
		click(i)
		if u.current != i || !u.sheet.visible() {
			t.Fatalf("page %d didn't open", i)
		}
		if tip := u.navs[pageSettings].tip; (i == pageSettings) != (tip == "Close Settings") {
			t.Fatalf("page %d open: Settings' tooltip %q", i, tip)
		}
		click(i)
		if u.current != pageTasks || u.sheet.visible() || u.navs[pageSettings].tip != "Settings" {
			t.Fatalf("page %d's button again: page %d, panel %v", i, u.current, u.sheet.visible())
		}
	}
	click(pageSettings)
	u.settings.tabs.SelectIndex(tabTimers)
	u.settings.focus.SetText("50")
	click(pageSettings)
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

// The panel follows the window as it is resized while open (the window
// lays its overlays out before its content): it stays in the page area,
// as big as it may be there.
func TestPanelFollowsAResize(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1400, 950))
	u.showPage(pageSettings)
	panel := u.sheet.obj.Objects[2]
	for _, size := range []fyne.Size{fyne.NewSize(1000, 720), fyne.NewSize(1400, 950)} {
		u.w.Resize(size)
		d := fyne.CurrentApp().Driver()
		at, area := d.AbsolutePositionForObject(u.pageArea), u.pageArea.Size()
		p, s := d.AbsolutePositionForObject(panel), panel.Size()
		want := fyne.NewSize(min(sheetMaxW, area.Width-2*sheetMargin), min(sheetMaxH, area.Height-2*sheetMargin))
		if s != want || p.X != at.X+(area.Width-s.Width)/2 || p.Y != at.Y+(area.Height-s.Height)/2 {
			t.Fatalf("window %v: panel %v at %v, want %v in the page area %v at %v", size, s, p, want, area, at)
		}
	}
}
