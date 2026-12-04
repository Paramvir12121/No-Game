package ui

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/sound"
	"nogame/internal/store"
)

// newTestUI builds the whole UI on Fyne's software test driver.
func newTestUI(t *testing.T) *UI {
	t.Helper()
	u, _ := newTestUIStore(t)
	return u
}

// newTestUIStore is newTestUI that also hands back its database.
func newTestUIStore(t *testing.T) (*UI, *store.Store) {
	t.Helper()
	return newTestUIClock(t, nil)
}

// newTestUIAt is newTestUI with the service's clock stopped at at.
func newTestUIAt(t *testing.T, at time.Time) *UI {
	t.Helper()
	u, _ := newTestUIClock(t, func() time.Time { return at })
	return u
}

// newTestUIClock is newTestUIStore on the clock now (nil: the computer's).
func newTestUIClock(t *testing.T, now func() time.Time) (*UI, *store.Store) {
	t.Helper()
	a := test.NewTempApp(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	relaxProtection(t, st)
	svc, err := app.New(app.Options{Store: st, Controller: platform.NewFake(), DataDir: t.TempDir(), Now: now})
	if err != nil {
		t.Fatal(err)
	}
	testLook(t, svc)
	if _, err := svc.QuickAdd("Read chapter 4 #french !2 ~3 today 9pm"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveSchedule(model.Schedule{Title: "Study", DaysMask: model.AllDays, StartMin: 22 * 60, EndMin: 2 * 60,
		BlockListID: svc.Settings().FocusBlockListID, Enabled: true, Color: "#2a78d6"}, ""); err != nil {
		t.Fatal(err)
	}
	u := New(a, svc, assets.Icon, "test", nil)
	u.sound = &fakeSound{vol: map[string]float64{}} // never the real audio device
	u.music.setPlayer(newSilentPlayer())
	testTimers(t, u)
	return u, st
}

// testTimers makes the UI's timers run at once in a test (or never), so
// none is left to fire in a later test.
func testTimers(t *testing.T, u *UI) {
	// Notes save on each key.
	now := func(_ time.Duration, f func()) { f() }
	u.dash.noteEd.after, u.notes.ed.after, u.tips.after = now, now, now
	u.dash.flow.after = now // the Flow arrows' changes are asked about at once
	u.settings.after = now  // a number typed in the Tracking tab saves at once
	// "Saved" stays: its real timer would fire in a later test.
	u.settings.saved.after = func(time.Duration, func()) {}
	oldTick := confirmTick
	confirmTick = func(f func()) { f() } // countdowns (the password's 10 s, Flow's wait) at once
	t.Cleanup(func() { confirmTick = oldTick })
	never := func(time.Duration, func()) {} // "Saved" stays: tests read it
	u.dash.noteEd.fade, u.notes.ed.fade = never, never
}

// silentDevice is an audio device that plays nothing: the mixer is only
// read when a test reads it.
type silentDevice struct{}

func (silentDevice) Play() error { return nil }
func (silentDevice) Pause()      {}

func newSilentPlayer() *sound.Player {
	return sound.NewPlayerWith(func(string) ([]byte, error) { return nil, errors.New("no ambient sounds in tests") },
		func(io.Reader) (sound.Device, error) { return silentDevice{}, nil })
}

// TestAllPagesBuildAndFitTheWindow checks that no page asks for more
// width than a small screen has, even with long names of apps, websites,
// tasks and programs. A page that does makes Fyne grow the window past the
// screen, which cuts off the right of every page.
func TestAllPagesBuildAndFitTheWindow(t *testing.T) {
	u, st := newTestUIStore(t)
	u.visible = true
	apps, sites := map[string]int{}, map[string]int{}
	for i, n := range []string{"hellraiser-win64-shipping.exe", "needforspeedunbound.exe", "cyberpunk2077-launcher-helper.exe",
		"steamwebhelper.exe", "battle.net-launcher-updater.exe", "windowsterminal.exe", "code.exe"} {
		apps[n] = 3600 * (10 - i)
	}
	for i, n := range []string{"very-long-subdomain.example-website-name.com", "docs.someverylongproductname.io",
		"another.rather-long-domain-name.co.uk", "github.com", "youtube.com"} {
		sites[n] = 3000 * (10 - i)
	}
	for d := 0; d < 30; d++ {
		day := time.Now().AddDate(0, 0, -d).Format("2006-01-02")
		if err := st.AddAppUsage(day, apps); err != nil {
			t.Fatal(err)
		}
		if err := st.AddSiteUsage(day, sites); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := u.svc.QuickAdd("Finish the very long quarterly report on the restructuring of the regional distribution network today"); err != nil {
		t.Fatal(err)
	}
	u.showPage(pageLists)
	if err := u.lists.addRule(model.BlockRule{Kind: model.RuleExePath,
		Value: `C:\Program Files (x86)\Steam\steamapps\common\Some Game With A Long Name\Binaries\Win64\SomeGame-Win64-Shipping.exe`}); err != nil {
		t.Fatal(err)
	}
	// Saved, so the loop can leave the page (a list with changes not saved
	// asks first, and the page would stay).
	u.lists.save()

	names := []string{"dashboard", "tasks", "notes", "schedule", "lists", "stats", "settings"}
	for i, p := range u.pages {
		u.showPage(i)
		p.refresh()
		if tk, ok := p.(ticker); ok {
			tk.tick(time.Now())
		}
		min, win := p.content().MinSize(), u.w.Content().MinSize()
		t.Logf("%-10s min %v, window %v", names[i], min, win)
		if win.Width > 900 {
			t.Errorf("on %s the window must be at least %v wide; it must fit a 900px window", names[i], win.Width)
		}
	}
	u.w.Resize(fyne.NewSize(900, 700))
	if got := u.w.Canvas().Size().Width; got > 900 {
		t.Errorf("window grew to %v", got)
	}
}

func TestFocusFlowFromUI(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	test.Tap(u.dash.startBtn)
	if !u.svc.Focus().Running() {
		t.Fatal("start button should start the timer")
	}
	u.dash.tick(time.Now())
	if u.dash.startBtn.Visible() || !u.dash.controls.Visible() {
		t.Fatal("a running timer should show Pause instead of Start")
	}
	test.Tap(u.dash.pauseBtn)
	if !u.svc.Focus().Paused {
		t.Fatal("pause should pause")
	}
}

func TestNiceScale(t *testing.T) {
	cases := []struct {
		max       float64
		steps     []float64
		top, step float64
	}{
		{200, minuteSteps, 240, 60}, // 3h20 of focus → grid every hour
		{50, minuteSteps, 60, 15},
		{7, nil, 8, 2},
		{0, nil, 1, 0.25},
	}
	for _, c := range cases {
		top, step := niceScale(c.max, c.steps)
		if top != c.top || step != c.step {
			t.Errorf("niceScale(%v) = %v,%v want %v,%v", c.max, top, step, c.top, c.step)
		}
	}
}

func TestDashboardTypedTasksAndChecklist(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	d := u.dash
	d.refresh()

	// START begins a session; the running view and the controls replace
	// the steppers and START without changing the panel's height.
	timer := d.board.item("timer").content
	idleH := timer.MinSize().Height
	test.Tap(d.startBtn)
	fs := u.svc.Focus()
	if !fs.Running() {
		t.Fatalf("START should start the session: %+v", fs)
	}
	d.tick(time.Now())
	if d.runView.Hidden || !d.idleView.Hidden || d.controls.Hidden || !d.startBtn.Hidden {
		t.Fatal("running view and controls should replace the steppers and START")
	}
	if h := timer.MinSize().Height; h != idleH {
		t.Fatalf("timer panel height %v while running, %v idle", h, idleH)
	}
	// The running step fills up as time passes.
	half := fs.StartedAt.Add(fs.EndsAt.Sub(fs.StartedAt) / 2)
	if v := cycleProgress(fs, u.svc.Settings().LongBreakEvery, half); v.progress < 0.45 || v.progress > 0.55 || v.currentStep != 0 {
		t.Fatalf("half way through the first session: %+v", v)
	}
	if v := cycleProgress(fs, 4, fs.EndsAt.Add(time.Minute)); v.progress != 1 {
		t.Fatalf("progress should stop at 1, got %v", v.progress)
	}

	// Steppers change the settings.
	u.svc.FocusStop("", "")
	before := u.svc.Settings().FocusMin
	d.refresh()
	test.Tap(d.steppers[0].up)
	if got := u.svc.Settings().FocusMin; got != before+5 {
		t.Fatalf("session stepper: %d → %d", before, got)
	}

	// Add tasks by writing them; tick one; untick it.
	test.Type(d.addEntry, "Anki grammar")
	d.addTask()
	d.refreshChecklist()
	var anki int64
	for _, it := range d.items {
		if it.Task.Title == "Anki grammar" {
			anki = it.Task.ID
		}
	}
	if anki == 0 || d.addEntry.Text != "" {
		t.Fatal("written task should be added and the field cleared")
	}
	u.svc.CompleteTask(anki)
	d.refreshChecklist()
	if !strings.HasPrefix(d.doneLbl.Text, "1/") {
		t.Fatalf("progress label %q", d.doneLbl.Text)
	}
	u.svc.ReopenTask(anki)
	d.refreshChecklist()
	if !strings.HasPrefix(d.doneLbl.Text, "0/") {
		t.Fatalf("after unticking %q", d.doneLbl.Text)
	}
}

func TestCycleState(t *testing.T) {
	cases := []struct {
		cycle      int
		phase, nxt model.Phase
		done, cur  int
	}{
		{0, model.PhaseIdle, model.PhaseFocus, 0, 0},
		{0, model.PhaseFocus, "", 0, 0},
		{1, model.PhaseShortBreak, "", 1, 1},
		{1, model.PhaseFocus, "", 2, 2},
		{3, model.PhaseLongBreak, "", 5, 5},
		{3, model.PhaseIdle, model.PhaseLongBreak, 5, 5},
		{0, model.PhaseShortBreak, "", 1, 1},
		{0, model.PhaseIdle, model.PhaseShortBreak, 1, 1},
	}
	for _, c := range cases {
		got := cycleState(c.cycle, c.phase, c.nxt, 3)
		if got.doneSteps != c.done || got.currentStep != c.cur {
			t.Errorf("%+v → %+v", c, got)
		}
	}
}

func TestDockTogglesPanelsAndRemembers(t *testing.T) {
	u := newTestUI(t)
	d := u.dash
	panel := func(key string) *dockPanel {
		for _, p := range d.panels {
			if p.key == key {
				return p
			}
		}
		t.Fatalf("no panel %s", key)
		return nil
	}
	if !panel("timer").obj.Visible() || panel("notes").obj.Visible() {
		t.Fatal("defaults: timer shown, notes hidden")
	}
	test.Tap(panel("timer").btn)
	test.Tap(panel("tasks").btn)
	test.Tap(panel("notes").btn)
	if panel("timer").obj.Visible() || !panel("notes").obj.Visible() {
		t.Fatal("dock buttons should toggle panels")
	}
	test.Type(d.notes, "Read ch. 5")
	u.flushNotes() // as quitting or closing the window does

	// A new window over the same data restores the layout and the notes.
	u2 := New(test.NewTempApp(t), u.svc, nil, "test", nil)
	d2 := u2.dash
	for _, p := range d2.panels {
		// The music bar waits for music: with none, it doesn't show.
		want := map[string]bool{"tasks": false, "timer": false, "today": true, "notes": true, "clock": true, "music": false}[p.key]
		if p.obj.Visible() != want || p.btn.selected != want {
			t.Errorf("%s visible=%v want %v", p.key, p.obj.Visible(), want)
		}
	}
	if d2.notes.Text != "Read ch. 5" {
		t.Fatalf("notes not restored: %q", d2.notes.Text)
	}
}

// noOverlap fails the test if two visible dashboard panels touch.
func noOverlap(t *testing.T, d *dashPage, when string) {
	t.Helper()
	var vis []*boardItem
	for _, it := range d.board.items {
		if it.obj.Visible() {
			vis = append(vis, it)
		}
	}
	for i, a := range vis {
		ra := a.rect()
		if ra.x < 0 || ra.y < 0 || ra.x+ra.w > d.board.size.Width+0.5 || ra.y+ra.h > d.board.size.Height+0.5 {
			t.Errorf("%s: %s %+v is off the board %v", when, a.key, ra, d.board.size)
		}
		for _, b := range vis[i+1:] {
			if ra.overlaps(b.rect()) {
				t.Errorf("%s: %s %+v and %s %+v overlap", when, a.key, ra, b.key, b.rect())
			}
		}
	}
}

func TestDashboardPanelsDragAndRemember(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	item := func(d *dashPage, key string) *boardItem { return d.board.item(key) }
	at := func(d *dashPage, key string) fyne.Position { return item(d, key).obj.Position() }
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	grab := func(key string) fyne.Position { // the grip, top centre
		it := item(d, key)
		return abs(it.obj).AddXY(it.obj.Size().Width/2, 4)
	}
	dock := func(key string) *dockPanel {
		for _, dp := range d.panels {
			if dp.key == key {
				return dp
			}
		}
		return nil
	}
	noOverlap(t, d, "default layout")

	// Default: the checklist sits under the timer in the right column and
	// moves up when the timer is hidden.
	W := d.board.size.Width
	timerH := item(d, "timer").obj.Size().Height
	if p := at(d, "tasks"); p.X != W-dashRightW || p.Y != timerH+dashGap {
		t.Fatalf("tasks at %v, want under the timer", p)
	}
	test.Tap(dock("timer").btn)
	if p := at(d, "tasks"); p.Y != 0 {
		t.Fatalf("tasks at %v, want top once the timer is hidden", p)
	}
	test.Tap(dock("timer").btn)
	noOverlap(t, d, "timer shown again")

	// Dragging "today" into the right column stops it beside the column.
	test.Drag(u.w.Canvas(), grab("today"), 500, 300)
	noOverlap(t, d, "today dragged right")
	if p := at(d, "today"); p.X == 0 || p.Y == 0 {
		t.Fatalf("today should still have moved, is at %v", p)
	}
	// Dropped on top of the checklist it goes to the nearest free spot.
	test.Drag(u.w.Canvas(), grab("today"), 700, -100)
	noOverlap(t, d, "today dropped on the checklist")

	// The checklist moves as a whole and keeps its height; the others stay.
	todayAt, tasksSize := at(d, "today"), item(d, "tasks").obj.Size()
	test.Drag(u.w.Canvas(), abs(item(d, "tasks").obj).AddXY(tasksSize.Width-30, tasksSize.Height-30), 0, -40)
	if s := item(d, "tasks").obj.Size(); s != tasksSize {
		t.Fatalf("tasks resized to %v while moving, want %v", s, tasksSize)
	}
	if at(d, "today") != todayAt {
		t.Fatal("moving the checklist moved another panel")
	}
	noOverlap(t, d, "tasks moved")

	// Resizing stops at the neighbours and the board edge.
	test.Tap(dock("notes").btn)
	noOverlap(t, d, "notes shown")
	notes := item(d, "notes")
	before := notes.obj.Size()
	br := notes.handles[3]
	test.Drag(u.w.Canvas(), abs(br).AddXY(4, 4), 2000, 2000)
	if s := notes.obj.Size(); s.Width <= before.Width || s.Height <= before.Height {
		t.Fatalf("notes %v → %v, want it to grow", before, s)
	}
	noOverlap(t, d, "notes resized")
	test.Drag(u.w.Canvas(), abs(br).AddXY(4, 4), -2000, -2000)
	if s, m := notes.obj.Size(), notes.content.MinSize(); s.Width != m.Width || s.Height != m.Height {
		t.Fatalf("notes shrunk to %v, want its minimum %v", s, m)
	}

	// Every corner resizes: the edges meeting there move, the opposite
	// ones stay, and the panel never overlaps another or leaves the board.
	// Give notes room on every side first.
	test.Tap(dock("today").btn)
	test.Tap(dock("clock").btn)
	d.board.put(notes, d.board.at(notes, 150, 150))
	d.board.commit(notes)
	for _, h := range notes.handles {
		name := map[corner]string{{true, true}: "top-left", {false, true}: "top-right", {true, false}: "bottom-left", {}: "bottom-right"}[h.c]
		sx, sy := float32(1), float32(1)
		if h.c.left {
			sx = -1
		}
		if h.c.top {
			sy = -1
		}
		r0 := notes.rect()
		test.Drag(u.w.Canvas(), abs(h).AddXY(4, 4), 60*sx, 40*sy)
		r1 := notes.rect()
		noOverlap(t, d, name+" corner grown")
		if r1.w <= r0.w || r1.h <= r0.h {
			t.Errorf("%s: %+v → %+v, want it to grow", name, r0, r1)
		}
		fixedX, fixedY := r0.x, r0.y // the opposite corner stays put
		gotX, gotY := r1.x, r1.y
		if h.c.left {
			fixedX, gotX = r0.x+r0.w, r1.x+r1.w
		}
		if h.c.top {
			fixedY, gotY = r0.y+r0.h, r1.y+r1.h
		}
		if gotX != fixedX || gotY != fixedY {
			t.Errorf("%s: opposite corner moved from %v,%v to %v,%v", name, fixedX, fixedY, gotX, gotY)
		}
		// Shrinking past the minimum stops at the minimum.
		test.Drag(u.w.Canvas(), abs(h).AddXY(4, 4), -2000*sx, -2000*sy)
		if s, m := notes.obj.Size(), notes.content.MinSize(); s.Width != m.Width || s.Height != m.Height {
			t.Errorf("%s: shrunk to %v, want minimum %v", name, s, m)
		}
	}
	test.Tap(dock("today").btn)
	test.Tap(dock("clock").btn)
	noOverlap(t, d, "today and clock shown again")

	// Width-only panels ignore vertical movement at any corner.
	today := item(d, "today")
	h0 := today.obj.Size().Height
	test.Drag(u.w.Canvas(), abs(today.handles[0]).AddXY(4, 4), -10, -50)
	if today.obj.Size().Height != h0 {
		t.Fatalf("today's height changed to %v", today.obj.Size().Height)
	}
	noOverlap(t, d, "today resized")

	// Snapping: dropped a few px from the board's left edge it lands on it.
	test.Drag(u.w.Canvas(), grab("clock"), 6, 0)
	if p := at(d, "clock"); p.X != 0 {
		t.Fatalf("clock at %v, want snapped to the left edge", p)
	}

	// A smaller window pushes panels aside instead of stacking them.
	u.w.Resize(fyne.NewSize(1000, 700))
	noOverlap(t, d, "smaller window")
	u.w.Resize(fyne.NewSize(1300, 860))
	noOverlap(t, d, "bigger window")

	// Arrow keys move the clicked panel.
	clock := item(d, "clock")
	test.Tap(clock.surface)
	if u.w.Canvas().Focused() != fyne.Focusable(clock.surface) || !clock.ring.Visible() {
		t.Fatal("clicking a panel should select it")
	}
	// A step is 10 px, short of a panel or the edge: down, then up, as
	// far as there is room (the panels above and below vary in height).
	p0 := clock.obj.Position()
	clock.surface.TypedKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	if p := clock.obj.Position(); p != p0.AddXY(10, 0) {
		t.Fatalf("clock at %v after →, want %v", p, p0.AddXY(10, 0))
	}
	clock.surface.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	p1 := clock.obj.Position()
	clock.surface.TypedKey(&fyne.KeyEvent{Name: fyne.KeyUp})
	p2 := clock.obj.Position()
	if down, up := p1.Y-p0.Y, p1.Y-p2.Y; down < 0 || down > 10 || up < 0 || up > 10 || (down != 10 && up != 10) {
		t.Fatalf("↓ moved %v, ↑ %v: want steps of 10 px where there is room", down, up)
	}

	// A new window over the same data restores positions and sizes.
	u2 := New(test.NewTempApp(t), u.svc, nil, "test", nil)
	u2.Show()
	u2.w.Resize(fyne.NewSize(1300, 860))
	for _, it := range d.board.items {
		if it.obj.Visible() && item(u2.dash, it.key).rect() != it.rect() {
			t.Errorf("restored %s at %+v, want %+v", it.key, item(u2.dash, it.key).rect(), it.rect())
		}
	}

	// Locked (More → Lock): nothing moves, no grips.
	moreAction(t, d, "Lock")
	before2 := at(d, "today")
	test.Drag(u.w.Canvas(), grab("today"), 50, 50)
	test.MoveMouse(u.w.Canvas(), grab("today"))
	if at(d, "today") != before2 || item(d, "today").grip.hot {
		t.Fatal("a locked layout must not move or show grips")
	}
	var locked bool
	u.svc.LoadPref("dash.locked", &locked)
	if !locked {
		t.Fatal("the lock should be remembered")
	}
	moreAction(t, d, "Lock")

	d.resetLayout()
	if p := at(d, "today"); p != (fyne.Position{}) {
		t.Fatalf("after reset today at %v, want top-left", p)
	}
	saved := map[string]anchor{}
	u.svc.LoadPref("dash.layout", &saved)
	if len(saved) != 0 {
		t.Fatalf("reset should clear saved positions, got %v", saved)
	}
	noOverlap(t, d, "after reset")
}

func TestClockOptions(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	d := u.dash
	st := u.svc.Settings()
	st.Clock12h, st.ClockSize = true, model.ClockLarge
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 5, 15, 4, 0, 0, time.Local)
	d.tick(now)
	if d.timeFg.Text != "3:04" || d.ampmFg.Text != "PM" || !d.ampm.Visible() {
		t.Fatalf("12-hour clock shows %q %q", d.timeFg.Text, d.ampmFg.Text)
	}
	if d.timeFg.TextSize < 98.7 || d.timeFg.TextSize > 98.9 {
		t.Fatalf("large clock text is %v", d.timeFg.TextSize)
	}
	long := strings.Repeat("Write the literature review chapter ", 4)
	if got := fitText(long, 17, false, 200); !strings.HasSuffix(got, "…") || fyne.MeasureText(got, 17, fyne.TextStyle{}).Width > 200 {
		t.Fatalf("fitText gave %q", got)
	}
}

func TestDroppedImageBecomesBackground(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	dir := t.TempDir()
	src := filepath.Join(dir, "room.png")
	img := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	for i := range img.Pix { // opaque green
		img.Pix[i] = []uint8{0, 255, 0, 255}[i%4]
	}
	f, _ := os.Create(src)
	png.Encode(f, img)
	f.Close()
	st := u.svc.Settings()
	st.BackgroundDim = 0
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}

	u.background = func(f func()) { f() } // the test driver has no UI thread to hand back to
	u.onDropped(fyne.Position{}, []fyne.URI{storage.NewFileURI(filepath.Join(dir, "notes.txt")), storage.NewFileURI(src)})
	if u.svc.Settings().BackgroundImage == "" {
		t.Fatal("dropping an image should set the background")
	}
	if !u.bg.img.Visible() || u.bg.img.File != u.svc.Settings().BackgroundImage {
		t.Fatal("backdrop should show the new image")
	}
	if u.settings.bgName.Text != "Your image" {
		t.Fatalf("settings still says %q", u.settings.bgName.Text)
	}
	// Empty space between the panels shows the image.
	if r, g, b, _ := u.w.Canvas().Capture().At(600, 400).RGBA(); g>>8 < 200 || r>>8 > 60 || b>>8 > 60 {
		t.Fatalf("background pixel is %d,%d,%d; want the green image", r>>8, g>>8, b>>8)
	}
}

// Regression: the background picker used to crash the app (Resize before
// Show on a Fyne file dialog).
func TestChooseBackgroundOpensDialog(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.chooseBackground()
	if len(u.w.Canvas().Overlays().List()) == 0 {
		t.Fatal("the file dialog should be showing")
	}
}

func TestGripDotsShowOnlyOnHover(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	shown := func(key string) bool { return d.board.item(key).grip.dots[0].Visible() }
	for _, it := range d.board.items {
		if it.grip.dots[0].Visible() {
			t.Fatalf("%s grip visible before any hover", it.key)
		}
	}
	if n := len(d.board.item("today").grip.dots); n != 10 {
		t.Fatalf("grip has %d dots, want 2 rows of 5", n)
	}

	today := d.board.item("today").obj
	test.MoveMouse(u.w.Canvas(), abs(today).AddXY(4, 4))
	if !shown("today") || shown("timer") {
		t.Fatal("hovering a panel shows only its grip")
	}
	// Over something inside the panel that takes the mouse (a tile with a
	// tooltip) the grip stays.
	test.MoveMouse(u.w.Canvas(), abs(d.stats[0].obj).AddXY(5, 5))
	if !shown("today") {
		t.Fatal("grip should stay while over a tile in the panel")
	}
	// Another panel takes over; empty space hides them all.
	test.MoveMouse(u.w.Canvas(), abs(d.board.item("timer").obj).AddXY(4, 4))
	if shown("today") || !shown("timer") {
		t.Fatal("moving to another panel should switch grips")
	}
	test.MoveMouse(u.w.Canvas(), abs(today).AddXY(today.Size().Width+40, today.Size().Height+120))
	if shown("timer") || shown("today") {
		t.Fatal("empty space should hide the grips")
	}
}

// The progress fill grows from nothing, as wide as the progress, and stays
// inside the running step's tile (its rounded corners too) at any progress.
func TestCycleProgressFillStaysInside(t *testing.T) {
	test.NewTempApp(t)
	const inset, r = 2, 6
	for _, pr := range []float64{0.0005, 0.01, 0.03, 0.05, 0.5, 1} {
		objs, _ := cycleDraw(2, focusView{progress: pr})(fyne.NewSize(300, 46))
		bg := objs[0]
		b, bs := bg.Position(), bg.Size()
		iw := bs.Width - 2*inset
		fill, ok := objs[1].(*canvas.Rectangle)
		if want := iw * float32(pr); want < 0.5 {
			if ok {
				t.Errorf("progress %v: a fill %v wide at the very start", pr, fill.Size().Width)
			}
			continue
		} else if !ok || math.Abs(float64(fill.Size().Width-want)) > 0.01 {
			t.Fatalf("progress %v: fill should be %v wide", pr, want)
		}
		f, fs := fill.Position(), fill.Size()
		if f.X < b.X+inset || f.Y < b.Y+inset || f.X+fs.Width > b.X+bs.Width-inset+0.01 || f.Y+fs.Height > b.Y+bs.Height-inset+0.01 {
			t.Errorf("progress %v: fill %v+%v outside tile %v+%v", pr, f, fs, b, bs)
		}
		if fill.CornerRadius > fs.Width/2+0.01 || fill.CornerRadius > r {
			t.Errorf("progress %v: corner radius %v for width %v", pr, fill.CornerRadius, fs.Width)
		}
		// Inside the inner rounding: where the fill's rounded end is widest
		// (its middle), its top is below the corner's arc.
		if mid := fs.Width / 2; mid < r {
			arc := r - float32(math.Sqrt(float64(r*r-(r-mid)*(r-mid))))
			if f.Y-b.Y-inset < arc-0.01 {
				t.Errorf("progress %v: fill top %v pokes out of the corner (arc at %v)", pr, f.Y-b.Y-inset, arc)
			}
		}
	}
}

// The cycle bar's tooltip shows under the pointer, over the buttons below
// the bar: the bar sits above them but is drawn after them.
func TestCycleTooltipIsOverTheButtons(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	var rows *fyne.Container
	for _, c := range findAll[*fyne.Container](u.dash.root) {
		if _, ok := c.Layout.(firstDrawnLast); ok {
			rows = c
		}
	}
	if rows == nil {
		t.Fatal("no cycle/buttons rows")
	}
	last := rows.Objects[len(rows.Objects)-1]
	if last != fyne.CanvasObject(u.dash.cycle) || u.dash.cycle.Position().Y >= rows.Objects[0].Position().Y {
		t.Fatalf("the cycle should be on top, drawn last (at %v, buttons at %v)", u.dash.cycle.Position(), rows.Objects[0].Position())
	}
}

func TestClockPanelFitsItsText(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	for _, h12 := range []bool{false, true} {
		st := u.svc.Settings()
		st.Clock12h = h12
		if err := u.svc.SaveSettings(st, ""); err != nil {
			t.Fatal(err)
		}
		d.refresh()
		d.tick(time.Now())
		clock := d.board.item("clock")
		text := max(d.timeFg.MinSize().Width+d.ampm.MinSize().Width, d.dateFg.MinSize().Width)
		if w := clock.obj.Size().Width; w > text+40 {
			t.Errorf("12h=%v: clock panel is %v wide for %v of text", h12, w, text)
		}
		if w := clock.obj.Size().Width; w < d.timeFg.MinSize().Width {
			t.Errorf("12h=%v: clock panel %v cuts the time", h12, w)
		}
	}
}

func TestPomodoroPanelResizesVertically(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	timer := d.board.item("timer")
	if m := timer.content.MinSize().Height; m > 256 { // with the Pomodoro | Flow tabs on top, the step named under the cycle, captions at 10
		t.Fatalf("the Pomodoro panel needs %v px; it should be compact", m)
	}
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	before := timer.obj.Size()
	br := timer.handles[3] // bottom-right corner
	test.Drag(u.w.Canvas(), abs(br).AddXY(4, 4), 0, 120)
	if s := timer.obj.Size(); s.Height < before.Height+80 { // as far as the task list under it can give way, 760 px high
		t.Fatalf("timer %v → %v, want it taller", before, s)
	}
	noOverlap(t, d, "timer made taller")
	// The task list below gives way, like a splitter.
	tasks := d.board.item("tasks")
	attached := func() bool {
		return tasks.obj.Position().Y == timer.obj.Position().Y+timer.obj.Size().Height+boardGap
	}
	if !attached() {
		t.Fatalf("tasks at %v should follow the timer's bottom edge (%v)", tasks.obj.Position(), timer.rect())
	}
	// It stops at the task list's minimum height.
	test.Drag(u.w.Canvas(), abs(br).AddXY(4, 4), 0, 2000)
	if h, m := tasks.obj.Size().Height, tasks.minSize().Height; h < m {
		t.Fatalf("tasks squeezed to %v, below its minimum %v", h, m)
	}
	noOverlap(t, d, "timer as tall as it gets")
	test.Drag(u.w.Canvas(), abs(br).AddXY(4, 4), 0, -2000)
	test.Drag(u.w.Canvas(), abs(br).AddXY(4, 4), 0, 120)
	// The steppers stay centred in the extra room.
	grid := d.idleView.Objects[0]
	top, bottom := grid.Position().Y, d.idleView.Size().Height-grid.Position().Y-grid.Size().Height
	if diff := top - bottom; diff > 2 || diff < -2 {
		t.Fatalf("steppers not centred: %v above, %v below", top, bottom)
	}
	test.Drag(u.w.Canvas(), abs(br).AddXY(4, 4), 0, -2000)
	if s, m := timer.obj.Size(), timer.content.MinSize(); s.Height != m.Height {
		t.Fatalf("timer shrunk to %v, want its minimum %v", s, m)
	}
	if !attached() {
		t.Fatal("tasks should take the room back when the timer shrinks")
	}
	noOverlap(t, d, "timer at its minimum")
}

func TestDockSidesAndFullScreen(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	// Sounds, clock and music sit at the bottom left; the rest at the
	// bottom right, More (the lock, full screen) in the corner.
	mid := u.w.Canvas().Size().Width / 2
	for _, p := range d.panels {
		if p.key == "notes" { // in More's column
			continue
		}
		if left := abs(p.btn).X < mid; left != (p.key == "sounds" || p.key == "clock" || p.key == "music") {
			t.Errorf("%s button at x=%v", p.key, abs(p.btn).X)
		}
	}
	for _, p := range d.panels {
		if p.key == "notes" {
			continue
		}
		if abs(p.btn).X >= abs(d.more).X {
			t.Errorf("%s button is right of More", p.key)
		}
	}
	clockX, soundsX := float32(0), float32(0)
	for _, p := range d.panels {
		switch p.key {
		case "clock":
			clockX = abs(p.btn).X
		case "sounds":
			soundsX = abs(p.btn).X
		}
	}
	if clockX >= soundsX {
		t.Error("the clock button comes first, then sounds")
	}
	if abs(d.more).X < mid {
		t.Error("More stays on the right")
	}

	// More, F11 and Esc switch full screen; the choice is remembered, and
	// More's button for it is filled.
	moreAction(t, d, "Full screen")
	if !u.w.FullScreen() || !moreItem(t, d, "Full screen").selected {
		t.Fatal("More goes full screen")
	}
	u2 := New(test.NewTempApp(t), u.svc, nil, "test", nil)
	if !u2.w.FullScreen() {
		t.Fatal("full screen is remembered")
	}
	u.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if u.w.FullScreen() || moreItem(t, d, "Full screen").selected {
		t.Fatal("Esc leaves full screen")
	}
	u.typedKey(&fyne.KeyEvent{Name: fyne.KeyF11})
	if !u.w.FullScreen() {
		t.Fatal("F11 goes full screen")
	}
	// A panel selected for moving with the arrow keys still passes F11 on.
	clock := d.board.item("clock")
	test.Tap(clock.surface)
	clock.surface.TypedKey(&fyne.KeyEvent{Name: fyne.KeyF11})
	if u.w.FullScreen() {
		t.Fatal("F11 on a selected panel leaves full screen")
	}
	var full bool
	u.svc.LoadPref("window.fullscreen", &full)
	if full {
		t.Fatal("leaving full screen is remembered")
	}
}

// Panels that touch keep together when the window grows (full screen) and
// return to the same places when it shrinks again.
func TestTouchingPanelsMoveTogether(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	b := u.dash.board
	today, timer, tasks, clock := b.item("today"), b.item("timer"), b.item("tasks"), b.item("clock")
	// "today" snapped to the left of the timer, which has the checklist
	// under it; today's own centre is on the left half of the window.
	tr := timer.rect()
	b.put(today, b.at(today, tr.x-boardGap-today.rect().w, tr.y))
	b.commit(today)
	if r := today.rect(); r.x+r.w/2 > b.size.Width/2 {
		t.Fatalf("today at %+v should be on the left half", r)
	}
	before := map[string]rect{}
	for _, it := range b.items {
		before[it.key] = it.rect()
	}

	u.w.Resize(fyne.NewSize(1920, 1080))
	W, H := b.size.Width, b.size.Height
	if gap := timer.rect().x - (today.rect().x + today.rect().w); gap != boardGap {
		t.Errorf("today and the timer are %v apart in full screen, want %v", gap, boardGap)
	}
	if gap := tasks.rect().y - (timer.rect().y + timer.rect().h); gap != dashGap {
		t.Errorf("the checklist is %v under the timer in full screen, want %v", gap, dashGap)
	}
	if r := timer.rect(); r.x+r.w != W {
		t.Errorf("the group keeps to the right edge: timer at %+v", r)
	}
	if r := clock.rect(); r.x != 0 || r.y+r.h != H {
		t.Errorf("the clock, on its own, keeps to the bottom-left corner: %+v", r)
	}

	u.w.Resize(fyne.NewSize(1100, 760))
	for _, it := range b.items {
		if it.obj.Visible() && it.rect() != before[it.key] {
			t.Errorf("%s at %+v after full screen, was %+v", it.key, it.rect(), before[it.key])
		}
	}
}

// Every page but Home has margins and a header drawn on the backdrop (no
// frosted panel), and no footer. Settings' margins on the sides are wider.
func TestPagesHaveMarginAndHeader(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	for i, pg := range u.pages[1:] {
		u.showPage(i + 1)
		frame := pg.content()
		at, size := abs(frame), frame.Size()
		left, right := float32(pageMarginLeft), float32(pageMarginSide)
		if frame == u.settings.root {
			frame = frame.(*fyne.Container).Objects[0]
			left, right = left+settingsMargin, right+settingsMargin
		}
		border := frame.(*fyne.Container).Objects[0].(*fyne.Container)
		body, head := border.Objects[0], border.Objects[1]
		if p := abs(head); p.Y != at.Y+pageMarginTop || p.X != at.X+left || p.X+head.Size().Width != at.X+size.Width-right {
			t.Errorf("page %d: header at %v, size %v", i+1, p, head.Size())
		}
		if blurs := deepFind[*canvas.Blur](head); len(blurs) != 0 {
			t.Errorf("page %d: the header has a frosted background", i+1)
		}
		if p := abs(body); p.X != at.X+left || p.X+body.Size().Width != at.X+size.Width-right ||
			p.Y+body.Size().Height != at.Y+size.Height-pageMarginBottom {
			t.Errorf("page %d: body at %v, size %v", i+1, p, body.Size())
		}
	}
}

// On Settings the scroll bar has a gutter of its own, in the right margin,
// so it doesn't cover the cards.
func TestSettingsScrollBarHasAGutter(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(len(u.pages) - 1)
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	frame := u.settings.content()
	right := abs(frame).X + frame.Size().Width - settingsMargin // inside Settings' wider margin
	scroll := deepFind[*container.Scroll](frame)[0]
	cards := scroll.Content.(*fyne.Container).Objects[0]
	if r := abs(scroll).X + scroll.Size().Width; r != right-pageMarginSide+scrollGap {
		t.Errorf("scroll area ends at %v, want %v", r, right-pageMarginSide+scrollGap)
	}
	if r := abs(cards).X + cards.Size().Width; r != right-pageMarginSide {
		t.Errorf("cards end at %v, want %v (same as the header)", r, right-pageMarginSide)
	}
}

// Settings imported (or saved anywhere else) show in the Settings form, so
// the next Save keeps them instead of writing back the old values.
func TestSettingsSaveAfterImportKeepsImportedPassword(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.showPage(pageSettings)
	for _, sc := range u.svc.Schedules() { // nothing blocking: no password asked
		if err := u.svc.DeleteSchedule(sc.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := `{"settings": {"enforcement": {"require_password_for_override": true, "override_password": 1234}}, "schedules": []}`
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := u.svc.ImportPython(path, ""); err != nil {
		t.Fatal(err)
	}
	p := u.settings
	if p.password.Text != "" || p.password.PlaceHolder == "No password" || !p.requirePw.Checked {
		t.Fatalf("the form should say a password is set, not show it: %q %q, %v", p.password.Text, p.password.PlaceHolder, p.requirePw.Checked)
	}
	p.goal.SetText("90")
	p.save()
	if st := u.svc.Settings(); st.Password != "1234" || !st.RequirePassword || st.DailyGoalMin != 90 {
		t.Fatalf("after Save: %+v", st)
	}
}

// A chart draws its marks again only when its size or data changes: Fyne
// lays it out again whenever something in it refreshes (an image finishing
// loading), and redrawing then made new images that did the same, endlessly.
func TestChartsDontRedrawOnEveryLayout(t *testing.T) {
	test.NewTempApp(t)
	draws := 0
	c := newChart(fyne.NewSize(100, 40), func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		draws++
		return []fyne.CanvasObject{canvas.NewImageFromResource(iconTomato)}, nil
	})
	r := test.WidgetRenderer(c)
	r.Layout(fyne.NewSize(200, 40))
	r.Layout(fyne.NewSize(200, 40))
	r.Layout(fyne.NewSize(200, 40))
	if draws != 1 {
		t.Fatalf("drawn %d times for one size", draws)
	}
	r.Layout(fyne.NewSize(250, 40))
	c.Refresh()
	if draws != 3 {
		t.Fatalf("a new size and new data are drawn: %d", draws)
	}

	// Home's idle timer doesn't redraw its cycle every second.
	u := newTestUI(t)
	u.Show()
	now := time.Now()
	u.dash.tick(now)
	before := test.WidgetRenderer(u.dash.cycle).Objects()
	u.dash.tick(now.Add(time.Second))
	if after := test.WidgetRenderer(u.dash.cycle).Objects(); len(before) == 0 || after[0] != before[0] {
		t.Fatal("an idle timer's cycle shouldn't be redrawn each second")
	}
}

// The steppers show plain numbers: "Repeat 4 times", not "04".
func TestSteppersShowPlainNumbers(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	st := u.svc.Settings()
	st.LongBreakEvery = 4
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	u.dash.refresh()
	if got := u.dash.steppers[3].value.Text; got != "4" {
		t.Fatalf("Repeat shows %q", got)
	}
}

// F11 and Esc work while typing in the app's own fields (Home keeps its
// task field focused after adding a task), and Esc leaves full screen in
// one press even with a Home panel selected.
func TestFullScreenKeysWhileTyping(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	c := u.w.Canvas()
	d := u.dash
	for _, dp := range d.panels {
		if dp.key == "notes" && !dp.on {
			test.Tap(dp.btn)
		}
	}
	for _, f := range []struct {
		name string
		obj  fyne.Focusable
		page int
	}{{"Home's task field", d.addEntry, pageDash}, {"Notes", d.notes, pageDash}, {"the Tasks page's field", u.tasks.quick, pageTasks}} {
		u.showPage(f.page)
		c.Focus(f.obj)
		pressKey(c, fyne.KeyF11)
		if !u.w.FullScreen() {
			t.Fatalf("F11 in %s: no full screen", f.name)
		}
		pressKey(c, fyne.KeyEscape)
		if u.w.FullScreen() {
			t.Fatalf("Esc in %s: still full screen", f.name)
		}
	}
	u.showPage(pageDash)
	u.setFullScreen(true)
	test.Tap(d.board.item("clock").surface)
	pressKey(c, fyne.KeyEscape)
	if u.w.FullScreen() {
		t.Fatal("Esc with a panel selected should leave full screen at once")
	}
}

// The app is always dark, whatever Windows uses, and Settings offers no
// theme to choose.
func TestAlwaysDark(t *testing.T) {
	u := newTestUI(t)
	for _, n := range []fyne.ThemeColorName{theme.ColorNameBackground, theme.ColorNameForeground, theme.ColorNameInputBackground} {
		got, want := (appTheme{}).Color(n, theme.VariantLight), theme.DefaultTheme().Color(n, theme.VariantDark)
		if n == theme.ColorNameBackground { // the dark, but transparent: what windows clear to (theme.go)
			g, w := color.NRGBAModel.Convert(got).(color.NRGBA), color.NRGBAModel.Convert(want).(color.NRGBA)
			g.A, w.A = 0, 0
			got, want = g, w
		}
		if got != want {
			t.Errorf("%s with Windows light: %v, want the dark %v", n, got, want)
		}
	}
	if got := panelFill(); got != tint(color.NRGBA{R: 26, G: 18, B: 36, A: 0xd0}) {
		t.Fatalf("glass %v, not the dark glass", got)
	}
	for _, f := range deepFind[*widget.Form](u.settings.root) {
		for _, it := range f.Items {
			if it.Text == "Theme" {
				t.Fatal("Settings still offers a theme")
			}
		}
	}
}

// While the window is too small for the saved arrangement, the default one
// is shown; moving a panel then saves that panel only, not the default
// spots of all the others in place of the saved arrangement.
func TestMoveInDefaultLayoutKeepsSavedOne(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1600, 1000))
	d := u.dash
	for _, dp := range d.panels {
		if dp.key == "notes" && !dp.on {
			test.Tap(dp.btn)
		}
	}
	b := d.board
	notes := b.item("notes")
	notes.fixedW, notes.fixedH = 640, 520
	b.relayout()
	b.commit(notes)
	today := b.item("today")
	b.put(today, b.free(today, b.at(today, 700, 40), b.others(today)))
	b.commit(today)
	big := map[string]rect{}
	for _, it := range b.items {
		if it.obj.Visible() {
			big[it.key] = it.rect()
		}
	}
	u.w.Resize(fyne.NewSize(1000, 700))
	if notes.rect().w == 640 {
		t.Fatal("setup: the small window should show the default arrangement")
	}
	clock := b.item("clock")
	clock.surface.TypedKey(&fyne.KeyEvent{Name: fyne.KeyUp}) // any move saves
	u.w.Resize(fyne.NewSize(1600, 1000))
	for _, it := range b.items {
		if want, ok := big[it.key]; ok && it != clock && it.rect() != want {
			t.Errorf("%s at %+v, was %+v before the move in the small window", it.key, it.rect(), want)
		}
	}
}

// With every panel shown, at every clock size, the window still fits a
// 1280×720 screen (1080p at 150%) with room for the title bar: a minimum
// taller than the screen draws the UI off from where clicks land. At
// 00:30 Today is at its tallest: the 22:00–02:00 block is on, and its next
// window is later today.
func TestHomeFitsSmallScreens(t *testing.T) {
	now := time.Now()
	u := newTestUIAt(t, time.Date(now.Year(), now.Month(), now.Day(), 0, 30, 0, 0, time.Local))
	u.Show()
	d := u.dash
	for _, dp := range d.panels {
		if !dp.on {
			test.Tap(dp.btn)
		}
	}
	for _, size := range []int{model.ClockSmall, model.ClockMedium, model.ClockLarge} {
		st := u.svc.Settings()
		st.ClockSize = size
		if err := u.svc.SaveSettings(st, ""); err != nil {
			t.Fatal(err)
		}
		d.refresh()
		m := u.w.Content().MinSize()
		t.Logf("clock %d%%: window minimum %v", size, m)
		if m.Height > 680 || m.Width > 1280 {
			t.Errorf("clock %d%%: window minimum %v, too big for a 1280×720 screen", size, m)
		}
		u.w.Resize(m.AddWidthHeight(2*theme.Padding(), 2*theme.Padding())) // the window's own padding
		noOverlap(t, d, fmt.Sprintf("clock %d%% in the smallest window", size))
		u.w.Resize(fyne.NewSize(1280, 680))
		noOverlap(t, d, fmt.Sprintf("clock %d%% in 1280×680", size))
	}
}

// relaxProtection sets the protection as it was before it could be tuned
// (no countdown, no characters to type, no reason, no waits): only the
// tests of those set them. Saving that would be a loosening: it goes
// into the database before the service starts.
func relaxProtection(t *testing.T, db *store.Store) {
	t.Helper()
	st, err := db.Settings()
	if err != nil {
		t.Fatal(err)
	}
	st.ProtectionLevel, st.WaitSec = model.LevelCustom, 0
	st.ChallengeLen, st.RequireReason, st.ProtectLeadMin, st.CoolOffMin, st.StrictCoolOffMin = 0, false, 0, 0, 0
	st.LimitsNextDay = false
	if err := db.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
}

// testLook is how a test UI looks unless the test says otherwise: the
// built-in gradient with no recent images (the photos No-Game comes with
// are 2560 px: the race detector takes a while over each, in every test),
// and a background the test changes leaves the accent as it is (its
// matching works off the UI thread). Tests of those set them again.
func testLook(t *testing.T, svc *app.Service) {
	t.Helper()
	st := svc.Settings()
	st.AccentFollowsBackground = false
	st.BackgroundImage, st.RecentBackgrounds = "", nil
	if err := svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
}

// answerUnlock fills in the unlock dialog on top (the characters shown,
// the password pw, a reason) and presses Unlock.
func answerUnlock(t *testing.T, u *UI, pw string) {
	t.Helper()
	top := u.w.Canvas().Overlays().Top()
	if top == nil {
		t.Fatal("no unlock is asked for")
	}
	set := ""
	for _, txt := range deepFind[*canvas.Text](top) {
		if txt.TextSize == 17 { // the set's lines
			set += strings.ReplaceAll(txt.Text, " ", "")
		}
	}
	for _, e := range deepFind[*noPasteEntry](top) {
		if e.Password {
			e.SetText("")
			test.Type(e, pw)
		} else {
			e.SetText("")
			test.Type(e, set)
		}
	}
	for _, e := range deepFind[*keyEntry](top) {
		if strings.HasPrefix(e.PlaceHolder, "Why") {
			e.SetText("a reason that is long enough")
		}
	}
	test.Tap(dialogButton(t, u, "Unlock"))
	// With the password right, it is asked again (the wait is at once in
	// tests): go ahead.
	if top := u.w.Canvas().Overlays().Top(); top != nil {
		for _, b := range deepFind[*widget.Button](top) {
			if b.Text == "Yes, go ahead" {
				test.Tap(b)
				break
			}
		}
	}
}

// Settings isn't one of the pages: it sits apart at the foot of the rail,
// in the pages' style (an icon over its name, on a strip of glass), its
// icon level with the dock buttons on Home whatever the window's height,
// with a tooltip (which says "Close Settings" while it is open). Block
// sits just above it.
func TestSettingsSitsApartAtTheFootOfTheRail(t *testing.T) {
	u := newTestUI(t)
	set, stats := u.navs[pageSettings], u.navs[pageStats]
	if !set.flat || !stats.flat || set.label != "Settings" {
		t.Fatalf("Settings: flat %v (Stats %v), caption %q", set.flat, stats.flat, set.label)
	}
	mid := func(b *navButton) float32 {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(b).Y + b.circleMid(b.Size().Height) // the icon's (circle's) middle
	}
	for _, h := range []float32{800, 560} {
		u.w.Resize(fyne.NewSize(1200, h))
		for _, dp := range u.dash.panels {
			if dp.key == "notes" { // in More's column, not the dock
				continue
			}
			if got, want := mid(set), mid(dp.btn); got != want {
				t.Fatalf("window %v high: Settings' middle at %v, the %s dock button's at %v", h, got, dp.key, want)
			}
		}
		if mid(set) < mid(stats)+150 {
			t.Fatalf("window %v high: Settings right under Stats", h)
		}
		// Block sits just above Settings; Stats follows Calendar.
		at := func(b *navButton) fyne.Position { return fyne.CurrentApp().Driver().AbsolutePositionForObject(b) }
		block, cal := u.navs[pageLists], u.navs[pageSched]
		if got, want := at(block).Y+block.Size().Height+theme.Padding(), at(set).Y; got != want {
			t.Fatalf("window %v high: Block ends at %v, Settings starts at %v", h, got, want)
		}
		if got, want := at(stats).Y, at(cal).Y+cal.Size().Height+theme.Padding(); got != want {
			t.Fatalf("window %v high: Stats at %v, not right under Calendar (%v)", h, got, want)
		}
	}
	set.MouseIn(&desktop.MouseEvent{})
	if !u.tips.txt.Visible() || u.tips.txt.Text != "Settings" {
		t.Fatalf("tooltip %q", u.tips.txt.Text)
	}
	// No room under it: the tooltip goes above, clear of the button.
	u.tips.obj.Resize(u.w.Canvas().Size())
	if tipEnd, top := u.tips.bg.Position().Y+u.tips.bg.Size().Height, fyne.CurrentApp().Driver().AbsolutePositionForObject(set).Y; tipEnd > top {
		t.Fatalf("the tooltip ends at %v, over the button at %v", tipEnd, top)
	}
	test.Tap(set)
	if u.current != pageSettings || u.tips.txt.Visible() || !set.selected {
		t.Fatal("tapping it opens Settings, without the tooltip")
	}
	// The same on another page, where the dock isn't shown.
	u.w.Resize(fyne.NewSize(1200, 700))
	area := fyne.CurrentApp().Driver().AbsolutePositionForObject(u.pageArea).Y + u.pageArea.Size().Height
	if got, want := mid(set), area-u.dash.dockMid(); got != want {
		t.Fatalf("on Settings: middle at %v, want %v", got, want)
	}
}

// moreItem is the button of the dock's More column labelled label, as
// the column would show it now.
func moreItem(t *testing.T, d *dashPage, label string) *navButton {
	t.Helper()
	d.syncMore()
	for _, b := range d.moreBtns {
		if b.label == label {
			return b
		}
	}
	t.Fatalf("More has no %q", label)
	return nil
}

// moreAction opens the dock's More, taps label in its column, which stays
// open, and closes it.
func moreAction(t *testing.T, d *dashPage, label string) {
	t.Helper()
	test.Tap(d.more)
	if !d.moreOpen {
		t.Fatal("More opens no column")
	}
	test.Tap(moreItem(t, d, label))
	if !d.moreOpen {
		t.Fatalf("%q closes More's column", label)
	}
	test.Tap(d.more)
}
