package app

import (
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/stats"
)

// The end of a focus session is told in the tone chosen: by name in Calm
// and Encouraging (not in every wording), never in Minimal; naming the
// task and the break; in wordings that change from session to session.
func TestFocusDoneWording(t *testing.T) {
	n := focusNote{Name: "Sam", Task: "Essay draft", FocusMin: 25, BreakMin: 5, Started: true}
	for _, tone := range model.Tones {
		titles, named := map[string]bool{}, false
		for v := range 3 {
			n.Variant = v
			title, body := focusDone(tone, n)
			titles[title] = true
			named = named || strings.Contains(title+body, "Sam")
			if !strings.Contains(body, "“Essay draft”") || !strings.Contains(body, "5") || !strings.Contains(body, "25") {
				t.Errorf("%s %d: %q / %q", tone, v, title, body)
			}
		}
		if tone == model.ToneMinimal {
			if named || len(titles) != 1 {
				t.Errorf("minimal: plain and the same each time: %v", titles)
			}
			continue
		}
		if !named || len(titles) < 3 {
			t.Errorf("%s: by name, in words that vary: %v", tone, titles)
		}
	}
	// No task, no name, the break not started: still a sentence each.
	title, body := focusDone(model.ToneCalm, focusNote{FocusMin: 50, Long: true})
	if title != "Focus session done" || body != "50 minutes of focus. A long break is next, when you're ready." {
		t.Fatalf("%q / %q", title, body)
	}
	if _, body := focusDone(model.ToneMinimal, focusNote{FocusMin: 90, BreakMin: 15, Long: true, Started: true}); body != "90 min. Long break: 15 min." {
		t.Fatalf("minimal: %q", body)
	}
	if minutesText(1) != "1 minute" || minutesText(90) != "1 h 30 min" || minutesText(120) != "2 h" {
		t.Fatal("lengths")
	}
}

// A milestone heads the notification, the session's line under it.
func TestMilestoneWording(t *testing.T) {
	n := focusNote{Name: "Sam", FocusMin: 25, BreakMin: 5, Started: true, GoalMin: 120, Streak: 6}
	for m, want := range map[milestone][3]string{
		firstToday:   {"First session of the day, Sam", "First one done, Sam!", "First session today"},
		goalReached:  {"Daily goal reached, Sam", "Goal reached, Sam!", "Daily goal reached"},
		streakKept:   {"6 days in a row, Sam", "6 days in a row, Sam!", "Streak: 6 days"},
		streakRecord: {"A new best: 6 days in a row", "New record, Sam: 6 days in a row!", "Streak record: 6 days"},
	} {
		n.Milestone = m
		for i, tone := range model.Tones {
			title, body := focusDone(tone, n)
			if title != want[i] || !strings.Contains(body, "25") {
				t.Errorf("%d %s: %q / %q", m, tone, title, body)
			}
			if m == goalReached && !strings.Contains(body, "2 h") {
				t.Errorf("%s: the goal in the body: %q", tone, body)
			}
		}
	}
	if title := breakOverTitle(model.ToneMinimal, "Sam", 1); title != "Break over" {
		t.Fatal(title)
	}
	if title := breakOverTitle(model.ToneEncouraging, "Sam", 1); title != "Ready to go, Sam?" {
		t.Fatal(title)
	}
	if title, body := NotifyExample(model.ToneCalm, " Sam "); title != "Well done, Sam" || !strings.Contains(body, "Essay draft") {
		t.Fatalf("example: %q / %q", title, body)
	}
}

// Through the timer: the first session of the day, then the goal, each
// marked once; the task named; the name and tone as set.
func TestFocusNotificationsMarkTheDay(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) {
		st.UserName, st.NotifyTone = "  Sam  ", model.ToneEncouraging
		st.DailyGoalMin, st.StreakMinMin, st.AutoStartBreaks = 50, 200, true
	})
	if got := e.s.Settings().UserName; got != "Sam" {
		t.Fatalf("name kept as %q", got)
	}
	task, err := e.s.QuickAdd("Essay draft")
	if err != nil {
		t.Fatal(err)
	}
	last := func() string {
		e.n.mu.Lock()
		defer e.n.mu.Unlock()
		for i := len(e.n.got) - 1; i >= 0; i-- {
			if !strings.HasPrefix(e.n.got[i], "Break") && !strings.HasPrefix(e.n.got[i], "Back") && !strings.HasPrefix(e.n.got[i], "Ready") {
				return e.n.got[i]
			}
		}
		return ""
	}
	e.s.FocusStart(task.ID)
	e.run(25*time.Minute + 30*time.Second)
	if got := last(); !strings.HasPrefix(got, "First one done, Sam!: ") || !strings.Contains(got, "“Essay draft”") || !strings.Contains(got, "5") {
		t.Fatalf("first: %q", got)
	}
	e.run(5 * time.Minute)
	e.s.FocusStart(task.ID)
	e.run(25*time.Minute + 30*time.Second)
	if got := last(); !strings.HasPrefix(got, "Goal reached, Sam!: 50 minutes of focus today") {
		t.Fatalf("goal: %q", got)
	}
	e.run(5 * time.Minute)
	e.s.FocusStart(task.ID)
	e.run(25*time.Minute + 30*time.Second)
	if got := last(); strings.Contains(got, "First") || strings.Contains(got, "Goal") {
		t.Fatalf("marked once a day: %q", got)
	}
}

// Days in a row: today counting keeps the streak, once; going past the
// longest streak so far is a new best (from three days).
func TestStreakMilestones(t *testing.T) {
	e := newEnv(t)
	tune(t, e, func(st *model.Settings) { st.DailyGoalMin, st.StreakMinMin = 0, 20 })
	day := stats.StartOfDay(e.now)
	for d := 1; d <= 3; d++ { // three days before today
		start := stats.AddDays(day, -d).Add(10 * time.Hour)
		en, err := e.st.StartTimeEntry(model.TimeEntry{Source: model.EntryManual, Start: start})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.st.FinishTimeEntry(en.ID, start.Add(30*time.Minute), 1800); err != nil {
			t.Fatal(err)
		}
	}
	// A note of the best so far (3 days), as it would be from before.
	if err := e.s.SavePref(dayMarksKey, dayMarks{BestStreak: 3}); err != nil {
		t.Fatal(err)
	}
	e.s.FocusStart(0)
	e.run(25*time.Minute + 30*time.Second)
	e.n.mu.Lock()
	got := e.n.got[len(e.n.got)-1]
	e.n.mu.Unlock()
	if !strings.HasPrefix(got, "A new best: 4 days in a row: ") {
		t.Fatalf("record: %q", got)
	}
	if m, _ := e.s.focusMilestone(); m != noMilestone {
		t.Fatalf("marked again: %d", m)
	}
}
