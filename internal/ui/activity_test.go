package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestActivitySettingsForWebsites(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSettings)
	p := u.settings
	p.tabs.SelectIndex(tabTracking)
	if !p.sites.Checked || !p.skipPriv.Checked || !p.countPriv.Checked {
		t.Fatal("websites are tracked and private windows skipped by default")
	}
	// The private-window options only apply while websites are tracked.
	p.sites.SetChecked(false)
	if !p.skipPriv.Disabled() || !p.countPriv.Disabled() {
		t.Fatal("options follow the websites switch")
	}
	p.sites.SetChecked(true)
	p.skipPriv.SetChecked(false)
	if !p.countPriv.Disabled() {
		t.Fatal("counting private windows only applies when they are skipped")
	}
	p.skipPriv.SetChecked(true)

	// Sites never recorded: typed or pasted, kept tidy, removable.
	for _, s := range []string{"https://www.MyBank.com/login", "mybank.com", "mail.example.org"} {
		test.Type(p.neverEntry, s)
		p.neverEntry.OnSubmitted(p.neverEntry.Text)
	}
	if strings.Join(p.never, ",") != "mail.example.org,mybank.com" {
		t.Fatalf("never %v", p.never)
	}
	var rm []*widget.Button
	for _, b := range deepFind[*widget.Button](p.neverBox) {
		rm = append(rm, b)
	}
	test.Tap(rm[1])
	p.countPriv.SetChecked(false)
	// Saved as they change: nothing waits for Save.
	st := u.svc.Settings()
	if strings.Join(st.NeverSites, ",") != "mail.example.org" || st.CountPrivate || !st.TrackSites || p.saveBtn.dirty {
		t.Fatalf("saved %+v (dirty %v)", st, p.saveBtn.dirty)
	}
}

func TestDeleteOneAppOrWebsite(t *testing.T) {
	u, st := newTestUIStore(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	day := time.Now().Format("2006-01-02")
	apps, sites := map[string]int{"chrome.exe": 3600, "steam.exe": 1200}, map[string]int{"youtube.com": 1800, "github.com": 600}
	for i := 0; i < 25; i++ { // more than the cards list
		apps[fmt.Sprintf("tool%02d.exe", i)] = 10 + i
		sites[fmt.Sprintf("site%02d.example", i)] = 10 + i
	}
	st.AddAppUsage(day, apps)
	st.AddSiteUsage(day, sites)
	u.showPage(pageSettings)
	p := u.settings
	p.tabs.SelectIndex(tabTracking)
	appRows := func() []fyne.CanvasObject { return p.apps.Objects[0].(*fyne.Container).Objects }
	siteRows := func() []fyne.CanvasObject { return p.siteRows.Objects[0].(*fyne.Container).Objects }
	if n, m := len(appRows()), len(siteRows()); n != topUsage || m != topUsage {
		t.Fatalf("%d apps, %d websites, want %d each", n, m, topUsage)
	}
	label := func(o fyne.CanvasObject) string { return deepFind[*widget.Label](o)[0].Text }
	if label(appRows()[0]) != "chrome.exe" || label(siteRows()[0]) != "youtube.com" {
		t.Fatal("the most used come first")
	}
	// Two to a row: the second is beside the first.
	abs0, abs1 := fyne.CurrentApp().Driver().AbsolutePositionForObject(siteRows()[0]), fyne.CurrentApp().Driver().AbsolutePositionForObject(siteRows()[1])
	if abs0.Y != abs1.Y || abs1.X <= abs0.X {
		t.Fatalf("rows at %v and %v", abs0, abs1)
	}
	// A website's category is saved like an app's.
	sel := deepFind[*widget.Select](siteRows()[0])[0]
	sel.SetSelected("Distracting")
	if cats, _ := u.svc.SiteCategories(); cats["youtube.com"] != "distracting" {
		t.Fatalf("categories %v", cats)
	}
	// The App tracking card comes before the Website tracking card.
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	if abs(p.apps).Y >= abs(p.siteRows).Y {
		t.Fatal("app tracking is above website tracking")
	}

	// Delete youtube.com: its row's bin, then Yes.
	test.Tap(deepFind[*widget.Button](siteRows()[0])[0])
	for _, b := range deepFind[*widget.Button](u.w.Canvas().Overlays().Top()) {
		if b.Text == "Yes" {
			test.Tap(b)
		}
	}
	if label(siteRows()[0]) != "github.com" {
		t.Fatalf("first site now %q", label(siteRows()[0]))
	}
	_, left, _ := u.svc.RecordedUsage()
	for _, x := range left {
		if x.Name == "youtube.com" {
			t.Fatal("youtube.com is deleted")
		}
	}

	// The Block lists Websites tab offers the most-visited sites.
	u.showPage(pageLists)
	if b := u.lists.mostSite["github.com"]; b == nil {
		t.Fatalf("quick add %v", u.lists.mostSite)
	}
}

func TestStatsProductiveTime(t *testing.T) {
	u, st := newTestUIStore(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	day := time.Now().Format("2006-01-02")
	st.AddAppUsage(day, map[string]int{"code.exe": 3600, "chrome.exe": 1800})
	st.AddSiteUsage(day, map[string]int{"github.com": 1200})
	u.svc.SetAppCategory("code.exe", "productive")
	u.svc.SetSiteCategory("github.com", "productive")
	u.showPage(pageStats)
	p := u.stats
	// code.exe and the github.com part of the browser's time: 1h 20m.
	if got := p.prodT.value.Text; got != "1h 20m" {
		t.Fatalf("productive tile %q", got)
	}
	if p.focusT.value.Text == p.prodT.value.Text {
		t.Fatal("productive time is apart from focus time")
	}
	_, hits := p.productive.draw(fyne.NewSize(600, 220))
	found := false
	for _, h := range hits {
		found = found || strings.Contains(h.tip, "1h 20m productive")
	}
	if !found {
		t.Fatal("the per-day chart shows today's productive time")
	}
}

// A subdomain without its own category shows its parent's and says so;
// changing the parent changes it.
func TestSiteCategoryFromParent(t *testing.T) {
	u, st := newTestUIStore(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	st.AddSiteUsage(time.Now().Format("2006-01-02"), map[string]int{"youtube.com": 1800, "music.youtube.com": 600})
	u.svc.SetSiteCategory("youtube.com", "distracting")
	u.showPage(pageSettings)
	p := u.settings
	p.tabs.SelectIndex(tabTracking)
	row := func(i int) fyne.CanvasObject { return p.siteRows.Objects[0].(*fyne.Container).Objects[i] }
	hint := func(o fyne.CanvasObject) string {
		for _, t := range deepFind[*canvas.Text](o) {
			if strings.HasPrefix(t.Text, "Category from") {
				return t.Text
			}
		}
		return ""
	}
	sel := func(i int) *widget.Select { return deepFind[*widget.Select](row(i))[0] }
	if sel(1).Selected != "Distracting" || hint(row(1)) != "Category from youtube.com" {
		t.Fatalf("music.youtube.com shows %q, %q", sel(1).Selected, hint(row(1)))
	}
	if hint(row(0)) != "" {
		t.Fatal("youtube.com has its own category")
	}
	sel(0).SetSelected("Productive")
	if sel(1).Selected != "Productive" {
		t.Fatalf("after changing youtube.com, music.youtube.com shows %q", sel(1).Selected)
	}
	// Its own category wins.
	sel(1).SetSelected("Neutral")
	if sel(1).Selected != "Neutral" || hint(row(1)) != "" {
		t.Fatalf("own category: %q, %q", sel(1).Selected, hint(row(1)))
	}
	if cats, _ := u.svc.SiteCategories(); cats["youtube.com"] != "productive" || cats["music.youtube.com"] != "neutral" {
		t.Fatalf("categories %v", cats)
	}
}
