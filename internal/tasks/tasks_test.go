package tasks

import (
	"testing"
	"time"
)

// 2026-10-06 is a Tuesday.
var now = time.Date(2026, 10, 6, 15, 0, 0, 0, time.UTC)

func TestParseQuickAdd(t *testing.T) {
	p, err := ParseQuickAdd("Read ch.4 !2 ~3 tomorrow 9am", now)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)
	if p.Title != "Read ch.4" || p.Priority != 2 || p.EstimatePomos != 3 || !p.Due.Equal(want) || p.Recurrence != "" {
		t.Fatalf("%+v", p)
	}
	// There are no projects: a # word is part of the title.
	if p, _ := ParseQuickAdd("Practise C# basics", now); p.Title != "Practise C# basics" {
		t.Fatalf("title %q", p.Title)
	}

	p, _ = ParseQuickAdd("Gym fri", now)
	if !p.Due.Equal(time.Date(2026, 10, 9, 23, 59, 0, 0, time.UTC)) {
		t.Fatalf("weekday due = %v", p.Due)
	}
	p, _ = ParseQuickAdd("Call mom 12pm", now)
	if !p.Due.Equal(time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("time only = %v", p.Due)
	}
	// Repeats make a daily task, which has no due date.
	for text, rule := range map[string]string{
		"Vocab *weekdays 2026-10-12 7:30": RecurWeekdays,
		"Stretch *daily":                  RecurDaily,
		"Review *weekly sun":              "weekly:0",
		"Review *weekly":                  "weekly:2", // today is a Tuesday
		"Gym *mon *wed *fri":              "weekly:1,3,5",
		"Laundry *weekends":               "weekly:0,6",
		"Run *mon *tue *wed *thu *fri":    RecurWeekdays,
	} {
		p, err := ParseQuickAdd(text, now)
		if err != nil || p.Recurrence != rule || !p.Due.IsZero() {
			t.Errorf("%q: rule %q due %v (%v), want %q and no date", text, p.Recurrence, p.Due, err, rule)
		}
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
		"Dentist next mon":         day(12), // the days of next week
		"Dentist next fri":         day(16),
		"Dentist next sunday":      day(18),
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
	if p, _ = ParseQuickAdd("Dentist next mon", now); p.Title != "Dentist" {
		t.Errorf("title %q", p.Title)
	}
	// Quoted words are kept as typed.
	for text, want := range map[string]Parsed{
		`"SAT prep" tomorrow`: {Title: "SAT prep", Due: day(7)},
		`Buy "sun" cream !2`:  {Title: "Buy sun cream", Priority: 2},
		`"Read in 3 days"`:    {Title: "Read in 3 days"},
		`next "fri" lunch`:    {Title: "next fri lunch"},
		`Say "hi`:             {Title: `Say "hi`},
		`"" Gym`:              {Title: "Gym"},
		`Watch "The Sun" mon`: {Title: "Watch The Sun", Due: day(12)},
	} {
		p, err := ParseQuickAdd(text, now)
		if err != nil || p != want {
			t.Errorf("%s: %+v (%v), want %+v", text, p, err, want)
		}
	}

	for _, bad := range []string{"", "!2", "x ~0", "x *hourly", "x *every3"} {
		if _, err := ParseQuickAdd(bad, now); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestRepeatDays(t *testing.T) {
	days, ok := Days("weekly:1,3")
	if !ok || !days[1] || !days[3] || days[0] {
		t.Fatalf("weekly:1,3 = %v %v", days, ok)
	}
	for _, rule := range []string{"daily", "weekdays", "weekly:0,6", "weekly:2"} {
		d, _ := Days(rule)
		if RuleFor(d) != rule {
			t.Errorf("round trip %q → %q", rule, RuleFor(d))
		}
	}
	if !OnDay(RecurWeekdays, time.Friday) || OnDay(RecurWeekdays, time.Sunday) || OnDay("", time.Monday) {
		t.Error("OnDay")
	}
	if ValidRecurrence("weekly:9") || ValidRecurrence("every:3") || ValidRecurrence("weekly:") || !ValidRecurrence("weekly:0,6") || !ValidRecurrence("") {
		t.Error("ValidRecurrence")
	}
	for rule, want := range map[string]string{
		"daily": "Every day", "weekdays": "Weekdays", "weekly:0,6": "Weekends", "weekly:0,1,3": "Mon, Wed, Sun", "": "",
	} {
		if got := DescribeRecurrence(rule); got != want {
			t.Errorf("DescribeRecurrence(%q) = %q, want %q", rule, got, want)
		}
	}
}

// Where summer time starts at midnight (America/Santiago, Sunday 6
// September 2026), dates still land on the right day.
func TestDatesWhereMidnightIsSkipped(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip(err)
	}
	sat := time.Date(2026, 9, 5, 0, 30, 0, 0, loc)
	for text, want := range map[string]string{
		"Essay 2026-09-06": "2026-09-06 23:59",
		"Essay tomorrow":   "2026-09-06 23:59",
		"Essay sun":        "2026-09-06 23:59",
		"Essay mon":        "2026-09-07 23:59",
		"Essay in 2 days":  "2026-09-07 23:59",
	} {
		p, _ := ParseQuickAdd(text, sat)
		if got := p.Due.Format("2006-01-02 15:04"); got != want {
			t.Errorf("%q: due %s, want %s", text, got, want)
		}
	}
}
