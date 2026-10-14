// Package tasks holds task logic that does not need the database: quick-add
// parsing and recurrence.
package tasks

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Recurrence rules (a small, readable subset of RRULE):
//
//	daily            every day
//	weekdays         Monday–Friday
//	weekly:1,3,5     on those weekdays (0 = Sunday)
//	every:N          every N days
const (
	RecurDaily    = "daily"
	RecurWeekdays = "weekdays"
)

// ValidRecurrence reports whether rule is understood ("" means none).
func ValidRecurrence(rule string) bool {
	if rule == "" {
		return true
	}
	_, ok := next(rule, time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC))
	return ok
}

// NextDue returns the next due time strictly after both prevDue and now's
// date, keeping the time of day of prevDue. A task without a previous due
// date recurs from now.
func NextDue(rule string, prevDue, now time.Time) (time.Time, bool) {
	if rule == "" {
		return time.Time{}, false
	}
	base := prevDue
	if base.IsZero() {
		base = now
	}
	d, ok := next(rule, base)
	if !ok {
		return time.Time{}, false
	}
	// Completing a late task should not create one that is already overdue.
	for i := 0; d.Before(startOfDay(now)) && i < 1000; i++ {
		d, _ = next(rule, d)
	}
	return d, true
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func addDays(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d+n, t.Hour(), t.Minute(), t.Second(), 0, t.Location())
}

func next(rule string, from time.Time) (time.Time, bool) {
	rule = strings.ToLower(strings.TrimSpace(rule))
	switch {
	case rule == RecurDaily:
		return addDays(from, 1), true
	case rule == RecurWeekdays:
		d := addDays(from, 1)
		for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
			d = addDays(d, 1)
		}
		return d, true
	case strings.HasPrefix(rule, "every:"):
		n, err := strconv.Atoi(strings.TrimPrefix(rule, "every:"))
		if err != nil || n < 1 || n > 365 {
			return time.Time{}, false
		}
		return addDays(from, n), true
	case strings.HasPrefix(rule, "weekly:"):
		var days [7]bool
		any := false
		for _, part := range strings.Split(strings.TrimPrefix(rule, "weekly:"), ",") {
			n, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || n < 0 || n > 6 {
				return time.Time{}, false
			}
			days[n], any = true, true
		}
		if !any {
			return time.Time{}, false
		}
		for i := 1; i <= 7; i++ {
			if d := addDays(from, i); days[d.Weekday()] {
				return d, true
			}
		}
	}
	return time.Time{}, false
}

// DescribeRecurrence renders a rule for the UI.
func DescribeRecurrence(rule string) string {
	switch {
	case rule == "":
		return ""
	case rule == RecurDaily:
		return "Every day"
	case rule == RecurWeekdays:
		return "Weekdays"
	case strings.HasPrefix(rule, "every:"):
		return "Every " + strings.TrimPrefix(rule, "every:") + " days"
	case strings.HasPrefix(rule, "weekly:"):
		names := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
		var out []string
		for _, p := range strings.Split(strings.TrimPrefix(rule, "weekly:"), ",") {
			if n, err := strconv.Atoi(p); err == nil && n >= 0 && n < 7 {
				out = append(out, names[n])
			}
		}
		return "Weekly on " + strings.Join(out, ", ")
	}
	return rule
}

// Parsed is the result of quick-add parsing.
type Parsed struct {
	Title         string
	Project       string
	Priority      int
	EstimatePomos int
	Due           time.Time
	Recurrence    string
}

var (
	timeRe   = regexp.MustCompile(`^(\d{1,2})(?::(\d{2}))?(am|pm)?$`)
	weekdays = map[string]time.Weekday{
		"sun": time.Sunday, "sunday": time.Sunday, "mon": time.Monday, "monday": time.Monday,
		"tue": time.Tuesday, "tuesday": time.Tuesday, "wed": time.Wednesday, "wednesday": time.Wednesday,
		"thu": time.Thursday, "thursday": time.Thursday, "fri": time.Friday, "friday": time.Friday,
		"sat": time.Saturday, "saturday": time.Saturday,
	}
)

func isWeekday(s string) bool {
	_, ok := weekdays[s]
	return ok
}

// inDays reads "3 days" / "2 weeks" as a number of days (0 if it isn't).
func inDays(n, unit string) int {
	v, err := strconv.Atoi(n)
	if err != nil || v < 1 || v > 365 {
		return 0
	}
	switch unit {
	case "day", "days":
		return v
	case "week", "weeks":
		return 7 * v
	}
	return 0
}

// ParseQuickAdd understands:
//
//	#project   !1..!3 priority   ~N pomodoro estimate
//	today | tomorrow | yesterday | mon..sun | YYYY-MM-DD
//	next week (Monday) | in N days | in N weeks  (due date)
//	9am | 9:30pm | 14:00                         (due time; today if no date)
//	*daily | *weekdays | *every3 | *weekly       (recurrence)
//
// Everything else is the title. Example: "Read ch.4 #french !2 ~3 tomorrow 9am".
func ParseQuickAdd(s string, now time.Time) (Parsed, error) {
	var p Parsed
	var title []string
	var date time.Time
	hour, minute, hasTime := 0, 0, false
	toks := strings.Fields(s)
	for i := 0; i < len(toks); i++ {
		tok := toks[i]
		low := strings.ToLower(tok)
		next := func(k int) string { // the token k places ahead, lower-cased
			if i+k < len(toks) {
				return strings.ToLower(toks[i+k])
			}
			return ""
		}
		switch {
		case len(tok) > 1 && tok[0] == '#':
			p.Project = tok[1:]
		case len(tok) == 2 && tok[0] == '!' && tok[1] >= '1' && tok[1] <= '3':
			p.Priority = int(tok[1] - '0')
		case len(tok) > 1 && tok[0] == '~':
			n, err := strconv.Atoi(tok[1:])
			if err != nil || n < 1 || n > 50 {
				return p, fmt.Errorf("estimate %q must be ~1 to ~50 pomodoros", tok)
			}
			p.EstimatePomos = n
		case len(tok) > 1 && tok[0] == '*':
			r := strings.ToLower(tok[1:])
			switch {
			case r == "daily" || r == "weekdays":
				p.Recurrence = r
			case r == "weekly":
				p.Recurrence = "weekly" // weekday resolved once the due date is known
			case strings.HasPrefix(r, "every"):
				p.Recurrence = "every:" + strings.TrimPrefix(r, "every")
			default:
				return p, fmt.Errorf("unknown repeat %q (use *daily, *weekdays, *weekly or *everyN)", tok)
			}
		case low == "today":
			date = now
		case low == "tomorrow" || low == "tmr":
			date = addDays(now, 1)
		case low == "yesterday":
			date = addDays(now, -1)
		case low == "next" && next(1) == "week": // next Monday
			d := addDays(now, 1)
			for d.Weekday() != time.Monday {
				d = addDays(d, 1)
			}
			date = d
			i++
		case low == "in" && inDays(next(1), next(2)) > 0: // in 3 days, in 2 weeks
			date = addDays(now, inDays(next(1), next(2)))
			i += 2
		case isWeekday(low):
			wd := weekdays[low]
			d := addDays(now, 1)
			for d.Weekday() != wd {
				d = addDays(d, 1)
			}
			date = d
		case len(tok) == 10 && tok[4] == '-' && tok[7] == '-':
			d, err := time.ParseInLocation("2006-01-02", tok, now.Location())
			if err != nil {
				title = append(title, tok)
				continue
			}
			date = d
		case timeRe.MatchString(low) && (strings.Contains(low, ":") || strings.HasSuffix(low, "am") || strings.HasSuffix(low, "pm")):
			m := timeRe.FindStringSubmatch(low)
			h, _ := strconv.Atoi(m[1])
			mi := 0
			if m[2] != "" {
				mi, _ = strconv.Atoi(m[2])
			}
			switch m[3] {
			case "am":
				if h == 12 {
					h = 0
				}
			case "pm":
				if h != 12 {
					h += 12
				}
			}
			if h > 23 || mi > 59 {
				title = append(title, tok)
				continue
			}
			hour, minute, hasTime = h, mi, true
		default:
			title = append(title, tok)
		}
	}
	p.Title = strings.Join(title, " ")
	if p.Title == "" {
		return p, fmt.Errorf("a task needs a title")
	}
	if hasTime && date.IsZero() {
		date = now
	}
	if !date.IsZero() {
		y, m, d := date.Date()
		if !hasTime {
			hour, minute = 23, 59 // due by the end of the day
		}
		p.Due = time.Date(y, m, d, hour, minute, 0, 0, now.Location())
	}
	if p.Recurrence == "weekly" {
		base := p.Due
		if base.IsZero() {
			base = now
		}
		p.Recurrence = fmt.Sprintf("weekly:%d", int(base.Weekday()))
	}
	if !ValidRecurrence(p.Recurrence) {
		return p, fmt.Errorf("invalid repeat rule")
	}
	return p, nil
}
