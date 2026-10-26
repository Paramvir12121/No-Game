package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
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
		if u.current != i || u.under != pageTasks || !u.sheet.obj.Visible() || u.pageArea.Objects[0] != u.tasks.content() {
			t.Fatalf("page %d over Tasks: current %d, under %d, shown %v", i, u.current, u.under, u.sheet.obj.Visible())
		}
		if !u.navs[i].selected || u.navs[pageTasks].selected {
			t.Fatal("the rail marks the panel's button")
		}
	}
	closed := func(how string) {
		t.Helper()
		if u.current != pageTasks || u.sheet.obj.Visible() || !u.navs[pageTasks].selected || u.navs[pageSettings].selected {
			t.Fatalf("%s: current %d, panel shown %v", how, u.current, u.sheet.obj.Visible())
		}
	}

	open(pageSettings)
	panel := u.sheet.obj.Objects[1]
	area := u.sheet.obj.Size()
	if s, p := panel.Size(), panel.Position(); s.Width != sheetMaxW || s.Height != sheetMaxH ||
		p.X != (area.Width-s.Width)/2 || p.Y != (area.Height-s.Height)/2 {
		t.Fatalf("panel %v at %v in %v", s, p, area)
	}
	test.Tap(deepFind[*sheetGuard](panel)[0]) // the panel's own background
	if !u.sheet.obj.Visible() {
		t.Fatal("a click on the panel closes it")
	}
	u.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	closed("Esc")

	open(pageLists)
	test.Tap(u.sheet.obj.Objects[0].(*scrim)) // beside the panel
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
	if u.current != pageSettings || u.under != pageTasks || u.sheet.obj.Objects[1] != u.sheet.panels[pageSettings] {
		t.Fatal("Settings in place of Block, over Tasks")
	}
	u.showPage(pageNotes)
	if u.current != pageNotes || u.sheet.obj.Visible() || u.pageArea.Objects[0] != u.notes.content() {
		t.Fatal("a page on the rail closes the panel and shows")
	}

	// Changes not saved: closing asks first, and the panel stays.
	u.showPage(pageTasks)
	open(pageSettings)
	u.settings.tabs.SelectIndex(tabTimers)
	u.settings.focus.SetText("50")
	u.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if u.current != pageSettings || u.w.Canvas().Overlays().Top() == nil {
		t.Fatal("closing with a change not saved asks first")
	}
	test.Tap(dialogButton(t, u, "Discard"))
	closed("Discard")
}
