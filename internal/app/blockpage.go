package app

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"regexp"
	"strings"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/stats"
)

// The block page: what a browser shows for a blocked website. A blocked
// HTTPS site can't be shown a page in its own tab (the connection is
// encrypted end to end), so when one is tried No-Game opens this page in
// a new tab (maybeOpenBlockPage); a plain-HTTP site gets it in place. It
// says what is blocking the site and until when, and what to get back
// to: the timer (counting on in the page), the current task and today's
// focus. It is served by the website blocker on 127.0.0.1, in the app's
// own look and fonts (Options.PageFonts: IBM Plex Sans Regular and
// SemiBold, Plex Mono SemiBold and Bold).

//go:embed blockpage.html
var blockPageHTML string

var blockPageTmpl = template.Must(template.New("block").Parse(blockPageHTML))

// blockPageOpenEvery is how often the page is opened for one site, and
// blockPageOpenGap how soon after another (any site): a page left open
// keeps loading pieces of a blocked site in the background, and a tab
// each time would bury the browser.
const (
	blockPageOpenEvery = 3 * time.Minute
	blockPageOpenGap   = 30 * time.Second
)

// blockPageData is what the page shows.
type blockPageData struct {
	Site       string
	Why        string // what is blocking it: "Focus session", a schedule's name
	Until      string // "until 10:45", or ""
	Fonts      string // where its fonts are: "http://127.0.0.1:port/page/"
	Accent     template.CSS
	Phase      string // "FOCUS · 2 OF 4", "FLOW · FOCUS", "SHORT BREAK"; "" with no timer
	Ink        template.CSS
	Time       string // as the page first shows it
	EndMs      int64  // a countdown's end, in Unix ms (0: none)
	StartMs    int64  // a count-up's start (Flow's focus, after a break)
	NowMs      int64  // when the page was made, for the browser clock's skew
	Paused     bool
	Progress   int // the step's progress, in percent
	Task       string
	Subtasks   string // "1/3", or ""
	Today      string // "1h 20m of 4h 00m"
	GoalPct    int
	BreakOver  bool
	Clock12h   bool
	LongPhrase string // the line under the title
}

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// renderBlockPage makes the block page for site.
func (s *Service) renderBlockPage(site string) []byte {
	now := s.now()
	st := s.Settings()
	fs := s.Focus()
	d := blockPageData{Site: site, Accent: model.DefaultAccent, Clock12h: st.Clock12h}
	if hexColour.MatchString(st.AccentColor) {
		d.Accent = template.CSS(st.AccentColor)
	}
	if addr := s.web.Addr(); addr != "" {
		d.Fonts = "http://" + addr + "/page/"
	}

	s.mu.Lock()
	_, dec, ok := policy.SiteMatch(s.webSites, site)
	s.mu.Unlock()
	if ok {
		d.Why = dec.Source.Title
		if u := dec.Source.Until; !u.IsZero() && u.After(now) && u.Sub(now) < 7*24*time.Hour {
			d.Until = "until " + clockText(u, now, st.Clock12h)
		}
	}
	switch {
	case d.Why != "" && d.Until != "":
		d.LongPhrase = d.Why + " is blocking it " + d.Until + "."
	case d.Why != "":
		d.LongPhrase = d.Why + " is blocking it."
	default:
		d.LongPhrase = "No-Game is blocking it right now."
	}

	// The timer, as the mini timer shows it.
	flow := fs.Mode == focus.ModeFlow
	nowMs := now.UnixMilli()
	d.NowMs = nowMs
	switch {
	case fs.Active():
		d.Phase = strings.ToUpper(fs.Phase.Label())
		switch {
		case flow && fs.Phase == model.PhaseFocus:
			d.Phase = "FLOW · FOCUS"
		case !fs.Phase.IsBreak():
			n := max(st.LongBreakEvery, 1)
			d.Phase += fmt.Sprintf(" · %d OF %d", min(fs.Cycle+1, n), n)
		}
		d.Ink = "#e5b568"
		if fs.Phase.IsBreak() {
			d.Ink = "#89d0aa"
		}
		if flow && fs.Phase == model.PhaseFocus {
			e := fs.Elapsed(now)
			d.Time, d.StartMs = durClock(e), nowMs-e.Milliseconds()
			d.Progress = 100
			if v := s.FocusFlow(); v.BreakIn > 0 {
				d.Progress = int(100 * v.Focused / (v.Focused + v.BreakIn))
			}
		} else {
			r := fs.Remaining(now)
			d.Time, d.EndMs = durClock(r), nowMs+r.Milliseconds()
			if total := fs.EndsAt.Sub(fs.StartedAt) - fs.PausedTotal; total > 0 {
				d.Progress = int(100 * (1 - float64(r)/float64(total)))
			}
		}
		if fs.Paused {
			d.Phase += " · PAUSED"
			d.Paused, d.EndMs, d.StartMs = true, 0, 0
			d.Ink = "#a9a2b5"
		}
	case fs.Wait.On():
		since := now.Sub(fs.Wait.EndedAt)
		d.Phase, d.Time, d.StartMs, d.BreakOver = "BREAK OVER", durClock(since), nowMs-since.Milliseconds(), true
		d.Ink = "#f08a80"
	}
	d.Progress = min(max(d.Progress, 0), 100)

	if id := fs.WorkTask(); id > 0 {
		d.Task = s.TaskTitle(id)
		if subs, err := s.Subtasks(id); err == nil && len(subs) > 0 {
			done := 0
			for _, x := range subs {
				if x.Done {
					done++
				}
			}
			d.Subtasks = fmt.Sprintf("%d/%d", done, len(subs))
		}
	}
	if t, err := s.Today(); err == nil {
		d.Today = stats.FormatDuration(t.FocusSec)
		if t.GoalSec > 0 {
			d.Today += " of " + stats.FormatDuration(t.GoalSec)
			d.GoalPct = min(100*t.FocusSec/t.GoalSec, 100)
		}
	}

	var b bytes.Buffer
	if err := blockPageTmpl.Execute(&b, d); err != nil {
		s.log.Error("block page", "err", err)
		return nil // the blocker's plain page instead
	}
	return b.Bytes()
}

// maybeOpenBlockPage opens the block page for site in the browser, when
// the setting is on and it wasn't opened for it (or for any site) just now.
func (s *Service) maybeOpenBlockPage(site string, now time.Time) {
	if s.openURL == nil || !s.Settings().BlockPage {
		return
	}
	s.mu.Lock()
	open := now.Sub(s.cooldown["page:"+site]) >= blockPageOpenEvery && now.Sub(s.cooldown["page:"]) >= blockPageOpenGap
	if open {
		s.cooldown["page:"+site], s.cooldown["page:"] = now, now
	}
	s.mu.Unlock()
	if !open {
		return
	}
	u := s.web.PageURL(site)
	if u == "" {
		return
	}
	if err := s.openURL(u); err != nil {
		s.log.Warn("opening the block page", "err", err)
	}
}

// clockText is t as a clock time, with the day when it isn't today.
func clockText(t, now time.Time, h12 bool) string {
	f := "15:04"
	if h12 {
		f = "3:04 PM"
	}
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return t.Format(f)
	case t.Sub(now) < 7*24*time.Hour:
		return t.Format("Mon " + f)
	}
	return t.Format("2 Jan " + f)
}

// durClock is d as a timer shows it: 04:59, or 1:12:00.
func durClock(d time.Duration) string {
	sec := max(int(d.Round(time.Second).Seconds()), 0)
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%02d:%02d", sec/60, sec%60)
}
