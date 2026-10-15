package ui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
	"nogame/internal/schedule"
	"nogame/internal/stats"
)

// Weekdays in display order (Monday first) with their mask bit.
var weekOrder = []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday}

type schedPage struct {
	frame *pageFrame
	u     *UI
	root  fyne.CanvasObject
	week  *chart
	list  *fyne.Container
}

func newSchedPage(u *UI) *schedPage {
	p := &schedPage{u: u}
	p.week = newChart(fyne.NewSize(600, 420), nil)
	p.week.onTap = func(id int) {
		for _, sc := range u.svc.Schedules() {
			if int(sc.ID) == id {
				p.editDialog(sc)
			}
		}
	}
	p.list = container.NewVBox()
	add := widget.NewButtonWithIcon("New schedule", theme.ContentAddIcon(), func() {
		p.editDialog(model.Schedule{Title: "", DaysMask: 0b0111110, StartMin: 9 * 60, EndMin: 17 * 60, Enabled: true,
			Action: model.ActionTerminate, Priority: 1, Color: userColors[len(u.svc.Schedules())%len(userColors)],
			BlockListID: u.svc.Settings().FocusBlockListID})
	})
	add.Importance = widget.HighImportance
	p.frame = u.newPageFrame("Schedule", "Weekly blocks. Click a block in the week view to edit it. Windows that end before they start run past midnight.",
		add, container.NewVScroll(container.NewVBox(card("This week", p.week), card("All schedules", p.list))))
	p.root = p.frame.obj
	return p
}

func (p *schedPage) content() fyne.CanvasObject { return p.root }

func (p *schedPage) refresh() {
	scheds := p.u.svc.Schedules()
	p.week.setDraw(weekDraw(scheds, time.Now()))
	on := 0
	for _, s := range scheds {
		if s.Enabled {
			on++
		}
	}
	if len(scheds) == 0 {
		p.frame.setInfo("No schedules yet")
	} else {
		p.frame.setInfo(fmt.Sprintf("%s · %d turned on", plural(len(scheds), "schedule"), on))
	}

	p.list.RemoveAll()
	if len(scheds) == 0 {
		l := widget.NewLabel("No schedules yet. A schedule blocks a list of apps at set times, and can start a focus session on a task.")
		l.Wrapping = fyne.TextWrapWord
		l.Importance = widget.LowImportance
		p.list.Add(l)
		return
	}
	now := time.Now()
	for _, sc := range scheds {
		sc := sc
		title := widget.NewLabelWithStyle(sc.Title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		var bits []string
		bits = append(bits, daysText(sc.DaysMask)+" "+schedule.FormatMin(sc.StartMin)+"–"+schedule.FormatMin(sc.EndMin))
		if l, ok := p.u.svc.BlockList(sc.BlockListID); ok {
			bits = append(bits, "blocks "+l.Name+" ("+strings.ToLower(actionLabels[sc.Action])+")")
		} else {
			bits = append(bits, "no blocking")
		}
		if sc.AutoStartFocus {
			bits = append(bits, "auto-starts focus")
		}
		if sc.Strict {
			bits = append(bits, "strict")
		}
		if sc.ValidFrom != "" || sc.ValidUntil != "" {
			bits = append(bits, "from "+orDash(sc.ValidFrom)+" to "+orDash(sc.ValidUntil))
		}
		if !sc.Enabled {
			bits = append(bits, "off")
		}
		if schedule.IsActive(sc, now) {
			bits = append([]string{"ACTIVE NOW"}, bits...)
		}
		meta := widget.NewLabel(strings.Join(bits, "  ·  "))
		meta.Importance = widget.LowImportance
		meta.Wrapping = fyne.TextWrapWord
		edit := widget.NewButtonWithIcon("", theme.DocumentCreateIcon(), func() { p.editDialog(sc) })
		skip := widget.NewButton("Skip today", func() {
			withPassword(p.u.w, p.u.svc, "Skip "+sc.Title+" today", func(pw string) error { return p.u.svc.SkipScheduleToday(sc.ID, pw) })
		})
		del := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
			dialog.ShowConfirm("Delete schedule", fmt.Sprintf("Delete “%s”?", sc.Title), func(ok bool) {
				if ok {
					withPassword(p.u.w, p.u.svc, "Delete an active schedule", func(pw string) error { return p.u.svc.DeleteSchedule(sc.ID, pw) })
				}
			}, p.u.w)
		})
		for _, b := range []*widget.Button{edit, del} {
			b.Importance = widget.LowImportance
		}
		p.list.Add(container.NewBorder(nil, nil, swatch(sc.Color), container.NewHBox(skip, edit, del), container.NewVBox(title, meta)))
		p.list.Add(widget.NewSeparator())
	}
}

func orDash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

func daysText(mask uint8) string {
	switch mask & model.AllDays {
	case model.AllDays:
		return "Every day"
	case 0b0111110:
		return "Weekdays"
	case 0b1000001:
		return "Weekends"
	}
	var out []string
	for _, d := range weekOrder {
		if mask&(1<<uint(d)) != 0 {
			out = append(out, d.String()[:3])
		}
	}
	return strings.Join(out, ", ")
}

// weekDraw draws Monday–Sunday columns with 24h rows and the schedule
// windows as blocks. A window past midnight continues in the next column.
func weekDraw(scheds []model.Schedule, now time.Time) drawFunc {
	return func(size fyne.Size) ([]fyne.CanvasObject, []hit) {
		var objs []fyne.CanvasObject
		var hits []hit
		cap := theme.CaptionTextSize()
		left, top := float32(40), cap+10
		colW := (size.Width - left) / 7
		plotH := size.Height - top - 4
		hourH := plotH / 24
		// Monday 00:00 of this week.
		offset := (int(now.Weekday()) + 6) % 7
		mon := stats.AddDays(stats.StartOfDay(now), -offset)
		for i, d := range weekOrder {
			x := left + float32(i)*colW
			day := stats.AddDays(mon, i)
			lbl := d.String()[:3] + " " + day.Format("2")
			c := cMuted()
			t := text(lbl, c, cap, fyne.TextAlignCenter)
			if i == offset {
				t.Color = cInk()
				t.TextStyle.Bold = true
			}
			objs = append(objs, place(t, x, 0, colW, cap))
		}
		for h := 0; h <= 24; h += 3 {
			y := top + float32(h)*hourH
			objs = append(objs, hline(left, size.Width, y, cGrid()))
			if h < 24 {
				objs = append(objs, place(text(fmt.Sprintf("%02d:00", h), cMuted(), cap, fyne.TextAlignTrailing), 0, y-cap/2, left-6, cap))
			}
		}
		for i := 1; i < 7; i++ {
			x := left + float32(i)*colW
			l := canvas.NewLine(cGrid())
			l.Position1, l.Position2 = fyne.NewPos(x, top), fyne.NewPos(x, top+plotH)
			objs = append(objs, l)
		}
		// Overlapping windows on a day are laid out side by side.
		type seg struct {
			sc         model.Schedule
			col        int
			from, to   float32 // hours
			start, end time.Time
		}
		var segs []seg
		weekEnd := stats.AddDays(mon, 7)
		for _, sc := range scheds {
			for _, w := range schedule.Windows(sc, mon, weekEnd) {
				for day := 0; day < 7; day++ {
					ds, de := stats.AddDays(mon, day), stats.AddDays(mon, day+1)
					s, e := w.Start, w.End
					if s.Before(ds) {
						s = ds
					}
					if e.After(de) {
						e = de
					}
					if !e.After(s) {
						continue
					}
					segs = append(segs, seg{sc, day, float32(s.Sub(ds).Hours()), float32(e.Sub(ds).Hours()), w.Start, w.End})
				}
			}
		}
		sort.Slice(segs, func(i, j int) bool {
			if segs[i].col != segs[j].col {
				return segs[i].col < segs[j].col
			}
			return segs[i].from < segs[j].from
		})
		lanes := make([]int, len(segs))
		laneCount := map[int]int{}
		for i := range segs {
			lane := 0
			for j := 0; j < i; j++ {
				if segs[j].col == segs[i].col && segs[j].to > segs[i].from && lanes[j] == lane {
					lane++
					j = -1
				}
			}
			lanes[i] = lane
			if lane+1 > laneCount[segs[i].col] {
				laneCount[segs[i].col] = lane + 1
			}
		}
		for i, sg := range segs {
			n := laneCount[sg.col]
			w := (colW - 6) / float32(n)
			x := left + float32(sg.col)*colW + 3 + float32(lanes[i])*w
			y := top + sg.from*hourH
			h := (sg.to - sg.from) * hourH
			c := parseHex(sg.sc.Color)
			fill := c
			if nc, ok := c.(color.NRGBA); ok {
				nc.A = 0x40
				fill = nc
			}
			r := canvas.NewRectangle(fill)
			r.StrokeColor = c
			r.StrokeWidth = 1.5
			r.CornerRadius = 4
			objs = append(objs, place(r, x, y+1, w-2, h-2))
			if h >= cap+6 {
				tt := text(ellipsize(sg.sc.Title, int(w/(cap*0.6))), cInk(), cap, fyne.TextAlignLeading)
				objs = append(objs, place(tt, x+4, y+3, w-8, cap))
			}
			tip := fmt.Sprintf("%s · %s–%s", sg.sc.Title, sg.start.Format("Mon 15:04"), sg.end.Format("Mon 15:04"))
			if sg.sc.Strict {
				tip += " · strict"
			}
			hits = append(hits, hit{pos: fyne.NewPos(x, y), size: fyne.NewSize(w, h), tip: tip + " · click to edit", id: int(sg.sc.ID)})
		}
		// Now line.
		nowY := top + float32(now.Sub(stats.StartOfDay(now)).Hours())*hourH
		x := left + float32(offset)*colW
		nl := canvas.NewLine(cBlocks())
		nl.StrokeWidth = 2
		nl.Position1, nl.Position2 = fyne.NewPos(x, nowY), fyne.NewPos(x+colW, nowY)
		objs = append(objs, nl)
		return objs, hits
	}
}

func (p *schedPage) editDialog(sc model.Schedule) {
	svc := p.u.svc
	title := widget.NewEntry()
	title.SetText(sc.Title)
	title.SetPlaceHolder("e.g. Study French")
	colorSel := widget.NewSelect(userColors, nil)
	colorSel.SetSelected(sc.Color)
	if colorSel.Selected == "" {
		colorSel.SetSelected(userColors[0])
	}
	var dayNames []string
	for _, d := range weekOrder {
		dayNames = append(dayNames, d.String()[:3])
	}
	days := widget.NewCheckGroup(dayNames, nil)
	days.Horizontal = true
	for i, d := range weekOrder {
		if sc.DaysMask&(1<<uint(d)) != 0 {
			days.Selected = append(days.Selected, dayNames[i])
		}
	}
	start := widget.NewEntry()
	start.SetText(schedule.FormatMin(sc.StartMin))
	end := widget.NewEntry()
	end.SetText(schedule.FormatMin(sc.EndMin))
	lists := newListPicker("Don't block (focus block only)")
	lists.load(svc.BlockLists(), sc.BlockListID)
	action := widget.NewSelect(actionOptions(), nil)
	action.SetSelected(actionLabels[sc.Action])
	auto := widget.NewCheck("Start a focus session when it begins", nil)
	auto.SetChecked(sc.AutoStartFocus)
	strict := widget.NewCheck("Strict: can't be paused, edited or quit while active", nil)
	strict.SetChecked(sc.Strict)
	enabled := widget.NewCheck("Enabled", nil)
	enabled.SetChecked(sc.Enabled)
	from := widget.NewEntry()
	from.SetPlaceHolder("YYYY-MM-DD (optional)")
	from.SetText(sc.ValidFrom)
	until := widget.NewEntry()
	until.SetPlaceHolder("YYYY-MM-DD (optional)")
	until.SetText(sc.ValidUntil)
	skips := widget.NewEntry()
	skips.SetPlaceHolder("Dates to skip, comma separated")
	skips.SetText(strings.Join(sc.Exceptions, ", "))

	name := "New schedule"
	if sc.ID != 0 {
		name = "Edit schedule"
	}
	d := dialog.NewForm(name, "Save", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Title", title),
		widget.NewFormItem("Color", colorSel),
		widget.NewFormItem("Days", days),
		widget.NewFormItem("From", start),
		widget.NewFormItem("To", end),
		widget.NewFormItem("Block", lists.sel),
		widget.NewFormItem("When a blocked app opens", action),
		widget.NewFormItem("", auto),
		widget.NewFormItem("", strict),
		widget.NewFormItem("", enabled),
		widget.NewFormItem("Starts on", from),
		widget.NewFormItem("Ends on", until),
		widget.NewFormItem("Skip dates", skips),
	}, func(ok bool) {
		if !ok {
			return
		}
		s, ok1 := schedule.ParseHHMM(strings.TrimSpace(start.Text))
		e, ok2 := schedule.ParseHHMM(strings.TrimSpace(end.Text))
		if !ok1 || !ok2 {
			showErr(p.u.w, fmt.Errorf("times must look like 09:00 or 21:30"))
			return
		}
		var mask uint8
		for i, n := range dayNames {
			for _, sel := range days.Selected {
				if sel == n {
					mask |= 1 << uint(weekOrder[i])
				}
			}
		}
		sc.Title, sc.Color, sc.DaysMask, sc.StartMin, sc.EndMin = title.Text, colorSel.Selected, mask, s, e
		// Schedules no longer carry a task; a focus session started by a
		// schedule uses whatever you type on the Focus page.
		sc.BlockListID, sc.Action, sc.TaskID = lists.selected(), actionFromLabel(action.Selected), 0
		sc.AutoStartFocus, sc.Strict, sc.Enabled = auto.Checked, strict.Checked, enabled.Checked
		sc.ValidFrom, sc.ValidUntil = strings.TrimSpace(from.Text), strings.TrimSpace(until.Text)
		sc.Exceptions = nil
		for _, part := range strings.Split(skips.Text, ",") {
			if part = strings.TrimSpace(part); part != "" {
				if _, err := time.Parse(stats.DayLayout, part); err != nil {
					showErr(p.u.w, fmt.Errorf("skip dates must look like 2026-12-25"))
					return
				}
				sc.Exceptions = append(sc.Exceptions, part)
			}
		}
		withPassword(p.u.w, svc, "Change an active schedule", func(pw string) error {
			_, err := svc.SaveSchedule(sc, pw)
			return err
		})
	}, p.u.w)
	d.Resize(fyne.NewSize(620, 700))
	d.Show()
}
