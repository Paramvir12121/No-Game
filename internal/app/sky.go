package app

import (
	"time"

	"nogame/internal/model"
	"nogame/internal/sky"
)

// The night sky's stars (internal/sky): each Pomodoro finished and each
// Flow session of 10 minutes or more lights one. For trying the sky out,
// Settings can add stars a month or a year at a time: they are kept apart
// from the focus history (Stats never count them) and can be cleared.

// skyTestKey holds the stars added to try the sky out.
const skyTestKey = "sky.test"

// SkyStars are the stars lit so far, and those added to try the sky out.
func (s *Service) SkyStars() []sky.Star {
	sessions, err := s.st.FocusSessionsBetween(time.Unix(0, 0), s.now().Add(24*time.Hour))
	if err != nil {
		s.log.Error("sky: focus sessions", "err", err)
	}
	var out []sky.Star
	for _, f := range sessions {
		if st, ok := skyStar(f); ok {
			out = append(out, st)
		}
	}
	return append(out, s.SkyTestStars()...)
}

// skyStar is the star session f lit, if it lit one: a Pomodoro's focus
// run to its end, or a Flow session with 10 minutes of focus or more (Flow
// has no end to reach).
func skyStar(f model.FocusSession) (sky.Star, bool) {
	if f.Kind != model.PhaseFocus || f.EndedAt.IsZero() {
		return sky.Star{}, false
	}
	flow := f.Mode == model.TimerFlow
	if flow && f.ActualSec < sky.MinFlowSec || !flow && !f.Completed {
		return sky.Star{}, false
	}
	return sky.Star{ID: f.ID, At: f.StartedAt, Sec: f.ActualSec, Flow: flow}, true
}

// SkyTestStars are the stars added to try the sky out.
func (s *Service) SkyTestStars() []sky.Star {
	var out []sky.Star
	if _, err := s.st.GetJSON(skyTestKey, &out); err != nil {
		s.log.Warn("sky: test stars", "err", err)
	}
	return out
}

// AddSkyTestMonths adds n months of stars to try the sky out, one month
// after another: from the month after the last one with stars (this month
// if there are none yet).
func (s *Service) AddSkyTestMonths(n int) error {
	loc := s.now().Location()
	test := s.SkyTestStars()
	next := s.now().In(loc)
	next = time.Date(next.Year(), next.Month(), 1, 0, 0, 0, 0, loc)
	var latest time.Time
	for _, st := range s.SkyStars() {
		if st.At.After(latest) {
			latest = st.At
		}
	}
	if !latest.IsZero() {
		l := latest.In(loc)
		next = time.Date(l.Year(), l.Month()+1, 1, 0, 0, 0, 0, loc)
	}
	// Ids from the clock: stars added after clearing are new stars, not
	// the old ones again.
	id := min(-s.now().UnixMilli()*10000, -1)
	for _, st := range test {
		id = min(id, st.ID-1)
	}
	for i := 0; i < n; i++ {
		m := next.AddDate(0, i, 0)
		ms := sky.SampleMonth(m.Year(), m.Month(), loc, id)
		id -= int64(len(ms))
		test = append(test, ms...)
	}
	if err := s.st.SetJSON(skyTestKey, test); err != nil {
		return err
	}
	s.emit(Event{Kind: EvSky})
	return nil
}

// ClearSkyTest takes the stars added to try the sky out away.
func (s *Service) ClearSkyTest() error {
	if err := s.st.SetJSON(skyTestKey, []sky.Star{}); err != nil {
		return err
	}
	s.emit(Event{Kind: EvSky})
	return nil
}
