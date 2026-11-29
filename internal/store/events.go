package store

import (
	"database/sql"
	"time"

	"nogame/internal/model"
)

// RecordBlockEvent stores an enforcement action. A repeat of the same
// (pid, process start, action) is ignored, so a process that stays alive
// under minimize/notify is counted once, not once per poll.
// inserted reports whether this was a new event.
func (s *Store) RecordBlockEvent(e model.BlockEvent) (inserted bool, err error) {
	res, err := s.db.Exec(`INSERT OR IGNORE INTO block_events (at, exe, pid, proc_created_at, action, source, source_id, ok)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, e.At.Unix(), e.Exe, e.PID, e.ProcCreatedAt.Unix(), e.Action, e.Source, e.SourceID, b2i(e.OK))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// BlockEventsBetween returns events in [from, to).
func (s *Store) BlockEventsBetween(from, to time.Time) ([]model.BlockEvent, error) {
	rows, err := s.db.Query(`SELECT id, at, exe, pid, proc_created_at, action, source, source_id, ok FROM block_events
		WHERE at >= ? AND at < ? ORDER BY at`, from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.BlockEvent
	for rows.Next() {
		var e model.BlockEvent
		var at, pc int64
		var ok int
		if err := rows.Scan(&e.ID, &at, &e.Exe, &e.PID, &pc, &e.Action, &e.Source, &e.SourceID, &ok); err != nil {
			return nil, err
		}
		e.At, e.ProcCreatedAt, e.OK = time.Unix(at, 0), time.Unix(pc, 0), ok != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// AddAppUsage adds foreground seconds per exe for a local day (YYYY-MM-DD).
func (s *Store) AddAppUsage(day string, secs map[string]int) error {
	return s.tx(func(tx *sql.Tx) error {
		for exe, n := range secs {
			if n <= 0 {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO app_usage (day, exe, seconds) VALUES (?, ?, ?)
				ON CONFLICT (day, exe) DO UPDATE SET seconds = seconds + excluded.seconds`, day, exe, n); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO apps (exe_name, display_name) VALUES (?, ?)`, exe, exe); err != nil {
				return err
			}
		}
		return nil
	})
}

// AppUsage is one row of app_usage.
type AppUsage struct {
	Day     string
	Exe     string
	Seconds int
}

// AppUsageBetween returns usage rows for days in [fromDay, toDay] (inclusive, YYYY-MM-DD).
func (s *Store) AppUsageBetween(fromDay, toDay string) ([]AppUsage, error) {
	rows, err := s.db.Query(`SELECT day, exe, seconds FROM app_usage WHERE day >= ? AND day <= ? ORDER BY day`, fromDay, toDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AppUsage
	for rows.Next() {
		var u AppUsage
		if err := rows.Scan(&u.Day, &u.Exe, &u.Seconds); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteActivityHistory removes all foreground-app and website history.
func (s *Store) DeleteActivityHistory() error {
	return s.tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM app_usage`); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM site_usage`)
		return err
	})
}

// SiteCategories returns the category of every website that has one.
func (s *Store) SiteCategories() (map[string]model.Category, error) {
	rows, err := s.db.Query(`SELECT site, category FROM site_categories`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]model.Category{}
	for rows.Next() {
		var site string
		var c model.Category
		if err := rows.Scan(&site, &c); err != nil {
			return nil, err
		}
		out[site] = c
	}
	return out, rows.Err()
}

// SetSiteCategory classifies a website for the activity stats.
func (s *Store) SetSiteCategory(site string, c model.Category) error {
	_, err := s.db.Exec(`INSERT INTO site_categories (site, category) VALUES (?, ?)
		ON CONFLICT (site) DO UPDATE SET category = excluded.category`, site, c)
	return err
}

// DeleteAllAppUsage removes all foreground-app history.
func (s *Store) DeleteAllAppUsage() error {
	_, err := s.db.Exec(`DELETE FROM app_usage`)
	return err
}

// DeleteAllSiteUsage removes all website history.
func (s *Store) DeleteAllSiteUsage() error {
	_, err := s.db.Exec(`DELETE FROM site_usage`)
	return err
}

// DeleteAppUsage removes the recorded time of one app (exe name).
func (s *Store) DeleteAppUsage(exe string) error {
	_, err := s.db.Exec(`DELETE FROM app_usage WHERE exe = ?`, exe)
	return err
}

// AddSiteUsage adds foreground seconds per website for a local day.
func (s *Store) AddSiteUsage(day string, secs map[string]int) error {
	return s.tx(func(tx *sql.Tx) error {
		for site, n := range secs {
			if n <= 0 || site == "" {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO site_usage (day, site, seconds) VALUES (?, ?, ?)
				ON CONFLICT (day, site) DO UPDATE SET seconds = seconds + excluded.seconds`, day, site, n); err != nil {
				return err
			}
		}
		return nil
	})
}

// SiteUsage is one row of site_usage.
type SiteUsage struct {
	Day     string
	Site    string
	Seconds int
}

// SiteUsageBetween returns usage rows for days in [fromDay, toDay] (inclusive).
func (s *Store) SiteUsageBetween(fromDay, toDay string) ([]SiteUsage, error) {
	rows, err := s.db.Query(`SELECT day, site, seconds FROM site_usage WHERE day >= ? AND day <= ? ORDER BY day`, fromDay, toDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SiteUsage
	for rows.Next() {
		var u SiteUsage
		if err := rows.Scan(&u.Day, &u.Site, &u.Seconds); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteSiteUsage removes the recorded time of one website, subdomains
// included ("youtube.com" also removes "m.youtube.com").
func (s *Store) DeleteSiteUsage(site string) error {
	_, err := s.db.Exec(`DELETE FROM site_usage WHERE site = ? OR site LIKE ?`, site, "%."+site)
	return err
}

// UsageTotals is the total recorded time of every app and of every website,
// for listing what can be deleted.
func (s *Store) UsageTotals() (apps, sites map[string]int, err error) {
	apps, sites = map[string]int{}, map[string]int{}
	for _, q := range []struct {
		sql string
		m   map[string]int
	}{{`SELECT exe, SUM(seconds) FROM app_usage GROUP BY exe`, apps}, {`SELECT site, SUM(seconds) FROM site_usage GROUP BY site`, sites}} {
		rows, err := s.db.Query(q.sql)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			var k string
			var n int
			if err := rows.Scan(&k, &n); err != nil {
				rows.Close()
				return nil, nil, err
			}
			q.m[k] = n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	}
	return apps, sites, nil
}

// Apps returns known apps.
func (s *Store) Apps() ([]model.App, error) {
	rows, err := s.db.Query(`SELECT id, display_name, exe_name, category FROM apps ORDER BY exe_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.App
	for rows.Next() {
		var a model.App
		if err := rows.Scan(&a.ID, &a.DisplayName, &a.ExeName, &a.Category); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SetAppCategory sets the category of an exe, creating the app row if needed.
func (s *Store) SetAppCategory(exe string, c model.Category) error {
	_, err := s.db.Exec(`INSERT INTO apps (exe_name, display_name, category) VALUES (?, ?, ?)
		ON CONFLICT (exe_name) DO UPDATE SET category = excluded.category`, exe, exe, c)
	return err
}

// SetAppLabels saves the names to show for apps (app → label).
func (s *Store) SetAppLabels(labels map[string]string) error {
	return s.tx(func(tx *sql.Tx) error {
		for app, label := range labels {
			if _, err := tx.Exec(`INSERT INTO app_labels (app, label) VALUES (?, ?)
				ON CONFLICT (app) DO UPDATE SET label = excluded.label`, app, label); err != nil {
				return err
			}
		}
		return nil
	})
}

// AppLabels is every saved app name (app → label).
func (s *Store) AppLabels() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT app, label FROM app_labels`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var app, label string
		if err := rows.Scan(&app, &label); err != nil {
			return nil, err
		}
		out[app] = label
	}
	return out, rows.Err()
}

// RecordAppUsage adds app time read in one go (day → app → seconds), the
// apps' names, and how far the reading got (a KV entry), in one
// transaction: a reading is counted once, or not at all.
func (s *Store) RecordAppUsage(byDay map[string]map[string]int, labels map[string]string, kv map[string]string) error {
	return s.tx(func(tx *sql.Tx) error {
		for day, apps := range byDay {
			for app, n := range apps {
				if n <= 0 {
					continue
				}
				if _, err := tx.Exec(`INSERT INTO app_usage (day, exe, seconds) VALUES (?, ?, ?)
					ON CONFLICT (day, exe) DO UPDATE SET seconds = seconds + excluded.seconds`, day, app, n); err != nil {
					return err
				}
			}
		}
		for app, label := range labels {
			if _, err := tx.Exec(`INSERT INTO app_labels (app, label) VALUES (?, ?)
				ON CONFLICT (app) DO UPDATE SET label = excluded.label`, app, label); err != nil {
				return err
			}
		}
		for k, v := range kv {
			if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
				ON CONFLICT (key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeviceAppUsage is one row of another device's app use (device_app_usage).
type DeviceAppUsage struct {
	Device  string
	Day     string
	App     string
	Label   string // the name to show ("YouTube"); "" if none came
	Seconds int
}

// DeviceAppUsageBetween returns other devices' app use for days in
// [fromDay, toDay]; kind ("android", "windows"; "" for any) picks the
// devices by kind.
func (s *Store) DeviceAppUsageBetween(kind, fromDay, toDay string) ([]DeviceAppUsage, error) {
	rows, err := s.db.Query(`SELECT u.device_id, u.day, u.app, u.label, u.seconds FROM device_app_usage u
		JOIN devices d ON d.id = u.device_id
		WHERE u.day >= ? AND u.day <= ? AND (? = '' OR d.kind = ?) ORDER BY u.day`, fromDay, toDay, kind, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DeviceAppUsage
	for rows.Next() {
		var u DeviceAppUsage
		if err := rows.Scan(&u.Device, &u.Day, &u.App, &u.Label, &u.Seconds); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// PickupsBetween counts the phones' pickups (unlocks during focus) from
// one moment to another, by day ("2006-01-02", local time).
func (s *Store) PickupsBetween(from, to time.Time) (map[string]int, error) {
	rows, err := s.db.Query(`SELECT date(at, 'unixepoch', 'localtime'), count(*) FROM pickups
		WHERE at >= ? AND at < ? GROUP BY 1`, from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var day string
		var n int
		if err := rows.Scan(&day, &n); err != nil {
			return nil, err
		}
		out[day] = n
	}
	return out, rows.Err()
}

// DeleteDeviceAppUsage deletes the app use other devices of kind sent
// ("android": the phones'). What they send next is kept again.
func (s *Store) DeleteDeviceAppUsage(kind string) error {
	_, err := s.db.Exec(`DELETE FROM device_app_usage WHERE device_id IN (SELECT id FROM devices WHERE kind = ?)`, kind)
	return err
}
