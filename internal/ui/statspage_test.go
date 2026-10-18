package ui

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"nogame/internal/stats"
)

// While Stats is open, new time redraws the tiles and charts too, once
// for a burst of events.
func TestStatsRefreshWhileOpen(t *testing.T) {
	u := newTestUI(t)
	var waiting []func()
	u.stats.after = func(d time.Duration, f func()) {
		if d < 500*time.Millisecond {
			t.Errorf("waits only %v", d)
		}
		waiting = append(waiting, f)
	}
	u.Show()
	u.showPage(pageStats)
	start := time.Now().Add(-2 * time.Hour)
	if stats.StartOfDay(start) != stats.StartOfDay(time.Now()) {
		t.Skip("near midnight")
	}
	before := u.stats.focusT.value.Text
	for i := 0; i < 2; i++ {
		if err := u.svc.AddManualEntry(0, start.Add(time.Duration(i)*30*time.Minute), 20*time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	if len(waiting) != 1 {
		t.Fatalf("%d redraws planned for two changes, want one", len(waiting))
	}
	waiting[0]()
	if after := u.stats.focusT.value.Text; after == before {
		t.Errorf("Focus time still %q after adding 40 min", after)
	}
	// Elsewhere, Stats waits until it is opened.
	u.showPage(pageDash)
	if err := u.svc.AddManualEntry(0, start.Add(time.Hour), 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if len(waiting) != 1 {
		t.Fatal("no redraw while another page shows")
	}
}

// The daily averages say when they count only the days since the user
// started.
func TestStatsAverageSinceStart(t *testing.T) {
	u, st := newTestUIStore(t)
	started := stats.AddDays(time.Now(), -11)
	st.SetKV("first.use", strconv.FormatInt(started.Unix(), 10))
	u.Show()
	u.showPage(pageStats)
	p := u.stats
	p.rng.SetSelected("Year")
	for _, tile := range []*statTile{p.avgT, p.prodAvgT} {
		if got := tile.sub.full; !strings.HasPrefix(got, "over the 12 days since you started") {
			t.Errorf("year: average says %q", got)
		}
	}
	if p.report.AvgDays != 12 {
		t.Errorf("year averages over %d days", p.report.AvgDays)
	}
	p.rng.SetSelected("7 days")
	if got := p.avgT.sub.full; strings.Contains(got, "since you started") {
		t.Errorf("7 days: average says %q", got)
	}
}
