package ui

import (
	"image/color"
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
func entryWith(t *testing.T, u *UI, text string) *widget.Entry {
	t.Helper()
	for _, e := range deepFind[*widget.Entry](u.w.Canvas().Overlays().Top()) {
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
	if !u.svc.PasswordNeeded() {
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
	test.Tap(dialogButton(t, u, "Save"))
	pw, _ := u.w.Canvas().Focused().(*widget.Entry)
	if pw == nil || !pw.Password || dialogError(u) == "" {
		t.Fatalf("asks for the password in the editor; error %q", dialogError(u))
	}
	test.Type(pw, "0000")
	test.Tap(dialogButton(t, u, "Save"))
	if dialogError(u) != "Wrong password" || entryWith(t, u, "Later") == nil {
		t.Fatalf("wrong password: %q", dialogError(u))
	}
	test.Type(pw, "1234")
	test.Tap(dialogButton(t, u, "Save"))
	if u.w.Canvas().Overlays().Top() != nil {
		t.Fatalf("saved with the password; error %q", dialogError(u))
	}
	for _, s := range u.svc.Schedules() {
		if s.ID == sc.ID && (s.Title != "Later" || s.Enabled) {
			t.Fatalf("title %q, enabled %v", s.Title, s.Enabled)
		}
	}
}

// A mistake in Add time is shown in the dialog, which keeps what was typed.
func TestAddTimeKeepsInputOnError(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageStats)
	u.stats.log.addTimeDialog()
	d := u.w.Canvas().Overlays().Top()
	start := entryWith(t, u, time.Now().Add(-time.Hour).Format("15:04"))
	start.SetText("9.30")
	entryWith(t, u, "30").SetText("45")
	test.Tap(dialogButton(t, u, "Add"))
	if u.w.Canvas().Overlays().Top() != d || dialogError(u) != "Start time must look like 14:30" {
		t.Fatalf("a bad start keeps the dialog open; error %q", dialogError(u))
	}
	entryWith(t, u, "45").SetText("0")
	start.SetText(time.Now().Add(-time.Hour).Format("15:04"))
	test.Tap(dialogButton(t, u, "Add"))
	if u.w.Canvas().Overlays().Top() != d || dialogError(u) == "" {
		t.Fatal("no minutes: the dialog stays open")
	}
}

// Just after midnight, Add time suggests an hour ago yesterday, not a
// time later today.
func TestAddTimeDefaultsAfterMidnight(t *testing.T) {
	now := time.Date(2026, 10, 16, 0, 30, 0, 0, time.Local)
	day, start := addTimeDefaults(now)
	if day.Day() != 15 || start != "23:30" {
		t.Fatalf("suggests %s %s", day.Format("2 Jan"), start)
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

// After a theme change the Calendar and Stats legends use the new theme's
// colours, like the charts.
func TestLegendsFollowTheTheme(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	for _, mode := range []string{model.ThemeLight, model.ThemeDark} {
		st := u.svc.Settings()
		st.Theme = mode
		if err := u.svc.SaveSettings(st, ""); err != nil {
			t.Fatal(err)
		}
		u.showPage(pageSched)
		if c := legendColors(u.sched.root); !c[cFocus()] || !c[cProductive()] {
			t.Errorf("%s theme: the calendar legend has %v, not %v and %v", mode, c, cFocus(), cProductive())
		}
		u.showPage(pageStats)
		if c := legendColors(u.stats.taskLegend); !c[cDistracting()] || !c[cProductive()] {
			t.Errorf("%s theme: the tasks legend on Stats has %v", mode, c)
		}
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
