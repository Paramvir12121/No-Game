package ui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/tasks"
)

// The Tasks page's add field has pickers under it for what its words say:
// a to-do's due date, priority and pomodoros, a daily task's days. Each
// writes its words into the text (and replaces the ones it had), so what
// is picked shows as it would be typed, and can be changed by hand. A
// #tag being typed is offered the tags used before.

type quickPickers struct {
	obj                            fyne.CanvasObject
	due, priority, pomodoros, days *widget.Button
	tags                           *fyne.Container // the known tags the #tag typed may be
	known                          []string        // the tags in the titles, the most used first
}

func (p *tasksPage) buildPickers() fyne.CanvasObject {
	q := &p.pick
	btn := func(text string, icon fyne.Resource, menu func() *fyne.Menu) *widget.Button {
		var b *widget.Button
		b = widget.NewButtonWithIcon(text, icon, func() {
			widget.ShowPopUpMenuAtRelativePosition(menu(), p.u.w.Canvas(), fyne.NewPos(0, b.Size().Height), b)
		})
		b.Importance = widget.LowImportance
		return b
	}
	q.due = btn("Due", theme.CalendarIcon(), p.dueMenu)
	q.priority = btn("Priority", theme.WarningIcon(), func() *fyne.Menu {
		return p.wordMenu(tasks.FieldPriority, []string{"No priority", "Low", "Medium", "High"}, []string{"", "!1", "!2", "!3"})
	})
	q.pomodoros = btn("Pomodoros", iconTomato, func() *fyne.Menu {
		names, words := []string{"No estimate"}, []string{""}
		for n := 1; n <= 8; n++ {
			names, words = append(names, plural(n, "pomodoro")), append(words, fmt.Sprintf("~%d", n))
		}
		return p.wordMenu(tasks.FieldEstimate, names, words)
	})
	q.days = btn("Days", theme.ViewRefreshIcon(), p.daysMenu)
	q.tags = container.NewHBox()
	q.tags.Hide()
	q.obj = container.NewVBox(container.NewHBox(q.due, q.days, q.priority, q.pomodoros), q.tags)
	return q.obj
}

// showPickers shows the pickers for the view: a to-do's or a daily task's.
func (p *tasksPage) showPickers() {
	daily := p.view.Selected == viewDaily
	setVisible(p.pick.due, !daily)
	setVisible(p.pick.priority, !daily)
	setVisible(p.pick.days, daily)
}

// write puts s in the add field, to go on typing at its end.
func (p *tasksPage) write(s string) {
	p.quick.SetText(s)
	p.quick.CursorColumn = len([]rune(s))
	p.quick.Refresh()
	p.u.w.Canvas().Focus(p.quick)
}

// wordMenu is a menu writing words[i] for names[i] as field f.
func (p *tasksPage) wordMenu(f tasks.Field, names, words []string) *fyne.Menu {
	var items []*fyne.MenuItem
	for i := range names {
		word := words[i]
		items = append(items, fyne.NewMenuItem(names[i], func() { p.write(tasks.SetField(p.quick.Text, f, word)) }))
	}
	return fyne.NewMenu("", items...)
}

// dueMenu offers the days ahead by name, next week, a date picked on a
// calendar, and no date.
func (p *tasksPage) dueMenu() *fyne.Menu {
	now := p.u.svc.Now()
	names, words := []string{"Today", "Tomorrow"}, []string{"today", "tomorrow"}
	for k := 2; k <= 6; k++ { // a day's name means the next one of it
		d := now.AddDate(0, 0, k)
		names, words = append(names, d.Format("Monday 2 Jan")), append(words, strings.ToLower(d.Format("Mon")))
	}
	m := p.wordMenu(tasks.FieldDue, append(names, "Next week (Monday)"), append(words, "next week"))
	m.Items = append(m.Items, fyne.NewMenuItem("Pick a date…", p.pickDate), fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("No due date", func() { p.write(tasks.SetField(p.quick.Text, tasks.FieldDue, "")) }))
	return m
}

// pickDate picks a due date on a calendar.
func (p *tasksPage) pickDate() {
	var m *modal
	cal := widget.NewCalendar(noonOf(p.u.svc.Now()), func(d time.Time) {
		m.Hide()
		p.write(tasks.SetField(p.quick.Text, tasks.FieldDue, d.Format("2006-01-02")))
	})
	m = newCustom("Due date", "Cancel", cal, p.u.w)
	m.Show()
}

// daysMenu sets a daily task's days: every day, weekdays or weekends, or
// days one by one (picked again, a day comes off).
func (p *tasksPage) daysMenu() *fyne.Menu {
	m := p.wordMenu(tasks.FieldRepeat, []string{"Every day", "Weekdays", "Weekends"}, []string{"*daily", "*weekdays", "*weekends"})
	m.Items = append(m.Items, fyne.NewMenuItemSeparator())
	parsed, _ := p.u.svc.QuickAddPreview(p.quick.Text + " x") // the days so far, with a title for sure
	on, _ := tasks.Days(parsed.Recurrence)
	for _, d := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday} {
		d := d
		it := fyne.NewMenuItem(d.String(), func() { p.write(tasks.ToggleDay(p.quick.Text, d)) })
		it.Checked = on[d]
		m.Items = append(m.Items, it)
	}
	return m
}

// offerTags offers the known tags the #tag being typed may be.
func (p *tasksPage) offerTags() {
	q := &p.pick
	typed := strings.ToLower(tasks.PartialTag(p.quick.Text))
	q.tags.RemoveAll()
	if typed != "" {
		for _, tag := range q.known {
			if low := strings.ToLower(tag); strings.HasPrefix(low, typed) && low != typed && len(q.tags.Objects) < 6 {
				tag := tag
				b := widget.NewButton(tag, func() { p.write(tasks.CompleteTag(p.quick.Text, tag)) })
				b.Importance = widget.LowImportance
				q.tags.Add(b)
			}
		}
	}
	if shown := len(q.tags.Objects) > 0; shown != q.tags.Visible() {
		setVisible(q.tags, shown)
		p.panel.Refresh() // a row more or less over the list
	} else if shown {
		q.tags.Refresh()
	}
}
