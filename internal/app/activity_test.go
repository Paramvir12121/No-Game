package app

import (
	"testing"
)

func TestWebsiteHistory(t *testing.T) {
	e := newEnv(t)
	day := e.now.Format("2006-01-02")
	e.st.AddAppUsage(day, map[string]int{"chrome.exe": 600, "code.exe": 300})
	e.st.AddSiteUsage(day, map[string]int{"youtube.com": 400, "m.youtube.com": 50, "github.com": 150})

	apps, sites, err := e.s.RecordedUsage()
	if err != nil || len(apps) != 2 || apps[0].Name != "chrome.exe" || len(sites) != 3 || sites[0].Name != "youtube.com" {
		t.Fatalf("apps %v sites %v %v", apps, sites, err)
	}
	if got, _ := e.s.MostVisitedSites(30); len(got) != 3 || got[0] != "youtube.com" || got[2] != "m.youtube.com" {
		t.Fatalf("most visited %v", got)
	}
	// Deleting a site takes its subdomains with it; an app goes alone.
	if err := e.s.DeleteSiteHistory("youtube.com"); err != nil {
		t.Fatal(err)
	}
	if err := e.s.DeleteAppHistory("code.exe"); err != nil {
		t.Fatal(err)
	}
	apps, sites, _ = e.s.RecordedUsage()
	if len(apps) != 1 || apps[0].Name != "chrome.exe" || len(sites) != 1 || sites[0].Name != "github.com" {
		t.Fatalf("after deleting: apps %v sites %v", apps, sites)
	}
	r, _ := e.s.Report(e.now, e.now.AddDate(0, 0, 1))
	if len(r.TopSites) != 1 || r.TopSites[0].Name != "github.com" {
		t.Fatalf("stats sites %v", r.TopSites)
	}
	// Deleting all activity history clears the websites too.
	e.s.DeleteActivityHistory()
	if apps, sites, _ = e.s.RecordedUsage(); len(apps)+len(sites) != 0 {
		t.Fatalf("left %v %v", apps, sites)
	}
}

func TestNeverSitesAreNormalized(t *testing.T) {
	e := newEnv(t)
	st := e.s.Settings()
	if !st.TrackSites || !st.SkipPrivate || !st.CountPrivate {
		t.Fatalf("defaults %+v", st)
	}
	st.NeverSites = []string{"https://www.Bank.com/login", "bank.com", "not a site", "mail.google.com"}
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if got := e.s.Settings().NeverSites; len(got) != 2 || got[0] != "bank.com" || got[1] != "mail.google.com" {
		t.Fatalf("never %v", got)
	}
}
