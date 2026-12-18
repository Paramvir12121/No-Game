package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// The shared timer, its settings, requests to it, and which app is open
// (docs/shared-database.md in Voxel Study). These tables come from the
// shared migrations.

// App names, in updated_by, sent_by and apps_open.
const (
	AppNoGame = "nogame"
	AppVoxel  = "voxel"
)

// SharedTimerRev returns the shared timer's revision and which app made it.
func (s *Store) SharedTimerRev() (rev int64, by string, err error) {
	err = s.db.QueryRow(`SELECT rev, updated_by FROM timer WHERE id = 1`).Scan(&rev, &by)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	return rev, by, err
}

// SharedTimer decodes the shared timer's state into v. ok is false when
// none has been saved yet.
func (s *Store) SharedTimer(v any) (rev int64, by string, ok bool, err error) {
	var raw string
	err = s.db.QueryRow(`SELECT state, rev, updated_by FROM timer WHERE id = 1`).Scan(&raw, &rev, &by)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && raw == "") {
		return rev, by, false, nil
	}
	if err != nil {
		return 0, "", false, err
	}
	return rev, by, true, json.Unmarshal([]byte(raw), v)
}

// SaveSharedTimer saves the shared timer's state as app by, and returns
// the new revision.
func (s *Store) SaveSharedTimer(v any, by string, now time.Time) (int64, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO timer (id, state, rev, updated_by, updated_at) VALUES (1, ?, 1, ?, ?)
		ON CONFLICT (id) DO UPDATE SET state = excluded.state, rev = timer.rev + 1,
		updated_by = excluded.updated_by, updated_at = excluded.updated_at`, string(b), by, now.Unix()); err != nil {
		return 0, err
	}
	if err := bump(tx, "timer"); err != nil {
		return 0, err
	}
	var rev int64
	if err := tx.QueryRow(`SELECT rev FROM timer WHERE id = 1`).Scan(&rev); err != nil {
		return 0, err
	}
	return rev, tx.Commit()
}

// bump moves a shared table's change counter on.
func bump(tx *sql.Tx, name string) error {
	_, err := tx.Exec(`INSERT INTO revs (name, rev) VALUES (?, 1) ON CONFLICT (name) DO UPDATE SET rev = revs.rev + 1`, name)
	return err
}

// SetSharedSetting saves a shared setting as JSON.
func (s *Store) SetSharedSetting(key string, v any, by string, now time.Time) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO shared_settings (key, value, updated_by, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		key, string(b), by, now.Unix()); err != nil {
		return err
	}
	if err := bump(tx, "shared_settings"); err != nil {
		return err
	}
	return tx.Commit()
}

// SharedSetting decodes a shared setting into v; ok is false when it is missing.
func (s *Store) SharedSetting(key string, v any) (bool, error) {
	var raw string
	err := s.db.QueryRow(`SELECT value FROM shared_settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(raw), v)
}

// TimerRequest is a request to the timer from the other app.
type TimerRequest struct {
	ID     int64
	Kind   string
	Arg    int64
	SentBy string
	SentAt time.Time
	DoneAt time.Time
	Result string
}

// SendTimerRequest records a request to the timer (what the other app does).
func (s *Store) SendTimerRequest(kind string, arg int64, by string, now time.Time) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO timer_requests (kind, arg, sent_by, sent_at) VALUES (?, ?, ?, ?)`, kind, arg, by, now.Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// OpenTimerRequests returns the requests not yet carried out, oldest first.
func (s *Store) OpenTimerRequests() ([]TimerRequest, error) {
	rows, err := s.db.Query(`SELECT id, kind, arg, sent_by, sent_at FROM timer_requests WHERE done_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TimerRequest
	for rows.Next() {
		var r TimerRequest
		var at int64
		if err := rows.Scan(&r.ID, &r.Kind, &r.Arg, &r.SentBy, &at); err != nil {
			return nil, err
		}
		r.SentAt = time.Unix(at, 0)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ClaimTimerRequest marks a timer request as being carried out now, unless the sender took it
// back first (see ClaimTaskRequest): only one of the two ever has it.
func (s *Store) ClaimTimerRequest(id int64, now time.Time) (bool, error) {
	res, err := s.db.Exec(`UPDATE timer_requests SET done_at = ?, result = 'working' WHERE id = ? AND done_at IS NULL`, now.Unix(), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// FinishTimerRequest records how a claimed request went ("ok", or why not).
func (s *Store) FinishTimerRequest(id int64, result string, now time.Time) error {
	_, err := s.db.Exec(`UPDATE timer_requests SET done_at = ?, result = ? WHERE id = ?`, now.Unix(), result, id)
	return err
}

// TimerRequest reads one request (for the app that sent it, to see how it went).
func (s *Store) TimerRequest(id int64) (TimerRequest, error) {
	var r TimerRequest
	var at int64
	var done sql.NullInt64
	err := s.db.QueryRow(`SELECT id, kind, arg, sent_by, sent_at, done_at, result FROM timer_requests WHERE id = ?`, id).
		Scan(&r.ID, &r.Kind, &r.Arg, &r.SentBy, &at, &done, &r.Result)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	r.SentAt = time.Unix(at, 0)
	if done.Valid {
		r.DoneAt = time.Unix(done.Int64, 0)
	}
	return r, err
}

// AppBeat records that app is open (pid, since started), as of now.
func (s *Store) AppBeat(app string, pid int, started, now time.Time) error {
	_, err := s.db.Exec(`INSERT INTO apps_open (app, pid, started_at, beat_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (app) DO UPDATE SET pid = excluded.pid, started_at = excluded.started_at, beat_at = excluded.beat_at`,
		app, pid, started.Unix(), now.Unix())
	return err
}

// AppOpen reports whether app has beaten within the last `within` of now.
func (s *Store) AppOpen(app string, within time.Duration, now time.Time) (bool, error) {
	var beat int64
	err := s.db.QueryRow(`SELECT beat_at FROM apps_open WHERE app = ?`, app).Scan(&beat)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return now.Sub(time.Unix(beat, 0)) <= within, nil
}

// TaskRequest is a request to change the task list, from the other app.
type TaskRequest struct {
	ID      int64
	Kind    string
	Payload string
	SentBy  string
	SentAt  time.Time
	DoneAt  time.Time
	Result  string
	TaskID  int64
}

// SendTaskRequest records a request to change the task list (what the other app does).
func (s *Store) SendTaskRequest(kind, payload, by string, now time.Time) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO task_requests (kind, payload, sent_by, sent_at) VALUES (?, ?, ?, ?)`, kind, payload, by, now.Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// OpenTaskRequests returns the task requests not yet carried out, oldest first.
func (s *Store) OpenTaskRequests() ([]TaskRequest, error) {
	rows, err := s.db.Query(`SELECT id, kind, payload, sent_by, sent_at FROM task_requests WHERE done_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaskRequest
	for rows.Next() {
		var r TaskRequest
		var at int64
		if err := rows.Scan(&r.ID, &r.Kind, &r.Payload, &r.SentBy, &at); err != nil {
			return nil, err
		}
		r.SentAt = time.Unix(at, 0)
		out = append(out, r)
	}
	return out, rows.Err()
}

// ClaimTaskRequest marks a request as being carried out now, unless the
// sender took it back first (it does, when No-Game is slow to answer, to
// make the change itself): only one of the two ever makes it. It reports
// whether No-Game has it.
func (s *Store) ClaimTaskRequest(id int64, now time.Time) (bool, error) {
	res, err := s.db.Exec(`UPDATE task_requests SET done_at = ?, result = 'working' WHERE id = ? AND done_at IS NULL`, now.Unix(), id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// FinishTaskRequest records how a claimed request went ("ok", or why not)
// and, for one that added a task, the task's id.
func (s *Store) FinishTaskRequest(id int64, result string, taskID int64, now time.Time) error {
	_, err := s.db.Exec(`UPDATE task_requests SET done_at = ?, result = ?, task_id = ? WHERE id = ?`, now.Unix(), result, nullID(taskID), id)
	return err
}

// TaskRequest reads one task request.
func (s *Store) TaskRequest(id int64) (TaskRequest, error) {
	var r TaskRequest
	var at int64
	var done, task sql.NullInt64
	err := s.db.QueryRow(`SELECT id, kind, payload, sent_by, sent_at, done_at, result, task_id FROM task_requests WHERE id = ?`, id).
		Scan(&r.ID, &r.Kind, &r.Payload, &r.SentBy, &at, &done, &r.Result, &task)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	r.SentAt = time.Unix(at, 0)
	if done.Valid {
		r.DoneAt = time.Unix(done.Int64, 0)
	}
	r.TaskID = task.Int64
	return r, err
}

// SetTaskActivity sets the villager's activity for a task (Voxel Study's; No-Game keeps it as it is).
func (s *Store) SetTaskActivity(id int64, activity string) error {
	_, err := s.db.Exec(`UPDATE tasks SET activity = ? WHERE id = ?`, activity, id)
	return err
}

// AppSeen returns when app said it started and last beat (unix seconds);
// ok is false when it never said it was open, or said it closed.
func (s *Store) AppSeen(app string) (started, beat int64, ok bool, err error) {
	err = s.db.QueryRow(`SELECT started_at, beat_at FROM apps_open WHERE app = ?`, app).Scan(&started, &beat)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, false, nil
	}
	return started, beat, err == nil, err
}

// Revs returns the shared change counters by name (revs): Voxel Study moves
// them on with each change it makes to a shared table, No-Game's own writes
// don't, so a counter that moved is the other app's change.
func (s *Store) Revs() (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT name, rev FROM revs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var n string
		var r int64
		if err := rows.Scan(&n, &r); err != nil {
			return nil, err
		}
		out[n] = r
	}
	return out, rows.Err()
}

// SharedSettingBy decodes a shared setting into v, and says which app wrote
// it last; ok is false when it is missing.
func (s *Store) SharedSettingBy(key string, v any) (by string, ok bool, err error) {
	var raw string
	err = s.db.QueryRow(`SELECT value, updated_by FROM shared_settings WHERE key = ?`, key).Scan(&raw, &by)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return by, true, json.Unmarshal([]byte(raw), v)
}
