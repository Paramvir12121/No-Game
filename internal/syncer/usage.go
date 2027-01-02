package syncer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"slices"

	"nogame/internal/store"
)

// App use isn't a table of rows with uids but each device's own totals,
// by day and app (app_usage). Each device sends its own days, whole: the
// days since it last sent, the last of them again (today goes on
// growing). The other keeps them, per device, in device_app_usage.

// UsageRow is one app's time on one day.
type UsageRow struct {
	Day   string `json:"day"` // YYYY-MM-DD
	App   string `json:"app"`
	Label string `json:"label,omitempty"`
	Sec   int    `json:"sec"`
}

type usagePage struct {
	Rows []UsageRow `json:"rows"`
}

// KV keys, each with the desktop's id after it (usageKey): the first day
// sent (pushed) and fetched (pulled) next time, and what was sent last
// (sent), which needn't be again while it is the same. Another desktop has
// none of it yet, and is sent, and asked for, all there is.
const (
	kvUsagePushed = "sync.usage.pushed"
	kvUsagePulled = "sync.usage.pulled"
	kvUsageSent   = "sync.usage.sent"
)

func usageKey(key, peer string) string { return key + "." + peer }

// forgetUsage has the next sync with a desktop begin from the first day
// again: paired anew, it may have lost what it had.
func forgetUsage(st *store.Store, peer string) error {
	for _, k := range []string{kvUsagePushed, kvUsagePulled, kvUsageSent} {
		if err := st.DeleteKV(usageKey(k, peer)); err != nil {
			return err
		}
	}
	return nil
}

// usageMark tells what was sent from another sending.
func usageMark(rows []UsageRow) string {
	js, _ := json.Marshal(rows)
	sum := sha256.Sum256(js)
	return hex.EncodeToString(sum[:])
}

// ownUsage is this device's app time from day since on.
func ownUsage(db *sql.DB, since string) ([]UsageRow, error) {
	rows, err := db.Query(`SELECT u.day, u.exe, coalesce(l.label, ''), u.seconds FROM app_usage u
		LEFT JOIN app_labels l ON l.app = u.exe WHERE u.day >= ? ORDER BY u.day, u.exe`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UsageRow{}
	for rows.Next() {
		var r UsageRow
		if err := rows.Scan(&r.Day, &r.App, &r.Label, &r.Sec); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// keepUsage stores another device's days, each replacing what it had, and
// reports how many of rows are of days that weren't so here already. The
// last day comes again with each sync: taken for news, each sync would
// call for the next.
func keepUsage(db *sql.DB, device string, rows []UsageRow) (int, error) {
	days := map[string]map[string]UsageRow{} // by day and app
	for _, r := range rows {
		if days[r.Day] == nil {
			days[r.Day] = map[string]UsageRow{}
		}
		days[r.Day][r.App] = r
	}
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	news := 0
	for day, apps := range days {
		had, err := usageOn(tx, device, day)
		if err != nil {
			return 0, err
		}
		if maps.Equal(had, apps) {
			continue
		}
		news += len(apps)
		if _, err := tx.Exec(`DELETE FROM device_app_usage WHERE device_id = ? AND day = ?`, device, day); err != nil {
			return 0, err
		}
		for _, r := range apps {
			if _, err := tx.Exec(`INSERT INTO device_app_usage (device_id, day, app, label, seconds) VALUES (?, ?, ?, ?, ?)`,
				device, r.Day, r.App, r.Label, r.Sec); err != nil {
				return 0, err
			}
		}
	}
	if news == 0 {
		return 0, nil
	}
	return news, tx.Commit()
}

// usageOn is what is kept of a device's day, by app.
func usageOn(tx *sql.Tx, device, day string) (map[string]UsageRow, error) {
	rows, err := tx.Query(`SELECT app, label, seconds FROM device_app_usage WHERE device_id = ? AND day = ?`, device, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]UsageRow{}
	for rows.Next() {
		r := UsageRow{Day: day}
		if err := rows.Scan(&r.App, &r.Label, &r.Sec); err != nil {
			return nil, err
		}
		out[r.App] = r
	}
	return out, rows.Err()
}

// lastDay is the latest day in rows, or since if none.
func lastDay(rows []UsageRow, since string) string {
	last := since
	for _, r := range rows {
		if r.Day > last {
			last = r.Day
		}
	}
	return last
}

func (s *Server) usageOut(w http.ResponseWriter, r *http.Request, _ store.Device) {
	rows, err := ownUsage(s.st.DB(), r.URL.Query().Get("since"))
	if err != nil {
		s.fail(w, "reading its app use", err)
		return
	}
	writeJSON(w, usagePage{Rows: rows})
}

func (s *Server) usageIn(w http.ResponseWriter, r *http.Request, peer store.Device) {
	var page usagePage
	if err := decode(w, r, &page); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	news, err := keepUsage(s.st.DB(), peer.ID, page.Rows)
	if err != nil {
		s.fail(w, "saving the phone's app use", err)
		return
	}
	if s.OnApplied != nil && news > 0 {
		s.OnApplied([]string{"device_app_usage"})
	}
	writeJSON(w, pushReply{Applied: len(page.Rows)})
}

// syncUsage sends this device's app time and fetches the desktop's; what
// it counts is what was new.
func (c *Client) syncUsage(ctx context.Context, hc *http.Client, base string, p peer) (pushed, pulled int, err error) {
	since, _, _ := c.st.GetKV(usageKey(kvUsagePushed, p.ID))
	rows, err := ownUsage(c.st.DB(), since)
	if err != nil {
		return 0, 0, err
	}
	sent, _, _ := c.st.GetKV(usageKey(kvUsageSent, p.ID))
	if mark := usageMark(rows); len(rows) > 0 && mark != sent {
		if err := c.post(ctx, hc, base+"/v1/usage", usagePage{Rows: rows}, &pushReply{}); err != nil {
			return 0, 0, err
		}
		pushed = len(rows)
		// The next starts at the last day: it alone is what was sent, then.
		last := lastDay(rows, since)
		rows = slices.DeleteFunc(rows, func(r UsageRow) bool { return r.Day < last })
		if err := c.st.SetKV(usageKey(kvUsagePushed, p.ID), last); err != nil {
			return pushed, 0, err
		}
		if err := c.st.SetKV(usageKey(kvUsageSent, p.ID), usageMark(rows)); err != nil {
			return pushed, 0, err
		}
	}
	from, _, _ := c.st.GetKV(usageKey(kvUsagePulled, p.ID))
	var page usagePage
	if err := c.get(ctx, hc, base+"/v1/usage?since="+from, &page); err != nil {
		return pushed, 0, err
	}
	if len(page.Rows) > 0 {
		if pulled, err = keepUsage(c.st.DB(), p.ID, page.Rows); err != nil {
			return pushed, 0, err
		}
		if err := c.st.SetKV(usageKey(kvUsagePulled, p.ID), lastDay(page.Rows, from)); err != nil {
			return pushed, pulled, err
		}
	}
	return pushed, pulled, nil
}
