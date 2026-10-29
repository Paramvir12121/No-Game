package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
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
	for _, e := range deepFind[*keyEntry](top) {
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
	// The colour is a swatch opening two rows of them, not a drop-down.
	if n := len(deepFind[*colorSwatch](top)); n != 1 {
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

// The colour chosen shows as one swatch; tapping it opens the palette, two
// rows, and a colour picked there closes it.
func TestColorPicker(t *testing.T) {
	test.NewTempApp(t)
	var got string
	p := newColorPicker(func(c string) { got = c })
	w := test.NewWindow(container.NewVBox(p.obj, layout.NewSpacer()))
	defer w.Close()
	w.Resize(fyne.NewSize(500, 300))
	p.SetSelected("#123456") // not in the palette: kept, nothing ringed
	for _, s := range p.swatches {
		if s.chosen {
			t.Fatal("nothing chosen")
		}
	}
	if p.current.hex != "#123456" {
		t.Fatal("the colour chosen shows")
	}
	test.Tap(p.current)
	if w.Canvas().Overlays().Top() == nil {
		t.Fatal("the palette opens")
	}
	if a, b := p.swatches[0].Position().Y, p.swatches[colorRow].Position().Y; b <= a {
		t.Fatal("two rows")
	}
	test.Tap(p.swatches[colorRow+3])
	if got != userColors[colorRow+3] || p.Selected != got || !p.swatches[colorRow+3].chosen || p.current.hex != got {
		t.Fatalf("picked %q", got)
	}
	if w.Canvas().Overlays().Top() != nil {
		t.Fatal("picking closes it")
	}
}

func TestCalendarTasksDoneDuringFocus(t *testing.T) {
	test.NewTempApp(t)
	now := time.Date(2026, 10, 15, 11, 0, 0, 0, time.Local) // Thursday
	mon := app.WeekStart(now)
	tue := mon.AddDate(0, 0, 1)
	w := &app.CalWeek{Start: mon, TaskTitles: map[int64]string{},
		Focus: []model.TimeEntry{{Start: tue.Add(9 * time.Hour), End: tue.Add(11 * time.Hour), Seconds: 7200}}}
	w.Tasks = []app.CalTask{
		{TaskID: 1, Title: "Essay", Day: tue, At: tue.Add(10 * time.Hour), State: app.CalDone},   // during focus
		{TaskID: 2, Title: "Laundry", Day: tue, At: tue.Add(18 * time.Hour), State: app.CalDone}, // after it
		{TaskID: 3, Title: "Gym", Day: tue, State: app.CalMissed},
	}
	// The task row lists only what wasn't done during focus time.
	var row []string
	for _, x := range stripTasks(w)[1] {
		row = append(row, x.Title)
	}
	if strings.Join(row, ",") != "Laundry,Gym" {
		t.Fatalf("task row %v", row)
	}
	// The focus block shows only its minutes; the task done in it is in
	// its tooltip.
	objs, hits := calGridDraw(w, nil, now)(fyne.NewSize(1000, 24*calHourH))
	var names []string
	for _, o := range objs {
		if x, ok := o.(*canvas.Text); ok {
			names = append(names, x.Text)
		}
	}
	if all := strings.Join(names, "|"); strings.Contains(all, "Essay") || !strings.Contains(all, "120m") {
		t.Fatalf("focus block texts %v", names)
	}
	dots := 0
	for _, o := range objs {
		if _, ok := o.(*canvas.Circle); ok {
			dots++
		}
	}
	if dots != 1 { // the one on the line at now
		t.Fatalf("%d dots: no tick dots in the focus block", dots)
	}
	tipOK := false
	for _, h := range hits {
		tipOK = tipOK || strings.Contains(h.tip, "done: Essay (10:00)")
	}
	if !tipOK {
		t.Fatal("the focus tip names the task done")
	}
	// The top shows the share done as a bar: 2 of 3, green over orange.
	objs, hits = calHeadDraw(w, now)(fyne.NewSize(1000, calHeadH))
	tip := ""
	for _, h := range hits {
		tip += h.tip
	}
	if tip != "2 of 3 tasks done · 1 not done" {
		t.Fatalf("head tip %q", tip)
	}
	var green, orange float32
	for _, o := range objs {
		if r, ok := o.(*canvas.Rectangle); ok {
			switch r.FillColor {
			case cProductive():
				green = r.Size().Width
			case calOrange():
				orange = r.Size().Width
			}
		}
	}
	if orange == 0 || green < orange*0.6 || green > orange*0.7 {
		t.Fatalf("bar green %v of %v", green, orange)
	}
}

func TestBlockDialogPickers(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSched)
	p := u.sched
	// A new block from the button starts today.
	for _, b := range deepFind[*widget.Button](p.root) {
		if b.Text == "Schedule blocks" {
			test.Tap(b)
		}
	}
	for _, b := range deepFind[*widget.Button](u.w.Canvas().Overlays().Top()) {
		if b.Text == "New block" {
			test.Tap(b)
		}
	}
	top := u.w.Canvas().Overlays().Top()
	var dates, times []*keyEntry
	for _, e := range deepFind[*keyEntry](top) {
		if b, ok := e.ActionItem.(*widget.Button); ok {
			if b.Icon == theme.CalendarIcon() {
				dates = append(dates, e)
			} else {
				times = append(times, e)
			}
		}
	}
	if len(dates) != 3 || len(times) != 2 {
		t.Fatalf("%d date fields, %d time fields", len(dates), len(times))
	}
	if today := time.Now().Format("2006-01-02"); dates[0].Text != today {
		t.Fatalf("Starts on %q, want today %s", dates[0].Text, today)
	}
	// The time picker sets hours and minutes.
	test.Tap(times[0].ActionItem.(*widget.Button))
	pick := u.w.Canvas().Overlays().Top()
	for _, label := range []string{"14", ":30"} {
		for _, b := range deepFind[*widget.Button](pick) {
			if b.Text == label {
				test.Tap(b)
				break
			}
		}
	}
	if times[0].Text != "14:30" {
		t.Fatalf("From %q", times[0].Text)
	}
	// The calendar picker fills a date in; for skip dates it adds one.
	test.Tap(dates[2].ActionItem.(*widget.Button))
	cal := deepFind[*widget.Calendar](u.w.Canvas().Overlays().Top())
	if len(cal) != 1 {
		t.Fatal("a calendar opens")
	}
	for _, b := range deepFind[*widget.Button](cal[0]) {
		if b.Text == "20" {
			test.Tap(b)
			break
		}
	}
	if !strings.HasSuffix(dates[2].Text, "-20") {
		t.Fatalf("skip dates %q", dates[2].Text)
	}
}

// On the days the clocks change, blocks are drawn at their clock times and
// never past the end of the grid.
func TestCalendarDaylightSaving(t *testing.T) {
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Skip(err)
	}
	at := func(m time.Month, d, h int) time.Time { return time.Date(2026, m, d, h, 0, 0, 0, loc) }
	for _, c := range []struct {
		name     string
		mon      time.Time
		from, to time.Time
		want     [2]float32
	}{
		{"clocks go back", at(10, 19, 0), at(10, 25, 9), at(10, 25, 10), [2]float32{9, 10}},
		{"clocks go forward", at(3, 23, 0), at(3, 29, 9), at(3, 29, 10), [2]float32{9, 10}},
		{"to midnight on a 25-hour day", at(10, 19, 0), at(10, 25, 22), at(10, 26, 0), [2]float32{22, 24}},
		{"to midnight on a 23-hour day", at(3, 23, 0), at(3, 29, 22), at(3, 30, 0), [2]float32{22, 24}},
	} {
		segs := daySegs(c.mon, c.from, c.to)
		if len(segs) != 1 || segs[0].col != 6 || segs[0].from != c.want[0] || segs[0].to != c.want[1] {
			t.Errorf("%s: %+v, want Sunday %v", c.name, segs, c.want)
		}
	}
	if h := wallHours(at(10, 25, 15).Add(30*time.Minute), at(10, 26, 0)); h != 15.5 {
		t.Errorf("the now line at 15:30 is drawn at %v", h)
	}
}

// A day's focused time counts overlapping entries once, as Stats does.
func TestCalendarFocusCountsOverlapsOnce(t *testing.T) {
	start := time.Date(2026, 10, 5, 0, 0, 0, 0, time.Local)
	at := start.Add(10 * time.Hour)
	w := &app.CalWeek{Start: start, Focus: []model.TimeEntry{
		{Source: model.EntryPomodoro, Start: at, End: at.Add(time.Hour), Seconds: 3600},
		{Source: model.EntryManual, Start: at.Add(30 * time.Minute), End: at.Add(90 * time.Minute), Seconds: 3600},
	}}
	if got := focusPerDay(w)[0]; got != 90*60 {
		t.Fatalf("Monday focused %d s, want 5400 (10:00–11:30)", got)
	}
}

// A block skipped while it was on ends with a red line at the skip; a block
// that was deleted since is drawn but can't be opened.
func TestCalendarSkippedAndEndedBlocks(t *testing.T) {
	test.NewTempApp(t)
	now := time.Date(2026, 10, 15, 11, 0, 0, 0, time.Local) // Thursday
	mon := app.WeekStart(now)
	tue := mon.AddDate(0, 0, 1)
	w := &app.CalWeek{Start: mon, TaskTitles: map[int64]string{}}
	scheds := []model.Schedule{
		{ID: 1, Title: "Study", DaysMask: 1 << 2, StartMin: 9 * 60, EndMin: 12 * 60, Color: "#6250d6", Enabled: true,
			Exceptions: []string{"2026-10-13"}, SkippedAt: map[string]time.Time{"2026-10-13": tue.Add(10*time.Hour + 30*time.Minute)}},
		{ID: 2, Title: "Gone", DaysMask: 1 << 1, StartMin: 13 * 60, EndMin: 14 * 60, Color: "#d65050", Enabled: true,
			EndedAt: now.Add(-time.Hour)},
	}
	objs, hits := calGridDraw(w, scheds, now)(fyne.NewSize(1000, 24*calHourH))
	tips := map[string]int{}
	for _, h := range hits {
		tips[h.tip] = h.id
	}
	if id, ok := tips["Study · Tue 09:00–10:30 · skipped at 10:30 · click to edit"]; !ok || id != 1 {
		t.Fatalf("tips %v", tips)
	}
	if id, ok := tips["Gone · Mon 13:00–14:00"]; !ok || id != calIDNone {
		t.Fatalf("tips %v", tips)
	}
	red := 0
	for _, o := range objs {
		if l, ok := o.(*canvas.Line); ok && l.StrokeColor == cSkipped() {
			red++
			if y := l.Position1.Y; y < 10.5*calHourH-2 || y > 10.5*calHourH {
				t.Errorf("the red line is at %v, want the skip at 10:30", y)
			}
		}
	}
	if red != 1 {
		t.Fatalf("%d red lines", red)
	}
}
