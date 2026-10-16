package ui

import (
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
