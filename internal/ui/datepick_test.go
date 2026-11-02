package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// A day picked on a date field's calendar is that day, also across a
// change of the clocks: the calendar works from the time and UTC offset it
// opened on, so from midnight before the clocks go back a later day came
// out as the day before.
func TestDatePickAcrossTheClockChange(t *testing.T) {
	loc, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Skip(err)
	}
	old := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = old })

	u := newTestUI(t)
	u.Show()
	e := newDateField(u.w, "YYYY-MM-DD", nil)
	e.SetText("2026-11-01") // summer time; the 20th is winter time
	test.Tap(e.ActionItem.(*widget.Button))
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
	if e.Text != "2026-11-20" {
		t.Fatalf("picked the 20th, got %q", e.Text)
	}
}
