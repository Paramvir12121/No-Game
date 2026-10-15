package ui

import (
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
	st.AddAppUsage(day, map[string]int{"chrome.exe": 3600, "steam.exe": 1200})
	st.AddSiteUsage(day, map[string]int{"youtube.com": 1800, "github.com": 600})
	u.showPage(pageSettings)
	u.settings.deleteHistoryDialog()
	dlg := u.w.Canvas().Overlays().Top()
	var labels []string
	for _, l := range deepFind[*widget.Label](dlg) {
		labels = append(labels, l.Text)
	}
	got := strings.Join(labels, "|")
	for _, want := range []string{"chrome.exe", "steam.exe", "youtube.com", "github.com", "1h 00m"} {
		if !strings.Contains(got, want) {
			t.Fatalf("dialog %q lacks %q", got, want)
		}
	}
	// Delete youtube.com: its row's button, then Yes.
	rows := deepFind[*fyne.Container](dlg)
	for _, r := range rows {
		ls := deepFind[*widget.Label](r)
		bs := deepFind[*widget.Button](r)
		if len(ls) == 2 && ls[0].Text == "youtube.com" && len(bs) == 1 {
			test.Tap(bs[0])
			break
		}
	}
	for _, b := range deepFind[*widget.Button](u.w.Canvas().Overlays().Top()) {
		if b.Text == "Yes" {
			test.Tap(b)
		}
	}
	apps, sites, _ := u.svc.RecordedUsage()
	if len(apps) != 2 || len(sites) != 1 || sites[0].Name != "github.com" {
		t.Fatalf("apps %v sites %v", apps, sites)
	}

	// The Block lists Websites tab offers the most-visited sites.
	u.showPage(pageLists)
	if b := u.lists.mostSite["github.com"]; b == nil {
		t.Fatalf("quick add %v", u.lists.mostSite)
	}
}
