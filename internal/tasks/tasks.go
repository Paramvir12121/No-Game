// Package tasks holds task logic that does not need the database: quick-add
// parsing and recurrence.
package tasks

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// A task with a repeat rule is a daily task: it comes back every day it is
// scheduled on and is ticked off once per day. Without one it is a to-do.
// Rules name the days of the week:
//
//	daily            every day
//	weekdays         Monday–Friday
//	weekly:1,3,5     on those weekdays (0 = Sunday)
const (
	RecurDaily    = "daily"
	RecurWeekdays = "weekdays"
)

// Days returns the weekdays a rule is scheduled on (index 0 = Sunday), and
// whether the rule is understood. "" has no days.
func Days(rule string) ([7]bool, bool) {
	var days [7]bool
	rule = strings.ToLower(strings.TrimSpace(rule))
	switch {
	case rule == "":
		return days, true
	case rule == RecurDaily:
		for i := range days {
			days[i] = true
		}
		return days, true
	case rule == RecurWeekdays:
		for i := 1; i <= 5; i++ {
			days[i] = true
		}
		return days, true
	case strings.HasPrefix(rule, "weekly:"):
		any := false
		for _, part := range strings.Split(strings.TrimPrefix(rule, "weekly:"), ",") {
			n, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || n < 0 || n > 6 {
				return days, false
			}
			days[n], any = true, true
		}
		return days, any
	}
	return days, false
}

// RuleFor is the rule for a set of weekdays: "daily" for all seven,
// "weekdays" for Monday–Friday, "" for none.
func RuleFor(days [7]bool) string {
	var on []string
	for i, d := range days {
		if d {
			on = append(on, strconv.Itoa(i))
		}
	}
	switch {
	case len(on) == 0:
		return ""
	case len(on) == 7:
		return RecurDaily
	case strings.Join(on, ",") == "1,2,3,4,5":
		return RecurWeekdays
	}
	return "weekly:" + strings.Join(on, ",")
}

// OnDay reports whether a rule is scheduled on a weekday.
func OnDay(rule string, wd time.Weekday) bool {
	days, ok := Days(rule)
	return ok && days[wd]
}

// ValidRecurrence reports whether rule is understood ("" means none).
func ValidRecurrence(rule string) bool {
	days, ok := Days(rule)
	return ok && (rule == "" || days != [7]bool{})
}

// addDays returns noon n calendar days after t's date. Only the date is
// used: going by noon, which always exists, keeps each step on the next
// date where midnight is skipped (summer time starting at 00:00).
func addDays(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d+n, 12, 0, 0, 0, t.Location())
}

// DayNames are the short weekday names, Sunday first.
var DayNames = [7]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

// DescribeRecurrence renders a rule for the UI: "Every day", "Weekdays",
// "Weekends" or the days, Monday first ("Mon, Wed, Fri").
func DescribeRecurrence(rule string) string {
	days, ok := Days(rule)
	if !ok || rule == "" {
		return ""
	}
	switch RuleFor(days) {
	case RecurDaily:
		return "Every day"
	case RecurWeekdays:
		return "Weekdays"
	case "weekly:0,6":
		return "Weekends"
	}
	var out []string
	for _, i := range []int{1, 2, 3, 4, 5, 6, 0} {
		if days[i] {
			out = append(out, DayNames[i])
		}
	}
	return strings.Join(out, ", ")
}

// Parsed is the result of quick-add parsing.
type Parsed struct {
	Title         string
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

// token is a word of quick-add text; literal words (in quotes) are title.
type token struct {
	text    string
	literal bool
}

// tokenize splits s into words. Text in double quotes is one literal token,
// so "SAT prep" stays a title instead of becoming "prep" due Saturday. A
// quote that isn't closed is an ordinary character.
func tokenize(s string) []token {
	var out []token
	for {
		s = strings.TrimLeftFunc(s, unicode.IsSpace)
		if s == "" {
			return out
		}
		if s[0] == '"' {
			if j := strings.IndexByte(s[1:], '"'); j >= 0 {
				if lit := strings.TrimSpace(s[1 : 1+j]); lit != "" {
					out = append(out, token{lit, true})
				}
				s = s[2+j:]
				continue
			}
		}
		j := strings.IndexFunc(s, unicode.IsSpace)
		if j < 0 {
			j = len(s)
		}
		out = append(out, token{s[:j], false})
		s = s[j:]
	}
}

// ParseQuickAdd understands:
//
//	!1..!3 priority   ~N pomodoro estimate
//	today | tomorrow | yesterday | mon..sun | YYYY-MM-DD
//	next week (Monday) | next mon..sun (that day of next week)
//	in N days | in N weeks                       (due date of a to-do)
//	9am | 9:30pm | 14:00                         (due time; today if no date)
//	*daily | *weekdays | *weekends | *mon *thu…  (a daily task on those days)
//	"..."                                        (kept as typed, in the title)
//
// Everything else is the title. Example: "Read ch.4 !2 ~3 tomorrow 9am".
// A daily task has no due date: it is due every day it is scheduled on.
func ParseQuickAdd(s string, now time.Time) (Parsed, error) {
	var p Parsed
	var title []string
	var date time.Time
	var days [7]bool
	repeats, weekly := false, false
	hour, minute, hasTime := 0, 0, false
	toks := tokenize(s)
	for i := 0; i < len(toks); i++ {
		tok := toks[i].text
		low := strings.ToLower(tok)
		next := func(k int) string { // the token k places ahead, lower-cased
			if i+k < len(toks) && !toks[i+k].literal {
				return strings.ToLower(toks[i+k].text)
			}
			return ""
		}
		nextMonday := func() time.Time {
			d := addDays(now, 1)
			for d.Weekday() != time.Monday {
				d = addDays(d, 1)
			}
			return d
		}
		switch {
		case toks[i].literal:
			title = append(title, tok)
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
			case r == "daily" || r == "everyday":
				days = [7]bool{true, true, true, true, true, true, true}
			case r == "weekdays":
				for d := 1; d <= 5; d++ {
					days[d] = true
				}
			case r == "weekends":
				days[0], days[6] = true, true
			case r == "weekly":
				weekly = true // on the weekday of the date given, or today
			case isWeekday(r):
				days[weekdays[r]] = true
			default:
				return p, fmt.Errorf("unknown repeat %q (use *daily, *weekdays, *weekends or days like *mon *thu)", tok)
			}
			repeats = true
		case low == "today":
			date = now
		case low == "tomorrow" || low == "tmr":
			date = addDays(now, 1)
		case low == "yesterday":
			date = addDays(now, -1)
		case low == "next" && next(1) == "week": // next Monday
			date = nextMonday()
			i++
		case low == "next" && isWeekday(next(1)): // that day of next week
			d := nextMonday()
			for d.Weekday() != weekdays[next(1)] {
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
			d, err := time.Parse("2006-01-02", tok)
			if err != nil {
				title = append(title, tok)
				continue
			}
			date = time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, now.Location())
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
	if repeats {
		if weekly {
			base := p.Due
			if base.IsZero() {
				base = now
			}
			days[base.Weekday()] = true
		}
		p.Recurrence = RuleFor(days)
		p.Due = time.Time{} // a daily task is due every day it is on
	}
	return p, nil
}
