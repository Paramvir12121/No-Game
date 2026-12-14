package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
)

// dialogError is the error a checked form shows, or "".
func dialogError(u *UI) string {
	for _, l := range deepFind[*widget.Label](u.w.Canvas().Overlays().Top()) {
		if l.Visible() && l.Importance == widget.DangerImportance {
			return l.Text
		}
	}
	return ""
}

// entryWith is the dialog's text field that shows text.
func entryWith(t *testing.T, u *UI, text string) *keyEntry {
	t.Helper()
	for _, e := range deepFind[*keyEntry](u.w.Canvas().Overlays().Top()) {
		if e.Text == text {
			return e
		}
	}
	t.Fatalf("no field shows %q", text)
	return nil
}

// A mistake in the block editor is shown in it; nothing typed is lost.
func TestBlockEditorKeepsInputOnError(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSched)
	u.sched.tapped(calIDSlot + 2*24 + 14) // Wednesday 14:00
	ed := u.w.Canvas().Overlays().Top()
	entryWith(t, u, "15:00").SetText("25:00")
	test.Tap(dialogButton(t, u, "Save"))
	if u.w.Canvas().Overlays().Top() != ed || dialogError(u) != "Times must look like 09:00 or 21:30" {
		t.Fatalf("a bad time keeps the editor open with the error; error %q", dialogError(u))
	}
	entryWith(t, u, "25:00").SetText("15:00")
	test.Tap(dialogButton(t, u, "Save"))
	if u.w.Canvas().Overlays().Top() != ed || dialogError(u) != "A schedule needs a title" {
		t.Fatalf("no title: error %q", dialogError(u))
	}
	entryWith(t, u, "").SetText("Deep work")
	n := len(u.svc.Schedules())
	test.Tap(dialogButton(t, u, "Save"))
	if u.w.Canvas().Overlays().Top() != nil || len(u.svc.Schedules()) != n+1 {
		t.Fatalf("saved and closed; error %q", dialogError(u))
	}
}

// Weakening a block that is blocking right now asks for the password in the
// editor, and a wrong one doesn't throw the changes away. Renaming it
// doesn't ask.
func TestBlockEditorAsksForThePassword(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	now := time.Now()
	m := now.Hour()*60 + now.Minute()
	sc, err := u.svc.SaveSchedule(model.Schedule{Title: "Now", DaysMask: model.AllDays, StartMin: (m + 24*60 - 30) % (24 * 60),
		EndMin: (m + 60) % (24 * 60), BlockListID: u.svc.Settings().FocusBlockListID, Enabled: true, Color: "#2a78d6"}, "")
	if err != nil {
		t.Fatal(err)
	}
	st := u.svc.Settings()
	st.Password, st.RequirePassword = "1234", true
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if len(u.svc.Policy().Active) == 0 {
		t.Skip("the block isn't active")
	}
	u.sched.editDialog(sc)
	entryWith(t, u, "Now").SetText("Renamed")
	test.Tap(dialogButton(t, u, "Save"))
	if u.w.Canvas().Overlays().Top() != nil {
		t.Fatalf("renaming doesn't need the password; error %q", dialogError(u))
	}
	sc.Title = "Renamed"
	u.sched.editDialog(sc)
	entryWith(t, u, "Renamed").SetText("Later")
	for _, c := range deepFind[*widget.Check](u.w.Canvas().Overlays().Top()) {
		if c.Text == "Enabled" {
			c.SetChecked(false)
		}
	}
	editor := u.w.Canvas().Overlays().Top()
	test.Tap(dialogButton(t, u, "Save"))
	if pw, _ := u.w.Canvas().Focused().(*noPasteEntry); pw == nil || !pw.Password || u.w.Canvas().Overlays().Top() == editor {
		t.Fatal("asks for an unlock over the editor")
	}
	answerUnlock(t, u, "0000")
	if dialogError(u) != "Wrong password" {
		t.Fatalf("wrong password: %q", dialogError(u))
	}
	answerUnlock(t, u, "1234")
	if u.w.Canvas().Overlays().Top() != nil {
		t.Fatalf("saved with the password; error %q", dialogError(u))
	}
	for _, s := range u.svc.Schedules() {
		if s.ID == sc.ID && (s.Title != "Later" || s.Enabled) {
			t.Fatalf("title %q, enabled %v", s.Title, s.Enabled)
		}
	}
}

// Add study time: the slider picks up to an hour in steps of 5, a chip
// picks the task (one of today's, No task or a typed one), and Add
// records it ending now. A mistake is said under the button, and what
// was picked stays.
func TestAddStudyTime(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageStats)
	// Adding time redraws Stats a moment later: not after this test ends.
	u.stats.after = func(time.Duration, func()) {}
	l := u.stats.log
	if l.mins.Min != 5 || l.mins.Max != 60 || l.mins.Step != 5 {
		t.Fatalf("slider %v–%v by %v", l.mins.Min, l.mins.Max, l.mins.Step)
	}
	l.mins.SetValue(45)
	if l.minsLbl.Text != "45 min" || l.addBtn.Text != "Add 45 min" {
		t.Fatalf("shows %q, button %q", l.minsLbl.Text, l.addBtn.Text)
	}
	chip := func(name string) *kbButton {
		t.Helper()
		for _, o := range l.chips.Objects {
			if b := o.(*kbButton); b.Text == name {
				return b
			}
		}
		t.Fatalf("no %q chip", name)
		return nil
	}
	// The test UI's one task, then No task (picked at first) and Other….
	if chip("No task").Importance != widget.HighImportance || chip("Other…") == nil {
		t.Fatal("No task isn't picked at first")
	}
	test.Tap(chip("Read chapter 4 #french"))
	if chip("Read chapter 4 #french").Importance != widget.HighImportance || chip("No task").Importance == widget.HighImportance {
		t.Fatal("the tapped task isn't the one picked")
	}
	test.Tap(l.addBtn)
	entries, _ := u.svc.EntriesOn(time.Now())
	if len(entries) != 1 || entries[0].Seconds != 45*60 || u.svc.TaskTitle(entries[0].TaskID) != "Read chapter 4 #french" ||
		time.Since(entries[0].End) > time.Minute || !l.status.Visible() || !strings.HasPrefix(l.status.Text, "Added 45 min to Read chapter 4") {
		t.Fatalf("entries %+v, said %q", entries, l.status.Text)
	}
	// The same again overlaps it: said, and the picks stay.
	test.Tap(l.addBtn)
	if l.status.Importance != widget.DangerImportance || !strings.Contains(l.status.Text, "already recorded") || l.minutes() != 45 {
		t.Fatalf("an overlap says %q (%v)", l.status.Text, l.status.Importance)
	}
	// Earlier, at a time typed; a new task typed under Other….
	test.Tap(chip("Other…"))
	if !l.other.e.Visible() {
		t.Fatal("Other… shows no field to type a task in")
	}
	l.other.e.SetText("Flashcards")
	l.endAt.SetText("bad")
	if l.earlier.Selected != endedEarlier {
		t.Fatal("typing a time doesn't pick Earlier")
	}
	test.Tap(l.addBtn)
	if !strings.Contains(l.status.Text, "like 14:30") {
		t.Fatalf("a bad time says %q", l.status.Text)
	}
}

// Finished earlier at a time still to come today means yesterday (just
// after midnight, 23:30 is last night); just now ends now.
func TestStudySpan(t *testing.T) {
	now := time.Date(2026, 10, 16, 0, 30, 0, 0, time.Local)
	if s, _ := studySpan(now, 30, false, ""); !s.Equal(now.Add(-30 * time.Minute)) {
		t.Fatalf("just now: starts %v", s)
	}
	if s, _ := studySpan(now, 60, true, "23:30"); !s.Equal(time.Date(2026, 10, 15, 22, 30, 0, 0, time.Local)) {
		t.Fatalf("23:30 just after midnight: starts %v", s)
	}
	if s, _ := studySpan(now, 15, true, " 00:20 "); !s.Equal(time.Date(2026, 10, 16, 0, 5, 0, 0, time.Local)) {
		t.Fatalf("00:20: starts %v", s)
	}
	if _, err := studySpan(now, 15, true, "9.30"); err == nil {
		t.Fatal("9.30 is taken")
	}
}

// The app lives in the tray for days: the calendar follows the current
// week, unless another week was picked.
func TestCalendarMovesOnToTheNewWeek(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	p := u.sched
	// As if the app had been started two weeks ago, on that week.
	old := app.WeekStart(time.Now().AddDate(0, 0, -14))
	p.start, p.thisWk = old, old
	u.showPage(pageSched)
	if !p.week.Start.Equal(app.WeekStart(time.Now())) {
		t.Fatalf("shows the week of %s, not this week", p.week.Start.Format("2 Jan"))
	}
	// A week picked by hand stays, minute after minute.
	p.showWeek(time.Now().AddDate(0, 0, 21))
	u.everyMinute()
	if p.week.Start.Equal(app.WeekStart(time.Now())) {
		t.Fatal("a week picked by hand should stay")
	}
}

// legendColors are the swatch colours of the legends under o.
func legendColors(o fyne.CanvasObject) map[color.Color]bool {
	out := map[color.Color]bool{}
	for _, r := range deepFind[*canvas.Rectangle](o) {
		if r.MinSize() == fyne.NewSize(10, 10) {
			out[r.FillColor] = true
		}
	}
	return out
}

// The Calendar and Stats legends use the charts' colours.
func TestLegendsUseTheChartColours(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSched)
	if c := legendColors(u.sched.root); !c[cFocus()] || !c[cProductive()] {
		t.Errorf("the calendar legend has %v, not %v and %v", c, cFocus(), cProductive())
	}
	u.showPage(pageStats)
	if c := legendColors(u.stats.taskLegend); !c[cDistracting()] || !c[cProductive()] {
		t.Errorf("the tasks legend on Stats has %v", c)
	}
}

// The tasks in a day's "+N more" list open the task editor, as on the
// calendar.
func TestDayListTasksOpenTheEditor(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	for _, n := range []string{"Alpha", "Bravo", "Charlie", "Delta", "Echo", "Foxtrot"} {
		if _, err := u.svc.QuickAdd(n + " today 11pm"); err != nil {
			t.Fatal(err)
		}
	}
	u.showPage(pageSched)
	p := u.sched
	today := int(time.Now().Weekday()+6) % 7
	p.dayDialog(today)
	var foxtrot *widget.Button
	for _, b := range deepFind[*widget.Button](u.w.Canvas().Overlays().Top()) {
		if b.Text == "Foxtrot" {
			foxtrot = b
		}
	}
	if foxtrot == nil {
		t.Fatal("Foxtrot can't be clicked")
	}
	test.Tap(foxtrot)
	var title string
	for _, x := range deepFind[*canvas.Text](u.w.Canvas().Overlays().Top()) {
		if x.TextSize == dialogTitleSize {
			title = x.Text
		}
	}
	if title != "Edit to-do" || entryWith(t, u, "Foxtrot") == nil || len(u.w.Canvas().Overlays().List()) != 1 {
		t.Fatalf("clicking a task edits it, in place of the list: %q", title)
	}
}
