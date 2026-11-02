package ui

import "testing"

// The rail's pages are on strips of glass, each an icon over its name: the
// page shown bright with a dot under it, the others dimmed. Home's dock
// keeps its round buttons.
func TestRailStrips(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	shown := func(want int) {
		t.Helper()
		for i, nb := range u.navs {
			if !nb.flat || !nb.dimOff || nb.selected != (i == want) {
				t.Fatalf("page %d shown: page %d flat %v, on %v", want, i, nb.flat, nb.selected)
			}
		}
	}
	shown(pageDash)
	u.showPage(pageStats)
	shown(pageStats)
	u.showPage(pageDash)
	for _, dp := range u.dash.panels {
		if dp.btn.flat {
			t.Fatalf("the %s dock button isn't round", dp.key)
		}
	}
	if u.dash.more.flat {
		t.Fatal("More isn't round")
	}
}
