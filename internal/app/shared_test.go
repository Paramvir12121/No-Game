package app

import (
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/stats"
	"nogame/internal/store"
)

// loseSharedTimer empties the shared timer, as a crash that lost the
// timer's state would (tests of crash repair lose the old setting too).
func loseSharedTimer(t *testing.T, e *env) {
	t.Helper()
	if _, err := e.st.DB().Exec(`UPDATE timer SET state = '' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
}

// The timer is saved to the shared row, as No-Game's.
func TestTimerIsSavedToTheSharedRow(t *testing.T) {
	e := newEnv(t)
	e.s.FocusStart(0)
	var fs focus.State
	rev, by, ok, err := e.st.SharedTimer(&fs)
	if err != nil || !ok {
		t.Fatalf("shared timer: ok=%v err=%v", ok, err)
	}
	if fs.Phase != model.PhaseFocus || by != store.AppNoGame || rev == 0 || rev != e.s.timerRev.Load() {
		t.Fatalf("shared timer: phase %s by %q rev %d (known %d)", fs.Phase, by, rev, e.s.timerRev.Load())
	}
	// And to the old setting, for an older No-Game.
	var old focus.State
	if ok, _ := e.st.GetJSON(kvFocusState, &old); !ok || old.Phase != model.PhaseFocus {
		t.Fatalf("old setting: %v %s", ok, old.Phase)
	}
}

// Requests from Voxel Study are carried out by No-Game's own timer, and
// their result recorded.
func TestRequestsAreCarriedOut(t *testing.T) {
	e := newEnv(t)
	id, err := e.st.SendTimerRequest(ReqStart, 0, store.AppVoxel, e.now)
	if err != nil {
		t.Fatal(err)
	}
	e.s.shareTimer(e.now)
	if e.s.Focus().Phase != model.PhaseFocus {
		t.Fatalf("after a start request: %s", e.s.Focus().Phase)
	}
	r, err := e.st.TimerRequest(id)
	if err != nil || r.Result != "ok" || r.DoneAt.IsZero() {
		t.Fatalf("request: %+v %v", r, err)
	}
	e.st.SendTimerRequest(ReqPause, 0, store.AppVoxel, e.now)
	e.s.shareTimer(e.now)
	if !e.s.Focus().Paused {
		t.Fatal("after a pause request the timer should be paused")
	}
	e.st.SendTimerRequest(ReqResume, 0, store.AppVoxel, e.now)
	e.st.SendTimerRequest(ReqExtend, 5, store.AppVoxel, e.now)
	bad, _ := e.st.SendTimerRequest(ReqExtend, 500, store.AppVoxel, e.now)
	odd, _ := e.st.SendTimerRequest("explode", 0, store.AppVoxel, e.now)
	ends := e.s.Focus().EndsAt
	e.s.shareTimer(e.now)
	if e.s.Focus().Paused || !e.s.Focus().EndsAt.After(ends) {
		t.Fatal("resume and +5 should both have been carried out, in order")
	}
	for _, id := range []int64{bad, odd} {
		if r, _ := e.st.TimerRequest(id); r.Result == "ok" || r.DoneAt.IsZero() {
			t.Fatalf("a bad request should be closed with why: %+v", r)
		}
	}
	// Nothing left open: each is carried out once.
	if open, _ := e.st.OpenTimerRequests(); len(open) != 0 {
		t.Fatalf("open requests: %+v", open)
	}
}

// A request sent while No-Game was closed is not carried out when it opens:
// focus starting long after it was asked for would surprise.
func TestOldRequestsAreDropped(t *testing.T) {
	e := newEnv(t)
	id, _ := e.st.SendTimerRequest(ReqStart, 0, store.AppVoxel, e.now.Add(-time.Hour))
	e.s.shareTimer(e.now)
	if e.s.Focus().Active() {
		t.Fatal("an hour-old start request started the timer")
	}
	if r, _ := e.st.TimerRequest(id); !strings.HasPrefix(r.Result, "too old") {
		t.Fatalf("result: %q", r.Result)
	}
}

// Stopping a session No-Game protects needs its unlock: Voxel Study can't
// get round it with a request.
func TestARequestCantStopAProtectedSession(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.ChallengeLen = 10 })
	if e.s.Settings().FocusBlockListID == 0 {
		t.Skip("no focus list")
	}
	e.s.FocusStart(0)
	for _, kind := range []string{ReqStop, ReqSkip} {
		id, _ := e.st.SendTimerRequest(kind, 0, store.AppVoxel, e.now)
		e.s.shareTimer(e.now)
		if e.s.Focus().Phase != model.PhaseFocus {
			t.Fatalf("a %s request ended a protected session", kind)
		}
		if r, _ := e.st.TimerRequest(id); r.Result == "ok" {
			t.Fatalf("a %s request of a protected session should be refused", kind)
		}
	}
}

// The timer's settings are published for Voxel Study, and kept up to date.
func TestTimerSettingsArePublished(t *testing.T) {
	e := newEnv(t)
	var ts TimerSettings
	if ok, err := e.st.SharedSetting("timer", &ts); !ok || err != nil || ts.FocusMin != e.s.Settings().FocusMin {
		t.Fatalf("published: %+v ok=%v err=%v", ts, ok, err)
	}
	tune(t, e, func(st *model.Settings) { st.FocusMin = st.FocusMin + 5 })
	e.st.SharedSetting("timer", &ts)
	if ts.FocusMin != e.s.Settings().FocusMin {
		t.Fatalf("after a change: %d, want %d", ts.FocusMin, e.s.Settings().FocusMin)
	}
}

// If the other app changed the timer anyway, No-Game takes its change up
// rather than writing over it.
func TestAForeignChangeIsTakenUp(t *testing.T) {
	e := newEnv(t)
	e.s.FocusStart(0)
	idle := focus.State{Phase: model.PhaseIdle, Next: model.PhaseFocus}
	if _, err := e.st.SaveSharedTimer(idle, store.AppVoxel, e.now); err != nil {
		t.Fatal(err)
	}
	e.s.shareTimer(e.now)
	if e.s.Focus().Active() {
		t.Fatal("No-Game kept its running phase over the other app's change")
	}
}

// No-Game says it is open, every few seconds.
func TestNoGameSaysItIsOpen(t *testing.T) {
	e := newEnv(t)
	if open, _ := e.st.AppOpen(store.AppNoGame, 15*time.Second, e.now); open {
		t.Fatal("open before any heartbeat")
	}
	e.s.shareTimer(e.now)
	if open, _ := e.st.AppOpen(store.AppNoGame, 15*time.Second, e.now); !open {
		t.Fatal("not open after a heartbeat")
	}
	if open, _ := e.st.AppOpen(store.AppNoGame, 15*time.Second, e.now.Add(time.Minute)); open {
		t.Fatal("still open a minute after the last heartbeat")
	}
}

// A database from before sharing: the timer is read from the old setting,
// and a restart reads it back from the shared row.
func TestTimerCarriesOverFromTheOldSetting(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.Local)
	old := focus.State{Phase: model.PhaseIdle, Next: model.PhaseShortBreak, Cycle: 2}
	if err := st.SetJSON(kvFocusState, old); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Store: st, Controller: newEnv(t).fake, Notifier: &notes{}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if f := s.Focus(); f.Cycle != 2 || f.Next != model.PhaseShortBreak {
		t.Fatalf("carried over: %+v", f)
	}
	s.FocusStart(0)
	s2, err := New(Options{Store: st, Controller: newEnv(t).fake, Notifier: &notes{}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if !s2.Focus().Active() {
		t.Fatal("a restart didn't read the timer back from the shared row")
	}
}

func taskReq(t *testing.T, e *env, kind string, p TaskPayload) int64 {
	t.Helper()
	b, _ := json.Marshal(p)
	id, err := e.st.SendTaskRequest(kind, string(b), store.AppVoxel, e.now)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// Voxel Study's task changes are made with No-Game's own task code: added,
// ticked off (with its history), unticked, reordered and deleted.
func TestTaskRequestsAreCarriedOut(t *testing.T) {
	e := newEnv(t)
	due := time.Date(2026, 10, 7, 23, 59, 0, 0, time.Local).Unix()
	add := taskReq(t, e, TaskReqAdd, TaskPayload{Title: "Read ch.4", Priority: 2, Estimate: 3, Due: due, Activity: "mining"})
	daily := taskReq(t, e, TaskReqAdd, TaskPayload{Title: "Flashcards", Recurrence: "weekly:1,3,5"})
	e.s.shareTimer(e.now)
	r, _ := e.st.TaskRequest(add)
	rd, _ := e.st.TaskRequest(daily)
	if r.Result != "ok" || r.TaskID == 0 || rd.Result != "ok" {
		t.Fatalf("add: %+v %+v", r, rd)
	}
	task, err := e.st.Task(r.TaskID)
	if err != nil || task.Title != "Read ch.4" || task.Priority != 2 || task.EstimatePomos != 3 || task.DueAt.Unix() != due {
		t.Fatalf("added: %+v %v", task, err)
	}
	var act string
	e.st.DB().QueryRow(`SELECT activity FROM tasks WHERE id = ?`, r.TaskID).Scan(&act)
	if act != "mining" {
		t.Fatalf("activity %q", act)
	}
	// Ticked off: done, with its history entry, as in No-Game.
	taskReq(t, e, TaskReqTick, TaskPayload{ID: r.TaskID})
	e.s.shareTimer(e.now)
	if task, _ = e.st.Task(r.TaskID); task.Status != model.TaskDone {
		t.Fatalf("ticked: %s", task.Status)
	}
	day := e.now.Format("2006-01-02")
	if log, _ := e.st.TaskLog(day, day); len(log) != 1 || log[0].Title != "Read ch.4" {
		t.Fatalf("history: %+v", log)
	}
	taskReq(t, e, TaskReqUntick, TaskPayload{ID: r.TaskID})
	e.s.shareTimer(e.now)
	if task, _ = e.st.Task(r.TaskID); task.Status != model.TaskTodo {
		t.Fatalf("unticked: %s", task.Status)
	}
	if log, _ := e.st.TaskLog(day, day); len(log) != 0 {
		t.Fatalf("history after unticking: %+v", log)
	}
	// Renamed: the title only; the history keeps the old one. A blank title is refused.
	taskReq(t, e, TaskReqRename, TaskPayload{ID: rd.TaskID, Title: " Flash cards "})
	blank := taskReq(t, e, TaskReqRename, TaskPayload{ID: rd.TaskID, Title: " "})
	e.s.shareTimer(e.now)
	if task, _ := e.st.Task(rd.TaskID); task.Title != "Flash cards" || task.Recurrence != "weekly:1,3,5" {
		t.Fatalf("renamed: %+v", task)
	}
	if r, _ := e.st.TaskRequest(blank); r.Result == "ok" {
		t.Fatal("a blank title should be refused")
	}
	// Edited from Voxel Study's editor: its fields; a daily task made a to-do with a day; a bad rule refused.
	editDue := time.Date(2026, 3, 9, 23, 59, 0, 0, time.Local).Unix()
	taskReq(t, e, TaskReqEdit, TaskPayload{ID: rd.TaskID, Title: " Cards ", Due: editDue, Priority: 5, Estimate: 2})
	badRule := taskReq(t, e, TaskReqEdit, TaskPayload{ID: rd.TaskID, Title: "Cards", Recurrence: "sometimes"})
	e.s.shareTimer(e.now)
	if task, _ := e.st.Task(rd.TaskID); task.Title != "Cards" || task.Recurrence != "" || task.DueAt.Unix() != editDue || task.Priority != 3 || task.EstimatePomos != 2 {
		t.Fatalf("edited: %+v", task)
	}
	if r, _ := e.st.TaskRequest(badRule); r.Result == "ok" {
		t.Fatal("a bad repeat rule should be refused")
	}
	taskReq(t, e, TaskReqEdit, TaskPayload{ID: rd.TaskID, Title: "Flash cards", Recurrence: "weekly:1,3,5", Due: editDue})
	e.s.shareTimer(e.now)
	if task, _ := e.st.Task(rd.TaskID); task.Recurrence != "weekly:1,3,5" || !task.DueAt.IsZero() {
		t.Fatalf("made daily again: %+v", task)
	}
	sub, _ := e.s.AddSubtask(rd.TaskID, "Deck 1")
	taskReq(t, e, TaskReqSubtaskRename, TaskPayload{ID: sub.ID, Title: "Deck one"})
	e.s.shareTimer(e.now)
	if st, _ := e.st.Subtask(sub.ID); st.Title != "Deck one" || st.TaskID != rd.TaskID {
		t.Fatalf("sub-task renamed: %+v", st)
	}
	// Reordered, then deleted.
	taskReq(t, e, TaskReqOrder, TaskPayload{IDs: []int64{rd.TaskID, r.TaskID}})
	e.s.shareTimer(e.now)
	if all, _ := e.st.Tasks(); len(all) < 2 || all[0].ID != rd.TaskID {
		t.Fatalf("order: %+v", all)
	}
	taskReq(t, e, TaskReqDelete, TaskPayload{ID: r.TaskID})
	e.s.shareTimer(e.now)
	if _, err := e.st.Task(r.TaskID); err == nil {
		t.Fatal("not deleted")
	}
	// A bad one is closed with why; nothing is left open.
	bad := taskReq(t, e, TaskReqAdd, TaskPayload{Title: "  "})
	e.s.shareTimer(e.now)
	if r, _ := e.st.TaskRequest(bad); r.Result == "ok" || r.DoneAt.IsZero() {
		t.Fatalf("an empty title should be refused: %+v", r)
	}
	if open, _ := e.st.OpenTaskRequests(); len(open) != 0 {
		t.Fatalf("open: %+v", open)
	}
}

// A request taken back by the sender (No-Game was slow) is never carried
// out; one No-Game has claimed can't be taken back. Old ones are dropped.
func TestTaskRequestsAreDoneOnce(t *testing.T) {
	e := newEnv(t)
	id := taskReq(t, e, TaskReqAdd, TaskPayload{Title: "Taken back"})
	// The sender takes it back: the same claim No-Game makes.
	if mine, _ := e.st.ClaimTaskRequest(id, e.now); !mine {
		t.Fatal("the sender should get it")
	}
	e.s.shareTimer(e.now)
	if all, _ := e.st.Tasks(); len(all) != 0 {
		t.Fatalf("a request taken back was carried out: %+v", all)
	}
	id = taskReq(t, e, TaskReqAdd, TaskPayload{Title: "Done by No-Game"})
	e.s.shareTimer(e.now)
	if mine, _ := e.st.ClaimTaskRequest(id, e.now); mine {
		t.Fatal("a request No-Game carried out can't be taken back")
	}
	old, _ := e.st.SendTaskRequest(TaskReqAdd, `{"title":"Old"}`, store.AppVoxel, e.now.Add(-time.Hour))
	e.s.shareTimer(e.now)
	if r, _ := e.st.TaskRequest(old); !strings.HasPrefix(r.Result, "too old") {
		t.Fatalf("old: %q", r.Result)
	}
	if all, _ := e.st.Tasks(); len(all) != 1 {
		t.Fatalf("tasks: %+v", all)
	}
}

// Sub-tasks, as ticked in No-Game: the history ("Task › Sub-task"), and the
// task ticked off with its last one when Settings says so; added and deleted.
func TestSubtaskRequests(t *testing.T) {
	e := newEnv(t)
	task, _ := e.s.QuickAdd("Essay")
	a, _ := e.s.AddSubtask(task.ID, "Outline")
	added := taskReq(t, e, TaskReqSubtaskAdd, TaskPayload{ID: task.ID, Title: "Draft"})
	e.s.shareTimer(e.now)
	r, _ := e.st.TaskRequest(added)
	if r.Result != "ok" || r.TaskID == 0 {
		t.Fatalf("add: %+v", r)
	}
	taskReq(t, e, TaskReqSubtaskTick, TaskPayload{ID: a.ID})
	e.s.shareTimer(e.now)
	day := e.now.Format("2006-01-02")
	log, _ := e.st.TaskLog(day, day)
	if len(log) != 1 || log[0].Title != "Essay › Outline" {
		t.Fatalf("history: %+v", log)
	}
	if got, _ := e.st.Task(task.ID); got.Status == model.TaskDone {
		t.Fatal("ticked off with a sub-task still open")
	}
	taskReq(t, e, TaskReqSubtaskTick, TaskPayload{ID: r.TaskID})
	e.s.shareTimer(e.now)
	if got, _ := e.st.Task(task.ID); got.Status != model.TaskDone {
		t.Fatal("the last sub-task should tick the task off (the setting is on by default)")
	}
	taskReq(t, e, TaskReqSubtaskUntick, TaskPayload{ID: a.ID})
	taskReq(t, e, TaskReqSubtaskDelete, TaskPayload{ID: r.TaskID})
	e.s.shareTimer(e.now)
	subs, _ := e.s.Subtasks(task.ID)
	if len(subs) != 1 || subs[0].Done {
		t.Fatalf("after untick and delete: %+v", subs)
	}
	var ts TaskSettings
	if ok, _ := e.st.SharedSetting("tasks", &ts); !ok || !ts.SubtasksCompleteTask {
		t.Fatalf("task settings published: %v %+v", ok, ts)
	}
}

// No-Game's Stats are published for Voxel Study: its own numbers, for the
// three ranges, brought up to date each minute.
func TestStatsArePublished(t *testing.T) {
	e := newEnv(t)
	e.s.FocusStart(0)
	e.run(26 * time.Minute) // a Pomodoro done
	var ps PublishedStats
	e.s.shareTimer(e.now)
	if ok, _ := e.st.SharedSetting("stats", &ps); ok {
		t.Fatal("published while Voxel Study isn't open")
	}
	voxelOpen := func() { e.st.AppBeat(store.AppVoxel, 1, e.now, e.now) }
	voxelOpen()
	e.s.shareTimer(e.now)
	if ok, err := e.st.SharedSetting("stats", &ps); !ok || err != nil {
		t.Fatalf("published: %v %v", ok, err)
	}
	day := stats.StartOfDay(e.now)
	r, err := e.s.Report(stats.AddDays(day, -6), stats.AddDays(day, 1))
	if err != nil {
		t.Fatal(err)
	}
	w := ps.Ranges["week"]
	if len(ps.Ranges) != 3 || len(w.Days) != 7 || len(ps.Ranges["year"].Days) != 365 {
		t.Fatalf("ranges: %d, week %d days", len(ps.Ranges), len(w.Days))
	}
	if w.FocusSec != r.TotalFocusSec || w.Pomodoros != r.TotalPomodoros || w.Pomodoros != 1 || w.Days[6].Day != day.Format(stats.DayLayout) {
		t.Fatalf("the week: %+v, the report: focus %d pomodoros %d", w, r.TotalFocusSec, r.TotalPomodoros)
	}
	// Not again within the minute; again after it.
	at := ps.At
	e.now = e.now.Add(30 * time.Second)
	voxelOpen()
	e.s.shareTimer(e.now)
	e.st.SharedSetting("stats", &ps)
	if ps.At != at {
		t.Fatal("published again within the minute")
	}
	e.now = e.now.Add(time.Minute)
	voxelOpen()
	e.s.shareTimer(e.now)
	e.st.SharedSetting("stats", &ps)
	if ps.At == at {
		t.Fatal("not brought up to date after a minute")
	}
}

// A timer request the sender took back (No-Game was slow, or had closed) is
// never carried out, even if No-Game comes back within the two minutes.
func TestATakenBackTimerRequestIsNotCarriedOut(t *testing.T) {
	e := newEnv(t)
	id, _ := e.st.SendTimerRequest(ReqStart, 0, store.AppVoxel, e.now)
	if mine, _ := e.st.ClaimTimerRequest(id, e.now); !mine { // what the sender does to take it back
		t.Fatal("the sender should get it")
	}
	e.s.shareTimer(e.now)
	if e.s.Focus().Active() {
		t.Fatal("a request taken back was carried out")
	}
	id, _ = e.st.SendTimerRequest(ReqStart, 0, store.AppVoxel, e.now)
	e.s.shareTimer(e.now)
	if mine, _ := e.st.ClaimTimerRequest(id, e.now); mine || !e.s.Focus().Active() {
		t.Fatal("a request No-Game carried out can't be taken back")
	}
}

// A session Voxel Study ran on the shared timer while No-Game was closed (its
// row, and the state as Voxel Study writes it): No-Game takes it up as it
// starts, the same row, and finishes it as its own.
func TestTakesUpTheTimerVoxelStudyRan(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	start := time.Date(2026, 10, 6, 10, 0, 0, 0, time.UTC)
	now := start.Add(10 * time.Minute)
	res, err := st.DB().Exec(`INSERT INTO focus_sessions (task_id, kind, mode, planned_sec, started_at, heartbeat_at, activity, app)
		VALUES (NULL, 'focus', '', 1500, ?, ?, 'mining', 'voxel')`, start.Unix(), now.Add(-30*time.Second).Unix())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	state := `{"phase":"focus","next":"focus","paused":false,"started_at":"2026-10-06T10:00:00.000Z","ends_at":"2026-10-06T10:25:00.000Z",` +
		`"paused_at":"0001-01-01T00:00:00Z","paused_total":0,"run_start":"2026-10-06T10:00:00.000Z","recorded":0,"planned":1500000000000,` +
		`"cycle":0,"task_id":0,"session_id":` + strconv.FormatInt(id, 10) + `}`
	if _, err := st.DB().Exec(`UPDATE timer SET state = ?, rev = rev + 1, updated_by = 'voxel', updated_at = ? WHERE id = 1`, state, now.Unix()); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Store: st, Controller: newEnv(t).fake, Notifier: &notes{}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	f := s.Focus()
	if f.Phase != model.PhaseFocus || f.Paused || f.SessionID != id || !f.StartedAt.Equal(start) {
		t.Fatalf("taken up: %+v", f)
	}
	for now.Before(start.Add(25 * time.Minute)) {
		now = now.Add(30 * time.Second)
		s.timer.Tick()
	}
	var ended sql.NullInt64
	var actual int
	var completed bool
	if err := st.DB().QueryRow(`SELECT ended_at, actual_sec, completed FROM focus_sessions WHERE id = ?`, id).Scan(&ended, &actual, &completed); err != nil {
		t.Fatal(err)
	}
	if !ended.Valid || actual != 1500 || !completed {
		t.Fatalf("finished: ended %v, %d s, completed %v", ended, actual, completed)
	}
	var n int
	if err := st.DB().QueryRow(`SELECT count(*) FROM focus_sessions`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows: %d (the session, and the break after it), %v", n, err)
	}
}
