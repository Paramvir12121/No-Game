package ui

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/schedule"
	"nogame/internal/stats"
)

// Weekdays in display order (Monday first) with their mask bit.
var weekOrder = []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday}

// schedPage is the Calendar: one week at a time, with the tasks done, not
// done and to come, the focus time, and the schedule blocks. The blocks are
// listed and managed from the "Schedule blocks" button.
type schedPage struct {
	u      *UI
	root   fyne.CanvasObject
	start  time.Time // Monday of the week shown
	thisWk time.Time // Monday of the current week at the last refresh
	week   *app.CalWeek
	weekLb *widget.Label
	sum    *widget.Label
	head   *chart
	strip  *chart
	grid   *chart
	scroll *container.Scroll
	list   *fyne.Container // the schedule blocks, in the Schedule blocks dialog
	body   *fyne.Container
	legend *fyne.Container
	placed bool // scrolled to the working hours once
}

func newSchedPage(u *UI) *schedPage {
	p := &schedPage{u: u, start: app.WeekStart(time.Now())}
	p.thisWk = p.start
	p.head = newChart(fyne.NewSize(chartMinW, calHeadH), nil)
	p.head.onTap = p.tapped
	p.strip = newChart(fyne.NewSize(chartMinW, calRowH), nil)
	p.strip.onTap = p.tapped
	p.grid = newChart(fyne.NewSize(chartMinW, 24*calHourH), nil)
	p.grid.onTap = p.tapped
	p.scroll = container.NewVScroll(p.grid)
	p.list = container.NewVBox()

	prev := newIconButton("Week before", theme.NavigateBackIcon(), func() { p.showWeek(p.start.AddDate(0, 0, -7)) })
	next := newIconButton("Week after", theme.NavigateNextIcon(), func() { p.showWeek(p.start.AddDate(0, 0, 7)) })
	today := newButton("Today", func() { p.showWeek(time.Now()) })
	p.weekLb = widget.NewLabelWithStyle("", fyne.TextAlignLeading, headingStyle)
	p.sum = widget.NewLabel("")
	p.sum.Importance = widget.LowImportance
	p.sum.Alignment = fyne.TextAlignTrailing
	p.sum.Truncation = fyne.TextTruncateEllipsis
	p.legend = container.NewStack() // filled in by refresh, in the theme's colours
	top := container.NewBorder(nil, nil, container.NewHBox(prev, today, next, p.weekLb), p.legend, p.sum)

	p.body = container.NewBorder(container.NewVBox(top, p.head, widget.NewSeparator()),
		container.NewVBox(widget.NewSeparator(), p.strip), nil, nil, p.scroll)
	blocks := newButtonWithIcon("Schedule blocks", theme.CalendarIcon(), p.blocksDialog)
	blocks.Importance = widget.HighImportance
	// The block lists live here, next to the blocks that use them: they
	// open as a panel over the calendar (Ctrl+B too).
	lists := newButtonWithIcon("Block lists", theme.VisibilityOffIcon(), func() { u.showPage(pageLists) })
	p.root = u.newPageFrame("Calendar", "Your week: tasks done, not done and to come, time focused, and schedule blocks. Click an empty hour to schedule a block there.",
		container.NewHBox(blocks, lists, u.helpButton("calendar")), glass(p.body))
	return p
}

func (p *schedPage) content() fyne.CanvasObject { return p.root }

// showWeek moves the calendar to the week of t.
func (p *schedPage) showWeek(t time.Time) {
	p.start = app.WeekStart(t)
	p.placed = false
	p.refresh()
}

func (p *schedPage) refresh() {
	now := time.Now()
	// The app stays in the tray for days: when a new week begins, the
	// calendar moves on with it, unless another week was picked.
	if cur := app.WeekStart(now); !cur.Equal(p.thisWk) {
		if p.start.Equal(p.thisWk) {
			p.start, p.placed = cur, false
		}
		p.thisWk = cur
	}
	w, err := p.u.svc.CalendarWeek(p.start)
	if err != nil {
		showErrAt(p.u.w, "Show the week", err)
		return
	}
	p.week = w
	scheds := p.u.svc.CalendarSchedules()
	end := stats.AddDays(w.Start, 6)
	if w.Start.Month() == end.Month() {
		p.weekLb.SetText(fmt.Sprintf("%d – %d %s", w.Start.Day(), end.Day(), end.Format("January 2006")))
	} else {
		p.weekLb.SetText(w.Start.Format("2 Jan") + " – " + end.Format("2 Jan 2006"))
	}
	secs, done, missed, todo := 0, 0, 0, 0
	for _, s := range focusPerDay(w) {
		secs += s
	}
	for _, t := range w.Tasks {
		switch t.State {
		case app.CalDone:
			done++
		case app.CalUpcoming:
			todo++
		default:
			missed++
		}
	}
	p.sum.SetText(fmt.Sprintf("%s focused · %d done · %d not done · %d to do", fmtDur(secs), done, missed, todo))
	p.legend.Objects = []fyne.CanvasObject{legend([]string{"Focus time", "Done", "Not done"}, []color.Color{cFocus(), cProductive(), calOrange()})}
	p.legend.Refresh()
	p.head.setDraw(calHeadDraw(w, now))
	rows := calStripRows(w)
	p.strip.min.Height = float32(rows) * calRowH
	p.strip.setDraw(calStripDraw(w))
	p.grid.setDraw(calGridDraw(w, scheds, now))
	p.body.Refresh()
	if !p.placed {
		// Open at the working day, or a little before now this week.
		h := 7.5
		if !now.Before(w.Start) && now.Before(stats.AddDays(w.Start, 7)) {
			h = min(h, float64(now.Hour())-1.5)
		}
		p.scroll.Offset = fyne.NewPos(0, float32(max(h, 0))*calHourH)
		p.scroll.Refresh()
		p.placed = true
	}
	p.refreshList(p.u.svc.Schedules(), now)
}

// tapped handles a click on the calendar.
func (p *schedPage) tapped(id int) {
	switch {
	case id >= calIDNone:
	case id >= calIDSlot:
		day, hour := (id-calIDSlot)/24, (id-calIDSlot)%24
		date := stats.AddDays(p.start, day)
		p.editDialog(p.newBlock(1<<uint(date.Weekday()), hour*60, min(hour+1, 24)*60%(24*60), date))
	case id >= calIDMore:
		p.dayDialog(id - calIDMore)
	case id >= calIDTask:
		if t, err := p.u.svc.Task(int64(id - calIDTask)); err == nil {
			p.u.tasks.editDialog(t)
		}
	default:
		for _, sc := range p.u.svc.Schedules() {
			if int(sc.ID) == id {
				p.editDialog(sc)
			}
		}
	}
}

// newBlock is a new schedule block with the given days and times, starting
// on the given date.
func (p *schedPage) newBlock(days uint8, from, to int, starts time.Time) model.Schedule {
	return model.Schedule{DaysMask: days, StartMin: from, EndMin: to, Enabled: true, ValidFrom: starts.Format(stats.DayLayout),
		Action: model.ActionTerminate, Priority: 1, Color: nextColor(len(p.u.svc.Schedules())),
		BlockListID: p.u.svc.Settings().FocusBlockListID}
}

// dayDialog lists all of a day's tasks. Clicking one edits it, as on the
// calendar.
func (p *schedPage) dayDialog(i int) {
	day := stats.AddDays(p.week.Start, i)
	box := container.NewVBox()
	var d *modal
	for _, t := range tasksByDay(p.week, nil)[i] {
		t := t
		fill, dotC, hollow := calTaskColors(t.State)
		dot := canvas.NewCircle(dotC)
		if hollow {
			dot.FillColor, dot.StrokeColor, dot.StrokeWidth = fill, dotC, 1.5
		}
		dotBox := container.New(layout.NewGridWrapLayout(fyne.NewSize(9, 9)), dot)
		state := widget.NewLabel(calStateText(t))
		state.Importance = widget.LowImportance
		var name fyne.CanvasObject = widget.NewLabel(t.Title)
		if t.TaskID != 0 { // 0: deleted since
			b := newButton(t.Title, func() {
				if task, err := p.u.svc.Task(t.TaskID); err == nil {
					d.Hide()
					p.u.tasks.editDialog(task)
				}
			})
			b.Alignment = widget.ButtonAlignLeading
			b.Importance = widget.LowImportance
			name = b
		}
		box.Add(container.NewBorder(nil, nil, container.NewCenter(dotBox), state, name))
	}
	d = newCustom(day.Format("Monday 2 January"), "Close", container.NewVScroll(box), p.u.w)
	d.Resize(fyne.NewSize(440, 420))
	d.Show()
}

// blocksDialog lists the schedule blocks, with a button for a new one.
func (p *schedPage) blocksDialog() {
	add := newButtonWithIcon("New block", theme.ContentAddIcon(), func() {
		p.editDialog(p.newBlock(0b0111110, 9*60, 17*60, time.Now()))
	})
	add.Importance = widget.HighImportance
	hint := widget.NewLabel("A schedule block shuts out a block list at set times each week, and can start a focus session. Blocks that end before they start run past midnight.")
	hint.Wrapping = fyne.TextWrapWord
	hint.Importance = widget.LowImportance
	d := newCustom("Schedule blocks", "Close", container.NewBorder(
		container.NewBorder(nil, nil, nil, container.NewVBox(add), hint), nil, nil, nil,
		container.NewVScroll(p.list)), p.u.w)
	d.Resize(fyne.NewSize(680, 480))
	d.Show()
}

// refreshList rebuilds the list in the Schedule blocks dialog.
func (p *schedPage) refreshList(scheds []model.Schedule, now time.Time) {
	p.list.RemoveAll()
	if len(scheds) == 0 {
		l := widget.NewLabel("No schedule blocks yet. Add one here, or click an empty hour on the calendar.")
		l.Wrapping = fyne.TextWrapWord
		p.list.Add(l)
		return
	}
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
		edit := newIconButton("Edit "+sc.Title, theme.DocumentCreateIcon(), func() { p.editDialog(sc) })
		skip := newButton("Skip today", func() {
			withUnlock(p.u.w, p.u.svc, "Skip "+sc.Title+" today", func(pw string) error { return p.u.svc.SkipScheduleToday(sc.ID, pw) })
		})
		del := newIconButton("Delete "+sc.Title, theme.DeleteIcon(), func() {
			showConfirm("Delete schedule block", fmt.Sprintf("Delete “%s”?", sc.Title), func(ok bool) {
				if ok {
					withUnlock(p.u.w, p.u.svc, "Delete the block "+sc.Title, func(pw string) error { return p.u.svc.DeleteSchedule(sc.ID, pw) })
				}
			}, p.u.w)
		})
		for _, b := range []*namedButton{edit, del} {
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

func (p *schedPage) editDialog(sc model.Schedule) {
	svc := p.u.svc
	title := newEntry()
	title.SetText(sc.Title)
	title.SetPlaceHolder("e.g. Study French")
	colorSel := newColorPicker(nil)
	if sc.Color == "" {
		sc.Color = nextColor(0)
	}
	colorSel.SetSelected(sc.Color)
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
	start := newTimeField(p.u.w)
	start.SetText(schedule.FormatMin(sc.StartMin))
	end := newTimeField(p.u.w)
	end.SetText(schedule.FormatMin(sc.EndMin))
	lists := newListPicker("Don't block (focus block only)")
	lists.load(svc.BlockLists(), sc.BlockListID)
	action := widget.NewSelect(actionOptions(), nil)
	action.SetSelected(actionLabels[sc.Action])
	auto := newCheck("Start a focus session when it begins", nil)
	auto.SetChecked(sc.AutoStartFocus)
	strict := newCheck("Strict: can't be paused, skipped, weakened or quit while on or about to start; always closes programs", nil)
	strict.SetChecked(sc.Strict)
	strictCloses(strict, action)
	enabled := newCheck("Enabled", nil)
	enabled.SetChecked(sc.Enabled)
	from := newDateField(p.u.w, "YYYY-MM-DD (optional)", nil)
	from.SetText(sc.ValidFrom)
	until := newDateField(p.u.w, "YYYY-MM-DD (optional)", nil)
	until.SetText(sc.ValidUntil)
	// Picking a day adds it to the dates to skip.
	skips := newDateField(p.u.w, "Dates to skip, comma separated", func(e *keyEntry, d time.Time) {
		day := d.Format(stats.DayLayout)
		if strings.Contains(e.Text, day) {
			return
		}
		if t := strings.TrimRight(strings.TrimSpace(e.Text), ","); t != "" {
			day = t + ", " + day
		}
		e.SetText(day)
	})
	skips.SetText(strings.Join(sc.Exceptions, ", "))
	skippedAt := sc.SkippedAt

	name := "New schedule block"
	if sc.ID != 0 {
		name = "Edit schedule block"
	}
	// Anything wrong (a bad time, no title, the password) is said in the
	// dialog, which stays open with everything typed.
	d := newCheckedForm(name, "Save", []*widget.FormItem{
		widget.NewFormItem("Title", title),
		widget.NewFormItem("Color", colorSel.obj),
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
	}, func(pw string) error {
		s, ok1 := schedule.ParseHHMM(strings.TrimSpace(start.Text))
		e, ok2 := schedule.ParseHHMM(strings.TrimSpace(end.Text))
		if !ok1 || !ok2 {
			return fmt.Errorf("times must look like 09:00 or 21:30")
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
		// A date that stays keeps when "Skip today" was used on it.
		sc.Exceptions, sc.SkippedAt = nil, nil
		for _, part := range strings.Split(skips.Text, ",") {
			if part = strings.TrimSpace(part); part != "" {
				if _, err := time.Parse(stats.DayLayout, part); err != nil {
					return fmt.Errorf("skip dates must look like 2026-12-25")
				}
				sc.Exceptions = append(sc.Exceptions, part)
				if at, ok := skippedAt[part]; ok {
					if sc.SkippedAt == nil {
						sc.SkippedAt = map[string]time.Time{}
					}
					sc.SkippedAt[part] = at
				}
			}
		}
		_, err := svc.SaveSchedule(sc, pw)
		return err
	}, svc, p.u.w)
	d.Resize(fyne.NewSize(620, 1)) // as tall as its content
	d.Show()
}
