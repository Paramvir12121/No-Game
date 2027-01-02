package mobile

import (
	"time"
	_ "time/tzdata" // the zones, where the phone's own file isn't where Go looks
)

// SetTimeZone tells the core the phone's time zone: its name
// ("America/Toronto") and how far ahead of UTC it is now, in seconds, for a
// zone Go has no rules for ("GMT+05:30"). Go doesn't ask Android for it:
// left alone, every day in here would begin at midnight UTC. Called before
// Open, and again when the phone's zone changes; what is shown is then read
// again. (time.Local is one pointer, swapped whole: a reading going on
// meanwhile takes the old zone or the new one.)
func SetTimeZone(name string, offsetSec int64) {
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" || name == "Local" {
		loc = time.FixedZone(name, int(offsetSec))
	}
	time.Local = loc
}
