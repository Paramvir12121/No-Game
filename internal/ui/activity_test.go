package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestActivitySettingsForWebsites(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSettings)
	p := u.settings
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
	if strings.Join(p.never, ",") != "mybank.com,mail.example.org" {
		t.Fatalf("never %v", p.never)
	}
	var rm []*widget.Button
	for _, b := range deepFind[*widget.Button](p.neverBox) {
		rm = append(rm, b)
	}
	test.Tap(rm[1])
	p.countPriv.SetChecked(false)
	u.toast.after = func(time.Duration, func()) {}
	p.save()
	st := u.svc.Settings()
	if strings.Join(st.NeverSites, ",") != "mybank.com" || st.CountPrivate || !st.TrackSites {
		t.Fatalf("saved %+v", st)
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
	if n, m := len(p.apps.Objects), len(p.siteRows.Objects); n != topUsage || m != topUsage {
		t.Fatalf("%d app rows, %d website rows, want %d each", n, m, topUsage)
	}
	label := func(o fyne.CanvasObject) string { return deepFind[*widget.Label](o)[0].Text }
	if label(p.apps.Objects[0]) != "chrome.exe" || label(p.siteRows.Objects[0]) != "youtube.com" {
		t.Fatal("the most used come first")
	}
	// The App tracking card comes before the Website tracking card.
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	if abs(p.apps).Y >= abs(p.siteRows).Y {
		t.Fatal("app tracking is above website tracking")
	}

	// Delete youtube.com: its row's bin, then Yes.
	test.Tap(deepFind[*widget.Button](p.siteRows.Objects[0])[0])
	for _, b := range deepFind[*widget.Button](u.w.Canvas().Overlays().Top()) {
		if b.Text == "Yes" {
			test.Tap(b)
		}
	}
	if label(p.siteRows.Objects[0]) != "github.com" {
		t.Fatalf("first site now %q", label(p.siteRows.Objects[0]))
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
