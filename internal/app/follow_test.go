package app

import (
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/store"
)

// Voxel Study opens mid-session and leads: No-Game follows (shows the row,
// writes nothing, sends what is asked of it as requests), and when Voxel
// Study closes takes the timer back where it was left, the same session.
func TestFollowsVoxelStudyWhileItLeads(t *testing.T) {
	e := newEnv(t)
	db := e.st.DB()
	e.s.FocusStartNow(-1)
	sess := e.s.Focus().SessionID
	if sess == 0 {
		t.Fatal("no session")
	}
	// Voxel Study opens, and leads once No-Game follows.
	if _, err := db.Exec(`INSERT INTO apps_open (app, pid, started_at, beat_at) VALUES ('voxel', 7, 100, ?)`, e.now.Unix()); err != nil {
		t.Fatal(err)
	}
	// An older Voxel Study (no voxel_leads): No-Game keeps leading.
	e.s.shareTimer(e.now)
	if e.s.Following() {
		t.Fatal("followed a Voxel Study that doesn't lead")
	}
	if err := e.st.SetSharedSetting(keyVoxelLeads, leadsJSON{StartedAt: 100}, store.AppVoxel, e.now); err != nil {
		t.Fatal(err)
	}
	e.s.shareTimer(e.now)
	if !e.s.Following() {
		t.Fatal("not following")
	}
	var f followsJSON
	if ok, _ := e.st.SharedSetting(keyNoGameFollows, &f); !ok || !f.Following || f.StartedAt != e.s.startedAt.Unix() {
		t.Fatalf("not said: %+v", f)
	}
	var g TimerGuard
	if ok, _ := e.st.SharedSetting(keyTimerGuard, &g); !ok {
		t.Fatal("no guard published")
	}
	rev, _, _ := e.st.SharedTimerRev()

	// Asked here: sent to Voxel Study, not done, and not answered by No-Game itself.
	e.s.FocusPause()
	e.now = e.now.Add(2 * time.Minute)
	e.s.timer.Tick()
	e.s.shareTimer(e.now)
	if e.s.Focus().Paused {
		t.Fatal("paused here while following")
	}
	if r2, _, _ := e.st.SharedTimerRev(); r2 != rev {
		t.Fatalf("No-Game wrote the timer while following: %d → %d", rev, r2)
	}
	reqs, _ := e.st.OpenTimerRequests()
	if len(reqs) != 1 || reqs[0].Kind != ReqPause || reqs[0].SentBy != store.AppNoGame {
		t.Fatalf("requests: %+v", reqs)
	}
	// Voxel Study does it, and writes the row: shown here.
	fs := e.s.Focus()
	fs.Paused, fs.PausedAt = true, e.now
	b, _ := json.Marshal(fs)
	if _, err := db.Exec(`UPDATE timer SET state = ?, rev = rev + 1, updated_by = 'voxel' WHERE id = 1`, string(b)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE focus_sessions SET heartbeat_at = ? WHERE id = ?`, e.now.Unix(), sess); err != nil {
		t.Fatal(err)
	}
	e.s.shareTimer(e.now)
	if st := e.s.Focus(); !st.Paused || st.SessionID != sess {
		t.Fatalf("not shown: %+v", st)
	}

	// Voxel Study closes: No-Game takes the timer back, the same session, paused as left.
	if _, err := db.Exec(`DELETE FROM apps_open WHERE app = 'voxel'`); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Second)
	e.s.shareTimer(e.now)
	if e.s.Following() {
		t.Fatal("still following")
	}
	if st := e.s.Focus(); !st.Paused || st.SessionID != sess {
		t.Fatalf("not taken back: %+v", st)
	}
	if ok, _ := e.st.SharedSetting(keyNoGameFollows, &f); !ok || f.Following {
		t.Fatalf("still said following: %+v", f)
	}
	e.s.FocusResume()
	if st := e.s.Focus(); st.Paused {
		t.Fatal("not resumed after taking the timer back")
	}
	if _, by, _ := e.st.SharedTimerRev(); by != store.AppNoGame {
		t.Fatalf("row by %q", by)
	}
}

// No-Game started while Voxel Study leads: it follows from the first moment,
// closing and writing nothing.
func TestStartsFollowingVoxelStudy(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	db := st.DB()
	res, _ := db.Exec(`INSERT INTO focus_sessions (task_id, kind, mode, planned_sec, started_at, heartbeat_at, app) VALUES (NULL, 'focus', '', 1500, ?, ?, 'voxel')`,
		now.Add(-40*time.Minute).Unix(), now.Add(-30*time.Minute).Unix())
	id, _ := res.LastInsertId()
	state := `{"phase":"focus","next":"focus","paused":false,"started_at":"2026-10-06T09:20:00Z","ends_at":"2026-10-06T09:45:00Z","paused_at":"0001-01-01T00:00:00Z",` +
		`"paused_total":0,"run_start":"2026-10-06T09:20:00Z","recorded":0,"planned":1500000000000,"cycle":0,"task_id":0,"session_id":` + strconv.FormatInt(id, 10) + `}`
	db.Exec(`UPDATE timer SET state = ?, rev = rev + 1, updated_by = 'voxel' WHERE id = 1`, state)
	db.Exec(`INSERT INTO apps_open (app, pid, started_at, beat_at) VALUES ('voxel', 7, 100, ?)`, now.Unix())
	st.SetSharedSetting(keyVoxelLeads, leadsJSON{StartedAt: 100}, store.AppVoxel, now)
	s, err := New(Options{Store: st, Controller: newEnv(t).fake, Notifier: &notes{}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	// Its end went by long ago: leading, No-Game would close it. Following, it is left to Voxel Study.
	if !s.Following() || s.Focus().SessionID != id || s.Focus().Paused {
		t.Fatalf("not following as it is: %v %+v", s.Following(), s.Focus())
	}
	var ended any
	db.QueryRow(`SELECT ended_at FROM focus_sessions WHERE id = ?`, id).Scan(&ended)
	if _, by, _ := st.SharedTimerRev(); ended != nil || by != "voxel" {
		t.Fatalf("written while following: ended %v, row by %s", ended, by)
	}
}

// While following, a protected session is still protected: Voxel Study is
// told stopping needs an unlock here, and No-Game asks for it before sending.
func TestFollowingKeepsTheProtection(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.TimerLevel, st.TimerWaitSec = model.LevelWait, 30 })
	e.s.FocusStartNow(-1)
	e.st.DB().Exec(`INSERT INTO apps_open (app, pid, started_at, beat_at) VALUES ('voxel', 7, 100, ?)`, e.now.Unix())
	e.st.SetSharedSetting(keyVoxelLeads, leadsJSON{StartedAt: 100}, store.AppVoxel, e.now)
	e.s.shareTimer(e.now)
	var g TimerGuard
	if ok, _ := e.st.SharedSetting(keyTimerGuard, &g); !ok || g.Stop == "" || g.Skip == "" {
		t.Fatalf("guard: %+v", g)
	}
	if err := e.s.FocusStop("x", ""); !errors.As(err, new(*NeedUnlock)) {
		t.Fatalf("stopped without the unlock: %v", err)
	}
	if reqs, _ := e.st.OpenTimerRequests(); len(reqs) != 0 {
		t.Fatalf("sent without the unlock: %+v", reqs)
	}
	// Idle: nothing to guard.
	e.st.DB().Exec(`UPDATE timer SET state = '{"phase":"idle","next":"focus"}', rev = rev + 1, updated_by = 'voxel' WHERE id = 1`)
	e.s.shareTimer(e.now)
	e.st.SharedSetting(keyTimerGuard, &g)
	if g.Stop != "" || g.Skip != "" || g.DoneForNow != "" {
		t.Fatalf("guard when idle: %+v", g)
	}
}
