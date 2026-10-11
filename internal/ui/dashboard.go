package ui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

type dashPage struct {
	u    *UI
	root fyne.CanvasObject

	title                          *widget.Label
	ring                           *chart
	pomos, tasksDone, streak, blks *statTile
	blockStatus                    *widget.Label
	focusNowBtn, pauseBtn          *widget.Button
	phase, countdown               *widget.Label
	focusBtn                       *widget.Button
	todayList                      *fyne.Container
	next                           *widget.Label
}

func newDashPage(u *UI) *dashPage {
	p := &dashPage{u: u}
	p.title = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	p.ring = newChart(fyne.NewSize(150, 150), nil)
	p.pomos = newStatTile("Pomodoros")
	p.tasksDone = newStatTile("Tasks done")
	p.streak = newStatTile("Streak")
	p.blks = newStatTile("Blocked today")

	p.blockStatus = widget.NewLabel("")
	p.blockStatus.Wrapping = fyne.TextWrapWord
	p.focusNowBtn = widget.NewButtonWithIcon("Focus now…", theme.VisibilityOffIcon(), p.focusNowDialog)
	p.pauseBtn = widget.NewButtonWithIcon("Pause blocking…", theme.MediaPauseIcon(), p.pauseDialog)

	p.phase = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	p.countdown = widget.NewLabel("")
	p.focusBtn = widget.NewButtonWithIcon("Start focus", theme.MediaPlayIcon(), func() { u.trayFocusAction() })
	p.focusBtn.Importance = widget.HighImportance
	openFocus := widget.NewButton("Open timer", func() { u.tabs.SelectIndex(1) })

	p.todayList = container.NewVBox()
	p.next = widget.NewLabel("")
	p.next.Wrapping = fyne.TextWrapWord

	ringCard := card("Focus today", container.NewCenter(p.ring))
	tiles := container.NewGridWithColumns(2, p.pomos.obj, p.tasksDone.obj, p.streak.obj, p.blks.obj)
	top := container.NewBorder(nil, nil, container.NewGridWrap(fyne.NewSize(240, 250), ringCard), nil, tiles)

	timer := card("Pomodoro", container.NewVBox(p.phase, p.countdown, container.NewHBox(p.focusBtn, openFocus)))
	blocking := card("Blocking right now", container.NewVBox(p.blockStatus, container.NewHBox(p.focusNowBtn, p.pauseBtn)))
	upcoming := card("Next scheduled block", p.next)
	addTask := widget.NewButtonWithIcon("All tasks", theme.ListIcon(), func() { u.tabs.SelectIndex(2) })
	today := card("Due today", container.NewBorder(nil, addTask, nil, nil, p.todayList))

	p.root = container.NewVScroll(container.NewPadded(container.NewVBox(
		header("Today", ""), p.title, top,
		container.NewGridWithColumns(2, container.NewVBox(timer, upcoming), container.NewVBox(blocking, today)),
	)))
	return p
}

func (p *dashPage) content() fyne.CanvasObject { return p.root }

func (p *dashPage) refresh() {
	svc, now := p.u.svc, time.Now()
	p.title.SetText(now.Format("Monday, 2 January"))
	if t, err := svc.Today(); err == nil {
		frac := 0.0
		if t.GoalSec > 0 {
			frac = float64(t.FocusSec) / float64(t.GoalSec)
		}
		small := "no goal set"
		if t.GoalSec > 0 {
			small = "of " + fmtDur(t.GoalSec) + " goal"
		}
		p.ring.setDraw(ringDraw(frac, fmtDur(t.FocusSec), small, cFocus()))
		p.pomos.set(fmt.Sprint(t.Pomodoros), "completed focus sessions")
		p.tasksDone.set(fmt.Sprint(t.TasksDone), "")
		p.streak.set(fmt.Sprintf("%d days", t.Streak), fmt.Sprintf("best %d · a day counts at %d min", t.LongestStreak, svc.Settings().StreakMinMin))
		sched := ""
		if t.ScheduledSec > 0 {
			sched = fmtDur(t.ScheduledSec) + " inside scheduled blocks"
		}
		p.blks.set(fmt.Sprint(t.Blocks), sched)
	}
	p.refreshBlocking()
	p.tick(now)

	p.todayList.RemoveAll()
	endOfDay := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
	n := 0
	for _, t := range p.u.openTasks() {
		if t.DueAt.IsZero() || t.DueAt.After(endOfDay) {
			continue
		}
		task := t
		chk := widget.NewCheck(t.Title, func(bool) { showErr(p.u.w, p.u.svc.CompleteTask(task.ID)) })
		due := widget.NewLabel(dueText(t.DueAt, now))
		due.Importance = widget.LowImportance
		if t.DueAt.Before(now) {
			due.Importance = widget.DangerImportance
		}
		play := widget.NewButtonWithIcon("", theme.MediaPlayIcon(), func() { p.u.svc.FocusStartNow(task.ID); p.u.tabs.SelectIndex(1) })
		play.Importance = widget.LowImportance
		p.todayList.Add(container.NewBorder(nil, nil, nil, container.NewHBox(due, play), chk))
		n++
	}
	if n == 0 {
		l := widget.NewLabel("Nothing due today.")
		l.Importance = widget.LowImportance
		p.todayList.Add(l)
	}

	if sc, w, ok := svc.UpcomingBlock(); ok {
		when := relDay(w.Start, now) + " " + w.Start.Format("15:04") + "–" + w.End.Format("15:04")
		if !w.Start.After(now) {
			when = "Now, until " + w.End.Format("15:04")
		}
		what := "focus block"
		if l, ok := svc.BlockList(sc.BlockListID); ok {
			what = "blocks " + l.Name
		}
		strict := ""
		if sc.Strict {
			strict = " · strict"
		}
		p.next.SetText(fmt.Sprintf("%s\n%s · %s%s", sc.Title, when, what, strict))
	} else {
		p.next.SetText("No schedules yet. Add one on the Schedule page.")
	}
}

func (p *dashPage) refreshBlocking() {
	pol := p.u.svc.Policy()
	var lines []string
	for _, src := range pol.Active {
		name := src.Title
		if l, ok := p.u.svc.BlockList(src.ListID); ok {
			name += " → " + l.Name
		}
		line := fmt.Sprintf("• %s, until %s", name, src.Until.Format("15:04"))
		if src.Strict {
			line += " (strict)"
		}
		lines = append(lines, line)
	}
	for _, src := range pol.Overridden {
		lines = append(lines, fmt.Sprintf("• %s is paused", src.Title))
	}
	if len(lines) == 0 {
		lines = append(lines, "Nothing is blocked.")
	}
	p.blockStatus.SetText(strings.Join(lines, "\n"))
	if _, ok := p.u.svc.ManualFocus(); ok {
		p.focusNowBtn.SetText("Stop focus now")
		p.focusNowBtn.OnTapped = func() {
			withPassword(p.u.w, p.u.svc, "Stop focus now", p.u.svc.StopManualFocus)
		}
	} else {
		p.focusNowBtn.SetText("Focus now…")
		p.focusNowBtn.OnTapped = p.focusNowDialog
	}
	if len(pol.Overridden) > 0 && len(pol.Active) == 0 {
		p.pauseBtn.SetText("Resume blocking")
		p.pauseBtn.SetIcon(theme.MediaPlayIcon())
		p.pauseBtn.OnTapped = p.u.svc.ResumeBlocking
	} else {
		p.pauseBtn.SetText("Pause blocking…")
		p.pauseBtn.SetIcon(theme.MediaPauseIcon())
		p.pauseBtn.OnTapped = p.pauseDialog
	}
	if len(pol.Active) == 0 && len(pol.Overridden) == 0 {
		p.pauseBtn.Disable()
	} else {
		p.pauseBtn.Enable()
	}
}

func (p *dashPage) tick(now time.Time) {
	fs := p.u.svc.Focus()
	switch {
	case fs.Active():
		p.phase.SetText(fs.Phase.Label())
		left := clock(fs.Remaining(now)) + " left"
		if fs.Paused {
			left += " (paused)"
		}
		p.countdown.SetText(left)
	default:
		p.phase.SetText("Ready")
		p.countdown.SetText("Next: " + fs.Next.Label())
	}
	switch {
	case fs.Running():
		p.focusBtn.SetText("Pause")
		p.focusBtn.SetIcon(theme.MediaPauseIcon())
	case fs.Active():
		p.focusBtn.SetText("Resume")
		p.focusBtn.SetIcon(theme.MediaPlayIcon())
	default:
		p.focusBtn.SetText("Start " + strings.ToLower(fs.Next.Label()))
		p.focusBtn.SetIcon(theme.MediaPlayIcon())
	}
}

// focusNowDialog starts a manual block ("Focus now for N minutes").
func (p *dashPage) focusNowDialog() {
	svc := p.u.svc
	lists := newListPicker("")
	lists.load(svc.BlockLists(), svc.Settings().FocusBlockListID)
	mins := widget.NewSelectEntry([]string{"25", "50", "90", "120"})
	mins.SetText("50")
	action := widget.NewSelect(actionOptions(), nil)
	action.SetSelected(actionLabels[model.ActionTerminate])
	strict := widget.NewCheck("Strict: no pausing, no quitting until it ends", nil)
	dialog.ShowForm("Focus now", "Start", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Block", lists.sel),
		widget.NewFormItem("Minutes", mins),
		widget.NewFormItem("When opened", action),
		widget.NewFormItem("", strict),
	}, func(ok bool) {
		if ok {
			showErr(p.u.w, svc.StartManualFocus(lists.selected(), atoi(mins.Text, 0), actionFromLabel(action.Selected), strict.Checked))
		}
	}, p.u.w)
}

// pauseDialog suspends all non-strict blocking for a while.
func (p *dashPage) pauseDialog() {
	svc := p.u.svc
	st := svc.Settings()
	pol := svc.Policy()
	if len(pol.Active) == 0 {
		showErr(p.u.w, fmt.Errorf("nothing is being blocked right now"))
		return
	}
	mins := widget.NewSelectEntry([]string{"5", "10", "15", "30"})
	mins.SetText(fmt.Sprint(min(10, st.MaxOverrideMin)))
	pw := widget.NewPasswordEntry()
	items := []*widget.FormItem{widget.NewFormItem("Minutes", mins)}
	if st.RequirePassword && st.Password != "" {
		items = append(items, widget.NewFormItem("Password", pw))
	}
	budget := "unlimited"
	if st.DailyOverrideBudget > 0 {
		budget = fmt.Sprintf("%d per day", st.DailyOverrideBudget)
	}
	hint := widget.NewLabel(fmt.Sprintf("Up to %d minutes. Overrides: %s.", st.MaxOverrideMin, budget))
	hint.Importance = widget.LowImportance
	items = append(items, widget.NewFormItem("", hint))
	dialog.ShowForm("Pause blocking", "Pause", "Cancel", items, func(ok bool) {
		if ok {
			showErr(p.u.w, svc.PauseAll(atoi(mins.Text, 0), pw.Text))
		}
	}, p.u.w)
}
