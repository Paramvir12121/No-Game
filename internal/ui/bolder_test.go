package ui

import (
	"image/color"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"nogame/internal/app"
	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/policy"
)

// The timer panel is outlined in what it is doing: focus amber, a break's
// green, the wait after a break (blocking's colour once it drags on), half
// strength while paused, the plain glass edge when idle.
func TestTimerFrameFollowsTheSession(t *testing.T) {
	u := newTestUI(t)
	d, now := u.dash, time.Now()
	for _, c := range []struct {
		name  string
		fs    focus.State
		color any
		width float32
	}{
		{"idle", focus.State{Phase: model.PhaseIdle}, panelStroke(), 1},
		{"focus", focus.State{Phase: model.PhaseFocus}, cFocus(), sessionFrameW},
		{"paused", focus.State{Phase: model.PhaseFocus, Paused: true}, withAlpha(cFocus(), 0x80), sessionFrameW},
		{"break", focus.State{Phase: model.PhaseShortBreak}, cBreak(), sessionFrameW},
		{"just back", focus.State{Phase: model.PhaseIdle, Wait: focus.Wait{EndedAt: now.Add(-time.Minute)}}, focusInk, sessionFrameW},
		{"drifting", focus.State{Phase: model.PhaseIdle, Wait: focus.Wait{EndedAt: now.Add(-10 * time.Minute)}}, cBlocks(), sessionFrameW},
	} {
		d.showFrame(c.fs, now)
		if f := d.timerFrame; f.StrokeColor != c.color || f.StrokeWidth != c.width {
			t.Errorf("%s: %v at %v", c.name, f.StrokeColor, f.StrokeWidth)
		}
	}
}

// Numbers wear what they mean; a nought stays plain.
func TestStatNumbersWearTheirMeaning(t *testing.T) {
	newTestUI(t)
	s := newStatTile("Times blocked").colored(cBlocks)
	s.set("4", "")
	if s.value.Color != cBlocks() {
		t.Fatal("4 times blocked: blocking's colour")
	}
	s.set("0", "")
	if s.value.Color == cBlocks() {
		t.Fatal("none: plain")
	}
}

// A task's title leads its row: larger than the text and bold while open;
// a done one's isn't.
func TestTaskTitlesLead(t *testing.T) {
	u := newTestUI(t)
	now := time.Now()
	for _, c := range []struct {
		task model.Task
		bold bool
	}{
		{model.Task{ID: 901, Title: "Essay"}, true},
		{model.Task{ID: 902, Title: "Laundry", Status: model.TaskDone, CompletedAt: now}, false},
	} {
		st := deepFind[*strikeText](u.tasks.taskRow(c.task, now))
		if len(st) != 1 || st[0].textSize() != taskTitleSize() || taskTitleSize() <= theme.TextSize() || st[0].bold != c.bold {
			t.Errorf("%s: %d titles, size %v (want %v), bold %v", c.task.Title, len(st), st[0].textSize(), taskTitleSize(), st[0].bold)
		}
	}
}

// Stats' focus time is the page's one big number; the other tiles sit
// quieter beside it.
func TestStatsFocusTimeLeads(t *testing.T) {
	u := newTestUI(t)
	p := u.stats
	if p.focusT.value.TextSize < 2*p.pomoT.value.TextSize {
		t.Fatalf("focus %v, pomodoros %v", p.focusT.value.TextSize, p.pomoT.value.TextSize)
	}
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageStats)
	hero, rest := p.tiles.(*fyne.Container).Objects[0], p.tiles.(*fyne.Container).Objects[1]
	if w := hero.Size().Width; w < 0.3*p.tiles.Size().Width || w > 0.4*p.tiles.Size().Width || rest.Position().X <= w {
		t.Fatalf("hero %v of %v", hero.Size(), p.tiles.Size())
	}
}

// A list that blocks says so as the page's headline: until when, if what
// blocks it ends.
func TestBlockingHeadline(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 11, 21, h, m, 0, 0, time.Local) }
	for _, c := range []struct {
		on   []policy.Source
		want string
	}{
		{[]policy.Source{{Title: "Study", Until: at(12, 0)}, {Title: "Focus", Until: at(12, 25)}}, "Blocking until 12:25"},
		{[]policy.Source{{Title: "Study", Until: at(12, 0)}, {Title: "Focus now"}}, "Blocking now"},
	} {
		if got := blockingHeadline(app.ListStatus{On: c.on}, false); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
	u := newTestUI(t)
	p := u.lists
	p.showStatus()
	if p.statusHeadAt.Visible() {
		t.Fatal("a headline while nothing blocks")
	}
}

// The calendar veils the days gone by, and marks now with the time.
func TestCalendarLeadsWithToday(t *testing.T) {
	test.NewTempApp(t)
	now := time.Date(2026, 10, 15, 11, 30, 0, 0, time.Local) // Thursday
	w := &app.CalWeek{Start: app.WeekStart(now), TaskTitles: map[int64]string{}}
	objs, _ := calGridDraw(w, nil, now)(fyne.NewSize(1000, 24*calHourH))
	veils, clock := 0, false
	for _, o := range objs {
		if r, ok := o.(*canvas.Rectangle); ok && r.FillColor == color.Color(calPastVeil) {
			veils++
		}
		if x, ok := o.(*canvas.Text); ok && x.Text == "11:30" {
			clock = true
		}
	}
	if veils != 3 || !clock {
		t.Fatalf("%d days veiled (want Mon–Wed), time shown %v", veils, clock)
	}
}

// Home's Focus stepper leads its row, larger but in the same white as the
// others; theirs are smaller, their labels level with its.
func TestFocusStepperLeads(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	d := u.dash
	d.refresh()
	f, b := d.steppers[0], d.steppers[1]
	if f.value.Color != b.value.Color || f.value.TextSize <= b.value.TextSize {
		t.Fatalf("focus %v %v, break %v %v", f.value.Color, f.value.TextSize, b.value.Color, b.value.TextSize)
	}
	if f.obj.MinSize().Height != b.obj.MinSize().Height {
		t.Fatalf("focus %v tall, break %v", f.obj.MinSize().Height, b.obj.MinSize().Height)
	}
}

// The step outlined in the cycle is as thin as the panel's own outline.
func TestCycleOutlineAsThinAsThePanels(t *testing.T) {
	newTestUI(t)
	objs, _ := cycleDraw(4, focusView{currentStep: 2})(fyne.NewSize(360, 40))
	n := 0
	for _, o := range objs {
		if r, ok := o.(*canvas.Rectangle); ok && r.StrokeWidth > 0 {
			n++
			if r.StrokeWidth != sessionFrameW {
				t.Fatalf("outline %v, the panel's %v", r.StrokeWidth, sessionFrameW)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d outlined steps", n)
	}
}
