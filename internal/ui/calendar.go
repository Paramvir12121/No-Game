package ui

import (
	"fmt"
	"image/color"
	"sort"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"

	"nogame/internal/app"
	"nogame/internal/colors"
	"nogame/internal/model"
	"nogame/internal/schedule"
	"nogame/internal/stats"
)

// The calendar shows one week, Monday to Sunday, in three parts that share
// their columns: the day names with the time focused and how many tasks got
// done, an hour grid (scrolled) with the focus time as solid blocks over the
// schedule blocks, drawn semi-transparent, and under it each day's tasks.
// A task ticked off during focus time shows in that block instead.

const (
	calLeft    = 48 // the hour labels' gutter
	calHourH   = 30
	calHeadH   = 54
	calRowH    = 20 // one task in the task row
	calMaxRows = 5  // more than this and the last row says "+N more"
)

// Hit ids: a schedule block is its own id; the others are offset so they
// never collide with one.
const (
	calIDTask = 1 << 40 // + task id
	calIDMore = 1 << 45 // + day index
	calIDSlot = 1 << 50 // + day*24 + hour
	calIDNone = 1 << 60 // focus time: shows a tip, does nothing
)

// calCols is the width of one day column.
func calCols(width float32) float32 { return (width - calLeft) / 7 }

// calHeadDraw draws the day names, today highlighted, with the time
// focused under each and a bar of the tasks done (green) and not done
// (orange). Days to come say how many tasks are planned.
func calHeadDraw(w *app.CalWeek, now time.Time) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		var objs []fyne.CanvasObject
		var hits []hit
		colW := calCols(size.Width)
		focused := focusPerDay(w)
		today := stats.StartOfDay(now)
		done, open := dayCounts(w)
		for i := 0; i < 7; i++ {
			day := stats.AddDays(w.Start, i)
			x := calLeft + float32(i)*colW
			name := text(day.Format("Mon 2"), cMuted(), theme.TextSize()+1, fyne.TextAlignCenter)
			if day.Equal(today) {
				pill := canvas.NewRectangle(theme.Color(theme.ColorNamePrimary))
				pill.CornerRadius = 10
				objs = append(objs, place(pill, x+colW/2-36, 1, 72, 21))
				name.Color = theme.Color(theme.ColorNameForegroundOnPrimary)
				name.TextStyle.Bold = true
			} else if day.After(today) {
				name.Color = cInk() // days past stay muted: the eye goes to today and on
			}
			objs = append(objs, place(name, x, 2, colW, 19))
			if secs := focused[i]; secs > 0 {
				objs = append(objs, place(text(fmtDur(secs)+" focused", cMuted(), theme.CaptionTextSize(), fyne.TextAlignCenter), x, 25, colW, 12))
			}
			bx, bw, by := x+12, colW-24, float32(42)
			switch n := done[i] + open[i]; {
			case n == 0:
			case day.After(today):
				objs = append(objs, place(text(plural(open[i], "task")+" to do", cMuted(), theme.CaptionTextSize(), fyne.TextAlignCenter), x, by-3, colW, 12))
			default:
				track := canvas.NewRectangle(calOrange())
				track.CornerRadius = 3
				objs = append(objs, place(track, bx, by, bw, 6))
				if done[i] > 0 {
					g := canvas.NewRectangle(cProductive())
					g.CornerRadius = 3
					objs = append(objs, place(g, bx, by, bw*float32(done[i])/float32(n), 6))
				}
				hits = append(hits, hit{pos: fyne.NewPos(bx, by-4), size: fyne.NewSize(bw, 14),
					tip: fmt.Sprintf("%d of %d tasks done · %d not done", done[i], n, open[i])})
			}
		}
		return objs, hits
	}
}

// calPastVeil darkens the hours of days gone by.
var calPastVeil = color.NRGBA{R: 8, G: 6, B: 12, A: 0x5c}

// calOrange marks tasks not done.
func calOrange() color.Color { return cDistracting() }

// cSkipped is the line where "Skip today" ended a block.
func cSkipped() color.Color { return theme.Color(theme.ColorNameError) }

// dayCounts is how many tasks each day had done and not (yet) done.
func dayCounts(w *app.CalWeek) (done, open [7]int) {
	for i, list := range tasksByDay(w, nil) {
		for _, t := range list {
			if t.State == app.CalDone {
				done[i]++
			} else {
				open[i]++
			}
		}
	}
	return done, open
}

// focusDone matches each task ticked off during focus time to that focus
// entry (by index): it shows in the focus block, not in the task row.
func focusDone(w *app.CalWeek) (byFocus map[int][]app.CalTask, inFocus map[int]bool) {
	byFocus, inFocus = map[int][]app.CalTask{}, map[int]bool{}
	for ti, t := range w.Tasks {
		if t.State != app.CalDone || t.At.IsZero() {
			continue
		}
		for fi, e := range w.Focus {
			if !t.At.Before(e.Start) && !t.At.After(e.End.Add(time.Minute)) {
				byFocus[fi] = append(byFocus[fi], t)
				inFocus[ti] = true
				break
			}
		}
	}
	return byFocus, inFocus
}

// focusPerDay is the time worked on each day of the week, in seconds.
func focusPerDay(w *app.CalWeek) [7]int {
	var out [7]int
	for _, e := range stats.MergeOverlaps(w.Focus) { // overlapping time counts once, as in Stats
		for i := 0; i < 7; i++ {
			ds, de := stats.AddDays(w.Start, i), stats.AddDays(w.Start, i+1)
			s, en := maxTime(e.Start, ds), minTime(e.End, de)
			if en.After(s) {
				span := e.End.Sub(e.Start).Seconds()
				part := en.Sub(s).Seconds()
				if span > 0 && e.Seconds > 0 {
					out[i] += int(float64(e.Seconds) * part / span)
				}
			}
		}
	}
	return out
}

// tasksByDay splits the week's tasks into its seven days, leaving out
// those in skip (indexes into w.Tasks).
func tasksByDay(w *app.CalWeek, skip map[int]bool) [7][]app.CalTask {
	var out [7][]app.CalTask
	for ti, t := range w.Tasks {
		if skip[ti] {
			continue
		}
		i := int(t.Day.Sub(w.Start).Hours()+12) / 24
		if i >= 0 && i < 7 {
			out[i] = append(out[i], t)
		}
	}
	return out
}

// stripTasks are the tasks the row under the grid lists: all but those
// ticked off during focus time.
func stripTasks(w *app.CalWeek) [7][]app.CalTask {
	_, inFocus := focusDone(w)
	return tasksByDay(w, inFocus)
}

// calStripRows is how many task rows the strip needs (at least one).
func calStripRows(w *app.CalWeek) int {
	n := 1
	for _, d := range stripTasks(w) {
		n = max(n, min(len(d), calMaxRows))
	}
	return n
}

func calStateText(t app.CalTask) string {
	switch t.State {
	case app.CalDone:
		return "Done"
	case app.CalMissed:
		return "Not done"
	case app.CalOverdue:
		return "Overdue"
	}
	return "To do"
}

// calTaskColors are a task chip's fill and its dot.
func calTaskColors(s app.CalState) (fill, dot color.Color, hollow bool) {
	switch s {
	case app.CalDone:
		return withAlpha(cProductive(), 0x30), cProductive(), false
	case app.CalMissed:
		return withAlpha(calOrange(), 0x28), calOrange(), false
	case app.CalOverdue:
		return withAlpha(calOrange(), 0x18), calOrange(), true
	}
	return tileFill(), cMuted(), true
}

// calStripDraw draws each day's tasks as small chips: done, not done,
// overdue or still to do.
func calStripDraw(w *app.CalWeek) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		var objs []fyne.CanvasObject
		var hits []hit
		colW := calCols(size.Width)
		capSize := theme.CaptionTextSize() + 1
		objs = append(objs, place(text("Tasks", cMuted(), theme.CaptionTextSize(), fyne.TextAlignTrailing), 0, 4, calLeft-8, 12))
		for i, list := range stripTasks(w) {
			x := calLeft + float32(i)*colW + 2
			shown := list
			more := 0
			if len(list) > calMaxRows {
				shown, more = list[:calMaxRows-1], len(list)-(calMaxRows-1)
			}
			for r, t := range shown {
				y := float32(r)*calRowH + 1
				fill, dotC, hollow := calTaskColors(t.State)
				bg := canvas.NewRectangle(fill)
				bg.CornerRadius = 5
				objs = append(objs, place(bg, x, y, colW-4, calRowH-2))
				dot := canvas.NewCircle(dotC)
				if hollow {
					dot.FillColor = color.Transparent
					dot.StrokeColor = dotC
					dot.StrokeWidth = 1.5
				}
				objs = append(objs, place(dot, x+5, y+(calRowH-2)/2-3.5, 7, 7))
				label := t.Title
				if t.State != app.CalDone && !t.At.IsZero() && !(t.At.Hour() == 23 && t.At.Minute() == 59) {
					label = t.At.Format("15:04") + " " + label
				}
				c := cInk()
				if t.State == app.CalDone {
					c = cMuted()
				}
				maxChars := int((colW - 22) / (capSize * 0.55))
				objs = append(objs, place(text(ellipsize(label, maxChars), c, capSize, fyne.TextAlignLeading), x+16, y+2, colW-24, calRowH-6))
				tip := calStateText(t) + " · " + t.Title
				if t.Daily {
					tip += " · daily task"
				}
				if !t.At.IsZero() {
					if t.State == app.CalDone {
						tip += " · ticked at " + t.At.Format("15:04")
					} else if !t.Daily {
						tip += " · due " + t.At.Format("Mon 15:04")
					}
				}
				id := calIDNone
				if t.TaskID != 0 {
					id = calIDTask + int(t.TaskID)
					tip += " · click to edit"
				}
				hits = append(hits, hit{pos: fyne.NewPos(x, y), size: fyne.NewSize(colW-4, calRowH-2), tip: tip, id: id})
			}
			if more > 0 {
				y := float32(calMaxRows-1)*calRowH + 1
				lbl := text(fmt.Sprintf("+%d more", more), theme.Color(theme.ColorNamePrimary), capSize, fyne.TextAlignLeading)
				lbl.TextStyle.Bold = true
				objs = append(objs, place(lbl, x+6, y+2, colW-12, calRowH-6))
				hits = append(hits, hit{pos: fyne.NewPos(x, y), size: fyne.NewSize(colW-4, calRowH-2), tip: "Show all of this day's tasks", id: calIDMore + i})
			}
		}
		return objs, hits
	}
}

// calSeg is a piece of a schedule block or of focus time within one day.
type calSeg struct {
	col        int
	from, to   float32 // hours since the day's midnight
	start, end time.Time
}

// daySegs cuts [s, e) at the week's midnights.
func daySegs(mon, s, e time.Time) []calSeg {
	var out []calSeg
	for day := 0; day < 7; day++ {
		ds, de := stats.AddDays(mon, day), stats.AddDays(mon, day+1)
		a, b := maxTime(s, ds), minTime(e, de)
		if b.After(a) {
			from, to := wallHours(a, de), wallHours(b, de)
			out = append(out, calSeg{day, from, max(to, from), s, e})
		}
	}
	return out
}

// wallHours is where t goes on the day's 24-hour grid: its clock time, or
// 24 at the next midnight (de). Counting the hours since midnight instead
// would put everything an hour off on the days the clocks change, and run
// past the grid on a 25-hour day.
func wallHours(t, de time.Time) float32 {
	if !t.Before(de) {
		return 24
	}
	return min(float32(t.Hour())+float32(t.Minute())/60+float32(t.Second())/3600, 24)
}

// calGridDraw draws the hours of the week: schedule blocks semi-transparent
// in their colours, focus time as solid blocks over them, and a line at the
// current time. Tapping an empty hour schedules a block there.
func calGridDraw(w *app.CalWeek, scheds []model.Schedule, now time.Time) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		var objs []fyne.CanvasObject
		var hits []hit
		colW := calCols(size.Width)
		capSize := theme.CaptionTextSize()
		today := stats.StartOfDay(now)
		end := stats.AddDays(w.Start, 7)

		// The hours sit on a darker pane than the glass around them, so
		// that the grid and the blocks read whatever the background.
		pane := canvas.NewRectangle(tint(color.NRGBA{R: 14, G: 10, B: 20, A: 0x8c}))
		pane.CornerRadius = 6
		objs = append(objs, place(pane, calLeft, 0, size.Width-calLeft, 24*calHourH))
		// Today's column is lit, and every hour is a slot to tap.
		for i := 0; i < 7; i++ {
			x := calLeft + float32(i)*colW
			if stats.AddDays(w.Start, i).Equal(today) {
				r := canvas.NewRectangle(accentA(0x24))
				r.StrokeColor, r.StrokeWidth = accentA(0x90), 1
				objs = append(objs, place(r, x, 0, colW, 24*calHourH))
			}
			for h := 0; h < 24; h++ {
				hits = append(hits, hit{pos: fyne.NewPos(x, float32(h)*calHourH), size: fyne.NewSize(colW, calHourH), id: calIDSlot + i*24 + h})
			}
		}
		for h := 0; h <= 24; h++ {
			y := float32(h) * calHourH
			objs = append(objs, hline(calLeft, size.Width, y, cHairline()))
			if h > 0 && h < 24 {
				objs = append(objs, place(text(fmt.Sprintf("%02d:00", h), cMuted(), capSize, fyne.TextAlignTrailing), 0, y-capSize/2-1, calLeft-8, capSize))
			}
		}
		for i := 1; i < 7; i++ {
			x := calLeft + float32(i)*colW
			l := canvas.NewLine(cHairline())
			l.Position1, l.Position2 = fyne.NewPos(x, 0), fyne.NewPos(x, 24*calHourH)
			objs = append(objs, l)
		}

		// Schedule blocks; overlapping ones share the column side by side.
		// A past day keeps the blocks it had (ended schedules included),
		// and one skipped while it was on ends at the skip.
		type block struct {
			calSeg
			sc      model.Schedule
			skipped bool // ends with "Skip today"
		}
		var blocks []block
		for _, sc := range scheds {
			for _, win := range schedule.Drawn(sc, w.Start, end) {
				for _, sg := range daySegs(w.Start, win.Start, win.End) {
					blocks = append(blocks, block{sg, sc, win.Skipped && sg.end.Equal(win.End)})
				}
			}
		}
		sort.Slice(blocks, func(i, j int) bool {
			if blocks[i].col != blocks[j].col {
				return blocks[i].col < blocks[j].col
			}
			return blocks[i].from < blocks[j].from
		})
		// Blocks that overlap, directly or through others, form a group
		// that shares the width; a block on its own keeps all of it.
		lanes := make([]int, len(blocks))
		group := make([]int, len(blocks))
		laneCount := map[int]int{} // per group
		groupEnd := float32(0)
		for i := range blocks {
			if i == 0 || blocks[i].col != blocks[i-1].col || blocks[i].from >= groupEnd {
				group[i], groupEnd = i, blocks[i].to
			} else {
				group[i], groupEnd = group[i-1], max(groupEnd, blocks[i].to)
			}
			lane := 0
			for j := group[i]; j < i; j++ {
				if blocks[j].to > blocks[i].from && lanes[j] == lane {
					lane++
					j = group[i] - 1
				}
			}
			lanes[i] = lane
			laneCount[group[i]] = max(laneCount[group[i]], lane+1)
		}
		// Focus time that falls inside a block gets a lane of its own on
		// the right of that day, so neither hides the other.
		type focusSeg struct {
			calSeg
			e    model.TimeEntry
			fi   int // index in w.Focus
			over bool
		}
		var focus []focusSeg
		split := map[int]bool{} // groups of blocks with focus time inside
		for fi, e := range w.Focus {
			for _, sg := range daySegs(w.Start, e.Start, e.End) {
				f := focusSeg{calSeg: sg, e: e, fi: fi}
				for bi, b := range blocks {
					if b.col == sg.col && b.from < sg.to && sg.from < b.to {
						f.over, split[group[bi]] = true, true
					}
				}
				focus = append(focus, f)
			}
		}
		const blockShare = 0.6 // of the column, for blocks with focus time beside them
		for i, b := range blocks {
			area := colW - 4
			if split[group[i]] {
				area *= blockShare
			}
			bw := area / float32(laneCount[group[i]])
			x := calLeft + float32(b.col)*colW + 2 + float32(lanes[i])*bw
			y, h := b.from*calHourH, (b.to-b.from)*calHourH
			c := parseHex(b.sc.Color)
			r := canvas.NewRectangle(withAlpha(c, 0x73)) // the block's own colour, semi-transparent
			r.StrokeColor = withAlpha(c, 0xd0)
			r.StrokeWidth = 1.5
			r.CornerRadius = 5
			objs = append(objs, place(r, x, y+1, bw-2, h-2))
			if h >= capSize+6 {
				t := text(ellipsize(b.sc.Title, int(bw/(capSize*0.6))), cInk(), capSize, fyne.TextAlignLeading)
				t.TextStyle.Bold = true
				objs = append(objs, place(t, x+5, y+4, bw-10, capSize))
			}
			tip := fmt.Sprintf("%s · %s–%s", b.sc.Title, b.start.Format("Mon 15:04"), b.end.Format("15:04"))
			if b.sc.Strict {
				tip += " · strict"
			}
			if b.skipped {
				// A red line where "Skip today" ended it.
				l := canvas.NewLine(cSkipped())
				l.StrokeWidth = 2
				l.Position1, l.Position2 = fyne.NewPos(x, y+h-1), fyne.NewPos(x+bw-2, y+h-1)
				objs = append(objs, l)
				tip += " · skipped at " + b.end.Format("15:04")
			}
			id := int(b.sc.ID)
			if b.sc.EndedAt.IsZero() {
				tip += " · click to edit"
			} else {
				id = calIDNone // deleted or changed since
			}
			hits = append(hits, hit{pos: fyne.NewPos(x, y), size: fyne.NewSize(bw, h), tip: tip, id: id})
		}

		// Focus time, solid; hovering lists the tasks ticked off during it.
		byFocus, _ := focusDone(w)
		onInk := colors.On(cFocus()) // the blocks are the focus colour, not the accent
		for _, f := range focus {
			sg, e := f.calSeg, f.e
			title := w.TaskTitles[e.TaskID]
			x, fw := calLeft+float32(sg.col)*colW+3, colW-6
			if f.over {
				x, fw = calLeft+float32(sg.col)*colW+2+(colW-4)*blockShare, (colW-4)*(1-blockShare)-1
			}
			y, h := sg.from*calHourH, max((sg.to-sg.from)*calHourH, 3)
			r := canvas.NewRectangle(cFocus())
			r.CornerRadius = 4
			objs = append(objs, place(r, x, y+1, fw, h-1))
			mins := int(e.End.Sub(e.Start).Minutes() + 0.5)
			if e.Seconds > 0 {
				mins = (e.Seconds + 30) / 60
			}
			// The tasks done in this piece of the focus time.
			var doneHere []app.CalTask
			ds := stats.AddDays(w.Start, sg.col)
			for _, t := range byFocus[f.fi] {
				if !t.At.Before(ds) && t.At.Before(stats.AddDays(ds, 1)) {
					doneHere = append(doneHere, t)
				}
			}
			// Only the minutes and the task here; the tasks done during
			// it are in the tooltip.
			if h-2 >= capSize {
				label := fmt.Sprintf("%dm", mins)
				if title != "" {
					label += " " + title
				}
				objs = append(objs, place(text(ellipsize(label, int((fw-8)/(capSize*0.6))), onInk, capSize, fyne.TextAlignLeading), x+4, y+2, fw-8, capSize))
			}
			tip := fmt.Sprintf("Focused %d min · %s–%s", mins, e.Start.Format("15:04"), e.End.Format("15:04"))
			if title != "" {
				tip += " · " + title
			}
			for i, t := range doneHere {
				if i == 0 {
					tip += " · done: "
				} else {
					tip += ", "
				}
				tip += t.Title + " (" + t.At.Format("15:04") + ")"
			}
			hits = append(hits, hit{pos: fyne.NewPos(x, y), size: fyne.NewSize(fw, h), tip: tip, id: calIDNone})
		}

		// Days past are veiled, what was done in them included: the eye goes
		// to today and the days to come.
		for i := 0; i < 7; i++ {
			if stats.AddDays(w.Start, i).Before(today) {
				veil := canvas.NewRectangle(calPastVeil)
				objs = append(objs, place(veil, calLeft+float32(i)*colW, 0, colW, 24*calHourH))
			}
		}

		// Now: a line across today, faint across the rest of the week, and
		// the time in the hours' margin; in the accent, as today is (ember
		// is blocking's, distraction's and tasks not done).
		if !now.Before(w.Start) && now.Before(end) {
			col := int(today.Sub(w.Start).Hours()+12) / 24
			x := calLeft + float32(col)*colW
			y := wallHours(now, stats.AddDays(today, 1)) * calHourH
			across := canvas.NewLine(accentA(0x70))
			across.StrokeWidth = 1
			across.Position1, across.Position2 = fyne.NewPos(calLeft, y), fyne.NewPos(size.Width, y)
			l := canvas.NewLine(accent())
			l.StrokeWidth = 3
			l.Position1, l.Position2 = fyne.NewPos(x, y), fyne.NewPos(x+colW, y)
			dot := canvas.NewCircle(accent())
			pill := canvas.NewRectangle(accent())
			pill.CornerRadius = 7
			at := text(now.Format("15:04"), theme.Color(theme.ColorNameForegroundOnPrimary), capSize, fyne.TextAlignCenter)
			at.TextStyle.Bold = true
			objs = append(objs, across, l, place(dot, x-5, y-5, 10, 10),
				place(pill, 2, y-8, calLeft-8, 16), place(at, 2, y-capSize/2-1, calLeft-8, capSize))
		}
		return objs, hits
	}
}

func withAlpha(c color.Color, a uint8) color.Color {
	r, g, b, _ := c.RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: a}
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
