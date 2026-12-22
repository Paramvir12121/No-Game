// Package syncer syncs No-Game's data between the desktop and the phone
// over the local network (docs/android/DESIGN.md, section 6): pairing
// with a QR code, mutual TLS with pinned certificates, and the change log
// read and applied in both directions.
//
// The store keeps what sync needs (migration 0016): each synced row's
// uid, its change stamps, and one change log in a rising sequence. This
// package turns a logged change into a Record (the row's synced columns,
// its references as uids) and applies a Record received from the other
// device, keeping whichever change is later.
package syncer

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// table is one synced table: its columns as sync sends them.
type table struct {
	name string
	cols []string       // the synced columns (the store's triggers log changes to these)
	refs map[string]ref // columns holding another synced row's local id
	// origin: the table keeps device_id, the device a row was made on.
	origin bool
	// desktopOnly: changed only on the desktop; the phone takes the
	// desktop's version whatever its own stamps, and the desktop ignores
	// the phone's.
	desktopOnly bool
	// where limits the rows synced (the settings table: the settings).
	where string
	// key is a natural key matched when a row's uid is unknown here (the
	// settings row, made on each device with its own uid).
	key string
}

// ref is a reference column: the table it points into, and whether a row
// can't be kept without it (a subtask without its task).
type ref struct {
	to       string
	required bool
	// when, if set, the reference holds only for rows whose column (the
	// first) has the value (the second): a time entry's source_id is a
	// focus session's id for Pomodoro entries, a schedule's for blocks.
	when [2]string
}

// tables, in the order changes are applied: rows referred to before the
// rows referring to them.
var tables = []table{
	{name: "projects", cols: cols("name color archived")},
	{name: "tasks", cols: cols("project_id title notes priority estimate_pomos due_at status sort_order recurrence created_at completed_at"),
		refs: map[string]ref{"project_id": {to: "projects"}}},
	{name: "subtasks", cols: cols("task_id title done sort_order"), refs: map[string]ref{"task_id": {to: "tasks", required: true}}},
	{name: "task_log", cols: cols("task_id subtask_id title daily day status at"),
		refs: map[string]ref{"task_id": {to: "tasks"}, "subtask_id": {to: "subtasks"}}},
	{name: "notes", cols: cols("title body pinned created_at updated_at deleted_at"), desktopOnly: true},
	{name: "schedules", cols: cols("title color days_mask start_min end_min valid_from valid_until block_list_id action task_id auto_start_focus strict enabled priority shown_from ended_at"),
		// Block lists don't sync: the phone shows schedules, it doesn't run them.
		refs: map[string]ref{"task_id": {to: "tasks"}, "block_list_id": {to: ""}}, desktopOnly: true},
	{name: "schedule_exceptions", cols: cols("schedule_id date skipped_at"), refs: map[string]ref{"schedule_id": {to: "schedules", required: true}}, desktopOnly: true},
	{name: "focus_sessions", cols: cols("task_id kind planned_sec started_at ended_at actual_sec paused_sec completed interrupt_reason mode activity"),
		refs: map[string]ref{"task_id": {to: "tasks"}}, origin: true},
	{name: "time_entries", cols: cols("task_id source source_id start_at end_at seconds"),
		refs: map[string]ref{"task_id": {to: "tasks"},
			"source_id": {to: "focus_sessions", when: [2]string{"source", "pomodoro"}}}, origin: true},
	{name: "break_returns", cols: cols("break_kind mode ended_at closed_at outcome"), origin: true},
	{name: "pickups", cols: cols("at"), origin: true},
	{name: "settings", cols: cols("key value"), where: "key = 'settings'", key: "key", desktopOnly: true},
}

func cols(s string) []string { return strings.Fields(s) }

func tableNamed(name string) (table, bool) {
	for _, t := range tables {
		if t.name == name {
			return t, true
		}
	}
	return table{}, false
}

func rank(name string) int {
	for i, t := range tables {
		if t.name == name {
			return i
		}
	}
	return len(tables)
}

// Record is one change as sync sends it.
type Record struct {
	Seq int64  `json:"seq"`           // its place in the sender's change log
	Tbl string `json:"tbl"`           // the table
	UID string `json:"uid"`           // the row
	Op  string `json:"op"`            // "upsert" or "delete"
	At  int64  `json:"at"`            // when it changed (the hybrid clock, unix ms)
	By  string `json:"by,omitempty"`  // the device that changed it
	Dev string `json:"dev,omitempty"` // the device the row was made on (tables with an origin)
	// Row is the synced columns; a reference column holds the uid of
	// the row it refers to (or null).
	Row map[string]any `json:"row,omitempty"`
}

// queryer is what reading needs: a *sql.DB or a *sql.Tx.
type queryer interface {
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

// errGone: the row a logged change was for no longer exists (deleted
// since, and its delete logged later).
var errGone = errors.New("row gone")

// export reads a logged upsert's row as a Record.
func export(q queryer, t table, uid string) (Record, error) {
	sel := "changed_at, changed_by"
	if t.origin {
		sel += ", device_id"
	}
	for _, c := range t.cols {
		sel += ", " + c
	}
	n := 2 + len(t.cols)
	if t.origin {
		n++
	}
	vals := make([]any, n)
	ptrs := make([]any, n)
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	err := q.QueryRow("SELECT "+sel+" FROM "+t.name+" WHERE uid = ?", uid).Scan(ptrs...)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, errGone
	}
	if err != nil {
		return Record{}, err
	}
	r := Record{Tbl: t.name, UID: uid, Op: "upsert", Row: map[string]any{}}
	r.At, _ = vals[0].(int64)
	r.By = str(vals[1])
	i := 2
	if t.origin {
		r.Dev = str(vals[2])
		i = 3
	}
	for j, c := range t.cols {
		v := vals[i+j]
		if b, ok := v.([]byte); ok {
			v = string(b)
		}
		if rf, ok := t.refs[c]; ok {
			v, err = refOut(q, t, rf, r.Row, v)
			if err != nil {
				return Record{}, err
			}
		}
		r.Row[c] = v
	}
	// A reference whose meaning depends on another column (when) is
	// resolved after that column is read.
	for c, rf := range t.refs {
		if rf.when[0] != "" && fmt.Sprint(r.Row[rf.when[0]]) != rf.when[1] {
			r.Row[c] = nil
		}
	}
	return r, nil
}

// refOut turns a local id into the uid of the row it refers to.
func refOut(q queryer, t table, rf ref, row map[string]any, v any) (any, error) {
	id, ok := v.(int64)
	if !ok || id == 0 || rf.to == "" {
		return nil, nil
	}
	var uid sql.NullString
	err := q.QueryRow("SELECT uid FROM "+rf.to+" WHERE id = ?", id).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !uid.Valid {
		return nil, nil
	}
	return uid.String, nil
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}

// Outcomes of applying a record.
const (
	applied = iota // written
	older          // this device's own change is later: kept
	skipped        // not taken (deleted here, its parent missing, not the sender's to change)
)

// apply writes a record received from the other device, unless this
// device's change to the row is later. fromDesktop: the sender is the
// desktop (whose desktopOnly tables the phone takes as they are).
func apply(tx *sql.Tx, r Record, fromDesktop bool) (int, error) {
	t, ok := tableNamed(r.Tbl)
	if !ok {
		return skipped, nil // a table this version doesn't know
	}
	if t.desktopOnly && !fromDesktop {
		return skipped, nil
	}
	if r.Op == "delete" {
		if _, err := tx.Exec("DELETE FROM "+t.name+" WHERE uid = ?", r.UID); err != nil {
			return 0, err
		}
		return applied, bump(tx, r.At)
	}
	// Deleted here: a delete beats an edit.
	var op string
	err := tx.QueryRow(`SELECT op FROM sync_changes WHERE tbl = ? AND uid = ?`, t.name, r.UID).Scan(&op)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	if op == "delete" {
		return skipped, nil
	}

	var names []string // the columns sent: one the sender doesn't know yet stays as it is here
	var vals []any
	for _, c := range t.cols {
		if _, sent := r.Row[c]; !sent && !t.refs[c].required {
			continue
		}
		v, err := valueIn(tx, t, c, r.Row)
		if errors.Is(err, errMissingParent) {
			return skipped, nil
		}
		if err != nil {
			return 0, err
		}
		names, vals = append(names, c), append(vals, v)
	}

	// The row here, by uid (or by its natural key).
	var id int64
	var at int64
	var by string
	err = tx.QueryRow("SELECT rowid, changed_at, changed_by FROM "+t.name+" WHERE uid = ?", r.UID).Scan(&id, &at, &by)
	if errors.Is(err, sql.ErrNoRows) && t.key != "" {
		err = tx.QueryRow("SELECT rowid, coalesce(changed_at, 0), coalesce(changed_by, '') FROM "+t.name+" WHERE "+t.key+" = ?",
			r.Row[t.key]).Scan(&id, &at, &by)
	}
	twin := false
	if errors.Is(err, sql.ErrNoRows) && t.name == "task_log" {
		// The same task ticked off for the same day on both devices before
		// they synced: one tick, under the lower of the two ids, the same
		// one on both, so that taking it back on either takes back both.
		var uid string
		id, uid, err = twinTick(tx, r)
		if err == nil && uid < r.UID {
			return older, bump(tx, r.At)
		}
		if err == nil {
			twin = true
			if _, err := tx.Exec(`UPDATE sync_changes SET uid = ? WHERE tbl = ? AND uid = ?`, r.UID, t.name, uid); err != nil {
				return 0, err
			}
		}
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		q := "INSERT INTO " + t.name + " (uid, changed_at, changed_by"
		args := []any{r.UID, r.At, r.By}
		if t.origin {
			q += ", device_id"
			args = append(args, r.Dev)
		}
		for _, c := range names {
			q += ", " + c
		}
		q += ") VALUES (?" + repeat(", ?", len(args)-1+len(names)) + ")"
		if _, err := tx.Exec(q, append(args, vals...)...); err != nil {
			return 0, fmt.Errorf("%s: %w", t.name, err)
		}
	case err != nil:
		return 0, err
	default:
		if !twin && !(t.desktopOnly && fromDesktop) && !later(r.At, r.By, at, by) {
			return older, bump(tx, r.At)
		}
		q := "UPDATE " + t.name + " SET uid = ?, changed_at = ?, changed_by = ?"
		args := []any{r.UID, r.At, r.By}
		for _, c := range names {
			q += ", " + c + " = ?"
		}
		if _, err := tx.Exec(q+" WHERE rowid = ?", append(append(args, vals...), id)...); err != nil {
			return 0, fmt.Errorf("%s: %w", t.name, err)
		}
		// The trigger takes a second change from the same device for this
		// one's own: put right, or the sender would be sent it back.
		if _, err := tx.Exec("UPDATE "+t.name+" SET changed_by = ? WHERE rowid = ? AND changed_by IS NOT ?", r.By, id, r.By); err != nil {
			return 0, err
		}
	}
	return applied, bump(tx, r.At)
}

// twinTick is the entry here for the same task (or sub-task), day and
// status as r, a task_log record whose uid isn't here.
func twinTick(tx *sql.Tx, r Record) (id int64, uid string, err error) {
	task, _ := r.Row["task_id"].(string)
	sub, _ := r.Row["subtask_id"].(string)
	err = tx.QueryRow(`SELECT l.id, l.uid FROM task_log l JOIN tasks t ON t.id = l.task_id LEFT JOIN subtasks s ON s.id = l.subtask_id
		WHERE t.uid = ? AND coalesce(s.uid, '') = ? AND l.day = ? AND l.status = ?`, task, sub, r.Row["day"], r.Row["status"]).Scan(&id, &uid)
	return id, uid, err
}

// later reports whether change a (stamp, device) is later than change b;
// the same stamp is decided by the device id, the same way everywhere.
func later(aAt int64, aBy string, bAt int64, bBy string) bool {
	if aAt != bAt {
		return aAt > bAt
	}
	return aBy > bBy
}

// bump moves the hybrid clock past a stamp received.
func bump(tx *sql.Tx, at int64) error {
	_, err := tx.Exec(`UPDATE sync_clock SET floor = max(floor, ?)`, at)
	return err
}

var errMissingParent = errors.New("the row it belongs to isn't here")

// valueIn is column c's value to write: a reference's uid turned into
// the local id (null if that row isn't here, or the record is skipped if
// it must be), a JSON number into an integer where it is one.
func valueIn(tx *sql.Tx, t table, c string, row map[string]any) (any, error) {
	v := row[c]
	if rf, ok := t.refs[c]; ok {
		uid, _ := v.(string)
		if rf.when[0] != "" && fmt.Sprint(row[rf.when[0]]) != rf.when[1] {
			return int64(0), nil // not a reference for this row
		}
		if uid == "" || rf.to == "" {
			if rf.required {
				return nil, errMissingParent
			}
			if c == "source_id" {
				return int64(0), nil // NOT NULL
			}
			return nil, nil
		}
		var id int64
		err := tx.QueryRow("SELECT id FROM "+rf.to+" WHERE uid = ?", uid).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			if rf.required {
				return nil, errMissingParent
			}
			if c == "source_id" {
				return int64(0), nil
			}
			return nil, nil
		}
		return id, err
	}
	if n, ok := v.(json.Number); ok {
		if i, err := strconv.ParseInt(string(n), 10, 64); err == nil {
			return i, nil
		}
		f, err := n.Float64()
		return f, err
	}
	return v, nil
}

func repeat(s string, n int) string {
	out := ""
	for range n {
		out += s
	}
	return out
}
