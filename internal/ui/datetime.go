package ui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/schedule"
	"nogame/internal/stats"
)

// Date and time fields: entries you can type in, with a button that opens
// a small picker (a month calendar, or the hours and minutes) under them.

// newDateField is an entry for a date (YYYY-MM-DD). Picking a day in its
// calendar calls pick, which by default puts the date in the entry.
func newDateField(w fyne.Window, placeholder string, pick func(e *keyEntry, d time.Time)) *keyEntry {
	e := newEntry()
	e.SetPlaceHolder(placeholder)
	if pick == nil {
		pick = func(e *keyEntry, d time.Time) { e.SetText(d.Format(stats.DayLayout)) }
	}
	var pop *widget.PopUp
	e.ActionItem = widget.NewButtonWithIcon("", theme.CalendarIcon(), func() {
		start := time.Now()
		if d, err := time.ParseInLocation(stats.DayLayout, strings.TrimSpace(e.Text), time.Local); err == nil {
			start = d
		}
		cal := widget.NewCalendar(noonOf(start), func(d time.Time) {
			pick(e, d)
			if pop != nil {
				pop.Hide()
			}
		})
		pop = widget.NewPopUp(container.NewPadded(cal), w.Canvas())
		showUnder(pop, e, w)
	})
	return e
}

// noonOf is noon on t's day. A calendar picker opens on it: Fyne's
// calendar gives a picked day the time and UTC offset it opened with, so
// from midnight a day after the clocks go back came out as the day before;
// from noon no clock change reaches another day.
func noonOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 12, 0, 0, 0, t.Location())
}

// newTimeField is an entry for a time of day (HH:MM) with a picker of the
// hours and of the minutes in steps of five.
func newTimeField(w fyne.Window) *keyEntry {
	e := newEntry()
	e.SetPlaceHolder("HH:MM")
	var pop *widget.PopUp
	e.ActionItem = widget.NewButtonWithIcon("", theme.HistoryIcon(), func() {
		h, m := 9, 0
		if v, ok := schedule.ParseHHMM(strings.TrimSpace(e.Text)); ok {
			h, m = v/60, v%60
		}
		var hours, mins []*widget.Button
		mark := func() {
			for i, b := range hours {
				b.Importance = pickImportance(i == h)
				b.Refresh()
			}
			for i, b := range mins {
				b.Importance = pickImportance(i*5 == m)
				b.Refresh()
			}
		}
		set := func() { e.SetText(fmt.Sprintf("%02d:%02d", h, m)) }
		hourGrid := container.New(layout.NewGridLayoutWithColumns(6))
		for i := 0; i < 24; i++ {
			i := i
			b := widget.NewButton(fmt.Sprintf("%02d", i), func() { h = i; set(); mark() })
			hours = append(hours, b)
			hourGrid.Add(b)
		}
		minGrid := container.New(layout.NewGridLayoutWithColumns(6))
		for i := 0; i < 12; i++ {
			i := i
			b := widget.NewButton(fmt.Sprintf(":%02d", i*5), func() {
				m = i * 5
				set()
				if pop != nil {
					pop.Hide()
				}
			})
			mins = append(mins, b)
			minGrid.Add(b)
		}
		mark()
		hl := widget.NewLabelWithStyle("Hour", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		ml := widget.NewLabelWithStyle("Minutes", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		pop = widget.NewPopUp(container.NewPadded(container.NewVBox(hl, hourGrid, ml, minGrid)), w.Canvas())
		showUnder(pop, e, w)
	})
	return e
}

func pickImportance(on bool) widget.Importance {
	if on {
		return widget.HighImportance
	}
	return widget.LowImportance
}

// showUnder shows a pop-up just below o, kept inside the window.
func showUnder(pop *widget.PopUp, o fyne.CanvasObject, w fyne.Window) {
	d := fyne.CurrentApp().Driver()
	at := d.AbsolutePositionForObject(o).AddXY(0, o.Size().Height+2)
	size, win := pop.MinSize(), w.Canvas().Size()
	if at.Y+size.Height > win.Height {
		at.Y = d.AbsolutePositionForObject(o).Y - size.Height - 2
	}
	at.X = max(0, min(at.X, win.Width-size.Width))
	at.Y = max(0, at.Y)
	pop.ShowAtPosition(at)
}
