package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// Focus now (a block started by hand) and Pause blocking are on the Block
// page's header and in the tray. Each turns into its undoing while it is
// on: Stop focus now, Resume blocking.

// blockingNow is what the two actions would do now.
type blockingNow struct {
	manual   bool // a Focus now block is on
	blocking bool // something is blocked
	paused   bool // blocking is paused, and nothing else blocks
}

func (u *UI) blockingNow() blockingNow {
	pol := u.svc.Policy()
	_, manual := u.svc.ManualFocus()
	return blockingNow{manual: manual, blocking: len(pol.Active) > 0, paused: len(pol.Overridden) > 0 && len(pol.Active) == 0}
}

// focusNowAction starts a Focus now block, or stops the one on.
func (u *UI) focusNowAction() {
	if u.blockingNow().manual {
		withUnlock(u.w, u.svc, "Stop focus now", u.svc.StopManualFocus)
		return
	}
	u.focusNowDialog()
}

// pauseAction pauses blocking, or resumes it while it is paused.
func (u *UI) pauseAction() {
	if u.blockingNow().paused {
		u.svc.ResumeBlocking()
		return
	}
	u.pauseDialog()
}

// blockActions are the two as buttons, for the Block page's header.
type blockActions struct {
	u        *UI
	focusNow *widget.Button
	pause    *widget.Button
	obj      fyne.CanvasObject
}

func newBlockActions(u *UI) *blockActions {
	b := &blockActions{u: u}
	b.focusNow = widget.NewButtonWithIcon("Focus now…", theme.VisibilityOffIcon(), u.focusNowAction)
	b.pause = widget.NewButtonWithIcon("Pause blocking…", theme.MediaPauseIcon(), u.pauseAction)
	b.obj = container.NewHBox(b.focusNow, b.pause)
	b.refresh()
	return b
}

// refresh names each for what it does now.
func (b *blockActions) refresh() {
	n := b.u.blockingNow()
	text := "Focus now…"
	if n.manual {
		text = "Stop focus now"
	}
	if b.focusNow.Text != text {
		b.focusNow.SetText(text)
	}
	text, icon := "Pause blocking…", theme.MediaPauseIcon()
	if n.paused {
		text, icon = "Resume blocking", theme.MediaPlayIcon()
	}
	if b.pause.Text != text {
		b.pause.SetText(text)
		b.pause.SetIcon(icon)
	}
	if n.blocking || n.paused {
		b.pause.Enable()
	} else {
		b.pause.Disable()
	}
}

// trayBlockLabels are the tray's names for the two now, and whether Pause
// blocking can be used.
func (n blockingNow) trayLabels() (focusNow, pause string, pauseOff bool) {
	focusNow, pause = "Focus now…", "Pause blocking…"
	if n.manual {
		focusNow = "Stop focus now"
	}
	if n.paused {
		pause = "Resume blocking"
	}
	return focusNow, pause, !n.blocking && !n.paused
}

// focusNowDialog starts a manual block ("Focus now for N minutes").
func (u *UI) focusNowDialog() {
	svc := u.svc
	lists := newListPicker("")
	lists.load(svc.BlockLists(), svc.Settings().FocusBlockListID)
	mins := newKeySelectEntry([]string{"25", "50", "90", "120"})
	mins.SetText("50")
	action := widget.NewSelect(actionOptions(), nil)
	action.SetSelected(actionLabels[model.ActionTerminate])
	strict := widget.NewCheck("Strict: no pausing, no quitting until it ends", nil)
	strictCloses(strict, action)
	showForm("Focus now", "Start", "Cancel", []*widget.FormItem{
		widget.NewFormItem("Block", lists.sel),
		widget.NewFormItem("Minutes", mins),
		widget.NewFormItem("When opened", action),
		widget.NewFormItem("", strict),
	}, func(ok bool) {
		if ok {
			showErr(u.w, svc.StartManualFocus(lists.selected(), atoi(mins.Text, 0), actionFromLabel(action.Selected), strict.Checked))
		}
	}, u.w)
}

// pauseDialog suspends all non-strict blocking for a while.
func (u *UI) pauseDialog() {
	svc := u.svc
	st := svc.Settings()
	if len(svc.Policy().Active) == 0 {
		showErr(u.w, fmt.Errorf("nothing is being blocked right now"))
		return
	}
	mins := newKeySelectEntry([]string{"5", "10", "15", "30"})
	mins.SetText(fmt.Sprint(min(10, st.MaxOverrideMin)))
	items := []*widget.FormItem{widget.NewFormItem("Minutes", mins)}
	budget := "unlimited"
	if st.DailyOverrideBudget > 0 {
		budget = fmt.Sprintf("%d per day", st.DailyOverrideBudget)
	}
	hint := widget.NewLabel(fmt.Sprintf("Up to %d minutes. Pauses: %s.", st.MaxOverrideMin, budget))
	hint.Importance = widget.LowImportance
	items = append(items, widget.NewFormItem("", hint))
	showForm("Pause blocking", "Pause", "Cancel", items, func(ok bool) {
		if ok {
			n := atoi(mins.Text, 0)
			withUnlock(u.w, svc, fmt.Sprintf("Pause blocking for %d minutes", min(n, st.MaxOverrideMin)),
				func(tok string) error { return svc.PauseAll(n, tok) })
		}
	}, u.w)
}
