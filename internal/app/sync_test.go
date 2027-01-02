package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"testing"
	"time"

	"nogame/internal/platform"
	"nogame/internal/store"
	"nogame/internal/syncer"
)

// The desktop and the phone, as services: the desktop pairs the phone
// (its user saying yes), serves it, and each sync shows on the other: a
// task, and the desktop's timer lengths, which the phone's timer takes.
func TestDesktopAndPhoneSync(t *testing.T) {
	old := SyncPort
	SyncPort = 0 // any free port
	t.Cleanup(func() { SyncPort = old })

	desk := newEnv(t)
	pst, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pst.Close() })
	phone, err := New(Options{Store: pst, Controller: platform.NewFake(), Companion: true, DeviceName: "Pixel 8"})
	if err != nil {
		t.Fatal(err)
	}
	var events []EventKind
	phone.Subscribe(func(e Event) { events = append(events, e.Kind) })

	asked := ""
	invite, err := desk.s.PairPhone(func(name, kind string) bool { asked = name + "/" + kind; return true })
	if err != nil && desk.s.sync.ln == nil {
		t.Fatal(err)
	}
	t.Cleanup(desk.s.stopSyncServer)
	// The test's own address: localhost, on the port the server got.
	var inv syncer.Invite
	if invite != "" {
		json.Unmarshal([]byte(invite), &inv)
	} else { // no local network here: make the invite by hand
		srv := desk.s.sync.server
		if inv, err = srv.StartPairing(nil); err != nil {
			t.Fatal(err)
		}
	}
	inv.Addrs = []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(desk.s.sync.port))}
	b, _ := json.Marshal(inv)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	d, err := phone.PairWithDesktop(ctx, string(b))
	if err != nil {
		t.Fatal(err)
	}
	if asked != "Pixel 8/android" || d.Kind == store.DeviceAndroid {
		t.Fatalf("asked %q, paired with %+v", asked, d)
	}
	if peers, _ := desk.s.PairedDevices(); len(peers) != 1 || peers[0].Name != "Pixel 8" {
		t.Fatalf("the desktop's paired devices: %+v", peers)
	}

	if _, err := desk.s.QuickAdd("Essay"); err != nil {
		t.Fatal(err)
	}
	set := desk.s.Settings()
	set.FocusMin = 50
	desk.s.setMu.Lock()
	err = desk.s.applySettings(set)
	desk.s.setMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := phone.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	items, _ := phone.Checklist()
	found := false
	for _, it := range items {
		found = found || it.Task.Title == "Essay"
	}
	if !found {
		t.Fatalf("the desktop's task isn't on the phone: %+v", items)
	}
	if phone.Settings().FocusMin != 50 {
		t.Fatalf("the phone's focus length: %d", phone.Settings().FocusMin)
	}
	phone.FocusStart(0)
	if p := phone.Focus().Planned; p != 50*time.Minute {
		t.Fatalf("the phone's timer took %v, not the desktop's 50 min", p)
	}
	saw := map[EventKind]bool{}
	for _, k := range events {
		saw[k] = true
	}
	if !saw[EvTasks] || !saw[EvSettings] {
		t.Fatalf("the phone's screens weren't told: %v", events)
	}

	// The phone's session reaches the desktop as the phone's.
	phone.FocusStop("", "")
	if _, err := phone.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	self, _ := pst.Self()
	desk.st.DB().QueryRow(`SELECT COUNT(*) FROM focus_sessions WHERE device_id = ?`, self.ID).Scan(&n)
	if n != 1 {
		t.Fatalf("the desktop has %d of the phone's sessions", n)
	}

	// Unpaired: the phone can't sync any more.
	peers, _ := desk.s.PairedDevices()
	if err := desk.s.Unpair(peers[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := phone.SyncNow(ctx); err == nil {
		t.Fatal("an unpaired phone synced")
	}
}

// A session started by the phone's command says so; one started here
// after it doesn't.
func TestStartedBy(t *testing.T) {
	e := newEnv(t)
	if err := e.s.TimerCommand(CmdStart, 0, "Pixel 8"); err != nil {
		t.Fatal(err)
	}
	if e.s.StartedBy() != "Pixel 8" || e.s.TimerView(e.now).StartedBy != "Pixel 8" {
		t.Fatalf("started by %q", e.s.StartedBy())
	}
	e.s.FocusStop("", "")
	if e.s.StartedBy() != "" {
		t.Fatal("named with nothing running")
	}
	e.s.FocusStart(0)
	if e.s.StartedBy() != "" {
		t.Fatalf("a session started here is named %q", e.s.StartedBy())
	}
}

// The other device's screen time: by day and by app, most used first,
// with names; a Windows program without one named from its file; the
// phones' pickups counted on the desktop.
func TestOtherDeviceUsage(t *testing.T) {
	e := newEnv(t)
	db := e.st.DB()
	today := e.now.Format("2006-01-02")
	yesterday := e.now.AddDate(0, 0, -1).Format("2006-01-02")
	for _, q := range []string{
		`INSERT INTO devices (id, name, kind) VALUES ('p1', 'Pixel', 'android'), ('w1', 'PC', 'windows')`,
		`INSERT INTO device_app_usage (device_id, day, app, label, seconds) VALUES
			('p1', '` + today + `', 'com.youtube', 'YouTube', 600),
			('p1', '` + yesterday + `', 'com.youtube', 'YouTube', 300),
			('p1', '` + today + `', 'com.chat', '', 900),
			('w1', '` + today + `', 'chrome.exe', '', 1200)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Exec(`INSERT INTO pickups (at) VALUES (?), (?)`, e.now.Add(-time.Minute).Unix(), e.now.AddDate(0, 0, -3).Unix())

	u, err := e.s.OtherDeviceUsage("android", e.now, 1)
	if err != nil {
		t.Fatal(err)
	}
	if u.TotalSec != 1500 || len(u.Apps) != 2 || u.Apps[0].Label != "com.chat" || u.Apps[1].Label != "YouTube" || u.Pickups != 1 || u.LastDay != today {
		t.Fatalf("today: %+v", u)
	}
	if u, _ = e.s.OtherDeviceUsage("android", e.now, 7); u.TotalSec != 1800 || len(u.Days) != 7 || u.Days[5].Sec != 300 || u.Pickups != 2 {
		t.Fatalf("week: %+v", u)
	}
	if u, _ = e.s.OtherDeviceUsage("windows", e.now, 1); u.TotalSec != 1200 || u.Apps[0].Label != "Chrome" || u.Pickups != 0 {
		t.Fatalf("the PC: %+v", u)
	}
}

// The sync port taken by another program: the desktop serves on another
// one, rather than not at all.
func TestSyncPortTaken(t *testing.T) {
	taken, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	old, oldPorts := SyncPort, syncer.Ports
	SyncPort, syncer.Ports = taken.Addr().(*net.TCPAddr).Port, nil // none of its others: any free port
	t.Cleanup(func() { SyncPort, syncer.Ports = old, oldPorts })
	e := newEnv(t)
	if err := e.s.startSyncServer(true); err != nil {
		t.Fatal(err)
	}
	defer e.s.stopSyncServer()
	e.s.sync.mu.Lock()
	port := e.s.sync.port
	e.s.sync.mu.Unlock()
	if port == 0 || port == SyncPort {
		t.Fatalf("serving on %d (the taken one is %d)", port, SyncPort)
	}
}

// The desktop keeps the port it served on: its own taken, it serves on
// the first free of syncer.Ports, and after a restart on that one again,
// even with its own free by then, so the paired phone finds it where it
// was.
func TestSyncPortKept(t *testing.T) {
	free := func() int {
		l, err := net.Listen("tcp", ":0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	taken, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	other := free()
	oldPort, oldPorts := SyncPort, syncer.Ports
	SyncPort, syncer.Ports = taken.Addr().(*net.TCPAddr).Port, []int{other}
	t.Cleanup(func() { SyncPort, syncer.Ports = oldPort, oldPorts })
	e := newEnv(t)
	port := func() int {
		if err := e.s.startSyncServer(true); err != nil {
			t.Fatal(err)
		}
		e.s.sync.mu.Lock()
		defer e.s.sync.mu.Unlock()
		return e.s.sync.port
	}
	if p := port(); p != other {
		t.Fatalf("serving on %d, want %d (the first free of the ports)", p, other)
	}
	e.s.stopSyncServer()
	taken.Close() // its own port free again
	if p := port(); p != other {
		t.Fatalf("after a restart serving on %d, want %d as before", p, other)
	}
	e.s.stopSyncServer()
}

// Stopped before it had begun to serve, the server lets go of its port
// all the same.
func TestSyncStoppedAtOnce(t *testing.T) {
	e := newEnv(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	e.s.sync.mu.Lock()
	e.s.sync.ln = ln // as startSyncServer leaves it, Serve not yet called
	e.s.sync.mu.Unlock()
	e.s.stopSyncServer()
	if err := ln.Close(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("still listening after the stop (%v)", err)
	}
}

// A sync server that stops by itself (its listening socket failed) is
// started again: the phone, paired, reaches it without pairing again.
func TestSyncServerRestarts(t *testing.T) {
	old := syncRetry
	syncRetry = 10 * time.Millisecond
	t.Cleanup(func() { syncRetry = old })
	e := newEnv(t)
	if _, err := e.st.DB().Exec(`INSERT INTO devices (id, name, kind, cert_sha256, paired_at) VALUES ('p1', 'Pixel', 'android', 'ab', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := e.s.startSyncServer(false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.s.stopSyncServer)
	e.s.sync.mu.Lock()
	ln := e.s.sync.ln
	e.s.sync.mu.Unlock()
	ln.Close() // as Windows may fail it
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.s.sync.mu.Lock()
		now, port := e.s.sync.ln, e.s.sync.port
		e.s.sync.mu.Unlock()
		if now != nil && now != ln {
			c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
			if err != nil {
				t.Fatalf("serving again, but not reachable: %v", err)
			}
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the sync server wasn't started again")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Stopped on purpose, it stays stopped.
	e.s.stopSyncServer()
	time.Sleep(100 * time.Millisecond)
	e.s.sync.mu.Lock()
	defer e.s.sync.mu.Unlock()
	if e.s.sync.ln != nil {
		t.Fatal("the sync server started again after being stopped")
	}
}
