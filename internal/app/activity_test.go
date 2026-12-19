package app

import (
	"testing"
	"time"

	"nogame/internal/platform"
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

// Deleting history also drops the time the tracker hasn't written yet, so
// its next flush doesn't bring it back.
func TestDeleteHistoryDropsPendingTime(t *testing.T) {
	e := newEnv(t)
	e.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 7, Exe: "code.exe"}, Path: `C:\Code\code.exe`})
	e.fake.Foreground = 7
	e.s.trk.Configure(true, 2*time.Minute)
	e.s.trk.Sample(2 * time.Second)
	if err := e.s.DeleteAllAppHistory(); err != nil {
		t.Fatal(err)
	}
	e.s.trk.Flush()
	if apps, _, _ := e.s.RecordedUsage(); len(apps) != 0 {
		t.Fatalf("deleted history came back: %v", apps)
	}
}

// Deleting all activity history also drops time not yet written.
func TestDeleteActivityHistoryDropsPendingTime(t *testing.T) {
	e := newEnv(t)
	e.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 7, Exe: "code.exe"}, Path: `C:\Code\code.exe`})
	e.fake.Foreground = 7
	e.s.trk.Configure(true, 2*time.Minute)
	e.s.trk.Sample(2 * time.Second)
	if err := e.s.DeleteActivityHistory(); err != nil {
		t.Fatal(err)
	}
	e.s.trk.Flush()
	if apps, _, _ := e.s.RecordedUsage(); len(apps) != 0 {
		t.Fatalf("deleted history came back: %v", apps)
	}
}

// Recorded time Voxel Study's Settings deleted (it moves "usage_deleted"
// on) doesn't come back with the tracker's next write, and Settings here
// shows the change.
func TestVoxelStudyDeletingDropsPendingTime(t *testing.T) {
	e := newEnv(t)
	var got []EventKind
	e.s.Subscribe(func(ev Event) { got = append(got, ev.Kind) })
	e.s.watchTogether()
	e.fake.Add(platform.FakeProc{Proc: platform.Proc{PID: 7, Exe: "code.exe"}, Path: `C:\Code\code.exe`})
	e.fake.Foreground = 7
	e.s.trk.Configure(true, 2*time.Minute)
	e.s.trk.Sample(2 * time.Second)
	db := e.st.DB()
	if _, err := db.Exec(`INSERT INTO revs (name, rev) VALUES ('usage_deleted', 1) ON CONFLICT (name) DO UPDATE SET rev = revs.rev + 1`); err != nil {
		t.Fatal(err)
	}
	e.s.watchTogether()
	e.s.trk.Flush()
	if apps, _, _ := e.s.RecordedUsage(); len(apps) != 0 {
		t.Fatalf("deleted time came back: %v", apps)
	}
	shown := false
	for _, k := range got {
		shown = shown || k == EvSettings
	}
	if !shown {
		t.Fatalf("Settings not shown anew: %v", got)
	}
}
