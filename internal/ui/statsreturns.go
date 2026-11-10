package ui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/stats"
)

// Stats › Coming back from breaks: how long it takes to start focus again
// after a break ends, on average, day by day, and break by break.

// returnsShown is how many breaks the list shows, the latest first.
const returnsShown = 30

// returnsCard is the Stats card on coming back from breaks.
type returnsCard struct {
	head  *widget.Label
	chart *chart
	list  *fyne.Container
	obj   fyne.CanvasObject
}

func newReturnsCard() *returnsCard {
	c := &returnsCard{head: widget.NewLabel(""), chart: newChart(fyne.NewSize(chartMinW, 160), nil), list: container.NewVBox()}
	c.head.Wrapping = fyne.TextWrapWord
	c.obj = card("Coming back from breaks", container.NewVBox(c.head, c.chart, c.list))
	return c
}

// returnSteps are the chart's grid steps, in minutes: coming back takes
// minutes, not hours.
var returnSteps = []float64{1, 2, 5, 10, 15, 30, 60}

// show fills the card in for r, over n days.
func (c *returnsCard) show(r stats.Returns, n int) {
	c.head.SetText(returnsSummary(r))
	vals, labels, tips := make([]float64, len(r.Days)), make([]string, len(r.Days)), make([]string, len(r.Days))
	for i, d := range r.Days {
		vals[i] = float64(r.DayAvgSec[i]) / 60
		labels[i] = d.Format("2 Jan")
		if n <= 7 {
			labels[i] = d.Format("Mon")
		}
		tips[i] = d.Format("Mon 2 Jan") + ": no break come back from"
		if r.DayCount[i] > 0 {
			tips[i] = fmt.Sprintf("%s: back in %s on average (%s)", d.Format("Mon 2 Jan"), waitDur(r.DayAvgSec[i]), plural(r.DayCount[i], "break"))
		}
	}
	c.chart.setDraw(barSpec{values: vals, labels: labels, tips: tips, color: cBreak(), fmtY: minutesAxis, steps: returnSteps}.draw)
	c.list.Objects = nil
	for i := len(r.Breaks) - 1; i >= 0 && len(r.Breaks)-i <= returnsShown; i-- {
		l := widget.NewLabel(returnLine(r.Breaks[i]))
		l.Truncation = fyne.TextTruncateEllipsis
		c.list.Add(l)
	}
	if len(r.Breaks) > returnsShown {
		more := widget.NewLabel(fmt.Sprintf("and %s before", plural(len(r.Breaks)-returnsShown, "break")))
		more.Importance = widget.LowImportance
		c.list.Add(more)
	}
	c.list.Refresh()
}

// returnsSummary is the card's first line: the average wait, the longest,
// and the breaks not come back from.
func returnsSummary(r stats.Returns) string {
	if len(r.Breaks) == 0 {
		return "No break ended in this range."
	}
	var parts []string
	if r.Returned > 0 {
		parts = append(parts, fmt.Sprintf("Back from a break in %s on average (%s); the longest wait was %s.",
			waitDur(r.AvgSec), plural(r.Returned, "break"), waitDur(r.LongSec)))
	}
	done, lapsed := 0, 0
	for _, b := range r.Breaks {
		switch b.Outcome {
		case model.ReturnDone:
			done++
		case model.ReturnLapsed:
			lapsed++
		}
	}
	if done > 0 {
		parts = append(parts, fmt.Sprintf("Done for now after %s.", plural(done, "break")))
	}
	if lapsed > 0 {
		parts = append(parts, fmt.Sprintf("Not back within %s after %s.", waitDur(int(waitMaxSec())), plural(lapsed, "break")))
	}
	return strings.Join(parts, " ")
}

// returnLine is a break in the list: when it ended, which it was, and how
// the wait after it ended.
func returnLine(b model.BreakReturn) string {
	line := b.EndedAt.Format("Mon 2 Jan, 15:04") + " · " + b.Break.Label()
	if b.Mode == string(model.TimerFlow) {
		line += " (Flow)"
	}
	w := int(b.Waited().Seconds())
	switch b.Outcome {
	case model.ReturnStarted:
		return line + " · back in " + waitDur(w)
	case model.ReturnAuto:
		return line + " · focus started on its own after " + waitDur(w)
	case model.ReturnDone:
		return line + " · Done for now after " + waitDur(w)
	}
	return line + " · not back within " + waitDur(w)
}

// waitDur is a wait: 45s, 3m 30s, 1h 05m.
func waitDur(secs int) string {
	switch {
	case secs < 60:
		return fmt.Sprintf("%ds", max(secs, 0))
	case secs < 3600 && secs%60 == 0:
		return fmt.Sprintf("%dm", secs/60)
	case secs < 3600:
		return fmt.Sprintf("%dm %02ds", secs/60, secs%60)
	}
	return fmtDur(secs)
}

// waitMaxSec is how long a wait after a break lasts with no focus, in
// seconds.
func waitMaxSec() time.Duration { return focus.WaitMax / time.Second }
