package mobile

import (
	"testing"
	"time"
)

// inZone sets the phone's zone for one test.
func inZone(t *testing.T, name string, offsetSec int64) {
	t.Helper()
	was := time.Local
	t.Cleanup(func() { time.Local = was })
	SetTimeZone(name, offsetSec)
}

func TestTimeZoneKeepsItsRules(t *testing.T) {
	inZone(t, "America/Toronto", 0)
	for _, c := range []struct {
		at   time.Time
		want string
	}{
		{time.Date(2026, 1, 15, 3, 0, 0, 0, time.UTC), "2026-01-14 22:00"}, // winter: five hours behind
		{time.Date(2026, 7, 15, 3, 0, 0, 0, time.UTC), "2026-07-14 23:00"}, // summer: four
	} {
		if got := time.Unix(c.at.Unix(), 0).Format("2006-01-02 15:04"); got != c.want {
			t.Errorf("%v is %s here, want %s", c.at, got, c.want)
		}
	}
}

func TestTimeZoneGoHasNoRulesFor(t *testing.T) {
	at := time.Date(2026, 12, 23, 20, 0, 0, 0, time.UTC)
	for _, name := range []string{"GMT+05:30", "", "Local"} {
		inZone(t, name, 5*3600+1800)
		if got := time.Unix(at.Unix(), 0).Format("2006-01-02 15:04"); got != "2026-12-24 01:30" {
			t.Errorf("zone %q: %s, want 2026-12-24 01:30", name, got)
		}
	}
}
