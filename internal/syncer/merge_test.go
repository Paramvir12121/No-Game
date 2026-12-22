package syncer

import (
	"context"
	"fmt"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/store"
)

func count(t *testing.T, st *store.Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := st.DB().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(q, err)
	}
	return n
}

// A sub-task whose task was changed again long after goes with its task,
// though their changes are pages apart; a session keeps its task.
func TestParentsGoAlong(t *testing.T) {
	r := paired(t)
	r.sync(t)
	task, err := r.phone.SaveTask(model.Task{Title: "Essay"})
	if err != nil {
		t.Fatal(err)
	}
	db := r.phone.DB()
	if _, err := db.Exec(`INSERT INTO subtasks (task_id, title, done, sort_order) VALUES (?, 'Outline', 0, 1)`, task.ID); err != nil {
		t.Fatal(err)
	}
	s, err := r.phone.StartFocusSession(model.FocusSession{TaskID: task.ID, Kind: model.PhaseFocus, Mode: "pomodoro", PlannedSec: 60, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	s.EndedAt = time.Now()
	r.phone.FinishFocusSession(s)
	for i := range pushSize + 50 {
		if _, err := db.Exec(`INSERT INTO pickups (at) VALUES (?)`, i+1); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE tasks SET title = 'Essay, again' WHERE id = ?`, task.ID); err != nil {
		t.Fatal(err)
	}
	r.sync(t)
	if n := count(t, r.desk, `SELECT count(*) FROM subtasks s JOIN tasks t ON t.id = s.task_id WHERE t.title = 'Essay, again' AND s.title = 'Outline'`); n != 1 {
		t.Errorf("the sub-task was lost: %d", n)
	}
	if n := count(t, r.desk, `SELECT count(*) FROM focus_sessions f JOIN tasks t ON t.id = f.task_id`); n != 1 {
		t.Errorf("the session lost its task: %d", n)
	}
	if n := count(t, r.desk, `SELECT count(*) FROM pickups`); n != pushSize+50 {
		t.Errorf("pickups %d", n)
	}
	if res := r.sync(t); res.Pushed+res.Pulled != 0 {
		t.Errorf("it doesn't settle: %+v", res)
	}
}

// The same daily task ticked off on both before they sync is one tick,
// and taking it back on either takes it back on both.
func TestTickedOnBoth(t *testing.T) {
	for i := range 6 { // the ids are random: either may be the lower
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			r := paired(t)
			task, err := r.desk.SaveTask(model.Task{Title: "Stretch"})
			if err != nil {
				t.Fatal(err)
			}
			r.sync(t)
			uid := uidOf(t, r.desk, "tasks", task.ID)
			tick := func(st *store.Store) {
				if _, err := st.DB().Exec(`INSERT INTO task_log (task_id, title, daily, day, status, at) VALUES (?, 'Stretch', 1, '2026-12-22', 'done', ?)`, idOf(t, st, "tasks", uid), time.Now().Unix()); err != nil {
					t.Fatal(err)
				}
			}
			tick(r.desk)
			tick(r.phone)
			r.sync(t)
			r.sync(t)
			var a, b string
			r.desk.DB().QueryRow(`SELECT uid FROM task_log`).Scan(&a)
			r.phone.DB().QueryRow(`SELECT uid FROM task_log`).Scan(&b)
			if a == "" || a != b {
				t.Fatalf("two ids for one tick: %q %q", a, b)
			}
			back := []*store.Store{r.desk, r.phone}[i%2]
			back.DB().Exec(`DELETE FROM task_log`)
			r.sync(t)
			if n, m := count(t, r.desk, `SELECT count(*) FROM task_log`), count(t, r.phone, `SELECT count(*) FROM task_log`); n+m != 0 {
				t.Errorf("still ticked: desktop %d, phone %d", n, m)
			}
			r.sync(t) // (a delete is told back once)
			if res := r.sync(t); res.Pushed+res.Pulled != 0 {
				t.Errorf("it doesn't settle: %+v", res)
			}
		})
	}
}

// What the villager did goes with the session; a sender that doesn't know
// the column leaves what is here as it is.
func TestSessionsActivity(t *testing.T) {
	r := paired(t)
	s, err := r.phone.StartFocusSession(model.FocusSession{Kind: model.PhaseFocus, Mode: "pomodoro", PlannedSec: 1500, StartedAt: time.Now().Add(-25 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	r.sync(t) // while it runs
	r.phone.DB().Exec(`UPDATE focus_sessions SET activity = 'fishing' WHERE id = ?`, s.ID)
	s.EndedAt, s.ActualSec = time.Now(), 1500
	r.phone.FinishFocusSession(s)
	r.sync(t)
	is := func() (act string, sec int) {
		r.desk.DB().QueryRow(`SELECT activity, actual_sec FROM focus_sessions`).Scan(&act, &sec)
		return
	}
	if a, n := is(); a != "fishing" || n != 1500 {
		t.Fatal(a, n)
	}
	if res := r.sync(t); res.Pushed+res.Pulled != 0 {
		t.Errorf("the phone was sent its own back: %+v", res)
	}
	rec, err := export(r.phone.DB(), mustTable(t, "focus_sessions"), uidOf(t, r.phone, "focus_sessions", s.ID))
	if err != nil {
		t.Fatal(err)
	}
	delete(rec.Row, "activity")
	rec.Row["actual_sec"], rec.At = int64(1400), rec.At+1000
	if _, err := applyAll(r.desk.DB(), []Record{rec}, false); err != nil {
		t.Fatal(err)
	}
	if a, n := is(); a != "fishing" || n != 1400 {
		t.Error("an older sender: ", a, n)
	}
}

// A sync cut off part-way is finished by the next, with nothing twice.
func TestCutOff(t *testing.T) {
	r := paired(t)
	for i := range pushSize * 3 {
		if _, err := r.phone.DB().Exec(`INSERT INTO tasks (title, created_at) VALUES (?, 1)`, fmt.Sprint("t", i)); err != nil {
			t.Fatal(err)
		}
	}
	for cut := 1; cut < 40; cut += 3 {
		ctx, stop := context.WithTimeout(context.Background(), time.Duration(cut)*time.Millisecond)
		r.cl.Sync(ctx)
		stop()
	}
	r.sync(t)
	if n := count(t, r.desk, `SELECT count(*) FROM tasks`); n != pushSize*3 {
		t.Errorf("%d tasks", n)
	}
}
