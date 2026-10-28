package tasks

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Field is what a quick-add picker sets: its words are read by
// ParseQuickAdd as any typed ones are.
type Field int

const (
	FieldDue      Field = iota // a due date: today, fri, next week, 2026-10-31…
	FieldPriority              // !1 to !3
	FieldEstimate              // ~N pomodoros
	FieldRepeat                // *daily, *weekdays, *mon…
)

// SetField is s with the words saying field f taken out and word (if
// not "") put at the end: what a picker writes into the text. Taking the
// due date out ("" for FieldDue) takes a due time with it; a new date
// keeps the time typed.
func SetField(s string, f Field, word string) string {
	out := without(tokenize(s), func(toks []token, i int) int { return fieldWords(toks, i, f, word == "") })
	if word != "" {
		out = append(out, word)
	}
	return strings.Join(out, " ")
}

// ToggleDay is s repeating on weekday d too, or no more if it did: a
// single day picked again is taken off. Every day, weekdays and weekends
// make way for the days one by one (only the day picked is kept, with the
// others of the rule).
func ToggleDay(s string, d time.Weekday) string {
	rule := ""
	toks := tokenize(s)
	for _, t := range toks {
		if !t.literal && len(t.text) > 1 && t.text[0] == '*' && t.text != "*weekly" {
			rule += " " + strings.ToLower(t.text[1:])
		}
	}
	var days [7]bool
	for _, r := range strings.Fields(rule) {
		switch r {
		case "daily", "everyday":
			days = [7]bool{true, true, true, true, true, true, true}
		case "weekdays":
			for i := 1; i <= 5; i++ {
				days[i] = true
			}
		case "weekends":
			days[0], days[6] = true, true
		default:
			if wd, ok := weekdays[r]; ok {
				days[wd] = true
			}
		}
	}
	days[d] = !days[d]
	word := ""
	for _, i := range []int{1, 2, 3, 4, 5, 6, 0} { // Monday first
		if days[i] {
			word += " *" + strings.ToLower(DayNames[i])
		}
	}
	return SetField(s, FieldRepeat, strings.TrimSpace(word))
}

// without is toks as text, without the words skip counts at each place.
// Words that were quoted stay quoted.
func without(toks []token, skip func([]token, int) int) []string {
	var out []string
	for i := 0; i < len(toks); i++ {
		if toks[i].literal {
			out = append(out, `"`+toks[i].text+`"`)
			continue
		}
		if n := skip(toks, i); n > 0 {
			i += n - 1
			continue
		}
		out = append(out, toks[i].text)
	}
	return out
}

// fieldWords is how many words from toks[i] say field f, as
// ParseQuickAdd reads them (0: none). withTime counts a due time as the
// due date's.
func fieldWords(toks []token, i int, f Field, withTime bool) int {
	low := strings.ToLower(toks[i].text)
	next := func(k int) string {
		if i+k < len(toks) && !toks[i+k].literal {
			return strings.ToLower(toks[i+k].text)
		}
		return ""
	}
	switch f {
	case FieldPriority:
		if len(low) == 2 && low[0] == '!' && low[1] >= '1' && low[1] <= '3' {
			return 1
		}
	case FieldEstimate:
		if len(low) > 1 && low[0] == '~' {
			if _, err := strconv.Atoi(low[1:]); err == nil {
				return 1
			}
		}
	case FieldRepeat:
		if len(low) > 1 && low[0] == '*' {
			return 1
		}
	case FieldDue:
		switch {
		case low == "today" || low == "tomorrow" || low == "tmr" || low == "yesterday" || isWeekday(low):
			return 1
		case low == "next" && (next(1) == "week" || isWeekday(next(1))):
			return 2
		case low == "in" && inDays(next(1), next(2)) > 0:
			return 3
		case len(low) == 10 && low[4] == '-' && low[7] == '-':
			if _, err := time.Parse("2006-01-02", low); err == nil {
				return 1
			}
		case withTime && timeRe.MatchString(low) && (strings.Contains(low, ":") || strings.HasSuffix(low, "am") || strings.HasSuffix(low, "pm")):
			return 1
		}
	}
	return 0
}

// PartialTag is the #tag being typed at the end of s ("" with none): the
// last word, if it starts with # and nothing follows it.
func PartialTag(s string) string {
	if s == "" || unicode.IsSpace(rune(s[len(s)-1])) {
		return ""
	}
	w := s[strings.LastIndexFunc(s, unicode.IsSpace)+1:]
	if !strings.HasPrefix(w, "#") {
		return ""
	}
	return w
}

// CompleteTag is s with the #tag being typed at its end made tag (and a
// space after it, to go on typing).
func CompleteTag(s, tag string) string {
	return s[:len(s)-len(PartialTag(s))] + tag + " "
}

// Tags are the #tags in titles, each once (as first written), the most
// used first.
func Tags(titles []string) []string {
	count := map[string]int{}
	shown := map[string]string{}
	var order []string
	for _, t := range titles {
		for _, w := range strings.Fields(t) {
			if len(w) < 2 || w[0] != '#' {
				continue
			}
			k := strings.ToLower(w)
			if count[k] == 0 {
				shown[k] = w
				order = append(order, k)
			}
			count[k]++
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return count[order[i]] > count[order[j]] })
	out := make([]string, len(order))
	for i, k := range order {
		out[i] = shown[k]
	}
	return out
}
