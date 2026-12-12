package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/store"
)

type rig struct {
	desk, phone *store.Store
	srv         *Server
	cl          *Client
	addr        string
	confirms    int
	applied     []string // tables the desktop heard the phone's changes wrote
}

func openStore(t *testing.T, name, kind string) *store.Store {
	t.Helper()
	st, err := store.Open(t.TempDir() + "/nogame.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.SetSelf(name, kind); err != nil {
		t.Fatal(err)
	}
	return st
}

// newRig is a desktop serving on localhost and a phone, not yet paired.
func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{desk: openStore(t, "Home PC", store.DeviceWindows), phone: openStore(t, "Pixel 8", store.DeviceAndroid)}
	var err error
	if r.srv, err = NewServer(r.desk, nil); err != nil {
		t.Fatal(err)
	}
	r.srv.Confirm = func(name, kind string) bool {
		r.confirms++
		return name == "Pixel 8" && kind == store.DeviceAndroid
	}
	r.srv.OnApplied = func(ts []string) { r.applied = append(r.applied, ts...) }
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r.addr = l.Addr().String()
	go r.srv.Serve(l)
	t.Cleanup(func() { r.srv.Close() })
	if r.cl, err = NewClient(r.phone, nil); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) invite(t *testing.T) string {
	t.Helper()
	inv, err := r.srv.StartPairing([]string{"127.0.0.1:1", r.addr}) // a dead address first: the next is tried
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(inv)
	return string(b)
}

// paired is a rig whose phone has paired with the desktop.
func paired(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	if _, err := r.cl.Pair(context.Background(), r.invite(t)); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) sync(t *testing.T) Result {
	t.Helper()
	res, err := r.cl.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func taskTitles(t *testing.T, st *store.Store) map[string]string {
	t.Helper()
	rows, err := st.DB().Query(`SELECT uid, title FROM tasks`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var uid, title string
		rows.Scan(&uid, &title)
		out[uid] = title
	}
	return out
}

func uidOf(t *testing.T, st *store.Store, tbl string, id int64) string {
	t.Helper()
	var uid string
	if err := st.DB().QueryRow(`SELECT uid FROM `+tbl+` WHERE id = ?`, id).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	return uid
}

func idOf(t *testing.T, st *store.Store, tbl, uid string) int64 {
	t.Helper()
	var id int64
	if err := st.DB().QueryRow(`SELECT id FROM `+tbl+` WHERE uid = ?`, uid).Scan(&id); err != nil {
		t.Fatalf("%s %s: %v", tbl, uid, err)
	}
	return id
}

// Pairing: the code and the desktop's user decide; a code works once and
// expires; a device that isn't paired, or a desktop whose certificate
// isn't the invite's, gets nothing.
func TestPairing(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()

	inv := r.invite(t)
	var wrong Invite
	json.Unmarshal([]byte(inv), &wrong)
	wrong.Code = "AAAAAAAAAA"
	b, _ := json.Marshal(wrong)
	if _, err := r.cl.Pair(ctx, string(b)); err == nil || !strings.Contains(err.Error(), "wrong or has expired") {
		t.Fatalf("a wrong code: %v", err)
	}
	if _, err := r.cl.Pair(ctx, inv); err == nil {
		t.Fatal("the code still worked after a wrong try (one use)")
	}

	// Another desktop's certificate: the phone won't talk to it.
	inv = r.invite(t)
	var other Invite
	json.Unmarshal([]byte(inv), &other)
	other.FP = strings.Repeat("0", 64)
	b, _ = json.Marshal(other)
	if _, err := r.cl.Pair(ctx, string(b)); err == nil {
		t.Fatal("paired with a certificate that isn't the invite's")
	}

	// Expired.
	inv = r.invite(t)
	r.srv.now = func() time.Time { return time.Now().Add(PairingFor + time.Second) }
	if _, err := r.cl.Pair(ctx, inv); err == nil {
		t.Fatal("an expired code worked")
	}
	r.srv.now = time.Now

	// Declined on the desktop.
	r.srv.Confirm = func(string, string) bool { return false }
	if _, err := r.cl.Pair(ctx, r.invite(t)); err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatalf("declined: %v", err)
	}
	if _, err := r.cl.Sync(ctx); err != ErrNotPaired {
		t.Fatalf("sync before pairing: %v", err)
	}

	// Yes.
	r.srv.Confirm = func(name, kind string) bool { return name == "Pixel 8" }
	d, err := r.cl.Pair(ctx, r.invite(t))
	if err != nil || d.Name != "Home PC" || d.Kind != store.DeviceWindows {
		t.Fatalf("paired %+v %v", d, err)
	}
	var addrs string
	r.phone.DB().QueryRow(`SELECT addrs FROM devices WHERE self = 0`).Scan(&addrs)
	if !strings.HasPrefix(addrs, r.addr) {
		t.Fatalf("the address that worked isn't first: %q", addrs)
	}
	var kind string
	if err := r.desk.DB().QueryRow(`SELECT kind FROM devices WHERE self = 0 AND name = 'Pixel 8'`).Scan(&kind); err != nil || kind != store.DeviceAndroid {
		t.Fatalf("the desktop's record of the phone: %q %v", kind, err)
	}
	if _, err := r.cl.Sync(ctx); err != nil {
		t.Fatalf("sync after pairing: %v", err)
	}

	// A phone that isn't paired (another identity) is turned away.
	stranger, err := NewClient(openStore(t, "Stranger", store.DeviceAndroid), nil)
	if err != nil {
		t.Fatal(err)
	}
	stranger.st.DB().Exec(`INSERT INTO devices (id, name, kind, cert_sha256, addrs) VALUES (?, 'Home PC', 'windows', ?, ?)`,
		"x", r.srv.Fingerprint(), r.addr)
	if _, err := stranger.Sync(ctx); !errors.Is(err, ErrForgotten) {
		t.Fatalf("an unpaired phone synced: %v", err)
	}
	// And it says so beside its last sync, until a sync works.
	if st, _ := ReadStatus(stranger.st); st.LastError != ErrForgotten.Error() {
		t.Fatalf("last error %q", st.LastError)
	}
}

// Tasks go both ways with their parts: the same uids on both, references
// (a subtask's task, a task's project) pointing at the right local rows
// even where the local ids differ.
func TestSyncBothWays(t *testing.T) {
	r := paired(t)
	// Different local ids on the two: the phone has a task already.
	if _, err := r.phone.SaveTask(model.Task{Title: "Phone's own"}); err != nil {
		t.Fatal(err)
	}
	res0, err := r.desk.DB().Exec(`INSERT INTO projects (name) VALUES ('School')`)
	if err != nil {
		t.Fatal(err)
	}
	projectID, _ := res0.LastInsertId()
	task, err := r.desk.SaveTask(model.Task{Title: "Essay"})
	if err != nil {
		t.Fatal(err)
	}
	r.desk.DB().Exec(`UPDATE tasks SET project_id = ? WHERE id = ?`, projectID, task.ID)
	sub, err := r.desk.SaveSubtask(model.Subtask{TaskID: task.ID, Title: "Outline"})
	if err != nil {
		t.Fatal(err)
	}

	res := r.sync(t)
	if res.Pulled == 0 || res.Pushed == 0 {
		t.Fatalf("first sync %+v", res)
	}
	taskUID := uidOf(t, r.desk, "tasks", task.ID)
	phoneTask := idOf(t, r.phone, "tasks", taskUID)
	if phoneTask == task.ID {
		t.Fatal("the ids happen to match: the test proves nothing")
	}
	var subTask, projectOf int64
	r.phone.DB().QueryRow(`SELECT task_id FROM subtasks WHERE uid = ?`, uidOf(t, r.desk, "subtasks", sub.ID)).Scan(&subTask)
	r.phone.DB().QueryRow(`SELECT project_id FROM tasks WHERE id = ?`, phoneTask).Scan(&projectOf)
	if subTask != phoneTask || projectOf != idOf(t, r.phone, "projects", uidOf(t, r.desk, "projects", projectID)) {
		t.Fatalf("references: subtask's task %d (want %d), task's project %d", subTask, phoneTask, projectOf)
	}
	if got := taskTitles(t, r.desk); len(got) != 2 {
		t.Fatalf("the desktop has %v", got)
	}
	if len(r.applied) == 0 {
		t.Fatal("the desktop wasn't told the phone's changes")
	}

	// An edit on the phone reaches the desktop; nothing echoes back.
	r.phone.DB().Exec(`UPDATE tasks SET title = 'Essay draft' WHERE uid = ?`, taskUID)
	res = r.sync(t)
	if taskTitles(t, r.desk)[taskUID] != "Essay draft" || res.Pushed != 1 {
		t.Fatalf("after the phone's edit: %v, %+v", taskTitles(t, r.desk), res)
	}
	if res = r.sync(t); res.Pulled != 0 || res.Pushed != 0 {
		t.Fatalf("an idle sync moved %+v", res)
	}
}

// Both edit the same task apart: the later edit wins on both.
func TestLaterEditWins(t *testing.T) {
	r := paired(t)
	task, _ := r.desk.SaveTask(model.Task{Title: "Essay"})
	r.sync(t)
	uid := uidOf(t, r.desk, "tasks", task.ID)

	r.desk.DB().Exec(`UPDATE tasks SET title = 'desktop' WHERE uid = ?`, uid)
	time.Sleep(5 * time.Millisecond)
	r.phone.DB().Exec(`UPDATE tasks SET title = 'phone, later' WHERE uid = ?`, uid)
	r.sync(t)
	if d, p := taskTitles(t, r.desk)[uid], taskTitles(t, r.phone)[uid]; d != "phone, later" || p != "phone, later" {
		t.Fatalf("desktop %q, phone %q", d, p)
	}

	r.phone.DB().Exec(`UPDATE tasks SET title = 'phone' WHERE uid = ?`, uid)
	time.Sleep(5 * time.Millisecond)
	r.desk.DB().Exec(`UPDATE tasks SET title = 'desktop, later' WHERE uid = ?`, uid)
	r.sync(t)
	if d, p := taskTitles(t, r.desk)[uid], taskTitles(t, r.phone)[uid]; d != "desktop, later" || p != "desktop, later" {
		t.Fatalf("desktop %q, phone %q", d, p)
	}
}

// A delete beats an edit, whichever came later and wherever it was made.
func TestDeleteBeatsEdit(t *testing.T) {
	for _, deleter := range []string{"desktop", "phone"} {
		t.Run(deleter, func(t *testing.T) {
			r := paired(t)
			task, _ := r.desk.SaveTask(model.Task{Title: "Essay"})
			r.sync(t)
			uid := uidOf(t, r.desk, "tasks", task.ID)
			del, edit := r.desk, r.phone
			if deleter == "phone" {
				del, edit = r.phone, r.desk
			}
			del.DB().Exec(`DELETE FROM tasks WHERE uid = ?`, uid)
			time.Sleep(5 * time.Millisecond)
			edit.DB().Exec(`UPDATE tasks SET title = 'edited later' WHERE uid = ?`, uid)
			r.sync(t)
			r.sync(t)
			if _, ok := taskTitles(t, r.desk)[uid]; ok {
				t.Fatal("still on the desktop")
			}
			if _, ok := taskTitles(t, r.phone)[uid]; ok {
				t.Fatal("still on the phone")
			}
		})
	}
}

// Notes, schedules and settings are the desktop's: the phone takes them
// as they are, and its own changes to them don't go back.
func TestDesktopOnlyTables(t *testing.T) {
	r := paired(t)
	n, err := r.desk.AddNote(model.Note{Title: "Ideas", Body: "one", CreatedAt: time.Now(), UpdatedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	st := model.DefaultSettings()
	st.FocusMin = 50
	if err := r.desk.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	r.sync(t)
	if got, _ := r.phone.Settings(); got.FocusMin != 50 {
		t.Fatalf("the phone's focus length %d", got.FocusMin)
	}
	uid := uidOf(t, r.desk, "notes", n.ID)
	var body string
	r.phone.DB().QueryRow(`SELECT body FROM notes WHERE uid = ?`, uid).Scan(&body)
	if body != "one" {
		t.Fatalf("the note on the phone: %q", body)
	}

	// The phone changes them anyway (later): nothing goes back, and the
	// desktop's next change overwrites them.
	time.Sleep(5 * time.Millisecond)
	r.phone.DB().Exec(`UPDATE notes SET body = 'phone' WHERE uid = ?`, uid)
	ps, _ := r.phone.Settings()
	ps.FocusMin = 10
	r.phone.SaveSettings(ps)
	r.sync(t)
	r.desk.DB().QueryRow(`SELECT body FROM notes WHERE uid = ?`, uid).Scan(&body)
	if got, _ := r.desk.Settings(); body != "one" || got.FocusMin != 50 {
		t.Fatalf("the desktop took the phone's: note %q, focus %d", body, got.FocusMin)
	}
	r.desk.DB().Exec(`UPDATE notes SET body = 'two' WHERE uid = ?`, uid)
	r.sync(t)
	r.phone.DB().QueryRow(`SELECT body FROM notes WHERE uid = ?`, uid).Scan(&body)
	if body != "two" {
		t.Fatalf("the phone kept its own note: %q", body)
	}
}

// A session made on the phone reaches the desktop as the phone's, with
// its task.
func TestSessionKeepsItsDevice(t *testing.T) {
	r := paired(t)
	task, _ := r.phone.SaveTask(model.Task{Title: "Essay"})
	f, err := r.phone.StartFocusSession(model.FocusSession{TaskID: task.ID, Kind: model.PhaseFocus, PlannedSec: 1500, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	r.sync(t)
	phoneSelf, _ := r.phone.Self()
	var dev string
	var taskID int64
	err = r.desk.DB().QueryRow(`SELECT device_id, task_id FROM focus_sessions WHERE uid = ?`, uidOf(t, r.phone, "focus_sessions", f.ID)).Scan(&dev, &taskID)
	if err != nil || dev != phoneSelf.ID || taskID != idOf(t, r.desk, "tasks", uidOf(t, r.phone, "tasks", task.ID)) {
		t.Fatalf("on the desktop: device %q task %d, %v", dev, taskID, err)
	}
}

// A device whose clock runs ahead: its change is stamped in the future;
// a change made after it on the other device must still count as later.
func TestClockAheadKeepsOrder(t *testing.T) {
	r := paired(t)
	task, _ := r.desk.SaveTask(model.Task{Title: "Essay"})
	r.sync(t)
	uid := uidOf(t, r.desk, "tasks", task.ID)

	ahead := time.Now().Add(time.Hour).UnixMilli()
	r.phone.DB().Exec(`UPDATE sync_clock SET floor = ?`, ahead) // the phone's clock, an hour fast
	r.phone.DB().Exec(`UPDATE tasks SET title = 'phone (fast clock)' WHERE uid = ?`, uid)
	r.sync(t)
	r.desk.DB().Exec(`UPDATE tasks SET title = 'desktop, after' WHERE uid = ?`, uid)
	r.sync(t)
	if d, p := taskTitles(t, r.desk)[uid], taskTitles(t, r.phone)[uid]; d != "desktop, after" || p != "desktop, after" {
		t.Fatalf("desktop %q, phone %q", d, p)
	}
}

// More than a page: it all arrives, a child before its parent's later
// change included.
func TestManyChanges(t *testing.T) {
	r := paired(t)
	tx, _ := r.desk.DB().Begin()
	for i := range 1200 {
		tx.Exec(`INSERT INTO tasks (title, created_at) VALUES (?, 1)`, fmt.Sprint("task ", i))
	}
	tx.Commit()
	first, _ := r.desk.SaveTask(model.Task{Title: "parent"})
	r.desk.SaveSubtask(model.Subtask{TaskID: first.ID, Title: "child"})
	r.desk.DB().Exec(`UPDATE tasks SET title = 'parent, edited' WHERE id = ?`, first.ID) // now after its child in the log
	res := r.sync(t)
	if got := len(taskTitles(t, r.phone)); got != 1201 || res.Pulled != 1202 {
		t.Fatalf("the phone has %d tasks, pulled %d", got, res.Pulled)
	}
	var n int
	r.phone.DB().QueryRow(`SELECT COUNT(*) FROM subtasks`).Scan(&n)
	if n != 1 {
		t.Fatal("the subtask was lost")
	}
}

// A session running on the desktop, synced to the phone, isn't the
// phone's to repair: its startup repair (for its own crashes) leaves it.
func TestRepairLeavesTheOtherDevicesSessions(t *testing.T) {
	r := paired(t)
	f, err := r.desk.StartFocusSession(model.FocusSession{Kind: model.PhaseFocus, PlannedSec: 1500, StartedAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.desk.StartTimeEntry(model.TimeEntry{Source: model.EntryPomodoro, SourceID: f.ID, Start: time.Now()}); err != nil {
		t.Fatal(err)
	}
	r.sync(t)
	open, err := r.phone.OpenFocusSessions()
	if err != nil || len(open) != 0 {
		t.Fatalf("the phone counts the desktop's session as its own: %+v %v", open, err)
	}
	if n, err := r.phone.CloseDanglingTimeEntries(); err != nil || n != 0 {
		t.Fatalf("the phone closed %d of the desktop's entries: %v", n, err)
	}
	if open, _ := r.desk.OpenFocusSessions(); len(open) != 1 {
		t.Fatal("the desktop lost sight of its own session")
	}
}

// App use goes both ways, by device: each side keeps the other's, each
// day replaced as it grows, and only from the last day sent on.
func TestUsageBothWays(t *testing.T) {
	r := paired(t)
	r.phone.RecordAppUsage(map[string]map[string]int{"2026-11-28": {"com.video": 600}, "2026-11-29": {"com.video": 60}},
		map[string]string{"com.video": "Video"}, nil)
	r.desk.AddAppUsage("2026-11-29", map[string]int{"code.exe": 3600})
	res := r.sync(t)
	if res.UsagePushed != 2 || res.UsagePulled != 1 {
		t.Fatalf("first sync %+v", res)
	}
	phoneSelf, _ := r.phone.Self()
	deskSelf, _ := r.desk.Self()
	secs := func(st *store.Store, dev, day, app string) (n int, label string) {
		t.Helper()
		st.DB().QueryRow(`SELECT seconds, label FROM device_app_usage WHERE device_id = ? AND day = ? AND app = ?`, dev, day, app).Scan(&n, &label)
		return
	}
	if n, l := secs(r.desk, phoneSelf.ID, "2026-11-29", "com.video"); n != 60 || l != "Video" {
		t.Fatalf("the desktop has the phone's day as %d %q", n, l)
	}
	if n, _ := secs(r.phone, deskSelf.ID, "2026-11-29", "code.exe"); n != 3600 {
		t.Fatalf("the phone has the desktop's day as %d", n)
	}

	// Today grows on the phone: sent again, replacing; yesterday isn't.
	r.phone.RecordAppUsage(map[string]map[string]int{"2026-11-29": {"com.video": 240}}, nil, nil)
	res = r.sync(t)
	if res.UsagePushed != 1 {
		t.Fatalf("resent %d rows, want only today's", res.UsagePushed)
	}
	if n, _ := secs(r.desk, phoneSelf.ID, "2026-11-29", "com.video"); n != 300 {
		t.Fatalf("today on the desktop: %d, want 300", n)
	}
	if n, _ := secs(r.desk, phoneSelf.ID, "2026-11-28", "com.video"); n != 600 {
		t.Fatalf("yesterday on the desktop: %d", n)
	}
}

// Found on the network: the paired desktop's new address is tried first
// (and works); another device's announcement changes nothing.
func TestFoundOnTheNetwork(t *testing.T) {
	r := paired(t)
	desk, _ := r.desk.Self()
	// The address it was paired at changes: only a dead one is known.
	r.phone.DB().Exec(`UPDATE devices SET addrs = '127.0.0.1:1' WHERE self = 0`)
	if _, err := r.cl.Sync(context.Background()); err == nil {
		t.Fatal("synced at a dead address")
	}
	if ok, err := r.cl.Found("someone-else", "10.0.0.9:1"); ok || err != nil {
		t.Fatalf("another device: %v %v", ok, err)
	}
	if ok, err := r.cl.Found(desk.ID, r.addr); !ok || err != nil {
		t.Fatalf("the paired desktop: %v %v", ok, err)
	}
	var addrs string
	r.phone.DB().QueryRow(`SELECT addrs FROM devices WHERE self = 0`).Scan(&addrs)
	if addrs != r.addr+",127.0.0.1:1" {
		t.Fatalf("addresses %q", addrs)
	}
	r.sync(t)
}

// The desktop announces itself where the network allows multicast.
func TestAnnounce(t *testing.T) {
	a, err := announce(strings.Repeat("a", 32), "Home PC", 47613, []net.IP{net.IPv4(192, 168, 1, 20)})
	if err != nil {
		t.Skipf("no multicast here: %v", err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	var none *Announcer
	if none.Close() != nil {
		t.Fatal("closing nothing failed")
	}
}

// Back on the Wi-Fi, an address that no longer answers (it takes the
// connection and says nothing) doesn't hold sync up: the addresses are
// tried at once. The desktop's reply says where it is now, and that's
// kept; a link-local address found on the network isn't.
func TestStaleAddress(t *testing.T) {
	r := paired(t)
	r.srv.Addrs = func() []string { return []string{r.addr, "192.168.1.20:47613", "[fe80::1]:47613"} }
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	go func() {
		for {
			c, err := silent.Accept()
			if err != nil {
				return
			}
			defer c.Close() // held open, never answered
		}
	}()
	r.phone.DB().Exec(`UPDATE devices SET addrs = ? WHERE self = 0`, silent.Addr().String()+",127.0.0.1:1,"+r.addr)
	start := time.Now()
	r.sync(t)
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("sync took %v", d)
	}
	addrs := func() string {
		var a string
		r.phone.DB().QueryRow(`SELECT addrs FROM devices WHERE self = 0`).Scan(&a)
		return a
	}
	if got := addrs(); got != r.addr+",192.168.1.20:47613" {
		t.Fatalf("addresses %q", got)
	}
	desk, _ := r.desk.Self()
	if ok, err := r.cl.Found(desk.ID, "[fe80::2]:47613"); !ok || err != nil || addrs() != r.addr+",192.168.1.20:47613" {
		t.Fatalf("a link-local address: %v %v %q", ok, err, addrs())
	}
}

// A change that can never be written here (it breaks a rule of this
// database: a task without a title) is left out, and the rest of the
// batch is written: it doesn't hold up every sync after it.
func TestUnwritableChangeLeftOut(t *testing.T) {
	src := openStore(t, "Home PC", store.DeviceWindows)
	good, _ := src.SaveTask(model.Task{Title: "Good"})
	bad, _ := src.SaveTask(model.Task{Title: "Bad"})
	recGood, err := export(src.DB(), mustTable(t, "tasks"), uidOf(t, src, "tasks", good.ID))
	if err != nil {
		t.Fatal(err)
	}
	recBad, err := export(src.DB(), mustTable(t, "tasks"), uidOf(t, src, "tasks", bad.ID))
	if err != nil {
		t.Fatal(err)
	}
	recBad.Row["title"] = nil // NOT NULL here

	dst := openStore(t, "Pixel 8", store.DeviceAndroid)
	touched, err := applyAll(dst.DB(), []Record{recBad, recGood}, true)
	if err != nil {
		t.Fatalf("the batch failed: %v", err)
	}
	titles := taskTitles(t, dst)
	if len(titles) != 1 || titles[recGood.UID] != "Good" || len(touched) != 1 {
		t.Fatalf("written %v, touched %v", titles, touched)
	}
	if st, _ := ReadStatus(dst); len(st.Rejected) != 1 || st.Rejected[0].UID != recBad.UID || st.Rejected[0].Table != "tasks" {
		t.Fatalf("kept as left out: %+v", st.Rejected)
	}
	if !transient(errors.New("database is locked (5) (SQLITE_BUSY)")) || transient(errors.New("NOT NULL constraint failed: tasks.title")) {
		t.Fatal("transient errors told apart wrongly")
	}
}

// A change whose error ends the whole transaction (SQLite does that for
// some errors; a trigger stands in for them here) used to fail every sync
// with "no such savepoint: rec". It is left out and the rest written.
func TestChangeEndingTheTransactionLeftOut(t *testing.T) {
	src := openStore(t, "Home PC", store.DeviceWindows)
	var recs []Record
	for _, title := range []string{"One", "Bad", "Two"} {
		tk, _ := src.SaveTask(model.Task{Title: title})
		r, err := export(src.DB(), mustTable(t, "tasks"), uidOf(t, src, "tasks", tk.ID))
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, r)
	}
	dst := openStore(t, "Pixel 8", store.DeviceAndroid)
	if _, err := dst.DB().Exec(`CREATE TEMP TRIGGER ends_it BEFORE INSERT ON tasks WHEN NEW.title = 'Bad'
		BEGIN SELECT RAISE(ROLLBACK, 'gone'); END`); err != nil {
		t.Fatal(err)
	}
	touched, err := applyAll(dst.DB(), recs, true)
	if err != nil {
		t.Fatalf("the batch failed: %v", err)
	}
	titles := taskTitles(t, dst)
	if len(titles) != 2 || titles[recs[0].UID] != "One" || titles[recs[2].UID] != "Two" || len(touched) != 1 {
		t.Fatalf("written %v, touched %v", titles, touched)
	}
	if st, _ := ReadStatus(dst); len(st.Rejected) != 1 || st.Rejected[0].UID != recs[1].UID || st.Rejected[0].Err == "" {
		t.Fatalf("kept as left out: %+v", st.Rejected)
	}
}

// The desktop's data restored from a backup: its change log has a new
// name, and what it had of the phone's since the backup is gone. The phone
// reads its log again from the start and sends all of its own again.
func TestDesktopRestoredSyncsAgain(t *testing.T) {
	r := paired(t)
	r.sync(t) // the desktop's log's name, kept
	mine, _ := r.phone.SaveTask(model.Task{Title: "From the phone"})
	r.sync(t)
	uid := uidOf(t, r.phone, "tasks", mine.ID)
	if taskTitles(t, r.desk)[uid] == "" {
		t.Fatal("the phone's task didn't reach the desktop")
	}
	// The restore: the phone's task gone from the desktop, log and all.
	r.desk.DB().Exec(`DELETE FROM tasks WHERE uid = ?`, uid)
	r.desk.DB().Exec(`DELETE FROM sync_changes WHERE uid = ?`, uid)
	if err := ResetEpoch(r.desk); err != nil {
		t.Fatal(err)
	}
	r.desk.SaveTask(model.Task{Title: "After the restore"})
	r.sync(t)
	titles := taskTitles(t, r.desk)
	if titles[uid] != "From the phone" {
		t.Fatalf("the phone's task wasn't sent again: %v", titles)
	}
	found := false
	for _, title := range taskTitles(t, r.phone) {
		found = found || title == "After the restore"
	}
	if !found {
		t.Fatal("the desktop's task since the restore didn't reach the phone")
	}
}

// The phone's place in the desktop's change log past its end (the log
// went back, by a restore the phone wasn't told of): it reads it again
// from the start, rather than wait for the log to get there.
func TestDesktopLogBehindPhone(t *testing.T) {
	r := paired(t)
	r.sync(t)
	r.phone.DB().Exec(`UPDATE devices SET pulled_seq = 1000000 WHERE self = 0`)
	r.desk.SaveTask(model.Task{Title: "New on the desktop"})
	r.sync(t)
	found := false
	for _, title := range taskTitles(t, r.phone) {
		found = found || title == "New on the desktop"
	}
	if !found {
		t.Fatal("the desktop's new task didn't reach the phone")
	}
}

// The desktop answering with another certificate than the one paired
// with: not "can't reach" (which trying again mends) but pair again. The
// failure shows beside the last sync until a sync works.
func TestDesktopChangedIdentity(t *testing.T) {
	r := paired(t)
	var fp string
	r.phone.DB().QueryRow(`SELECT cert_sha256 FROM devices WHERE self = 0`).Scan(&fp)
	r.phone.DB().Exec(`UPDATE devices SET cert_sha256 = ? WHERE self = 0`, strings.Repeat("ab", 32))
	if _, err := r.cl.Sync(context.Background()); !errors.Is(err, ErrDesktopChanged) {
		t.Fatalf("err %v, want ErrDesktopChanged", err)
	}
	if st, _ := ReadStatus(r.phone); st.LastError != ErrDesktopChanged.Error() || st.ErrorAt.IsZero() {
		t.Fatalf("status %+v", st)
	}
	r.phone.DB().Exec(`UPDATE devices SET cert_sha256 = ? WHERE self = 0`, fp)
	r.sync(t)
	if st, _ := ReadStatus(r.phone); st.LastError != "" {
		t.Fatalf("still failed after a sync that worked: %q", st.LastError)
	}
}

// A failure serving the phone is kept on the desktop until the phone is
// served again.
func TestServerErrorShownUntilServed(t *testing.T) {
	r := paired(t)
	r.srv.NoteError("reading its changes: disk full")
	if st, _ := ReadStatus(r.desk); st.LastError != "reading its changes: disk full" {
		t.Fatalf("status %+v", st)
	}
	r.sync(t)
	if st, _ := ReadStatus(r.desk); st.LastError != "" {
		t.Fatalf("still failed after serving the phone: %q", st.LastError)
	}
}

func mustTable(t *testing.T, name string) table {
	t.Helper()
	tb, ok := tableNamed(name)
	if !ok {
		t.Fatalf("no table %s", name)
	}
	return tb
}

func TestLocalPeersOnly(t *testing.T) {
	_, lan6, _ := net.ParseCIDR("2a01:e0a:1:2::/64")
	nets := []*net.IPNet{lan6}
	for ip, want := range map[string]bool{
		"127.0.0.1":          true,
		"192.168.1.20":       true,
		"10.0.0.5":           true,
		"172.20.1.1":         true,
		"169.254.10.1":       true,
		"::1":                true,
		"fe80::1":            true,
		"fd12::5":            true,
		"::ffff:192.168.1.9": true,
		"2a01:e0a:1:2::99":   true,  // global, but on this computer's subnet
		"8.8.8.8":            false, // the internet
		"100.64.1.1":         false,
		"2001:db8::1":        false,
	} {
		if got := localIP(net.ParseIP(ip), nets); got != want {
			t.Errorf("localIP(%s) = %v, want %v", ip, got, want)
		}
	}
}

func TestGuardLimitsConnections(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := guard(l, 1, nil)
	defer g.Close()
	accepted := make(chan net.Conn, 2)
	go func() {
		for {
			c, err := g.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()
	for range 2 {
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	first := <-accepted
	select {
	case <-accepted:
		t.Fatal("a second connection was taken while the only slot was held")
	case <-time.After(200 * time.Millisecond):
	}
	first.Close()
	select {
	case c := <-accepted:
		c.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("the slot wasn't given back")
	}
}

// A connection that finds every slot in use waits a while, then is
// closed, and the server is told: it doesn't wait on unseen.
func TestGuardTurnsAwayWhenFull(t *testing.T) {
	old := slotWait
	slotWait = 50 * time.Millisecond
	t.Cleanup(func() { slotWait = old })
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	full := make(chan struct{}, 4)
	g := guard(l, 1, func() { full <- struct{}{} })
	defer g.Close()
	go func() {
		for {
			if _, err := g.Accept(); err != nil {
				return
			}
		}
	}()
	held, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	second, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	select {
	case <-full:
	case <-time.After(2 * time.Second):
		t.Fatal("not told every connection was in use")
	}
	second.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := second.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the connection turned away wasn't closed: %v", err)
	}
}

// The desktop on another of its ports (its own was taken as it started):
// the phone, finding nothing where it was, tries the host on each, syncs,
// and keeps where it found it. Paired still: nothing to do again.
func TestDesktopOnAnotherPort(t *testing.T) {
	r := paired(t)
	_, port, _ := net.SplitHostPort(r.addr)
	p, _ := strconv.Atoi(port)
	old := Ports
	Ports = []int{1, p} // the desktop's ports: the first answers nothing
	t.Cleanup(func() { Ports = old })
	r.phone.DB().Exec(`UPDATE devices SET addrs = '127.0.0.1:2' WHERE self = 0`) // its old port
	r.sync(t)
	var addrs string
	r.phone.DB().QueryRow(`SELECT addrs FROM devices WHERE self = 0`).Scan(&addrs)
	if !strings.HasPrefix(addrs, r.addr) {
		t.Fatalf("kept %q, want %s first", addrs, r.addr)
	}
	// Nowhere at all: unreachable, as before.
	r.srv.Close()
	if _, err := r.cl.Sync(context.Background()); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("err %v", err)
	}
}
