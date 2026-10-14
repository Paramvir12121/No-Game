package tasks

import (
	"testing"
	"time"
)

// 2026-10-06 is a Tuesday.
var now = time.Date(2026, 10, 6, 15, 0, 0, 0, time.UTC)

func TestParseQuickAdd(t *testing.T) {
	p, err := ParseQuickAdd("Read ch.4 #french !2 ~3 tomorrow 9am", now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	if p.Title != "Read ch.4" || p.Project != "french" || p.Priority != 2 || p.EstimatePomos != 3 || !p.Due.Equal(want) {
		t.Fatalf("%+v", p)
	}

	p, _ = ParseQuickAdd("Gym fri", now)
	if !p.Due.Equal(time.Date(2026, 10, 9, 23, 59, 0, 0, time.UTC)) {
		t.Fatalf("weekday due = %v", p.Due)
	}
	p, _ = ParseQuickAdd("Call mom 12pm", now)
	if !p.Due.Equal(time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("time only = %v", p.Due)
	}
	p, _ = ParseQuickAdd("Vocab *weekdays 2026-10-12 7:30", now)
	if p.Recurrence != RecurWeekdays || !p.Due.Equal(time.Date(2026, 10, 12, 7, 30, 0, 0, time.UTC)) {
		t.Fatalf("%+v", p)
	}
	p, _ = ParseQuickAdd("Review *weekly sun", now)
	if p.Recurrence != "weekly:0" {
		t.Fatalf("weekly = %q", p.Recurrence)
	}
	p, _ = ParseQuickAdd("Water plants *every3", now)
	if p.Recurrence != "every:3" {
		t.Fatalf("every = %q", p.Recurrence)
	}
	p, _ = ParseQuickAdd("Room 101 meeting", now) // numbers stay in the title
	if p.Title != "Room 101 meeting" || !p.Due.IsZero() {
		t.Fatalf("%+v", p)
	}
	// Relative dates; "in" without a number of days or weeks is just a word.
	day := func(d int) time.Time { return time.Date(2026, 10, d, 23, 59, 0, 0, time.UTC) }
	for text, want := range map[string]time.Time{
		"Read chapter 5 yesterday": day(5),
		"Plan sprint next week":    day(12), // the next Monday
		"Essay draft in 3 days":    day(9),
		"Revise in 2 weeks 9am":    time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC),
	} {
		p, err := ParseQuickAdd(text, now)
		if err != nil || !p.Due.Equal(want) {
			t.Errorf("%q: due %v (%v), want %v", text, p.Due, err, want)
		}
	}
	for _, text := range []string{"Read in bed", "Call in 3 hours", "Next steps"} {
		p, _ := ParseQuickAdd(text, now)
		if p.Title != text || !p.Due.IsZero() {
			t.Errorf("%q should stay a plain title: %+v", text, p)
		}
	}
	p, _ = ParseQuickAdd("Read chapter 5 yesterday", now)
	if p.Title != "Read chapter 5" {
		t.Errorf("title %q", p.Title)
	}

	for _, bad := range []string{"", "#proj !2", "x ~0", "x *hourly"} {
		if _, err := ParseQuickAdd(bad, now); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestNextDue(t *testing.T) {
	due := time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC) // Tue 09:00
	cases := []struct {
		rule string
		want time.Time
	}{
		{RecurDaily, time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)},
		{"every:3", time.Date(2026, 10, 9, 9, 0, 0, 0, time.UTC)},
		{"weekly:1,4", time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		got, ok := NextDue(c.rule, due, now)
		if !ok || !got.Equal(c.want) {
			t.Errorf("%s: got %v want %v", c.rule, got, c.want)
		}
	}
	fri := time.Date(2026, 10, 9, 9, 0, 0, 0, time.UTC)
	if got, _ := NextDue(RecurWeekdays, fri, fri); got.Weekday() != time.Monday {
		t.Errorf("weekdays after Friday = %v", got.Weekday())
	}
	// A daily task completed 5 days late is due today or later, not in the past.
	old := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	if got, _ := NextDue(RecurDaily, old, now); got.Before(time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("late recurrence = %v", got)
	}
	if _, ok := NextDue("", due, now); ok {
		t.Error("no rule, no next")
	}
	if ValidRecurrence("weekly:9") || ValidRecurrence("every:0") || !ValidRecurrence("weekly:0,6") {
		t.Error("ValidRecurrence")
	}
	if DescribeRecurrence("weekly:1,3") != "Weekly on Mon, Wed" {
		t.Error(DescribeRecurrence("weekly:1,3"))
	}
}
