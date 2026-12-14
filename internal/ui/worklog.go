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

	"nogame/internal/focus"
	"nogame/internal/model"
)

// workLog is "Add study time" (time studied without the timer, added
// afterwards) and today's recorded time, shown on the Stats page.
type workLog struct {
	u   *UI
	obj fyne.CanvasObject

	mins    *widget.Slider
	minsLbl *widget.Label
	earlier *widget.RadioGroup // finished: just now, or earlier at…
	endAt   *keyEntry          // that time, HH:MM
	chips   *fyne.Container    // the tasks to pick from, one tap each
	taskID  int64              // the task picked (0: no task)
	other   *taskEntry         // a task not among the chips, typed
	otherOn bool               // Other… picked
	addBtn  *kbButton
	status  *widget.Label // what was added, or what went wrong
	swRow   *fyne.Container
	log     *fyne.Container
}

// The finished choices.
const (
	endedNow     = "Just now"
	endedEarlier = "Earlier, at"
)

func newWorkLog(u *UI) *workLog {
	l := &workLog{u: u}
	// Up to an hour, in steps of 5 minutes: a study block, not a day.
	l.mins = widget.NewSlider(5, 60)
	l.mins.Step = 5
	l.mins.Value = 30
	l.minsLbl = widget.NewLabelWithStyle("", fyne.TextAlignTrailing, headingStyle)
	l.mins.OnChanged = func(float64) { l.showMinutes() }
	l.endAt = newEntry()
	l.endAt.SetPlaceHolder("14:30")
	l.earlier = widget.NewRadioGroup([]string{endedNow, endedEarlier}, func(sel string) {
		if sel == endedEarlier && strings.TrimSpace(l.endAt.Text) == "" {
			l.endAt.SetText(time.Now().Add(-time.Hour).Format("15:04"))
		}
	})
	l.earlier.Horizontal = true
	l.earlier.Required = true
	l.earlier.SetSelected(endedNow)
	l.endAt.OnChanged = func(string) { // typing a time means earlier
		if l.earlier.Selected != endedEarlier {
			l.earlier.SetSelected(endedEarlier)
		}
	}
	l.other = newTaskEntry(u.w, u.svc, "Type a task (a new one is added)")
	l.other.e.Hide()
	l.chips = flowRow(theme.Padding())
	l.addBtn = newButtonWithIcon("", theme.ContentAddIcon(), l.add)
	l.addBtn.Importance = widget.HighImportance
	l.status = widget.NewLabel("")
	l.status.Wrapping = fyne.TextWrapWord
	l.status.Hide()
	l.swRow = container.NewVBox()
	l.showMinutes()

	intro := widget.NewLabel("Studied without the timer? Add the time here.")
	intro.Wrapping = fyne.TextWrapWord
	intro.Importance = widget.LowImportance
	what := widget.NewLabelWithStyle("What did you work on?", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	finished := widget.NewLabelWithStyle("Finished", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	// Each question with its answer close under it, more room between
	// them (proximity).
	add := card("Add study time", container.NewVBox(
		intro,
		container.NewBorder(nil, nil, nil, l.minsLbl, l.mins),
		container.NewBorder(nil, nil, finished, nil,
			container.NewHBox(l.earlier, container.NewGridWrap(fyne.NewSize(80, l.endAt.MinSize().Height), l.endAt))),
		what,
		l.chips,
		l.other.e,
		container.New(layout.NewCustomPaddedLayout(theme.Padding()*2, 0, 0, 0), container.NewHBox(layout.NewSpacer(), l.addBtn)),
		l.status,
		l.swRow,
	))
	l.log = container.NewVBox()
	l.obj = container.NewGridWithColumns(2, add, card("Today's log", l.log))
	return l
}

// minutes is the length picked on the slider.
func (l *workLog) minutes() int { return int(l.mins.Value) }

// showMinutes shows the length picked, on its label and the Add button.
func (l *workLog) showMinutes() {
	m := fmt.Sprintf("%d min", l.minutes())
	if l.minsLbl.Text != m {
		l.minsLbl.SetText(m)
	}
	l.addBtn.show("Add "+m, nil)
}

// showChips lays out the tasks to pick from: today's (Home's list), then
// No task and Other…, the one picked filled in the accent. Chips beat a
// drop-down here: the few likely tasks are all in sight, one tap away.
func (l *workLog) showChips() {
	items, _ := l.u.svc.Checklist()
	l.chips.RemoveAll()
	seen := false
	chip := func(name string, on bool, tap func()) {
		b := newButton(name, tap)
		if on {
			b.Importance = widget.HighImportance
		}
		l.chips.Add(b)
	}
	const most, chipChars = 8, 28
	for i, it := range items {
		if i == most {
			break
		}
		t := it.Task
		on := !l.otherOn && l.taskID == t.ID
		seen = seen || on
		chip(ellipsize(t.Title, chipChars), on, func() { l.pick(t.ID, false) }) // a long title mustn't widen the page
	}
	if !seen && !l.otherOn {
		l.taskID = 0 // the task picked went (done, deleted): no task
	}
	chip("No task", !l.otherOn && l.taskID == 0, func() { l.pick(0, false) })
	chip("Other…", l.otherOn, func() { l.pick(0, true) })
	l.chips.Refresh()
}

// pick chooses a task chip, or Other… (typing a task).
func (l *workLog) pick(id int64, other bool) {
	l.taskID, l.otherOn = id, other
	if other {
		l.other.e.Show()
		l.u.w.Canvas().Focus(l.other.e)
	} else {
		l.other.e.Hide()
	}
	l.showChips()
}

// add records the time picked.
func (l *workLog) add() {
	start, err := studySpan(time.Now(), l.minutes(), l.earlier.Selected == endedEarlier, l.endAt.Text)
	if err == nil {
		id := l.taskID
		if l.otherOn {
			id, err = l.other.resolve()
		}
		if err == nil {
			err = l.u.svc.AddManualEntry(id, start, time.Duration(l.minutes())*time.Minute)
		}
		if err == nil {
			what := "no task"
			if id != 0 {
				what = l.u.svc.TaskTitle(id)
			}
			l.say(fmt.Sprintf("Added %d min to %s, %s–%s.", l.minutes(), what,
				start.Format("15:04"), start.Add(time.Duration(l.minutes())*time.Minute).Format("15:04")), false)
			l.other.e.SetText("")
			l.endAt.SetText("") // (selects Earlier: then back to Just now)
			l.earlier.SetSelected(endedNow)
			return
		}
	}
	l.say(capitalize(err.Error())+".", true) // what was picked stays, to correct
}

// say shows what happened under the Add button.
func (l *workLog) say(text string, bad bool) {
	l.status.Importance = widget.MediumImportance
	if bad {
		l.status.Importance = widget.DangerImportance
	}
	l.status.SetText(text)
	l.status.Show()
}

// studySpan is when studying d minutes began: ending now, or (earlier)
// at the time typed, today, or yesterday when that time is still to come
// today (just after midnight, 23:30 is last night).
func studySpan(now time.Time, mins int, earlier bool, at string) (time.Time, error) {
	end := now
	if earlier {
		t, err := time.ParseInLocation("15:04", strings.TrimSpace(at), time.Local)
		if err != nil {
			return time.Time{}, fmt.Errorf("type when you finished like 14:30")
		}
		end = time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
		if end.After(now) {
			end = end.AddDate(0, 0, -1)
		}
	}
	return end.Add(-time.Duration(mins) * time.Minute), nil
}

func (l *workLog) refresh() {
	l.showChips()
	l.tick(time.Now())

	l.log.RemoveAll()
	entries, _ := l.u.svc.EntriesOn(time.Now())
	titles := map[int64]string{}
	all, _ := l.u.svc.Tasks()
	for _, t := range all {
		titles[t.ID] = t.Title
	}
	for _, e := range entries {
		e := e
		end := "now"
		if !e.End.IsZero() {
			end = e.End.Format("15:04")
		}
		what := titles[e.TaskID]
		if what == "" {
			what = "No task"
		}
		src := "Pomodoro"
		if e.Source == model.EntryManual {
			src = "Manual"
		}
		secs := e.Seconds
		if e.End.IsZero() {
			secs = int(time.Since(e.Start).Seconds())
		}
		row := widget.NewLabel(fmt.Sprintf("%s–%s   %s   %s · %s", e.Start.Format("15:04"), end, fmtDur(secs), what, src))
		row.Truncation = fyne.TextTruncateEllipsis
		del := newIconButton("Delete entry", theme.DeleteIcon(), func() {
			showConfirm("Delete entry", "Remove this time entry from your stats?", func(ok bool) {
				if ok {
					showErr(l.u.w, l.u.svc.DeleteTimeEntry(e.ID))
				}
			}, l.u.w)
		})
		del.Importance = widget.LowImportance
		if e.End.IsZero() {
			del.Disable()
		}
		l.log.Add(container.NewBorder(nil, nil, nil, del, row))
	}
	if len(entries) == 0 {
		empty := widget.NewLabel("No focus time recorded today yet.")
		empty.Importance = widget.LowImportance
		l.log.Add(empty)
	}
}

// tick shows a manual timer started before Add study time replaced it,
// with its Stop, while it runs. Only what changed is set: Fyne redraws
// the window for any SetText, the same text included.
func (l *workLog) tick(now time.Time) {
	sw, ok := l.u.svc.Stopwatch()
	if !ok {
		if len(l.swRow.Objects) > 0 {
			l.swRow.RemoveAll()
		}
		return
	}
	// Seconds is what it worked before a sleep split it; sleep isn't counted.
	line := "A manual timer is running: " + clock(time.Duration(sw.Seconds)*time.Second+now.Sub(sw.Start))
	if len(l.swRow.Objects) == 0 {
		lbl := widget.NewLabel(line)
		stop := newButtonWithIcon("Stop it", theme.MediaStopIcon(), func() { showErr(l.u.w, l.u.svc.StopStopwatch()) })
		l.swRow.Add(container.NewBorder(nil, nil, nil, stop, lbl))
		return
	}
	if lbl := l.swRow.Objects[0].(*fyne.Container).Objects[0].(*widget.Label); lbl.Text != line {
		lbl.SetText(line)
	}
}

// ---------------------------------------------------------------- stop

var interruptReasons = []string{"Phone", "Got distracted", "Someone interrupted", "Meeting", "Done early", "Other"}

// stopFocusDialog stops the timer, asking why when a focus session is cut
// short (shown in Stats).
func (u *UI) stopFocusDialog() { u.stopFocusIn(u.w, func() {}) }

// stopFocusIn is stopFocusDialog asking in the window w (the mini timer
// asks in its own), calling after once it is over: stopped, kept going, or
// the unlock not given.
func (u *UI) stopFocusIn(w fyne.Window, after func()) {
	fs := u.svc.Focus()
	stop := func(reason string) {
		withUnlockThen(w, u.svc, "Stop the focus session", func(pw string) error { return u.svc.FocusStop(reason, pw) }, after)
	}
	if fs.Phase != model.PhaseFocus || fs.Mode == focus.ModeFlow { // Flow focus has no set end to stop short of
		stop("")
		return
	}
	reason := newKeySelectEntry(interruptReasons)
	reason.SetPlaceHolder("Optional")
	showForm("Stop focus session", "Stop", "Keep going", []*widget.FormItem{
		widget.NewFormItem("Why did you stop?", reason),
	}, func(ok bool) {
		if !ok {
			after()
			return
		}
		r := reason.Text
		if r == "" {
			r = "stopped"
		}
		stop(r)
	}, w)
}
