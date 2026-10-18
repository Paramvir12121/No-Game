package tracker

import (
	"fmt"
	"testing"
	"time"

	"nogame/internal/platform"
)

type sink struct{ got, sites map[string]map[string]int }

func add(to *map[string]map[string]int, day string, m map[string]int) {
	if *to == nil {
		*to = map[string]map[string]int{}
	}
	if (*to)[day] == nil {
		(*to)[day] = map[string]int{}
	}
	for k, v := range m {
		(*to)[day][k] += v
	}
}

func (s *sink) AddAppUsage(day string, m map[string]int) error  { add(&s.got, day, m); return nil }
func (s *sink) AddSiteUsage(day string, m map[string]int) error { add(&s.sites, day, m); return nil }

func TestSampling(t *testing.T) {
	f := platform.NewFake()
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 5, Exe: "code.exe"}, Path: `C:\Apps\Code.exe`})
	f.Foreground = 5
	s := &sink{}
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	tr := New(f, s, func() time.Time { return now })

	tr.Sample(2 * time.Second) // disabled: ignored
	tr.Configure(true, 2*time.Minute)
	for i := 0; i < 30; i++ {
		tr.Sample(2 * time.Second)
	}
	f.Idle = 3 * time.Minute // away from keyboard
	tr.Sample(2 * time.Second)
	if tr.Current() != "" {
		t.Fatal("idle should clear current app")
	}
	f.Idle = 0
	f.Foreground = 0 // desktop / unknown
	tr.Sample(2 * time.Second)
	if err := tr.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := s.got["2026-10-06"]["code.exe"]; got != 60 {
		t.Fatalf("code.exe = %d, all %v", got, s.got)
	}
	tr.Flush() // nothing pending: no double count
	if got := s.got["2026-10-06"]["code.exe"]; got != 60 {
		t.Fatalf("double count: %d", got)
	}
}

func TestWebsites(t *testing.T) {
	f := platform.NewFake()
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 7, Exe: "chrome.exe"}, Path: `C:\Chrome\chrome.exe`})
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 8, Exe: "code.exe"}, Path: `C:\Apps\Code.exe`})
	f.Foreground = 7
	s := &sink{}
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	tr := New(f, s, func() time.Time { return now })
	tr.Configure(true, 2*time.Minute)
	tr.ConfigureSites(true, true, true, []string{"https://www.bank.com/login"})
	step := func(tab platform.BrowserTab, n int) {
		f.SetTab(tab)
		for i := 0; i < n; i++ {
			tr.Sample(2 * time.Second)
		}
	}
	step(platform.BrowserTab{Known: true, Address: "www.youtube.com/watch?v=abc"}, 5)   // 10 s
	step(platform.BrowserTab{Known: true, Address: "https://m.youtube.com/feed"}, 1)    // 2 s
	step(platform.BrowserTab{Known: true, Address: "how to cook rice"}, 2)              // typing a search
	step(platform.BrowserTab{Known: true, Address: "chrome://settings"}, 1)             // the browser's own page
	step(platform.BrowserTab{Known: true, Address: "online.bank.com/accounts"}, 3)      // never recorded
	step(platform.BrowserTab{Known: true, Private: true, Address: "secret.example"}, 4) // incognito: no site
	step(platform.BrowserTab{Known: false}, 1)                                          // can't tell: no site
	if tr.CurrentSite() != "" || tr.Current() != "chrome.exe" {
		t.Fatalf("current %q %q", tr.Current(), tr.CurrentSite())
	}
	step(platform.BrowserTab{Known: true, Address: "reddit.com"}, 1)
	if tr.CurrentSite() != "reddit.com" {
		t.Fatalf("current site %q", tr.CurrentSite())
	}
	f.Foreground = 8 // not a browser: no site even if a tab is set
	tr.Sample(2 * time.Second)
	tr.Flush()
	day := "2026-10-06"
	want := map[string]int{"youtube.com": 10, "m.youtube.com": 2, "reddit.com": 2}
	if fmt.Sprint(s.sites[day]) != fmt.Sprint(want) {
		t.Fatalf("sites %v, want %v", s.sites[day], want)
	}
	// The browser's own time covers every sample, private ones included.
	if got := s.got[day]["chrome.exe"]; got != 2*18 || s.got[day]["code.exe"] != 2 {
		t.Fatalf("apps %v", s.got[day])
	}

	// Private windows can be left out of the time altogether…
	tr.ConfigureSites(true, true, false, nil)
	f.Foreground = 7
	step(platform.BrowserTab{Known: true, Private: true, Address: "secret.example"}, 3)
	// …or recorded like any other when skipping them is off.
	tr.ConfigureSites(true, false, true, nil)
	step(platform.BrowserTab{Known: true, Private: true, Address: "secret.example"}, 1)
	// With websites off nothing about sites is read.
	tr.ConfigureSites(false, true, true, nil)
	step(platform.BrowserTab{Known: true, Address: "news.example"}, 1)
	tr.Flush()
	if s.got[day]["chrome.exe"] != 2*18+2+2 || s.sites[day]["secret.example"] != 2 || s.sites[day]["news.example"] != 0 {
		t.Fatalf("apps %v sites %v", s.got[day], s.sites[day])
	}
}

func TestSiteFromAddress(t *testing.T) {
	for in, want := range map[string]string{
		"youtube.com/watch?v=1":           "youtube.com",
		"https://www.YouTube.com/":        "youtube.com",
		"http://docs.google.com/document": "docs.google.com",
		"github.com":                      "github.com",
		"localhost:8080":                  "",
		"about:blank":                     "",
		"edge://settings":                 "",
		"file:///C:/notes.txt":            "",
		"view-source:https://x.com":       "",
		"what is go":                      "",
		"":                                "",
		"192.168.1.1":                     "",
	} {
		got, ok := SiteFromAddress(in)
		if got != want || ok != (want != "") {
			t.Errorf("%q → %q %v, want %q", in, got, ok, want)
		}
	}
}

// Websites can be tracked with app tracking off: only sites are recorded.
func TestWebsitesWithoutApps(t *testing.T) {
	f := platform.NewFake()
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 7, Exe: "chrome.exe"}, Path: `C:\Chrome\chrome.exe`})
	f.Foreground = 7
	f.SetTab(platform.BrowserTab{Known: true, Address: "github.com/x"})
	s := &sink{}
	tr := New(f, s, func() time.Time { return time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC) })
	tr.Configure(false, 2*time.Minute)
	tr.ConfigureSites(true, true, true, nil)
	tr.Sample(2 * time.Second)
	tr.Flush()
	if s.sites["2026-10-06"]["github.com"] != 2 || len(s.got) != 0 {
		t.Fatalf("apps %v sites %v", s.got, s.sites)
	}
	tr.ConfigureSites(false, true, true, nil) // both off: nothing
	tr.Sample(2 * time.Second)
	tr.Flush()
	if s.sites["2026-10-06"]["github.com"] != 2 || len(s.got) != 0 {
		t.Fatalf("apps %v sites %v", s.got, s.sites)
	}
}

// Samples arrive about 2 s apart but rarely exactly: time is credited in
// full, not cut down to whole seconds per sample (1.99 s isn't 1 s).
func TestUnevenSamplesLoseNoTime(t *testing.T) {
	f := platform.NewFake()
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 5, Exe: "code.exe"}, Path: `C:\Apps\Code.exe`})
	f.Foreground = 5
	s := &sink{}
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	tr := New(f, s, func() time.Time { return now })
	tr.Configure(true, 2*time.Minute)
	var total time.Duration
	for i := 0; i < 100; i++ {
		d := 2*time.Second - 7*time.Millisecond // a ticker running a hair early…
		if i%2 == 1 {
			d = 2*time.Second + 7*time.Millisecond // …then a hair late
		}
		total += d
		tr.Sample(d)
	}
	if err := tr.Flush(); err != nil {
		t.Fatal(err)
	}
	if got, want := s.got["2026-10-06"]["code.exe"], int(total.Seconds()); got < want-1 || got > want {
		t.Fatalf("credited %d s for %v of use", got, total)
	}
}

// Windows reuses PIDs: when an app exits and another gets its PID, the
// new app's time is its own.
func TestPIDReuse(t *testing.T) {
	f := platform.NewFake()
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 5, Exe: "code.exe"}, Path: `C:\Apps\Code.exe`})
	f.Foreground = 5
	s := &sink{}
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	tr := New(f, s, func() time.Time { return now })
	tr.Configure(true, 2*time.Minute)
	tr.Sample(2 * time.Second)
	// code.exe exits; a game starts and gets the same PID.
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 5, Exe: "game.exe"}, Path: `C:\Games\game.exe`, Created: time.Unix(99, 0)})
	for i := 0; i < 30; i++ {
		tr.Sample(2 * time.Second)
	}
	tr.Flush()
	if got := s.got["2026-10-06"]; got["game.exe"] != 60 || got["code.exe"] != 2 {
		t.Fatalf("got %v", got)
	}
}

// failSink fails its first app or site writes.
type failSink struct {
	sink
	appFails, siteFails int
}

func (s *failSink) AddAppUsage(day string, m map[string]int) error {
	if s.appFails > 0 {
		s.appFails--
		return fmt.Errorf("disk full")
	}
	return s.sink.AddAppUsage(day, m)
}

func (s *failSink) AddSiteUsage(day string, m map[string]int) error {
	if s.siteFails > 0 {
		s.siteFails--
		return fmt.Errorf("disk full")
	}
	return s.sink.AddSiteUsage(day, m)
}

// A flush that fails keeps its data for the next one instead of dropping
// it, and writes nothing twice.
func TestFlushKeepsDataOnError(t *testing.T) {
	f := platform.NewFake()
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 5, Exe: "chrome.exe"}, Path: `C:\Chrome\chrome.exe`})
	f.Foreground = 5
	f.SetTab(platform.BrowserTab{Known: true, Address: "https://github.com/x"})
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	for _, s := range []*failSink{{appFails: 1}, {siteFails: 2}} {
		fails := s.appFails + s.siteFails
		tr := New(f, s, func() time.Time { return now })
		tr.Configure(true, 2*time.Minute)
		tr.ConfigureSites(true, true, true, nil)
		for i := 0; i < 10; i++ {
			tr.Sample(2 * time.Second)
		}
		for i := 0; i < fails; i++ {
			if err := tr.Flush(); err == nil {
				t.Fatal("flush should fail")
			}
		}
		tr.Sample(2 * time.Second)
		if err := tr.Flush(); err != nil {
			t.Fatal(err)
		}
		if a, w := s.got["2026-10-06"]["chrome.exe"], s.sites["2026-10-06"]["github.com"]; a != 22 || w != 22 {
			t.Fatalf("fails %d: app %d s, site %d s, want 22 each", fails, a, w)
		}
	}
}

// Time not yet written when history is deleted doesn't come back with the
// next flush.
func TestForgetPending(t *testing.T) {
	f := platform.NewFake()
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 5, Exe: "chrome.exe"}, Path: `C:\Chrome\chrome.exe`})
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 6, Exe: "code.exe"}, Path: `C:\Code\code.exe`})
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	s := &sink{}
	tr := New(f, s, func() time.Time { return now })
	tr.Configure(true, 2*time.Minute)
	tr.ConfigureSites(true, true, true, nil)
	f.Foreground = 5
	for _, a := range []string{"https://youtube.com", "https://m.youtube.com", "https://github.com"} {
		f.SetTab(platform.BrowserTab{Known: true, Address: a})
		tr.Sample(2 * time.Second)
	}
	f.Foreground = 6
	tr.Sample(2 * time.Second)

	tr.ForgetSite("youtube.com")
	tr.ForgetApp("code.exe")
	tr.Flush()
	if got := s.sites["2026-10-06"]; len(got) != 1 || got["github.com"] != 2 {
		t.Fatalf("sites %v", got)
	}
	if got := s.got["2026-10-06"]; len(got) != 1 || got["chrome.exe"] != 6 {
		t.Fatalf("apps %v", got)
	}
	tr.Sample(2 * time.Second)
	tr.ForgetApp("")
	tr.ForgetSite("")
	tr.Flush()
	if got := s.got["2026-10-06"]; got["code.exe"] != 0 {
		t.Fatalf("apps %v", got)
	}
}

// Playing with a game controller or watching something full screen isn't
// being away, though the keyboard and mouse are idle; with neither, idle
// time is skipped as before.
func TestGamepadAndFullScreenCountAsActive(t *testing.T) {
	f := platform.NewFake()
	f.Add(platform.FakeProc{Proc: platform.Proc{PID: 5, Exe: "game.exe"}, Path: `C:\Games\game.exe`})
	f.Foreground = 5
	s := &sink{}
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	tr := New(f, s, func() time.Time { return now })
	tr.Configure(true, 2*time.Minute)
	step := func(n int) {
		for i := 0; i < n; i++ {
			now = now.Add(2 * time.Second)
			f.Idle += 2 * time.Second
			tr.Sample(2 * time.Second)
		}
	}
	credited := func() int {
		t.Helper()
		if err := tr.Flush(); err != nil {
			t.Fatal(err)
		}
		return s.got["2026-10-06"]["game.exe"]
	}

	// Ten minutes on the controller alone: every sample counts.
	f.SetActivity(true, false)
	step(300)
	if got := credited(); got != 600 || tr.Current() != "game.exe" {
		t.Fatalf("controller in use: %d s, current %q", got, tr.Current())
	}
	if f.FullChecks != 0 {
		t.Fatalf("full screen asked %d times while in use", f.FullChecks)
	}
	// The controller put down: idle once the idle time has passed since it
	// was last used (59 more samples), not since the keyboard was.
	f.SetActivity(false, false)
	step(90) // 3 min
	if got := credited(); got != 600+118 || tr.Current() != "" {
		t.Fatalf("controller put down: %d s, current %q", got, tr.Current())
	}
	// Full screen counts however long the input has been idle.
	f.SetActivity(false, true)
	step(30)
	if got := credited(); got != 718+60 || tr.Current() != "game.exe" {
		t.Fatalf("full screen: %d s, current %q", got, tr.Current())
	}
	// Neither: idle.
	f.SetActivity(false, false)
	step(30)
	if got := credited(); got != 778 || tr.Current() != "" {
		t.Fatalf("idle: %d s, current %q", got, tr.Current())
	}
	// The keyboard alone still works as before.
	f.Idle = 0
	step(1)
	if got := credited(); got != 780 {
		t.Fatalf("keyboard: %d s", got)
	}
}
