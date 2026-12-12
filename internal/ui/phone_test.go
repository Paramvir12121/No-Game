package ui

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/store"
	"nogame/internal/syncer"
)

// Settings › Devices: no phone at first; Pair a phone
// shows the QR code, copies the code; a phone pairing with it (the user
// saying yes) is listed with when it synced, and can be unpaired.
func TestPairAPhone(t *testing.T) {
	oldPort, oldAddrs := app.SyncPort, app.SyncAddrs
	app.SyncPort = 0
	app.SyncAddrs = func(port int) []string { return []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(port))} }
	t.Cleanup(func() { app.SyncPort, app.SyncAddrs = oldPort, oldAddrs })

	u := newTestUI(t)
	u.Show()
	p := u.settings
	if !strings.Contains(labelsText(p.phone.list), "No phone paired") {
		t.Fatalf("at first: %q", labelsText(p.phone.list))
	}
	asked := ""
	p.phone.confirm = func(name string) bool { asked = name; return true }

	if !strings.Contains(labelsText(p.phone.track), "No phone paired") {
		t.Fatalf("tracking at first: %q", labelsText(p.phone.track))
	}
	p.tabs.SelectIndex(tabDevices)
	test.Tap(findButton(t, p.root, "Pair a phone…"))
	top := u.w.Canvas().Overlays().Top()
	if top == nil || len(deepFind[*canvas.Image](top)) == 0 {
		t.Fatal("no pairing dialog with its code")
	}
	test.Tap(dialogButton(t, u, "Copy the code instead"))
	invite := u.a.Clipboard().Content()
	if _, err := syncer.ParseInvite(invite); err != nil {
		t.Fatalf("the copied code %q: %v", invite, err)
	}

	// A phone pairs with it.
	pst, err := store.Open(t.TempDir() + "/phone.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pst.Close() })
	pst.SetSelf("Pixel 8", store.DeviceAndroid)
	cl, err := syncer.NewClient(pst, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := cl.Pair(ctx, invite); err != nil {
		t.Fatal(err)
	}
	if asked != "Pixel 8" {
		t.Fatalf("asked about %q", asked)
	}
	if _, err := cl.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	p.phone.refresh()
	if got := labelsText(p.phone.list); !strings.Contains(got, "Pixel 8") || !strings.Contains(got, "synced just now") {
		t.Fatalf("listed: %q", got)
	}
	test.Tap(dialogButton(t, u, "Close")) // the pairing dialog

	// The phone's screen time comes with its next sync: Phone app
	// tracking sums it up, and Stats shows it.
	today := time.Now().Format("2006-01-02")
	pst.AddAppUsage(today, map[string]int{"com.google.android.youtube": 3600})
	pst.SetAppLabels(map[string]string{"com.google.android.youtube": "YouTube"})
	pst.GuessPhoneAppCategory("com.google.android.youtube", "distracting")
	if _, err := cl.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	p.phone.refresh()
	if got := labelsText(p.phone.track); !strings.Contains(got, "Today: 1h 00m on the phone") || !strings.Contains(got, "YouTube") {
		t.Fatalf("phone tracking: %q", got)
	}
	// Its apps are listed with their categories (the phone's guess), and
	// one chosen here goes to the phone with the next sync.
	sels := deepFind[*widget.Select](p.phone.apps)
	if got := labelsText(p.phone.apps); !strings.Contains(got, "YouTube") || len(sels) != 1 || sels[0].Selected != "Distracting" {
		t.Fatalf("phone apps: %q, %d pickers", got, len(sels))
	}
	sels[0].SetSelected("Productive")
	if _, err := cl.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if cs, _ := pst.PhoneAppCategories(); len(cs) != 1 || cs[0].Category != "productive" {
		t.Fatalf("the phone has %+v", cs)
	}
	u.stats.refresh()
	if !u.stats.phone.Visible() || !strings.Contains(u.stats.phoneT.value.Text, "1h") {
		t.Fatalf("stats: shown %v, %q", u.stats.phone.Visible(), u.stats.phoneT.value.Text)
	}

	test.Tap(findButton(t, p.phone.list, "Unpair"))
	test.Tap(dialogButton(t, u, "Yes"))
	if !strings.Contains(labelsText(p.phone.list), "No phone paired") {
		t.Fatalf("after unpairing: %q", labelsText(p.phone.list))
	}
	if _, err := cl.Sync(ctx); err == nil {
		t.Fatal("the unpaired phone synced")
	}
}

func TestLastSync(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.Local)
	for at, want := range map[time.Time]string{
		{}:                         "not synced yet",
		now.Add(-20 * time.Second): "synced just now",
		now.Add(-5 * time.Minute):  "synced 5 min ago",
		now.Add(-3 * time.Hour):    "synced 3 h ago",
		now.AddDate(0, 0, -3):      "synced Nov 26",
	} {
		if got := lastSync(at, now); got != want {
			t.Errorf("%v: %q, want %q", at, got, want)
		}
	}
}

func TestQRImage(t *testing.T) {
	img, err := qrImage(`{"v":1,"id":"x"}`)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	if b.Dx() != b.Dy() || b.Dx() < 100 {
		t.Fatalf("size %v", b)
	}
}

// findButton is the button showing text under o.
func findButton(t *testing.T, o fyne.CanvasObject, text string) *kbButton {
	t.Helper()
	for _, b := range deepFind[*kbButton](o) {
		if b.Text == text {
			return b
		}
	}
	t.Fatalf("no %q button", text)
	return nil
}

func TestSyncProblems(t *testing.T) {
	now := time.Date(2026, 12, 12, 18, 0, 0, 0, time.Local)
	if got := syncProblems(syncer.Status{}, now); len(got) != 0 {
		t.Fatalf("nothing wrong, yet %q", got)
	}
	st := syncer.Status{
		LastError: "reading its changes: disk full",
		ErrorAt:   time.Date(2026, 12, 12, 9, 5, 0, 0, time.Local),
		Rejected: []syncer.Reject{
			{At: now.Add(-8 * 24 * time.Hour).Unix(), Table: "tasks"}, // too old to mention
			{At: now.Add(-time.Hour).Unix(), Table: "tasks"},
			{At: now.Add(-time.Minute).Unix(), Table: "notes"},
		},
	}
	got := syncProblems(st, now)
	if len(got) != 2 || got[0] != "Sync failed at 09:05: reading its changes: disk full." ||
		!strings.HasPrefix(got[1], "This week, 2 changes from the phone couldn't be saved") {
		t.Fatalf("%q", got)
	}
	st.ErrorAt = st.ErrorAt.AddDate(0, 0, -1)
	if got := syncProblems(st, now); !strings.HasPrefix(got[0], "Sync failed at Dec 11, 09:05:") {
		t.Fatalf("%q", got[0])
	}
}
