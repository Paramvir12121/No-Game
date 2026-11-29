package syncer

import (
	"context"
	"database/sql"
	"net/http"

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

// KV keys: the first day sent (pushed) and fetched (pulled) next time.
const (
	kvUsagePushed = "sync.usage.pushed"
	kvUsagePulled = "sync.usage.pulled"
)

// ownUsage is this device's app time from day since on.
func ownUsage(db *sql.DB, since string) ([]UsageRow, error) {
	rows, err := db.Query(`SELECT u.day, u.exe, coalesce(l.label, ''), u.seconds FROM app_usage u
		LEFT JOIN app_labels l ON l.app = u.exe WHERE u.day >= ? ORDER BY u.day`, since)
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

// keepUsage stores another device's days, each replacing what it had.
func keepUsage(db *sql.DB, device string, rows []UsageRow) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cleared := map[string]bool{}
	for _, r := range rows {
		if !cleared[r.Day] {
			if _, err := tx.Exec(`DELETE FROM device_app_usage WHERE device_id = ? AND day = ?`, device, r.Day); err != nil {
				return err
			}
			cleared[r.Day] = true
		}
		if _, err := tx.Exec(`INSERT INTO device_app_usage (device_id, day, app, label, seconds) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (device_id, day, app) DO UPDATE SET label = excluded.label, seconds = excluded.seconds`,
			device, r.Day, r.App, r.Label, r.Sec); err != nil {
			return err
		}
	}
	return tx.Commit()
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
		http.Error(w, "server error", http.StatusInternalServerError)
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
	if err := keepUsage(s.st.DB(), peer.ID, page.Rows); err != nil {
		s.log.Error("sync: keeping the phone's app use", "err", err)
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	if s.OnApplied != nil && len(page.Rows) > 0 {
		s.OnApplied([]string{"device_app_usage"})
	}
	writeJSON(w, pushReply{Applied: len(page.Rows)})
}

// syncUsage sends this device's app time and fetches the desktop's.
func (c *Client) syncUsage(ctx context.Context, hc *http.Client, base string, p peer) (pushed, pulled int, err error) {
	since, _, _ := c.st.GetKV(kvUsagePushed)
	rows, err := ownUsage(c.st.DB(), since)
	if err != nil {
		return 0, 0, err
	}
	if len(rows) > 0 {
		if err := c.post(ctx, hc, base+"/v1/usage", usagePage{Rows: rows}, &pushReply{}); err != nil {
			return 0, 0, err
		}
		if err := c.st.SetKV(kvUsagePushed, lastDay(rows, since)); err != nil {
			return len(rows), 0, err
		}
	}
	from, _, _ := c.st.GetKV(kvUsagePulled)
	var page usagePage
	if err := c.get(ctx, hc, base+"/v1/usage?since="+from, &page); err != nil {
		return len(rows), 0, err
	}
	if len(page.Rows) > 0 {
		if err := keepUsage(c.st.DB(), p.ID, page.Rows); err != nil {
			return len(rows), 0, err
		}
		if err := c.st.SetKV(kvUsagePulled, lastDay(page.Rows, from)); err != nil {
			return len(rows), len(page.Rows), err
		}
	}
	return len(rows), len(page.Rows), nil
}
