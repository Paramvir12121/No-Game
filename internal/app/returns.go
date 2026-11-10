package app

import (
	"fmt"
	"strings"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/stats"
)

// blocksBetween reports whether focus blocking carries on while the timer
// waits after a break: with the setting on, and not after the long break,
// which ends a set.
func blocksBetween(fs focus.State, st model.Settings) bool {
	return st.BlockBetweenSessions && !fs.Active() && fs.Wait.On() && fs.Wait.Break != model.PhaseLongBreak
}

// ReturnPitch says what coming back from a break earns, most telling
// first: the daily goal, the streak, and the next session (its task, and
// where it is in the set). Empty with nothing to say.
func (s *Service) ReturnPitch() []string {
	st, fs := s.Settings(), s.timer.State()
	var out []string
	if t, err := s.Today(); err == nil {
		session := st.FocusMin * 60 // what one more session brings
		if fs.Mode == focus.ModeFlow {
			session = st.FlowMinFocusMin * 60
		}
		if left := t.GoalSec - t.FocusSec; t.GoalSec > 0 && left > 0 {
			if left <= session {
				out = append(out, fmt.Sprintf("%s of your %s goal: one more session gets you there", pitchDur(t.FocusSec), pitchDur(t.GoalSec)))
			} else {
				out = append(out, fmt.Sprintf("%s of your %s goal: %s to go", pitchDur(t.FocusSec), pitchDur(t.GoalSec), pitchDur(left)))
			}
		}
		if left := st.StreakMinMin*60 - t.FocusSec; left > 0 {
			if t.Streak > 0 {
				out = append(out, fmt.Sprintf("%s more today keeps your %d-day streak", pitchDur(left), t.Streak))
			} else {
				out = append(out, fmt.Sprintf("%s more today starts a streak", pitchDur(left)))
			}
		}
	}
	next := "Next: "
	task := s.TaskTitle(fs.WorkTask())
	if task == "" && st.FocusTakesTopTask {
		task = s.TaskTitle(s.TopTask())
	}
	if task != "" {
		next += task
	}
	if fs.Mode != focus.ModeFlow {
		n := max(st.LongBreakEvery, 1)
		at := min(fs.Cycle+1, n)
		set := fmt.Sprintf("session %d of %d", at, n)
		if at == n {
			set += ", then a long break"
		}
		if task != "" {
			set = " · " + set
		}
		next += set
	}
	if next != "Next: " {
		out = append(out, next)
	}
	return out
}

// pitchDur is a duration for the pitch: 25m, 1h, 1h 15m.
func pitchDur(secs int) string {
	m := (secs + 59) / 60 // a part-minute counts: "1m more", never "0m"
	switch {
	case m < 60:
		return fmt.Sprintf("%dm", m)
	case m%60 == 0:
		return fmt.Sprintf("%dh", m/60)
	}
	return fmt.Sprintf("%dh %dm", m/60, m%60)
}

// breakOverText is the notification's text when a break ends: when focus
// starts on its own, if it does, then what coming back earns.
func (s *Service) breakOverText(fs focus.State) string {
	var lines []string
	if !fs.Wait.RestartAt.IsZero() {
		lines = append(lines, "Focus starts again in a minute.")
	}
	pitch := s.ReturnPitch()
	lines = append(lines, pitch[:min(len(pitch), 2)]...)
	if len(lines) == 0 {
		return "Ready for the next focus session?"
	}
	return strings.Join(lines, "\n")
}

// BreakReturns returns the waits after the breaks that ended in [from, to).
func (s *Service) BreakReturns(from, to time.Time) ([]model.BreakReturn, error) {
	return s.st.BreakReturnsBetween(from, to)
}

// ReturnReport sums up coming back from breaks in [from, to).
func (s *Service) ReturnReport(from, to time.Time) (stats.Returns, error) {
	rs, err := s.BreakReturns(from, to)
	if err != nil {
		return stats.Returns{}, err
	}
	return stats.ReturnsOf(rs, from, to), nil
}
