package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/tasks"
)

// unlockNow is a token for action a: the challenge as asked, with the
// password given.
func unlockNow(t *testing.T, u *UI, a app.Action) string {
	t.Helper()
	ch := u.svc.NewChallenge(a)
	tok, err := u.svc.Unlock(a, "", ch.Text, u.svc.Settings().Password, "a good enough reason")
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// Home's Today panel says how hard loosening is, both restrictions, each
// opening its tab, and what waits to take effect, opening its list.
func TestTodaySaysTheRestrictionsAndWhatWaits(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	st := u.svc.Settings()
	st.TimerLevel, st.TimerWaitSec = model.LevelWait, 30
	st.StrictCoolOffMin, st.Password = 60, "1234"
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	g := &u.dash.guard
	if g.timer.text.Text != "Timer: Wait (30 s)" || g.blocking.text.Text != "Blocking: Custom" || g.waiting.Visible() {
		t.Fatalf("levels: %q · %q, waiting %v", g.timer.text.Text, g.blocking.text.Text, g.waiting.Visible())
	}
	st = u.svc.Settings()
	st.Password = "5678" // waits the hour
	if err := u.svc.SaveSettings(st, unlockNow(t, u, app.ActProtection)); !errors.Is(err, app.ErrQueued) {
		t.Fatalf("queued: %v", err)
	}
	if !g.waiting.Visible() || g.waiting.text.Text != "1 change waiting · the next in 1 h" {
		t.Fatalf("waiting: %q", g.waiting.text.Text)
	}
	test.Tap(g.timer)
	if u.current != pageSettings || u.settings.tabs.SelectedIndex() != tabTimers {
		t.Fatal("the timer's level opens its strip")
	}
	u.closeSheet()
	test.Tap(g.waiting)
	if u.current != pageSettings || u.settings.tabs.SelectedIndex() != tabBlocking {
		t.Fatal("what waits opens its list")
	}
}

// With nothing recorded in the range, Stats says so, with a way to start,
// in place of the tiles and charts' zeros.
func TestStatsSaysWhenNothingIsRecorded(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.showPage(pageStats)
	p := u.stats
	p.after = func(_ time.Duration, f func()) { f() } // no redraw left for later, on another goroutine
	if !p.empty.Visible() || p.tiles.Visible() || p.numbers.Visible() || !strings.Contains(p.emptyText.Text, "last 30 days") {
		t.Fatalf("empty: %v %v %q", p.empty.Visible(), p.tiles.Visible(), p.emptyText.Text)
	}
	if err := u.svc.AddManualEntry(0, u.svc.Now().Add(-2*time.Hour), 25*time.Minute); err != nil {
		t.Fatal(err)
	}
	p.refresh()
	if p.empty.Visible() || !p.tiles.Visible() || !p.numbers.Visible() {
		t.Fatal("with time recorded: the numbers")
	}
}

// Home's Pomodoro panel names its steppers as Settings does, and names
// the step its row of icons outlines, and the next.
func TestPomodoroStepsAreNamed(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	d := u.dash
	var names []string
	for _, s := range d.steppers {
		names = append(names, s.label)
	}
	if strings.Join(names, ", ") != "Focus, Short break, Long break, Long break after" {
		t.Fatalf("steppers: %v", names)
	}
	d.tick(u.svc.Now())
	if d.stepLbl.Text != "Next: focus session 1 of 4" || !d.stepLbl.Visible() {
		t.Fatalf("idle: %q", d.stepLbl.Text)
	}
	u.svc.FocusStart(0)
	d.tick(u.svc.Now())
	if d.stepLbl.Text != "Now: focus session 1 of 4 · then short break" {
		t.Fatalf("running: %q", d.stepLbl.Text)
	}
	if stepName(7, 4) != "long break" || stepName((7+1)%8, 4) != "focus session 1 of 4" {
		t.Fatal("after the long break, a new set")
	}
}

// A to-do's priority shows as a word in a chip, not as !s in its title.
func TestPriorityIsAChip(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	if _, err := u.svc.QuickAdd("Essay !3"); err != nil {
		t.Fatal(err)
	}
	u.showPage(pageTasks)
	var high, bangs bool
	for _, txt := range deepFind[*canvas.Text](u.tasks.root) {
		high = high || txt.Text == "High"
		bangs = bangs || strings.Contains(txt.Text, "Essay") && strings.Contains(txt.Text, "!")
	}
	if !high || bangs {
		t.Fatalf("chip %v, !s %v", high, bangs)
	}
}

// The dock's buttons have their names under them; the layout lock and full
// screen are under More. With no music, the music bar doesn't show and its
// button opens the song list to add some.
func TestDockNamesMoreAndMusicToAdd(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	d := u.dash
	for _, p := range d.panels {
		if p.btn.label == "" {
			t.Errorf("%s has no caption", p.key)
		}
	}
	if d.more.label != "More" || moreItem(t, d, "Lock") == nil || moreItem(t, d, "Help") == nil {
		t.Fatal("More: the lock, full screen, reset and help")
	}
	var music *dockPanel
	for _, p := range d.panels {
		if p.key == "music" {
			music = p
		}
	}
	if music.obj.Visible() {
		t.Fatal("no music: no bar")
	}
	test.Tap(music.btn)
	if u.w.Canvas().Overlays().Top() == nil || music.obj.Visible() {
		t.Fatal("the music button opens the song list")
	}
}

// More opens a column of round buttons over it, as the dock's are, each
// with an icon and a short name; the lock and full screen are filled
// while on. A tap on one, beside the column or on More again, Esc or
// another page closes it.
func TestMoreColumn(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1300, 860))
	d := u.dash
	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	open := func() {
		t.Helper()
		test.Tap(d.more)
		if !d.moreOpen || u.w.Canvas().Overlays().Top() != d.moreLayer || !d.more.selected {
			t.Fatal("More opens its column, filled while it is open")
		}
	}
	closed := func(how string) {
		t.Helper()
		if d.moreOpen || d.more.selected || u.w.Canvas().Overlays().Top() != nil {
			t.Fatalf("%s should close More's column", how)
		}
	}

	open()
	var names []string
	for _, b := range d.moreBtns {
		if b.icon == nil || len([]rune(b.label)) > 11 || b.d != d.more.d || b.selected {
			t.Errorf("%q: an icon, a short name, the dock's size, nothing on", b.label)
		}
		names = append(names, b.label)
	}
	if got := strings.Join(names, ", "); got != "Lock, Full screen, Reset, Help" {
		t.Fatalf("More's column: %s", got)
	}
	col := d.moreLayer.Objects[1]
	cp, cs, mp := abs(col), col.Size(), abs(d.more)
	mid := mp.X + d.more.Size().Width/2
	if cp.Y+cs.Height > mp.Y || cp.X > mid || cp.X+cs.Width < mid || cp.X+cs.Width > u.w.Canvas().Size().Width {
		t.Fatalf("the column at %v, %v should stand over More at %v", cp, cs, mp)
	}
	if abs(d.moreBtns[0]).Y < cp.Y || abs(d.moreBtns[3]).Y+d.moreBtns[3].Size().Height > cp.Y+cs.Height {
		t.Fatal("the buttons are on the column's panel")
	}
	test.Tap(d.more)
	closed("More again")
	open()
	test.Tap(d.moreLayer.Objects[0].(*tapAway))
	closed("a tap beside it")
	open()
	u.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	closed("Esc")
	open()
	u.showPage(pageTasks)
	closed("another page")
	u.showPage(pageDash)

	moreAction(t, d, "Lock")
	if b := moreItem(t, d, "Lock"); !d.board.locked || !b.selected || b.icon != iconLock {
		t.Fatal("Lock locks the panels, and is filled with a closed lock while they are")
	}
	moreAction(t, d, "Lock")
	if b := moreItem(t, d, "Lock"); d.board.locked || b.selected || b.icon != iconUnlock {
		t.Fatal("Lock again unlocks them")
	}
	moreAction(t, d, "Help")
	if dialogShown(u) == nil || d.moreOpen {
		t.Fatal("Help opens Home's help")
	}
}

// The add field's pickers write the words they stand for, replacing the
// ones there; a #tag being typed is offered the tags used before.
func TestQuickAddPickersAndTags(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	if _, err := u.svc.QuickAdd("Vocab #french"); err != nil {
		t.Fatal(err)
	}
	u.showPage(pageTasks)
	p := u.tasks
	if !p.pick.due.Visible() || p.pick.days.Visible() {
		t.Fatal("to-dos: due, priority and pomodoros")
	}
	p.quick.SetText("Essay !1")
	pickMenu := func(m *fyne.Menu, label string) {
		t.Helper()
		for _, it := range m.Items {
			if it.Label == label {
				it.Action()
				return
			}
		}
		t.Fatalf("no %q", label)
	}
	pickMenu(p.wordMenu(tasks.FieldPriority, []string{"No priority", "Low", "Medium", "High"}, []string{"", "!1", "!2", "!3"}), "High")
	pickMenu(p.dueMenu(), "Tomorrow")
	if p.quick.Text != "Essay !3 tomorrow" || !strings.Contains(p.hint.Text, "high priority") || !strings.Contains(p.hint.Text, "due tomorrow") {
		t.Fatalf("picked: %q, %q", p.quick.Text, p.hint.Text)
	}
	p.quick.SetText("Read #fr")
	if !p.pick.tags.Visible() || len(p.pick.tags.Objects) != 1 {
		t.Fatal("#fr: #french offered")
	}
	test.Tap(p.pick.tags.Objects[0].(*widget.Button))
	if p.quick.Text != "Read #french " {
		t.Fatalf("completed: %q", p.quick.Text)
	}
	p.view.SetSelected(viewDaily)
	if p.pick.due.Visible() || !p.pick.days.Visible() {
		t.Fatal("daily: days and pomodoros")
	}
	p.quick.SetText("Gym")
	pickMenu(p.daysMenu(), "Monday")
	pickMenu(p.daysMenu(), "Thursday")
	if p.quick.Text != "Gym *mon *thu" {
		t.Fatalf("days: %q", p.quick.Text)
	}
	// Home's field says what it will add as it is typed.
	u.showPage(pageDash)
	u.dash.addEntry.SetText("Essay fri ~2")
	if !u.dash.addHint.Visible() || !strings.Contains(u.dash.addHint.Text, "2 pomodoros") {
		t.Fatalf("Home's preview: %q", u.dash.addHint.Text)
	}
}

// The keyboard shortcuts: pages, a new to-do, Settings, the timer on
// Space and the instructions on F1; a text field passes them on, and a
// dialog holds them.
func TestShortcuts(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	ctrl := fyne.KeyModifierShortcutDefault
	key := func(k fyne.KeyName, mod fyne.KeyModifier) {
		t.Helper()
		if !u.onShortcut(&desktop.CustomShortcut{KeyName: k, Modifier: mod}) {
			t.Fatalf("%s isn't a shortcut", k)
		}
	}
	key(fyne.Key2, ctrl)
	if u.current != pageTasks {
		t.Fatalf("Ctrl+2: page %d", u.current)
	}
	key(fyne.Key4, ctrl)
	if u.current != pageSched {
		t.Fatal("Ctrl+4: Calendar")
	}
	key(fyne.KeyN, ctrl)
	if u.current != pageTasks || u.tasks.view.Selected != viewTodos || u.w.Canvas().Focused() != u.tasks.quick {
		t.Fatal("Ctrl+N: the field to add a to-do")
	}
	u.tasks.quick.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.Key1, Modifier: ctrl}) // typing in the field
	if u.current != pageDash {
		t.Fatal("a text field passes the shortcuts on")
	}
	u.w.Canvas().Unfocus()
	key(fyne.KeyComma, ctrl)
	if u.current != pageSettings {
		t.Fatal("Ctrl+,: Settings")
	}
	key(fyne.KeyComma, ctrl)
	if u.current == pageSettings {
		t.Fatal("Ctrl+, again closes it")
	}
	u.typedKey(&fyne.KeyEvent{Name: fyne.KeySpace})
	if !u.svc.Focus().Running() {
		t.Fatal("Space starts the timer")
	}
	u.typedKey(&fyne.KeyEvent{Name: fyne.KeySpace})
	if !u.svc.Focus().Paused {
		t.Fatal("Space again pauses it")
	}
	u.typedKey(&fyne.KeyEvent{Name: fyne.KeyF1})
	if top := u.w.Canvas().Overlays().Top(); top == nil || !strings.Contains(labelsText(top), "Home is made of panels") {
		t.Fatal("F1: the page's help")
	}
	closeDialogs(u)
	showInfo("A dialog", "Open", u.w)
	key(fyne.Key2, ctrl)
	if u.current != pageDash {
		t.Fatal("a dialog holds the shortcuts")
	}
}

// Help text shows its first sentence; More… opens the rest there, Less
// folds it again.
func TestShortHelp(t *testing.T) {
	test.NewTempApp(t)
	laid := 0
	h := newShortHelp("First thing. Then more about it. And more.", func() { laid++ })
	if h.label.Text != "First thing." || h.more == nil {
		t.Fatalf("folded: %q", h.label.Text)
	}
	test.Tap(h.more)
	if h.label.Text != "First thing. Then more about it. And more." || h.more.Text != "Less" || laid != 1 {
		t.Fatalf("opened: %q", h.label.Text)
	}
	test.Tap(h.more)
	if h.label.Text != "First thing." || h.more.Text != "More…" {
		t.Fatal("folded again")
	}
	if one := newShortHelp("Only one sentence.", nil); one.more != nil {
		t.Fatal("nothing more to open")
	}
}

// Each page's ? opens its instructions; All instructions goes on to
// Settings → Instructions, opened there. The instructions can be searched,
// and list the shortcuts. What's this? opens a topic's.
func TestHelpInTheApp(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1280, 820))
	u.showPage(pageTasks)
	u.showHelp(pageHelp[u.current])
	top := u.w.Canvas().Overlays().Top()
	if top == nil || !strings.Contains(labelsText(top), "Two kinds of task") {
		t.Fatal("Tasks' help")
	}
	test.Tap(dialogButton(t, u, "All instructions"))
	if u.current != pageSettings || u.settings.tabs.SelectedIndex() != tabInstructions || !u.instr.items["tasks"].Open {
		t.Fatal("All instructions: Settings → Instructions at Tasks")
	}
	u.filterInstructions("ctrl+n")
	if len(u.instr.acc.Items) != 1 || u.instr.acc.Items[0].Title != "Keyboard shortcuts" || !u.instr.acc.Items[0].Open {
		t.Fatalf("search: %d topics", len(u.instr.acc.Items))
	}
	u.filterInstructions("")
	if len(u.instr.acc.Items) != len(helpTopics) {
		t.Fatal("no search: every topic")
	}
	for _, k := range pageHelp {
		helpFor(k) // each page has its topic
	}
	u.settings.tabs.SelectIndex(tabBlocking)
	var link *widget.Button
	for _, b := range deepFind[*widget.Button](u.settings.restrict.obj) {
		if b.Text == "What's this?" {
			link = b
		}
	}
	if link == nil {
		t.Fatal("the blocking restriction's What's this?")
	}
	test.Tap(link)
	if top := u.w.Canvas().Overlays().Top(); !strings.Contains(labelsText(top), "Two restrictions set how hard loosening is") {
		t.Fatal("What's this? opens its topic")
	}
}

// The getting-started guide picks the list a focus session blocks and the
// two restrictions (a password for one that needs it), then starts a
// session; it is marked seen, finished or skipped.
func TestGettingStartedGuide(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.showGuide()
	next := func() { t.Helper(); test.Tap(dialogButton(t, u, "Next")) }
	if !strings.Contains(labelsText(u.w.Canvas().Overlays().Top()), "1 of 3") {
		t.Fatal("step 1")
	}
	next()
	g := u.w.Canvas().Overlays().Top()
	if !strings.Contains(labelsText(g), "2 of 3") {
		t.Fatal("step 2")
	}
	var timer, blocking *widget.Select
	for _, sel := range deepFind[*widget.Select](g) {
		switch sel.Options[0] {
		case "Password only":
			blocking = sel
		case "No restriction":
			timer = sel
		}
	}
	if timer == nil || blocking == nil {
		t.Fatal("the two restrictions")
	}
	timer.SetSelected("Wait")
	blocking.SetSelected("Strict")
	next()
	if !strings.Contains(dialogError(u), "password") {
		t.Fatalf("Strict needs a password: %q", dialogError(u))
	}
	for _, e := range deepFind[*noPasteEntry](g) {
		if e.Password {
			test.Type(e, "1234")
		}
	}
	next()
	if st := u.svc.Settings(); st.TimerLevel != model.LevelWait || st.ProtectionLevel != model.LevelStrict || st.Password != "1234" {
		t.Fatalf("made: %q %q", st.TimerLevel, st.ProtectionLevel)
	}
	if !strings.Contains(labelsText(u.w.Canvas().Overlays().Top()), "3 of 3") {
		t.Fatal("step 3")
	}
	test.Tap(dialogButton(t, u, "Start a focus session"))
	var seen bool
	u.svc.LoadPref("guide.done", &seen)
	if !u.svc.Focus().Running() || !seen || u.w.Canvas().Overlays().Top() != nil {
		t.Fatalf("started %v, seen %v", u.svc.Focus().Running(), seen)
	}
}
