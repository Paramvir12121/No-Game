package tasks

import (
	"reflect"
	"testing"
	"time"
)

// A picker's word replaces the words saying the same thing, wherever
// they were, and is read back as typed ones are.
func TestSetField(t *testing.T) {
	now := time.Date(2026, 10, 28, 10, 0, 0, 0, time.Local) // a Wednesday
	for _, c := range []struct {
		in   string
		f    Field
		word string
		want string
	}{
		{"Essay fri 9am !2 ~3", FieldDue, "tomorrow", "Essay 9am !2 ~3 tomorrow"},
		{"Essay next week", FieldDue, "2026-11-04", "Essay 2026-11-04"},
		{"Essay in 3 days 14:30", FieldDue, "", "Essay"},
		{"Essay !2", FieldPriority, "!3", "Essay !3"},
		{"Essay !2", FieldPriority, "", "Essay"},
		{"Essay ~3 fri", FieldEstimate, "~5", "Essay fri ~5"},
		{"Gym *mon *thu", FieldRepeat, "*weekends", "Gym *weekends"},
		{`"SAT prep" fri`, FieldDue, "today", `"SAT prep" today`},
		{"Read in the park", FieldDue, "today", "Read in the park today"},
	} {
		if got := SetField(c.in, c.f, c.word); got != c.want {
			t.Errorf("SetField(%q, %d, %q) = %q, want %q", c.in, c.f, c.word, got, c.want)
		}
	}
	p, err := ParseQuickAdd(SetField("Essay !1", FieldPriority, "!3"), now)
	if err != nil || p.Priority != 3 || p.Title != "Essay" {
		t.Fatalf("read back: %+v %v", p, err)
	}
}

// Days picked one by one add to the rule; picked again, they come off.
func TestToggleDay(t *testing.T) {
	s := ToggleDay("Gym", time.Monday)
	s = ToggleDay(s, time.Thursday)
	if s != "Gym *mon *thu" {
		t.Fatalf("added: %q", s)
	}
	if s = ToggleDay(s, time.Monday); s != "Gym *thu" {
		t.Fatalf("taken off: %q", s)
	}
	if s = ToggleDay("Gym *weekdays", time.Friday); s != "Gym *mon *tue *wed *thu" {
		t.Fatalf("from weekdays: %q", s)
	}
}

// The #tag being typed is completed with a known one; the known ones are
// the most used first.
func TestTags(t *testing.T) {
	if PartialTag("Read ch.4 #fr") != "#fr" || PartialTag("Read #fr ") != "" || PartialTag("Read") != "" {
		t.Fatal("partial")
	}
	if got := CompleteTag("Read ch.4 #fr", "#french"); got != "Read ch.4 #french " {
		t.Fatalf("complete: %q", got)
	}
	got := Tags([]string{"A #maths", "B #French", "C #french #maths", "D #french"})
	if !reflect.DeepEqual(got, []string{"#French", "#maths"}) {
		t.Fatalf("tags: %v", got)
	}
}
