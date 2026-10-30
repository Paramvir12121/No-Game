package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// skyUI is a test UI with the Sky panel shown on Home, painting at once.
func skyUI(t *testing.T) (*UI, *skyView) {
	t.Helper()
	u := newTestUI(t)
	u.background = func(f func()) { f() }
	u.Show()
	u.w.Resize(fyne.NewSize(1300, 900))
	for _, dp := range u.dash.panels {
		if dp.key == "sky" && !dp.on {
			test.Tap(dp.btn)
		}
	}
	if !u.dash.board.item("sky").obj.Visible() {
		t.Fatal("the Sky button shows the Sky panel")
	}
	return u, u.dash.skyV
}

// Settings' test card adds a month, then a year, of stars after the last
// month with stars, and clears them; Home's Sky panel follows the last
// month, painted at the screen's pixels, and lights the new stars as it
// is seen.
func TestSkyPanelAndTestStars(t *testing.T) {
	u, v := skyUI(t)
	u.refreshSky()
	now := u.svc.Now()
	if v.yr == nil || len(v.yr.Stars) != 0 || v.month != int(now.Month())-1 {
		t.Fatalf("no stars yet: this month (%d) in view, got %d", int(now.Month())-1, v.month)
	}
	if !strings.HasPrefix(u.dash.skyCaption.Text, strings.ToUpper(now.Month().String())) || !strings.HasSuffix(u.dash.skyCaption.Text, "0 stars") {
		t.Fatalf("caption %q", u.dash.skyCaption.Text)
	}

	u.showPage(pageSettings)
	u.settings.tabs.SelectIndex(tabAppearance)
	var add, addYear, clear *widget.Button
	for _, b := range deepFind[*widget.Button](u.settings.content()) {
		switch b.Text {
		case "Add a month of stars":
			add = b
		case "Add a year of stars":
			addYear = b
		case "Clear test stars":
			clear = b
		}
	}
	if add == nil || addYear == nil || clear == nil {
		t.Fatal("Settings has the sky's test buttons")
	}
	test.Tap(add)
	n := len(u.svc.SkyTestStars())
	if n < 20 || !strings.Contains(labelsText(u.settings.content()), "test stars") {
		t.Fatalf("a month added: %d stars", n)
	}
	u.refreshSky() // the service's event, now
	if v.unseenFrom() != 0 || v.frame.Upto != 0 {
		t.Fatal("under Settings the panel isn't seen: its new stars wait")
	}
	u.showPage(pageDash)
	u.updateSkyMotion()
	if v.unseenFrom() != len(v.yr.Stars) || v.frame.Upto != n || v.forming != nil || len(v.yr.Stars) != n {
		t.Fatalf("seen: %d of %d stars lit", v.frame.Upto, len(v.yr.Stars))
	}
	img := v.img.Image
	scale := u.w.Canvas().Scale()
	if b := img.Bounds(); b.Dx() != int(v.Size().Width*scale+0.5) || b.Dy() != int(v.Size().Height*scale+0.5) {
		t.Fatalf("painted %v for a view of %v at scale %v", b, v.Size(), scale)
	}

	u.showPage(pageSettings)
	test.Tap(addYear)
	u.refreshSky()
	last := u.svc.SkyTestStars()[len(u.svc.SkyTestStars())-1].At.In(time.Local)
	if v.month != int(last.Month())-1 || v.yr.Year != last.Year() {
		t.Fatalf("the panel follows the last month: %d/%d, the last star %v", v.month, v.yr.Year, last)
	}
	test.Tap(clear)
	u.refreshSky()
	if len(u.svc.SkyTestStars()) != 0 || len(v.yr.Stars) != 0 {
		t.Fatal("cleared: no stars")
	}
}

// The whole year's sky opens from the panel: its year between arrows,
// its stars and constellations counted, the years with stars to step
// through; closing it stops its animations.
func TestSkyFullView(t *testing.T) {
	u, v := skyUI(t)
	if err := u.svc.AddSkyTestMonths(14); err != nil {
		t.Fatal(err)
	}
	u.refreshSky()
	test.Tap(v)
	f := u.skyFull
	if f == nil || len(f.years) < 2 {
		t.Fatalf("the full view, two years: %+v", f)
	}
	if f.year != f.years[len(f.years)-1] || f.title.Text != f.v.center.Text || !f.prev.Visible() || f.prev.Disabled() || !f.next.Disabled() {
		t.Fatalf("the last year first, Back to the one before: %d of %v", f.year, f.years)
	}
	if !strings.Contains(f.summary.Text, "stars ·") || !strings.Contains(f.summary.Text, "constellation") {
		t.Fatalf("summary %q", f.summary.Text)
	}
	if len(f.v.labels) != 12 || f.v.labels[f.v.month].Color != cInk() {
		t.Fatal("the months around the rim, the one at the top brighter")
	}
	test.Tap(f.prev)
	if f.year != f.years[0] || !f.prev.Disabled() || f.next.Disabled() || f.v.yr.Year != f.year {
		t.Fatalf("Back: %d", f.year)
	}
	test.Tap(dialogButton(t, u, "Close"))
	if u.skyFull != nil || f.v.twinkling {
		t.Fatal("closed: gone, its twinkle stopped")
	}
}
