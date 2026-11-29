package mobile

import (
	"time"

	"nogame/internal/stats"
)

// Pickups (docs/android/DESIGN.md, section 4): each time the phone is
// unlocked during focus, Kotlin records one (and buzzes). Which unlocks
// count (not right after a step ends, not into No-Game) is decided
// there, where the unlock is seen.

// AddPickup records a pickup at at (unix ms).
func (c *Core) AddPickup(at int64) error {
	_, err := c.st.DB().Exec(`INSERT INTO pickups (at) VALUES (?)`, at/1000)
	if err == nil {
		c.syncSoon(afterChange)
	}
	return err
}

// PickupsSince counts this phone's pickups from since (unix ms) on: the
// focus screen's "picked up twice this session".
func (c *Core) PickupsSince(since int64) (int64, error) {
	var n int64
	err := c.st.DB().QueryRow(`SELECT COUNT(*) FROM pickups WHERE at >= ? AND device_id = (SELECT id FROM devices WHERE self = 1)`,
		since/1000).Scan(&n)
	return n, err
}

// pickupsToday counts this phone's pickups today.
func (c *Core) pickupsToday(now time.Time) int {
	n, err := c.PickupsSince(stats.StartOfDay(now).UnixMilli())
	if err != nil {
		c.log("counting today's pickups", err)
	}
	return int(n)
}
