package ui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/focus"
	"nogame/internal/model"
)

// workLog is the manual timer, "Add time…" and today's recorded time,
// shown on the Stats page.
type workLog struct {
	u   *UI
	obj fyne.CanvasObject

	swTask  *taskEntry
	swLabel *widget.Label
	swBtn   *kbButton
	log     *fyne.Container
}

func newWorkLog(u *UI) *workLog {
	l := &workLog{u: u}
	l.swTask = newTaskEntry(u.w, u.svc, "Task you're timing")
	l.swLabel = widget.NewLabel("")
	l.swBtn = newButtonWithIcon("Start timer", theme.MediaPlayIcon(), l.toggleStopwatch)
	addTime := newButtonWithIcon("Add time…", theme.ContentAddIcon(), l.addTimeDialog)
	intro := widget.NewLabel("Track work that doesn't fit a Pomodoro, or add time afterwards.")
	intro.Wrapping = fyne.TextWrapWord
	timer := card("Manual timer", container.NewVBox(
		intro,
		container.NewBorder(nil, nil, nil, container.NewHBox(l.swBtn, addTime), l.swTask.e),
		l.swLabel,
	))
	l.log = container.NewVBox()
	l.obj = container.NewGridWithColumns(2, timer, card("Today's log", l.log))
	return l
}

func (l *workLog) refresh() {
	if sw, running := l.u.svc.Stopwatch(); running {
		l.swTask.show(sw.TaskID)
	}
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

// tick shows the manual timer each second. Only what changed is set:
// Fyne redraws the window for any SetText, the same text included.
func (l *workLog) tick(now time.Time) {
	text, icon, line := "Start timer", theme.MediaPlayIcon(), ""
	if sw, ok := l.u.svc.Stopwatch(); ok {
		text, icon = "Stop timer", theme.MediaStopIcon()
		// Seconds is what it worked before a sleep split it; sleep isn't counted.
		line = "Running for " + clock(time.Duration(sw.Seconds)*time.Second+now.Sub(sw.Start))
	}
	l.swBtn.show(text, icon)
	if l.swLabel.Text != line {
		l.swLabel.SetText(line)
	}
}

func (l *workLog) toggleStopwatch() {
	if _, ok := l.u.svc.Stopwatch(); ok {
		showErr(l.u.w, l.u.svc.StopStopwatch())
		return
	}
	id, err := l.swTask.resolve()
	if err != nil {
		showErrAt(l.u.w, "Start the timer", err)
		return
	}
	showErr(l.u.w, l.u.svc.StartStopwatch(id))
}

func (l *workLog) addTimeDialog() {
	task := newTaskEntry(l.u.w, l.u.svc, "Task (optional)")
	task.e.SetText(l.swTask.e.Text)
	date := newKeyDateEntry()
	day, at := addTimeDefaults(time.Now())
	date.SetDate(&day)
	start := newEntry()
	start.SetText(at)
	mins := newEntry()
	mins.SetText("30")
	// A mistake is said in the dialog, which keeps what was typed.
	newCheckedForm("Add time", "Add", []*widget.FormItem{
		widget.NewFormItem("Task", task.e),
		widget.NewFormItem("Date", date),
		widget.NewFormItem("Start (HH:MM)", start),
		widget.NewFormItem("Minutes", mins),
	}, func(string) error {
		if date.Date == nil {
			return fmt.Errorf("pick a date")
		}
		t, err := time.ParseInLocation("15:04", strings.TrimSpace(start.Text), time.Local)
		if err != nil {
			return fmt.Errorf("start time must look like 14:30")
		}
		d := *date.Date
		at := time.Date(d.Year(), d.Month(), d.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
		id, err := task.resolve()
		if err != nil {
			return err
		}
		return l.u.svc.AddManualEntry(id, at, time.Duration(atoi(mins.Text, 0))*time.Minute)
	}, l.u.svc, l.u.w).Show()
}

// addTimeDefaults is the date and start Add time suggests: an hour ago, on
// that hour's day (just after midnight, that is yesterday).
func addTimeDefaults(now time.Time) (day time.Time, start string) {
	t := now.Add(-time.Hour)
	return t, t.Format("15:04")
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
