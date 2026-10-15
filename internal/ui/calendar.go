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
	"nogame/internal/model"
	"nogame/internal/schedule"
	"nogame/internal/stats"
)

// The calendar shows one week, Monday to Sunday, in three parts that share
// their columns: the day names, a row of each day's tasks, and an hour grid
// (scrolled) with the focus time as solid blocks over the schedule blocks,
// which are drawn semi-transparent.

const (
	calLeft    = 48 // the hour labels' gutter
	calHourH   = 44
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
// focused under each.
func calHeadDraw(w *app.CalWeek, now time.Time) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		var objs []fyne.CanvasObject
		colW := calCols(size.Width)
		focused := focusPerDay(w)
		today := stats.StartOfDay(now)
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
			} else if day.Before(today) {
				name.Color = cInk()
			}
			objs = append(objs, place(name, x, 2, colW, 19))
			if secs := focused[i]; secs > 0 {
				objs = append(objs, place(text(fmtDur(secs)+" focused", cMuted(), theme.CaptionTextSize(), fyne.TextAlignCenter), x, 25, colW, 12))
			}
		}
		return objs, nil
	}
}

// focusPerDay is the time worked on each day of the week, in seconds.
func focusPerDay(w *app.CalWeek) [7]int {
	var out [7]int
	for _, e := range w.Focus {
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

// tasksByDay splits the week's tasks into its seven days.
func tasksByDay(w *app.CalWeek) [7][]app.CalTask {
	var out [7][]app.CalTask
	for _, t := range w.Tasks {
		i := int(t.Day.Sub(w.Start).Hours()+12) / 24
		if i >= 0 && i < 7 {
			out[i] = append(out[i], t)
		}
	}
	return out
}

// calStripRows is how many task rows the strip needs (at least one).
func calStripRows(w *app.CalWeek) int {
	n := 1
	for _, d := range tasksByDay(w) {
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
		return withAlpha(cDistracting(), 0x28), cDistracting(), false
	case app.CalOverdue:
		return withAlpha(cDistracting(), 0x18), cDistracting(), true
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
		for i, list := range tasksByDay(w) {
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
			out = append(out, calSeg{day, float32(a.Sub(ds).Hours()), float32(b.Sub(ds).Hours()), s, e})
		}
	}
	return out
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

		// Today's column is lit, and every hour is a slot to tap.
		for i := 0; i < 7; i++ {
			x := calLeft + float32(i)*colW
			if stats.AddDays(w.Start, i).Equal(today) {
				r := canvas.NewRectangle(color.NRGBA{R: 0x76, G: 0x53, B: 0xbf, A: 0x14})
				objs = append(objs, place(r, x, 0, colW, 24*calHourH))
			}
			for h := 0; h < 24; h++ {
				hits = append(hits, hit{pos: fyne.NewPos(x, float32(h)*calHourH), size: fyne.NewSize(colW, calHourH), id: calIDSlot + i*24 + h})
			}
		}
		for h := 0; h <= 24; h++ {
			y := float32(h) * calHourH
			objs = append(objs, hline(calLeft, size.Width, y, cGrid()))
			if h > 0 && h < 24 {
				objs = append(objs, place(text(fmt.Sprintf("%02d:00", h), cMuted(), capSize, fyne.TextAlignTrailing), 0, y-capSize/2-1, calLeft-8, capSize))
			}
		}
		for i := 1; i < 7; i++ {
			x := calLeft + float32(i)*colW
			l := canvas.NewLine(cGrid())
			l.Position1, l.Position2 = fyne.NewPos(x, 0), fyne.NewPos(x, 24*calHourH)
			objs = append(objs, l)
		}

		// Schedule blocks; overlapping ones share the column side by side.
		type block struct {
			calSeg
			sc model.Schedule
		}
		var blocks []block
		for _, sc := range scheds {
			for _, win := range schedule.Windows(sc, w.Start, end) {
				for _, sg := range daySegs(w.Start, win.Start, win.End) {
					blocks = append(blocks, block{sg, sc})
				}
			}
		}
		sort.Slice(blocks, func(i, j int) bool {
			if blocks[i].col != blocks[j].col {
				return blocks[i].col < blocks[j].col
			}
			return blocks[i].from < blocks[j].from
		})
		lanes := make([]int, len(blocks))
		laneCount := map[int]int{}
		for i := range blocks {
			lane := 0
			for j := 0; j < i; j++ {
				if blocks[j].col == blocks[i].col && blocks[j].to > blocks[i].from && lanes[j] == lane {
					lane++
					j = -1
				}
			}
			lanes[i] = lane
			laneCount[blocks[i].col] = max(laneCount[blocks[i].col], lane+1)
		}
		// Focus time that falls inside a block gets a lane of its own on
		// the right of that day, so neither hides the other.
		type focusSeg struct {
			calSeg
			e    model.TimeEntry
			over bool
		}
		var focus []focusSeg
		split := map[int]bool{}
		for _, e := range w.Focus {
			for _, sg := range daySegs(w.Start, e.Start, e.End) {
				f := focusSeg{calSeg: sg, e: e}
				for _, b := range blocks {
					if b.col == sg.col && b.from < sg.to && sg.from < b.to {
						f.over, split[sg.col] = true, true
						break
					}
				}
				focus = append(focus, f)
			}
		}
		const blockShare = 0.6 // of the column, on a day with its own focus lane
		for i, b := range blocks {
			area := colW - 4
			if split[b.col] {
				area *= blockShare
			}
			bw := area / float32(laneCount[b.col])
			x := calLeft + float32(b.col)*colW + 2 + float32(lanes[i])*bw
			y, h := b.from*calHourH, (b.to-b.from)*calHourH
			c := parseHex(b.sc.Color)
			r := canvas.NewRectangle(withAlpha(c, 0x3c))
			r.StrokeColor = withAlpha(c, 0x99)
			r.StrokeWidth = 1
			r.CornerRadius = 5
			objs = append(objs, place(r, x, y+1, bw-2, h-2))
			if h >= capSize+8 {
				t := text(ellipsize(b.sc.Title, int(bw/(capSize*0.6))), cInk(), capSize, fyne.TextAlignLeading)
				t.TextStyle.Bold = true
				objs = append(objs, place(t, x+5, y+4, bw-10, capSize))
			}
			tip := fmt.Sprintf("%s · %s–%s", b.sc.Title, b.start.Format("Mon 15:04"), b.end.Format("15:04"))
			if b.sc.Strict {
				tip += " · strict"
			}
			hits = append(hits, hit{pos: fyne.NewPos(x, y), size: fyne.NewSize(bw, h), tip: tip + " · click to edit", id: int(b.sc.ID)})
		}

		// Focus time, solid.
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
			if h >= capSize+6 {
				label := fmt.Sprintf("%dm", mins)
				if title != "" {
					label += " " + title
				}
				t := text(ellipsize(label, int(fw/(capSize*0.6))), theme.Color(theme.ColorNameForegroundOnPrimary), capSize, fyne.TextAlignLeading)
				objs = append(objs, place(t, x+4, y+3, fw-8, capSize))
			}
			tip := fmt.Sprintf("Focused %d min · %s–%s", mins, e.Start.Format("15:04"), e.End.Format("15:04"))
			if title != "" {
				tip += " · " + title
			}
			hits = append(hits, hit{pos: fyne.NewPos(x, y), size: fyne.NewSize(fw, h), tip: tip, id: calIDNone})
		}

		// Now.
		if !now.Before(w.Start) && now.Before(end) {
			col := int(today.Sub(w.Start).Hours()+12) / 24
			x := calLeft + float32(col)*colW
			y := float32(now.Sub(today).Hours()) * calHourH
			l := canvas.NewLine(cBlocks())
			l.StrokeWidth = 2
			l.Position1, l.Position2 = fyne.NewPos(x, y), fyne.NewPos(x+colW, y)
			dot := canvas.NewCircle(cBlocks())
			objs = append(objs, l, place(dot, x-4, y-4, 8, 8))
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
