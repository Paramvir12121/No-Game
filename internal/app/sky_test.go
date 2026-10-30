package app

import (
	"testing"
	"time"

	"nogame/internal/model"
)

// A Pomodoro run to its end lights a star, and a Flow session of 10
// minutes or more; a stopped Pomodoro, a short Flow, a break or a session
// still open don't. Test stars come a month at a time after the last month
// with stars, apart from the history, and go when cleared.
func TestSkyStars(t *testing.T) {
	s := musicService(t)
	at := time.Date(2026, 3, 10, 9, 0, 0, 0, time.Local)
	add := func(kind model.Phase, mode string, sec int, completed, open bool) {
		t.Helper()
		f, err := s.st.StartFocusSession(model.FocusSession{Kind: kind, Mode: mode, PlannedSec: sec, StartedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Hour)
		if open {
			return
		}
		f.EndedAt, f.ActualSec, f.Completed = f.StartedAt.Add(time.Duration(sec)*time.Second), sec, completed
		if err := s.st.FinishFocusSession(f); err != nil {
			t.Fatal(err)
		}
	}
	add(model.PhaseFocus, "", 1500, true, false)               // a star
	add(model.PhaseFocus, "", 900, false, false)               // stopped early
	add(model.PhaseFocus, model.TimerFlow, 3600, false, false) // a star: Flow, an hour
	add(model.PhaseFocus, model.TimerFlow, 300, false, false)  // Flow, too short
	add(model.PhaseShortBreak, "", 300, true, false)           // a break
	add(model.PhaseFocus, "", 1500, false, true)               // still open
	stars := s.SkyStars()
	if len(stars) != 2 || stars[0].Sec != 1500 || stars[0].Flow || !stars[1].Flow || stars[1].Sec != 3600 {
		t.Fatalf("stars: %+v", stars)
	}

	events := 0
	s.Subscribe(func(e Event) {
		if e.Kind == EvSky {
			events++
		}
	})
	if err := s.AddSkyTestMonths(1); err != nil {
		t.Fatal(err)
	}
	test := s.SkyTestStars()
	if len(test) < 20 || events != 1 {
		t.Fatalf("a month: %d stars, %d events", len(test), events)
	}
	for _, st := range test {
		if st.ID >= 0 || st.At.In(time.Local).Month() != time.April {
			t.Fatalf("a test star of the month after March's, with an id below 0: %+v", st)
		}
	}
	if err := s.AddSkyTestMonths(12); err != nil {
		t.Fatal(err)
	}
	test = s.SkyTestStars()
	last := test[len(test)-1].At.In(time.Local)
	if last.Year() != 2027 || last.Month() != time.April {
		t.Fatalf("a year after April 2026 ends in April 2027: %v", last)
	}
	ids := map[int64]bool{}
	for _, st := range test {
		if ids[st.ID] {
			t.Fatalf("id %d twice", st.ID)
		}
		ids[st.ID] = true
	}
	if r, err := s.Report(time.Date(2026, 4, 1, 0, 0, 0, 0, time.Local), time.Date(2027, 5, 1, 0, 0, 0, 0, time.Local)); err != nil || r.TotalFocusSec != 0 {
		t.Fatalf("Stats count no test stars: %v %v", r, err)
	}
	if err := s.ClearSkyTest(); err != nil || len(s.SkyTestStars()) != 0 || len(s.SkyStars()) != 2 {
		t.Fatalf("cleared: %d test stars, %d stars", len(s.SkyTestStars()), len(s.SkyStars()))
	}
}
