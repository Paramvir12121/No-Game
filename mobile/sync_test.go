package mobile

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/stats"
	"nogame/internal/store"
	"nogame/internal/syncer"
)

// The phone pairs with a desktop (its sync server, on localhost), then
// shows the desktop's tasks with subtasks, its notes, a calendar day with
// both devices' sessions and the desktop's blocks, and the desktop's
// screen time today; unpaired, it can't sync.
func TestPhoneWithDesktop(t *testing.T) {
	desk, err := store.Open(t.TempDir() + "/desk.db")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	desk.SetSelf("Home PC", store.DeviceWindows)
	srv, err := syncer.NewServer(desk, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv.Confirm = func(string, string) bool { return true }
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(ln)
	defer srv.Close()

	now := time.Now()
	today := now.Format(stats.DayLayout)
	task, _ := desk.SaveTask(model.Task{Title: "Essay"})
	desk.SaveSubtask(model.Subtask{TaskID: task.ID, Title: "Outline"})
	desk.AddNote(model.Note{Title: "Ideas", Body: "one\ntwo", CreatedAt: now, UpdatedAt: now})
	start := now.Add(-time.Hour)
	desk.StartFocusSession(model.FocusSession{TaskID: task.ID, Kind: model.PhaseFocus, PlannedSec: 1500, StartedAt: start})
	desk.DB().Exec(`INSERT INTO schedules (title, days_mask, start_min, end_min, enabled) VALUES ('Evening', 127, 1140, 1260, 1)`)
	desk.AddAppUsage(today, map[string]int{"code.exe": 3600})

	c, err := Open(t.TempDir(), "Pixel 8")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var d Desktop
	js, _ := c.DesktopJSON()
	json.Unmarshal([]byte(js), &d)
	if d.Paired {
		t.Fatal("paired before pairing")
	}
	inv, err := srv.StartPairing([]string{ln.Addr().String()})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(inv)
	name, err := c.Pair(string(b))
	if err != nil || name != "Home PC" {
		t.Fatalf("paired with %q: %v", name, err)
	}
	js, _ = c.DesktopJSON()
	json.Unmarshal([]byte(js), &d)
	if !d.Paired || d.Name != "Home PC" || d.LastSyncAt == 0 {
		t.Fatalf("the desktop: %+v", d)
	}
	if d.LastError != "" || d.ErrorAt != 0 {
		t.Fatalf("a failure after a sync that worked: %+v", d)
	}

	var tasks []FullTask
	js, err = c.AllTasksJSON()
	if err != nil || json.Unmarshal([]byte(js), &tasks) != nil || len(tasks) != 1 || tasks[0].Title != "Essay" ||
		len(tasks[0].Subtasks) != 1 || tasks[0].Subtasks[0].Title != "Outline" {
		t.Fatalf("tasks %s %v", js, err)
	}
	if _, err := c.SetSubtaskDone(tasks[0].Subtasks[0].ID, true, true); err != nil {
		t.Fatal(err)
	}

	var notes []NoteItem
	js, _ = c.NotesJSON()
	json.Unmarshal([]byte(js), &notes)
	if len(notes) != 1 || notes[0].Title != "Ideas" || notes[0].Preview != "one two" {
		t.Fatalf("notes %s", js)
	}
	var note Note
	js, _ = c.NoteJSON(notes[0].ID)
	json.Unmarshal([]byte(js), &note)
	if note.Body != "one\ntwo" {
		t.Fatalf("note %s", js)
	}

	// A session on the phone too.
	if err := c.Command(CmdStart, 0); err != nil {
		t.Fatal(err)
	}
	var day CalDay
	js, err = c.CalendarJSON(today)
	if err != nil || json.Unmarshal([]byte(js), &day) != nil {
		t.Fatalf("calendar %s %v", js, err)
	}
	devices := map[string]bool{}
	for _, s := range day.Sessions {
		devices[s.Device] = true
	}
	if !devices["Home PC"] || !devices[""] || len(day.Blocks) != 1 || day.Blocks[0].Title != "Evening" {
		t.Fatalf("the day: %s", js)
	}

	var td Today
	js, _ = c.TodayJSON()
	json.Unmarshal([]byte(js), &td)
	if td.DesktopSec != 3600 {
		t.Fatalf("the desktop's time today: %d", td.DesktopSec)
	}

	// The subtask ticked here reaches the desktop.
	if _, err := c.SyncNow(); err != nil {
		t.Fatal(err)
	}
	subs, _ := desk.Subtasks(task.ID, time.Now().Format("2006-01-02"))
	if len(subs) != 1 || !subs[0].Done {
		t.Fatalf("the desktop's subtask: %+v", subs)
	}
	// And its entry in the history, still the sub-task's (Stats count it).
	today = time.Now().Format("2006-01-02")
	log, _ := desk.TaskLog(today, today)
	var sub bool
	for _, e := range log {
		sub = sub || (e.SubtaskID == subs[0].ID && e.TaskID == task.ID && e.Status == model.LogDone)
	}
	if !sub {
		t.Fatalf("the desktop's history: %+v", log)
	}

	// The desktop gone: the failure is shown beside the last sync, until
	// a sync works.
	srv.Close()
	if _, err := c.SyncNow(); err == nil {
		t.Fatal("synced with the desktop gone")
	}
	js, _ = c.DesktopJSON()
	d = Desktop{}
	json.Unmarshal([]byte(js), &d)
	if !strings.Contains(d.LastError, "can't reach") || d.ErrorAt == 0 {
		t.Fatalf("after a failed sync: %+v", d)
	}

	if err := c.Unpair(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SyncNow(); err == nil {
		t.Fatal("synced after unpairing")
	}
	js, _ = c.DesktopJSON()
	json.Unmarshal([]byte(js), &d)
	if js != `{"paired":false}` {
		t.Fatalf("after unpairing: %s", js)
	}
}

func TestPreview(t *testing.T) {
	if got := preview("a\n\n b  c", 10); got != "a b c" {
		t.Fatalf("%q", got)
	}
	if got := preview("one two three", 7); got != "one two…" {
		t.Fatalf("%q", got)
	}
}
