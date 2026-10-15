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

func TestCalendarPage(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	if u.navs[pageSched].label != "Calendar" {
		t.Fatalf("nav says %q", u.navs[pageSched].label)
	}
	u.showPage(pageSched)
	p := u.sched
	if p.week == nil || !p.week.Start.Equal(app.WeekStart(time.Now())) {
		t.Fatal("opens on this week")
	}
	// Weeks go back and forth; there is no month or day view.
	p.showWeek(p.start.AddDate(0, 0, 7))
	if d := p.week.Start.Sub(app.WeekStart(time.Now())); d < 6*24*time.Hour || d > 8*24*time.Hour {
		t.Fatalf("next week starts %v", p.week.Start)
	}
	p.showWeek(time.Now())

	// Clicking an empty hour opens a new block on that day and hour.
	p.tapped(calIDSlot + 2*24 + 14) // Wednesday 14:00
	top := u.w.Canvas().Overlays().Top()
	var title string
	for _, x := range deepFind[*canvas.Text](top) {
		if strings.Contains(x.Text, "schedule block") {
			title = x.Text
		}
	}
	if title != "New schedule block" {
		t.Fatalf("dialog %q", title)
	}
	var times []string
	for _, e := range deepFind[*widget.Entry](top) {
		if strings.Contains(e.Text, ":") {
			times = append(times, e.Text)
		}
	}
	checked := map[string]bool{}
	for _, g := range deepFind[*widget.CheckGroup](top) {
		for _, s := range g.Selected {
			checked[s] = true
		}
	}
	if strings.Join(times, " ") != "14:00 15:00" || len(checked) != 1 || !checked["Wed"] {
		t.Fatalf("times %v, days %v", times, checked)
	}
	// The colour is two rows of swatches, not a drop-down.
	if n := len(deepFind[*colorSwatch](top)); n < 16 || n != 2*colorRow {
		t.Fatalf("%d swatches", n)
	}
	if len(deepFind[*widget.Select](top)) != 2 { // the block list and the action, no colour
		t.Fatal("no colour drop-down")
	}
	top.Hide()
	u.w.Canvas().Overlays().Remove(top)

	// The Schedule blocks button lists the blocks.
	var blocks *widget.Button
	for _, b := range deepFind[*widget.Button](p.root) {
		if b.Text == "Schedule blocks" {
			blocks = b
		}
	}
	if blocks == nil {
		t.Fatal("no Schedule blocks button")
	}
	test.Tap(blocks)
	var names []string
	for _, l := range deepFind[*widget.Label](u.w.Canvas().Overlays().Top()) {
		names = append(names, l.Text)
	}
	if !strings.Contains(strings.Join(names, "|"), "Study") {
		t.Fatalf("blocks dialog shows %v", names)
	}
}

func TestCalendarDrawing(t *testing.T) {
	test.NewTempApp(t)
	now := time.Date(2026, 10, 15, 11, 0, 0, 0, time.Local) // Thursday
	mon := app.WeekStart(now)
	day := func(i int) time.Time { return mon.AddDate(0, 0, i) }
	w := &app.CalWeek{Start: mon, TaskTitles: map[int64]string{7: "Essay"},
		Focus: []model.TimeEntry{{TaskID: 7, Start: day(3).Add(9 * time.Hour), End: day(3).Add(9*time.Hour + 50*time.Minute), Seconds: 3000}},
	}
	w.Tasks = append(w.Tasks,
		app.CalTask{TaskID: 1, Title: "Stretch", Daily: true, Day: day(2), At: day(2).Add(8 * time.Hour), State: app.CalDone},
		app.CalTask{TaskID: 2, Title: "Essay", Day: day(2), At: day(2).Add(23*time.Hour + 59*time.Minute), State: app.CalMissed})
	for i := 0; i < 7; i++ {
		w.Tasks = append(w.Tasks, app.CalTask{TaskID: int64(10 + i), Title: "Read", Day: day(4), State: app.CalUpcoming})
	}
	scheds := []model.Schedule{{ID: 3, Title: "Deep work", DaysMask: 1 << 4, StartMin: 9 * 60, EndMin: 12 * 60, Color: "#6250d6", Enabled: true}}

	_, hits := calStripDraw(w)(fyne.NewSize(1000, 100))
	tips := map[string]int{}
	for _, h := range hits {
		tips[h.tip] = h.id
	}
	if id, ok := tips["Done · Stretch · daily task · ticked at 08:00 · click to edit"]; !ok || id != calIDTask+1 {
		t.Fatalf("tips %v", tips)
	}
	if _, ok := tips["Not done · Essay · due Wed 23:59 · click to edit"]; !ok {
		t.Fatalf("tips %v", tips)
	}
	if id := tips["Show all of this day's tasks"]; id != calIDMore+4 { // seven on Friday: four and "+3 more"
		t.Fatalf("more %v", tips)
	}
	if rows := calStripRows(w); rows != calMaxRows {
		t.Fatalf("%d rows", rows)
	}

	objs, hits := calGridDraw(w, scheds, now)(fyne.NewSize(1000, 24*calHourH))
	var block, focus *canvas.Rectangle
	for _, o := range objs {
		if r, ok := o.(*canvas.Rectangle); ok {
			c := color.NRGBAModel.Convert(r.FillColor).(color.NRGBA)
			switch {
			case c.R == 0x62 && c.G == 0x50 && c.B == 0xd6:
				block = r
			case r.FillColor == cFocus():
				focus = r
			}
		}
	}
	if block == nil || color.NRGBAModel.Convert(block.FillColor).(color.NRGBA).A == 0xff {
		t.Fatal("schedule blocks are semi-transparent")
	}
	if focus == nil {
		t.Fatal("focus time is a solid block")
	}
	// Inside a block, focus time has a lane of its own: it hides nothing.
	if block.Position().X+block.Size().Width > focus.Position().X {
		t.Fatalf("focus at x=%v covers the block ending at %v", focus.Position().X, block.Position().X+block.Size().Width)
	}
	if focus.Position().Y != 9*calHourH+1 || focus.Size().Height < 50*calHourH/60-2 {
		t.Fatalf("focus block at %v size %v", focus.Position(), focus.Size())
	}
	found := false
	for _, h := range hits {
		if strings.HasPrefix(h.tip, "Focused 50 min · 09:00–09:50 · Essay") {
			found = true
		}
	}
	if !found {
		t.Fatal("focus tip")
	}
}

func TestColorPicker(t *testing.T) {
	test.NewTempApp(t)
	var got string
	p := newColorPicker(func(c string) { got = c })
	p.SetSelected("#123456") // not in the palette: kept, nothing ringed
	for _, s := range p.swatches {
		if s.chosen {
			t.Fatal("nothing chosen")
		}
	}
	test.Tap(p.swatches[colorRow+3])
	if got != userColors[colorRow+3] || p.Selected != got || !p.swatches[colorRow+3].chosen {
		t.Fatalf("picked %q", got)
	}
	w := test.NewWindow(p.obj)
	defer w.Close()
	w.Resize(p.obj.MinSize())
	if a, b := p.swatches[0].Position().Y, p.swatches[colorRow].Position().Y; b <= a {
		t.Fatal("two rows")
	}
}
