package ui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/stats"
	"nogame/internal/store"
)

var ranges = []struct {
	label string
	days  int
}{{"7 days", 7}, {"30 days", 30}, {"90 days", 90}, {"Year", 365}}

type statsPage struct {
	u    *UI
	root fyne.CanvasObject

	rng                                     *widget.Select
	focusT, avgT, pomoT, rateT, taskT, blkT *statTile
	prodT, prodAvgT                         *statTile // productive computer time
	productive                              *chart
	daily, year, hours, usage               *chart
	taskDays, taskBars, reasons             *chart
	blockApps, blockSrc, topApps            *chart
	topSites                                *chart
	// The paired phone's screen time (sync brings it): shown once a
	// phone is paired.
	phone                          fyne.CanvasObject
	phoneT, phoneAvgT, pickT, allT *statTile
	phoneDaily, phoneApps          *chart
	usageLegend, taskLegend        *fyne.Container
	unlocks                        *fyne.Container   // each time blocking was loosened, and why
	returns                        *returnsCard      // coming back from breaks
	tiles, numbers, empty          fyne.CanvasObject // the tiles, the charts; what shows instead with nothing recorded
	emptyText                      *widget.Label
	table                          *widget.Table
	report                         *stats.Report
	log                            *workLog

	// Time recorded, sessions and ticked tasks redraw the page a moment
	// later, once for a burst of them.
	after   func(time.Duration, func()) // time.AfterFunc; tests run it at once
	pending bool
}

// statsDelay is how long the page waits before redrawing for new data.
const statsDelay = time.Second

// chartMinW is the least width of a chart: charts stretch to the space
// they get, so two side by side still fit a small window.
const chartMinW = 280

func newStatsPage(u *UI) *statsPage {
	p := &statsPage{u: u, log: newWorkLog(u)}
	p.after = func(d time.Duration, f func()) { time.AfterFunc(d, f) }
	var opts []string
	for _, r := range ranges {
		opts = append(opts, r.label)
	}
	p.rng = widget.NewSelect(opts, nil)
	p.rng.SetSelected("30 days")
	p.rng.OnChanged = func(string) { p.refresh() }

	// The numbers wear what they mean: focus amber, done and productive the
	// green of things done, blocking its own colour.
	p.focusT, p.avgT, p.pomoT = newStatTile("Focus time").colored(cFocus).hero(), newStatTile("Daily average").twoLines().colored(cFocus),
		newStatTile("Pomodoros").colored(cFocus)
	p.rateT, p.taskT, p.blkT = newStatTile("Completed sessions"), newStatTile("Tasks done").colored(cBreak),
		newStatTile("Times blocked").colored(cBlocks)

	p.daily = newChart(fyne.NewSize(chartMinW, 220), nil)
	p.prodT, p.prodAvgT = newStatTile("Productive time").colored(cBreak), newStatTile("Productive per day").twoLines().colored(cBreak)
	p.productive = newChart(fyne.NewSize(chartMinW, 220), nil)
	p.year = newChart(fyne.NewSize(chartMinW, 130), nil)
	p.hours = newChart(fyne.NewSize(chartMinW, 190), nil)
	p.usage = newChart(fyne.NewSize(chartMinW, 200), nil)
	p.taskDays = newChart(fyne.NewSize(chartMinW, 150), nil)
	p.taskBars = newChart(fyne.NewSize(chartMinW, 40), nil)
	p.reasons = newChart(fyne.NewSize(chartMinW, 40), nil)
	p.blockApps = newChart(fyne.NewSize(chartMinW, 40), nil)
	p.blockSrc = newChart(fyne.NewSize(chartMinW, 40), nil)
	p.topApps = newChart(fyne.NewSize(chartMinW, 40), nil)
	p.topSites = newChart(fyne.NewSize(chartMinW, 40), nil)
	p.usageLegend, p.taskLegend = container.NewHBox(), container.NewHBox() // filled in by refresh, in the theme's colours
	p.phoneT, p.phoneAvgT = newStatTile("Phone screen time"), newStatTile("Phone per day").twoLines()
	p.pickT, p.allT = newStatTile("Pickups during focus").colored(cDistracting), newStatTile("Phone and computer").twoLines()
	p.phoneDaily = newChart(fyne.NewSize(chartMinW, 180), nil)
	p.phoneApps = newChart(fyne.NewSize(chartMinW, 40), nil)

	p.table = widget.NewTable(
		func() (int, int) {
			if p.report == nil {
				return 1, 5
			}
			return len(p.report.Days) + 1, 5
		},
		func() fyne.CanvasObject { return widget.NewLabel("00h 00m 00") },
		func(id widget.TableCellID, o fyne.CanvasObject) {
			l := o.(*widget.Label)
			if id.Row == 0 {
				l.TextStyle.Bold = true
				l.SetText([]string{"Day", "Focus", "Pomodoros", "Tasks", "Blocks"}[id.Col])
				return
			}
			l.TextStyle.Bold = false
			r := p.report
			i := len(r.Days) - id.Row // newest first
			switch id.Col {
			case 0:
				l.SetText(r.Days[i].Format("Mon 2 Jan"))
			case 1:
				l.SetText(fmtDur(r.FocusSec[i]))
			case 2:
				l.SetText(fmt.Sprint(r.Pomodoros[i]))
			case 3:
				l.SetText(fmt.Sprint(r.TasksDone[i]))
			case 4:
				l.SetText(fmt.Sprint(r.Blocks[i]))
			}
		})
	for c, w := range []float32{130, 100, 100, 80, 80} {
		p.table.SetColumnWidth(c, w)
	}
	tableBox := container.NewGridWrap(fyne.NewSize(520, 300), p.table)

	exportEntries := newButtonWithIcon("Export time entries (CSV)", theme.DownloadIcon(), func() { p.export(false) })
	exportSessions := newButtonWithIcon("Export Pomodoro sessions (CSV)", theme.DownloadIcon(), func() { p.export(true) })

	p.unlocks = container.NewVBox()
	p.returns = newReturnsCard()
	// Focus time is the page's one big number, its daily average under it;
	// the other numbers sit quieter beside it, productive time first.
	// A rule between the two, room around it: they are two numbers.
	rule := canvas.NewRectangle(cHairline())
	rule.SetMinSize(fyne.NewSize(1, 1))
	avg := container.New(layout.NewCustomPaddedLayout(theme.Padding(), 0, 0, 0), container.NewVBox(rule, p.avgT.body))
	hero := card("", container.NewBorder(p.focusT.body, avg, nil, nil, layout.NewSpacer()))
	tiles := container.New(heroLayout{frac: 0.34, gap: theme.Padding()}, hero, container.NewGridWithColumns(3,
		p.prodT.obj, p.prodAvgT.obj, p.pomoT.obj, p.rateT.obj, p.taskT.obj, p.blkT.obj))
	two := func(a, b fyne.CanvasObject) fyne.CanvasObject { return container.NewGridWithColumns(2, a, b) }
	// With nothing recorded in the range, one line says so in place of
	// the tiles and charts' zeros.
	emptyText := widget.NewLabel("")
	emptyText.Wrapping = fyne.TextWrapWord
	goHome := newButtonWithIcon("Go to Home", theme.HomeIcon(), func() { u.showPage(pageDash) })
	goHome.Importance = widget.HighImportance
	p.empty = card("Nothing recorded yet", container.NewVBox(emptyText, container.NewHBox(goHome)))
	p.empty.Hide()
	p.emptyText = emptyText
	p.numbers = container.NewVBox(
		card("Focus time per day", p.daily),
		p.returns.obj,
		card("Productive time per day (apps and websites marked productive)", p.productive),
		card("Last 12 months", p.year),
		two(card("When you focus (hour × weekday)", p.hours), card("Computer time by category", container.NewBorder(p.usageLegend, nil, nil, nil, p.usage))),
		two(card("Tasks done and missed", container.NewBorder(p.taskLegend, nil, nil, nil, p.taskDays)), card("By task (time · pomodoros done / estimated)", p.taskBars)),
		two(card("Most-used apps", p.topApps), card("Most-visited websites", p.topSites)),
		p.phoneSection(two),
		two(card("Why sessions were stopped", p.reasons), card("Blocks by source", p.blockSrc)),
		card("Blocked apps", p.blockApps),
		card("Unlocks (the timer or blocking loosened, and why)", p.unlocks),
		widget.NewAccordion(widget.NewAccordionItem("Daily table", tableBox)),
		container.NewHBox(exportEntries, exportSessions),
	)
	p.tiles = tiles
	// The cards stand a little in from the rail (statsInset).
	p.root = u.newPageFrame("Stats", "", container.NewHBox(widget.NewLabel("Range"), p.rng, u.helpButton("stats")), container.NewVScroll(
		container.New(layout.NewCustomPaddedLayout(0, 0, statsInset, 0), container.NewVBox(
			p.empty,
			tiles,
			p.log.obj,
			p.numbers,
		))))
	return p
}

// statsInset is the room left of the Stats cards, so they don't crowd the
// rail.
const statsInset = 12

func (p *statsPage) content() fyne.CanvasObject { return p.root }

// heroLayout puts its first object on the left, frac of the width, and
// its second beside it; both are as tall as the taller.
type heroLayout struct{ frac, gap float32 }

func (h heroLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	w := max(objs[0].MinSize().Width, size.Width*h.frac)
	objs[0].Move(fyne.NewPos(0, 0))
	objs[0].Resize(fyne.NewSize(w, size.Height))
	objs[1].Move(fyne.NewPos(w+h.gap, 0))
	objs[1].Resize(fyne.NewSize(size.Width-w-h.gap, size.Height))
}

func (h heroLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	a, b := objs[0].MinSize(), objs[1].MinSize()
	return fyne.NewSize(a.Width+h.gap+b.Width, max(a.Height, b.Height))
}

func (p *statsPage) tick(now time.Time) { p.log.tick(now) }

// refreshSoon redraws the tiles and charts for new data while the page is
// open. A Pomodoro or a ticked task sends several events; the page is
// built again once for all of them.
func (p *statsPage) refreshSoon() {
	if p.pending {
		return
	}
	p.pending = true
	p.after(statsDelay, func() {
		fyne.Do(func() {
			p.pending = false
			if p.u.visible && p.u.current == pageStats {
				p.refresh()
			}
		})
	})
}

func (p *statsPage) days() int {
	for _, r := range ranges {
		if r.label == p.rng.Selected {
			return r.days
		}
	}
	return 30
}

func (p *statsPage) refresh() {
	p.log.refresh()
	now := time.Now()
	n := p.days()
	to := stats.AddDays(stats.StartOfDay(now), 1)
	from := stats.AddDays(to, -n)
	r, err := p.u.svc.Report(from, to)
	if err != nil {
		showErrAt(p.u.w, "Show the stats", err)
		return
	}
	prev, _ := p.u.svc.Report(stats.AddDays(from, -n), from)
	p.report = r
	nothing := r.TotalFocusSec == 0 && r.TotalTasksDone == 0 && r.TotalMissed == 0 && r.TotalBlocks == 0 && r.FocusPhases == 0
	for _, u := range r.Usage {
		nothing = nothing && u.Productive+u.Neutral+u.Distracting == 0
	}
	if nothing {
		p.emptyText.SetText(fmt.Sprintf("Nothing was recorded in the last %s. Start a focus session on Home (Space starts "+
			"the timer), tick off tasks, or turn on app tracking in Settings → Tracking & data: your focus time, tasks and "+
			"blocks show here as they come. The manual timer below records time of its own.", plural(n, "day")))
	}
	setVisible(p.empty, nothing)
	setVisible(p.tiles, !nothing)
	setVisible(p.numbers, !nothing)

	delta := func(cur, old int) string {
		if prev == nil || old == 0 {
			if cur > 0 {
				return "new this period"
			}
			return ""
		}
		d := float64(cur-old) / float64(old) * 100
		return fmt.Sprintf("%+.0f%% vs previous %d days", d, n)
	}
	p.focusT.set(fmtDur(r.TotalFocusSec), delta(r.TotalFocusSec, prevVal(prev, func(x *stats.Report) int { return x.TotalFocusSec })))
	// The averages count the days since the user started, if that is
	// within the range: say so.
	since := ""
	switch {
	case r.AvgDays >= len(r.Days):
	case r.AvgDays == 1:
		since = "you started today"
	default:
		since = fmt.Sprintf("over the %d days since you started", r.AvgDays)
	}
	withSince := func(sub string) string {
		if since == "" {
			return sub
		}
		if sub == "" {
			return since
		}
		return since + " · " + sub
	}
	best := ""
	if r.BestDaySec > 0 {
		best = "best: " + r.BestDay.Format("Mon 2 Jan") + " (" + fmtDur(r.BestDaySec) + ")"
	}
	p.avgT.set(fmtDur(r.AvgFocusPerDay), withSince(best))
	p.pomoT.set(fmt.Sprint(r.TotalPomodoros), delta(r.TotalPomodoros, prevVal(prev, func(x *stats.Report) int { return x.TotalPomodoros })))
	rate := "–"
	if r.FocusPhases > 0 {
		rate = fmt.Sprintf("%.0f%%", r.CompletionRate*100)
	}
	p.rateT.set(rate, fmt.Sprintf("%d of %s ran to the end", r.TotalPomodoros, plural(r.FocusPhases, "focus session")))
	p.taskT.set(fmt.Sprint(r.TotalTasksDone), delta(r.TotalTasksDone, prevVal(prev, func(x *stats.Report) int { return x.TotalTasksDone })))
	p.blkT.set(fmt.Sprint(r.TotalBlocks), "a blocked app or site was opened")
	p.showUnlocks(from)

	// Daily focus bars (minutes) with goal line.
	vals := make([]float64, len(r.Days))
	labels := make([]string, len(r.Days))
	tips := make([]string, len(r.Days))
	for i, d := range r.Days {
		vals[i] = float64(r.FocusSec[i]) / 60
		if n <= 7 {
			labels[i] = d.Format("Mon")
		} else {
			labels[i] = d.Format("2 Jan")
		}
		tips[i] = fmt.Sprintf("%s: %s focus, %s", d.Format("Mon 2 Jan"), fmtDur(r.FocusSec[i]), plural(r.Pomodoros[i], "pomodoro"))
	}
	goal := float64(p.u.svc.Settings().DailyGoalMin)
	p.daily.setDraw(barSpec{values: vals, labels: labels, tips: tips, color: cFocus(), goal: goal, fmtY: minutesAxis, steps: minuteSteps}.draw)

	// Coming back from breaks.
	if rr, err := p.u.svc.ReturnReport(from, to); err != nil {
		showErr(p.u.w, err)
	} else {
		p.returns.show(rr, n)
	}

	// Productive computer time, apart from focus time.
	p.prodT.set(fmtDur(r.TotalProductiveSec), delta(r.TotalProductiveSec, prevVal(prev, func(x *stats.Report) int { return x.TotalProductiveSec })))
	bestProd := "apps and websites marked productive"
	if r.BestProductiveSec > 0 {
		bestProd = "best: " + r.BestProductiveDay.Format("Mon 2 Jan") + " (" + fmtDur(r.BestProductiveSec) + ")"
	}
	if since != "" && r.BestProductiveSec == 0 {
		bestProd = ""
	}
	p.prodAvgT.set(fmtDur(r.AvgProductivePerDay), withSince(bestProd))
	pvals := make([]float64, len(r.Days))
	ptips := make([]string, len(r.Days))
	for i, d := range r.Days {
		u := r.Usage[i]
		pvals[i] = float64(u.Productive) / 60
		ptips[i] = fmt.Sprintf("%s: %s productive, %s neutral, %s distracting", d.Format("Mon 2 Jan"),
			fmtDur(u.Productive), fmtDur(u.Neutral), fmtDur(u.Distracting))
	}
	p.productive.setDraw(barSpec{values: pvals, labels: labels, tips: ptips, color: cProductive(), fmtY: minutesAxis, steps: minuteSteps}.draw)

	// Year heatmap: 53 week columns × 7 weekday rows (Mon first).
	yearTo := to
	yr, _ := p.u.svc.Report(stats.AddDays(yearTo, -371), yearTo)
	if yr != nil {
		p.year.setDraw(yearDraw(yr))
	}

	// Hour × weekday heatmap (rows Mon..Sun, cols 0..23).
	hw := r.HourWeekday
	p.hours.setDraw(heatSpec{rows: 7, cols: 24,
		value: func(row, c int) float64 { return float64(hw[weekOrder[row]][c]) },
		tip: func(row, c int) string {
			return fmt.Sprintf("%s %02d:00–%02d:00: %s", weekOrder[row].String()[:3], c, c+1, fmtDur(hw[weekOrder[row]][c]))
		},
		rowLabel: func(row int) string { return weekOrder[row].String()[:3] },
		colLabel: func(c int) string {
			if c%6 == 0 {
				return fmt.Sprintf("%02d", c)
			}
			return ""
		},
	}.draw)

	// Usage: stacked productive / neutral / distracting, hours per day.
	stacks := make([][]float64, len(r.Days))
	utips := make([]string, len(r.Days))
	for i, u := range r.Usage {
		stacks[i] = []float64{float64(u.Productive) / 3600, float64(u.Neutral) / 3600, float64(u.Distracting) / 3600}
		utips[i] = fmt.Sprintf("%s: productive %s, neutral %s, distracting %s", r.Days[i].Format("Mon 2 Jan"),
			fmtDur(u.Productive), fmtDur(u.Neutral), fmtDur(u.Distracting))
	}
	ucolors := []color.Color{cProductive(), cNeutral(), cDistracting()}
	p.usage.setDraw(barSpec{stacks: stacks, colors: ucolors, labels: labels, tips: utips, fmtY: hoursAxis}.draw)
	p.usageLegend.Objects = []fyne.CanvasObject{legend([]string{"Productive", "Neutral", "Distracting"}, ucolors)}
	p.usageLegend.Refresh()

	setBars := func(c *chart, items []hbarItem, col color.Color) {
		c.min = fyne.NewSize(300, hbarHeight(len(items)))
		c.setDraw(hbarDraw(items, col))
		c.Refresh()
	}
	// Tasks per day: daily tasks ticked and to-dos completed, against
	// daily tasks left unticked and to-dos past their due date.
	tstacks := make([][]float64, len(r.Days))
	ttips := make([]string, len(r.Days))
	for i := range r.Days {
		tstacks[i] = []float64{float64(r.TasksDone[i]), float64(r.TasksMissed[i])}
		ttips[i] = fmt.Sprintf("%s: %d done, %d missed", r.Days[i].Format("Mon 2 Jan"), r.TasksDone[i], r.TasksMissed[i])
	}
	tcolors := []color.Color{cProductive(), cDistracting()}
	p.taskDays.setDraw(barSpec{stacks: tstacks, colors: tcolors, labels: labels, tips: ttips,
		fmtY: func(v float64) string { return fmt.Sprintf("%.0f", v) }, steps: []float64{1, 2, 5, 10, 20, 50, 100}}.draw)
	p.taskLegend.Objects = []fyne.CanvasObject{legend([]string{"Done", "Missed"}, tcolors)}
	p.taskLegend.Refresh()
	var items []hbarItem
	for i, x := range r.ByTask {
		if i == 10 {
			break
		}
		t := fmtDur(x.Seconds) + fmt.Sprintf(" · %d", x.Pomodoros)
		if x.EstimatePomos > 0 {
			t += fmt.Sprintf("/%d", x.EstimatePomos)
		}
		items = append(items, hbarItem{x.Title, float64(x.Seconds), t})
	}
	setBars(p.taskBars, items, cFocus())
	setBars(p.reasons, countItems(r.Interruptions), cFocus())
	setBars(p.blockApps, countItems(r.BlocksByApp), cBlocks())
	setBars(p.blockSrc, countItems(r.BlocksBySource), cBlocks())
	items = nil
	for _, x := range r.TopApps {
		items = append(items, hbarItem{x.Name, float64(x.Value), fmtDur(x.Value)})
	}
	setBars(p.topApps, items, cNeutral())
	items = nil
	for _, x := range r.TopSites {
		items = append(items, hbarItem{x.Name, float64(x.Value), fmtDur(x.Value)})
	}
	setBars(p.topSites, items, cNeutral())
	p.refreshPhone(r, from, n, setBars)
	p.table.Refresh()
}

// phoneSection is the paired phone's screen time: its numbers, a bar a
// day, and its most-used apps.
func (p *statsPage) phoneSection(two func(a, b fyne.CanvasObject) fyne.CanvasObject) fyne.CanvasObject {
	tiles := container.NewGridWithColumns(4, p.phoneT.obj, p.phoneAvgT.obj, p.pickT.obj, p.allT.obj)
	p.phone = container.NewVBox(
		tiles,
		two(card("Phone screen time per day", p.phoneDaily), card("Most-used phone apps", p.phoneApps)),
	)
	p.phone.Hide()
	return p.phone
}

// refreshPhone shows the phone's screen time over the range, if a phone
// is paired.
func (p *statsPage) refreshPhone(r *stats.Report, from time.Time, n int, setBars func(*chart, []hbarItem, color.Color)) {
	peers, _ := p.u.svc.PairedDevices()
	paired := slices.ContainsFunc(peers, func(d store.Peer) bool { return d.Kind == store.DeviceAndroid }) && p.u.svc.ShowPhoneInStats()
	setVisible(p.phone, paired)
	if !paired {
		return
	}
	u, err := p.u.svc.OtherDeviceUsage(store.DeviceAndroid, time.Now(), n)
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	days := max(1, min(n, r.AvgDays))
	note := ""
	if u.LastDay == "" {
		note = "nothing from the phone yet: it sends its use when it syncs"
	}
	p.phoneT.set(fmtDur(u.TotalSec), note)
	p.phoneAvgT.set(fmtDur(u.TotalSec/days), "")
	p.pickT.set(fmt.Sprint(u.Pickups), "times the phone was unlocked during focus")
	computer := 0
	for _, d := range r.Usage {
		computer += d.Productive + d.Neutral + d.Distracting
	}
	p.allT.set(fmtDur(computer+u.TotalSec), fmt.Sprintf("computer %s · phone %s", fmtDur(computer), fmtDur(u.TotalSec)))

	vals := make([]float64, len(u.Days))
	labels := make([]string, len(u.Days))
	tips := make([]string, len(u.Days))
	for i, d := range u.Days {
		day, _ := time.ParseInLocation(stats.DayLayout, d.Day, time.Local)
		vals[i] = float64(d.Sec) / 3600
		if n <= 7 {
			labels[i] = day.Format("Mon")
		} else {
			labels[i] = day.Format("2 Jan")
		}
		tips[i] = day.Format("Mon 2 Jan") + ": " + fmtDur(d.Sec) + " on the phone"
	}
	p.phoneDaily.setDraw(barSpec{values: vals, labels: labels, tips: tips, color: cNeutral(), fmtY: hoursAxis}.draw)
	p.phoneDaily.Refresh()
	var items []hbarItem
	for i, a := range u.Apps {
		if i == 10 {
			break
		}
		items = append(items, hbarItem{a.Label, float64(a.Sec), fmtDur(a.Sec)})
	}
	setBars(p.phoneApps, items, cNeutral())
}

func prevVal(r *stats.Report, f func(*stats.Report) int) int {
	if r == nil {
		return 0
	}
	return f(r)
}

func countItems(xs []stats.Named) []hbarItem {
	var out []hbarItem
	for _, x := range xs {
		out = append(out, hbarItem{x.Name, float64(x.Value), fmt.Sprint(x.Value)})
	}
	return out
}

func minutesAxis(v float64) string {
	if v >= 60 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", v/60), ".0") + "h"
	}
	return fmt.Sprintf("%.0fm", v)
}

func hoursAxis(v float64) string { return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") + "h" }

// yearDraw draws a GitHub-style calendar: columns are weeks, rows Mon..Sun.
func yearDraw(r *stats.Report) drawFunc {
	byDay := map[string]int{}
	for i, d := range r.Days {
		byDay[d.Format(stats.DayLayout)] = r.FocusSec[i]
	}
	last := r.Days[len(r.Days)-1]
	// Start on the Monday 52 weeks before the current week's Monday.
	off := (int(last.Weekday()) + 6) % 7
	start := stats.AddDays(last, -off-52*7)
	day := func(row, col int) time.Time { return stats.AddDays(start, col*7+row) }
	return heatSpec{rows: 7, cols: 53, cell: 14,
		value: func(row, col int) float64 {
			d := day(row, col)
			if d.After(last) {
				return -1
			}
			return float64(byDay[d.Format(stats.DayLayout)])
		},
		tip: func(row, col int) string {
			d := day(row, col)
			return d.Format("Mon 2 Jan 2006") + ": " + fmtDur(byDay[d.Format(stats.DayLayout)])
		},
		rowLabel: func(row int) string {
			if row%2 == 0 {
				return weekOrder[row].String()[:3]
			}
			return ""
		},
		colLabel: func(col int) string {
			d := day(0, col)
			if col == 0 || d.Day() <= 7 {
				return d.Format("Jan")
			}
			return ""
		},
	}.draw
}

func (p *statsPage) export(sessions bool) {
	name := "nogame-time-entries.csv"
	if sessions {
		name = "nogame-pomodoro-sessions.csv"
	}
	d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil || w == nil {
			return
		}
		defer w.Close()
		to := stats.AddDays(stats.StartOfDay(time.Now()), 1)
		if err := p.u.svc.ExportCSV(w, stats.AddDays(to, -p.days()), to, sessions); err != nil {
			showErrAt(p.u.w, "Export the CSV", err)
			return
		}
		showInfo("Exported", "Saved "+w.URI().Path(), p.u.w)
	}, p.u.w)
	d.SetFileName(name)
	d.Show()
}

// unlocksShown is how many unlocks the card lists (the newest).
const unlocksShown = 15

// showUnlocks lists the unlocks since from, newest first, with the
// restriction each was for (the timer's or blocking's) and their reasons:
// impulses seen afterwards.
func (p *statsPage) showUnlocks(from time.Time) {
	p.unlocks.Objects = nil
	us, err := p.u.svc.Unlocks(from)
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	today := 0
	for _, u := range us {
		if !u.At.Before(stats.StartOfDay(time.Now())) {
			today++
		}
	}
	head := widget.NewLabel(fmt.Sprintf("%s in this range, %d today.", plural(len(us), "unlock"), today))
	if len(us) == 0 {
		head.SetText("No unlocks in this range: the timer and blocking were never loosened.")
	}
	head.Importance = widget.LowImportance
	p.unlocks.Add(head)
	for i, u := range us {
		if i == unlocksShown {
			break
		}
		which := "Blocking"
		if app.TimerAction(app.Action(u.Action)) {
			which = "Timer"
		}
		line := u.At.Format("Mon 2 Jan, 15:04") + " · " + which + " · " + u.Label
		if u.Reason != "" {
			line += ": “" + u.Reason + "”"
		}
		l := widget.NewLabel(line)
		l.Wrapping = fyne.TextWrapWord
		p.unlocks.Add(l)
	}
	p.unlocks.Refresh()
}
