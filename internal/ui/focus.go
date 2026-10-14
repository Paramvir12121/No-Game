package ui

import (
	"fmt"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

type focusPage struct {
	u    *UI
	root fyne.CanvasObject

	phase     *canvas.Text
	time      *canvas.Text
	cycle     *chart
	task      *taskEntry
	startBtn  *widget.Button
	skipBtn   *widget.Button
	stopBtn   *widget.Button
	extendBtn *widget.Button
	blocking  *widget.Label

	swTask  *taskEntry
	swLabel *widget.Label
	swBtn   *widget.Button
	log     *fyne.Container
}

var interruptReasons = []string{"Phone", "Got distracted", "Someone interrupted", "Meeting", "Done early", "Other"}

func newFocusPage(u *UI) *focusPage {
	p := &focusPage{u: u}
	p.phase = canvas.NewText("", theme.Color(theme.ColorNameForeground))
	p.phase.TextSize = theme.TextSize() * 1.4
	p.phase.TextStyle = headingStyle
	p.phase.Alignment = fyne.TextAlignCenter
	p.time = canvas.NewText("25:00", theme.Color(theme.ColorNameForeground))
	p.time.TextSize = 70
	p.time.TextStyle = headingStyle
	p.time.Alignment = fyne.TextAlignCenter
	p.cycle = newChart(fyne.NewSize(380, 48), nil)

	p.task = newTaskEntry(u.w, u.svc, "What are you working on?")
	p.task.e.OnSubmitted = func(string) { p.linkTask() }
	p.startBtn = widget.NewButtonWithIcon("Start", theme.MediaPlayIcon(), p.start)
	p.startBtn.Importance = widget.HighImportance
	p.skipBtn = widget.NewButtonWithIcon("Skip", theme.MediaSkipNextIcon(), u.svc.FocusSkip)
	p.stopBtn = widget.NewButtonWithIcon("Stop", theme.MediaStopIcon(), p.stopDialog)
	p.extendBtn = widget.NewButtonWithIcon("+5 min", theme.ContentAddIcon(), func() { u.svc.FocusExtend(5) })
	p.blocking = widget.NewLabel("")
	p.blocking.Wrapping = fyne.TextWrapWord
	p.blocking.Alignment = fyne.TextAlignCenter

	timer := container.NewVBox(
		p.phase, p.time, container.NewCenter(container.NewGridWrap(fyne.NewSize(400, 48), p.cycle)),
		container.NewCenter(container.NewHBox(widget.NewLabel("Working on"), container.NewGridWrap(fyne.NewSize(320, 36), p.task.e))),
		container.NewCenter(container.NewHBox(p.startBtn, p.skipBtn, p.stopBtn, p.extendBtn)),
		p.blocking,
	)

	p.swTask = newTaskEntry(u.w, u.svc, "Task you're timing")
	p.swLabel = widget.NewLabel("")
	p.swBtn = widget.NewButtonWithIcon("Start timer", theme.MediaPlayIcon(), p.toggleStopwatch)
	addTime := widget.NewButtonWithIcon("Add time…", theme.ContentAddIcon(), p.addTimeDialog)
	stopwatch := card("Manual timer", container.NewVBox(
		widget.NewLabel("Track work that doesn't fit a Pomodoro, or add time afterwards."),
		container.NewBorder(nil, nil, nil, container.NewHBox(p.swBtn, addTime), p.swTask.e),
		p.swLabel,
	))
	p.log = container.NewVBox()

	p.root = container.NewVScroll(container.NewPadded(container.NewVBox(
		header("Focus", "Pomodoro timer. Blocking turns on during focus phases."),
		card("", container.NewPadded(timer)),
		stopwatch,
		card("Today's log", p.log),
	)))
	return p
}

func (p *focusPage) content() fyne.CanvasObject { return p.root }

func (p *focusPage) refresh() {
	fs := p.u.svc.Focus()
	p.task.show(fs.TaskID)
	if sw, running := p.u.svc.Stopwatch(); running {
		p.swTask.show(sw.TaskID)
	}
	p.refreshBlocking()
	p.tick(time.Now())

	p.log.RemoveAll()
	entries, _ := p.u.svc.EntriesOn(time.Now())
	titles := map[int64]string{}
	all, _ := p.u.svc.Tasks()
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
		del := widget.NewButtonWithIcon("", theme.DeleteIcon(), func() {
			dialog.ShowConfirm("Delete entry", "Remove this time entry from your stats?", func(ok bool) {
				if ok {
					showErr(p.u.w, p.u.svc.DeleteTimeEntry(e.ID))
				}
			}, p.u.w)
		})
		del.Importance = widget.LowImportance
		if e.End.IsZero() {
			del.Disable()
		}
		p.log.Add(container.NewBorder(nil, nil, nil, del, row))
	}
	if len(entries) == 0 {
		l := widget.NewLabel("No focus time recorded today yet.")
		l.Importance = widget.LowImportance
		p.log.Add(l)
	}
}

func (p *focusPage) refreshBlocking() {
	st := p.u.svc.Settings()
	l, ok := p.u.svc.BlockList(st.FocusBlockListID)
	if !ok {
		p.blocking.SetText("Focus blocking is off. Choose a block list in Settings, under Focus blocking.")
		return
	}
	when := "during focus phases"
	if st.BlockDuringBreaks {
		when = "during focus phases and breaks"
	}
	p.blocking.SetText(fmt.Sprintf("Blocks “%s” (%d apps) %s: %s.", l.Name, len(l.Rules), when, actionLabels[st.FocusAction]))
}

func (p *focusPage) tick(now time.Time) {
	fs := p.u.svc.Focus()
	st := p.u.svc.Settings()
	fg := theme.Color(theme.ColorNameForeground)
	p.time.Color = fg
	p.phase.Color = fg
	if fs.Active() {
		p.phase.Text = fs.Phase.Label()
		if fs.Paused {
			p.phase.Text += " · paused"
		}
		p.time.Text = clock(fs.Remaining(now))

	} else {
		p.phase.Text = "Ready for " + fs.Next.Label()
		d := time.Duration(st.FocusMin) * time.Minute
		switch fs.Next {
		case model.PhaseShortBreak:
			d = time.Duration(st.ShortBreakMin) * time.Minute
		case model.PhaseLongBreak:
			d = time.Duration(st.LongBreakMin) * time.Minute
		}
		p.time.Text = clock(d)
	}
	p.time.Refresh()
	p.phase.Refresh()

	p.cycle.setDraw(cycleDraw(st.LongBreakEvery, cycleProgress(fs, st.LongBreakEvery, now)))

	switch {
	case fs.Running():
		p.startBtn.SetText("Pause")
		p.startBtn.SetIcon(theme.MediaPauseIcon())
	case fs.Active():
		p.startBtn.SetText("Resume")
		p.startBtn.SetIcon(theme.MediaPlayIcon())
	default:
		p.startBtn.SetText("Start " + fs.Next.Label())
		p.startBtn.SetIcon(theme.MediaPlayIcon())
	}
	if fs.Active() {
		p.stopBtn.Enable()
		p.extendBtn.Enable()
	} else {
		p.stopBtn.Disable()
		p.extendBtn.Disable()
	}
	if sw, ok := p.u.svc.Stopwatch(); ok {
		p.swBtn.SetText("Stop timer")
		p.swBtn.SetIcon(theme.MediaStopIcon())
		p.swLabel.SetText("Running for " + clock(now.Sub(sw.Start)))
	} else {
		p.swBtn.SetText("Start timer")
		p.swBtn.SetIcon(theme.MediaPlayIcon())
		p.swLabel.SetText("")
	}
}

func (p *focusPage) stopDialog() {
	fs := p.u.svc.Focus()
	if fs.Phase != model.PhaseFocus {
		p.u.svc.FocusStop("")
		return
	}
	reason := widget.NewSelectEntry(interruptReasons)
	reason.SetPlaceHolder("Optional")
	dialog.ShowForm("Stop focus session", "Stop", "Keep going", []*widget.FormItem{
		widget.NewFormItem("Why did you stop?", reason),
	}, func(ok bool) {
		if ok {
			r := reason.Text
			if r == "" {
				r = "stopped"
			}
			p.u.svc.FocusStop(r)
		}
	}, p.u.w)
}

func (p *focusPage) toggleStopwatch() {
	if _, ok := p.u.svc.Stopwatch(); ok {
		showErr(p.u.w, p.u.svc.StopStopwatch())
		return
	}
	id, err := p.swTask.resolve()
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	showErr(p.u.w, p.u.svc.StartStopwatch(id))
}

// linkTask attaches the typed task to the timer.
func (p *focusPage) linkTask() int64 {
	id, err := p.task.resolve()
	if err != nil {
		showErr(p.u.w, err)
		return -1
	}
	p.u.svc.FocusSetTask(id)
	return id
}

// start begins the next phase with the typed task, or pauses/resumes.
func (p *focusPage) start() {
	if p.u.svc.Focus().Active() {
		p.u.trayFocusAction()
		return
	}
	if id := p.linkTask(); id >= 0 {
		p.u.svc.FocusStart(id)
	}
}

func (p *focusPage) addTimeDialog() {
	task := newTaskEntry(p.u.w, p.u.svc, "Task (optional)")
	task.e.SetText(p.swTask.e.Text)
	date := widget.NewDateEntry()
	today := time.Now()
	date.SetDate(&today)
	start := widget.NewEntry()
	start.SetText(time.Now().Add(-time.Hour).Format("15:04"))
	mins := widget.NewEntry()
	mins.SetText("30")
	dialog.ShowForm("Add time", "Add", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Task", task.e),
		widget.NewFormItem("Date", date),
		widget.NewFormItem("Start (HH:MM)", start),
		widget.NewFormItem("Minutes", mins),
	}, func(ok bool) {
		if !ok {
			return
		}
		if date.Date == nil {
			showErr(p.u.w, fmt.Errorf("pick a date"))
			return
		}
		t, err := time.ParseInLocation("15:04", start.Text, time.Local)
		if err != nil {
			showErr(p.u.w, fmt.Errorf("start time must look like 14:30"))
			return
		}
		d := *date.Date
		at := time.Date(d.Year(), d.Month(), d.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
		id, err := task.resolve()
		if err != nil {
			showErr(p.u.w, err)
			return
		}
		showErr(p.u.w, p.u.svc.AddManualEntry(id, at, time.Duration(atoi(mins.Text, 0))*time.Minute))
	}, p.u.w)
}
