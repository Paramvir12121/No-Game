package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// newTestUI builds the whole UI on Fyne's software test driver.
func newTestUI(t *testing.T) *UI {
	t.Helper()
	a := test.NewTempApp(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	svc, err := app.New(app.Options{Store: st, Controller: platform.NewFake()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.QuickAdd("Read chapter 4 #french !2 ~3 today 9pm"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveSchedule(model.Schedule{Title: "Study", DaysMask: model.AllDays, StartMin: 22 * 60, EndMin: 2 * 60,
		BlockListID: svc.Settings().FocusBlockListID, Enabled: true, Color: "#2a78d6"}, ""); err != nil {
		t.Fatal(err)
	}
	return New(a, svc, assets.Icon, "test", nil)
}

func TestAllPagesBuildAndFitTheWindow(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	names := []string{"dashboard", "focus", "tasks", "schedule", "lists", "stats", "settings"}
	for i, p := range u.pages {
		u.tabs.SelectIndex(i)
		p.refresh()
		if tk, ok := p.(ticker); ok {
			tk.tick(time.Now())
		}
		min := p.content().MinSize()
		t.Logf("%-10s min %v", names[i], min)
		if min.Width > 1000 {
			t.Errorf("%s page is %v wide; it must fit a 1100px window", names[i], min.Width)
		}
	}
	u.w.Resize(fyne.NewSize(1100, 760))
	if got := u.w.Canvas().Size().Width; got > 1100 {
		t.Errorf("window grew to %v", got)
	}
}

func TestFocusFlowFromUI(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	test.Tap(u.focus.startBtn)
	if !u.svc.Focus().Running() {
		t.Fatal("start button should start the timer")
	}
	u.focus.tick(time.Now())
	if u.focus.startBtn.Text != "Pause" {
		t.Fatalf("button text %q", u.focus.startBtn.Text)
	}
	test.Tap(u.focus.startBtn)
	if !u.svc.Focus().Paused {
		t.Fatal("second tap should pause")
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
