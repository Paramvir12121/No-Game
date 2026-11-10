package ui

import (
	"errors"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
)

// The getting-started guide: four steps, shown once to a new user as the
// window first opens (and again from Settings → Instructions). It asks
// the name and tone the notifications use, picks what a focus session
// blocks and how hard loosening is, and starts a session; Skip leaves
// things as they are.

// guide is the guide's dialog and what it has chosen so far.
type guide struct {
	u        *UI
	m        *modal
	step     int
	body     *fyne.Container
	back     *widget.Button
	list     *listPicker
	timer    *widget.Select
	blocking *widget.Select
	pw       *noPasteEntry
	pwRow    *fyne.Container
	name     *keyEntry
	tone     *widget.Select
}

var (
	guideTimerLevels    = []string{model.LevelNone, model.LevelWait, model.LevelStrict}
	guideBlockingLevels = []string{model.LevelPassword, model.LevelWait, model.LevelStrict}
)

// showGuide opens the getting-started guide at its first step.
func (u *UI) showGuide() {
	g := &guide{u: u, body: container.NewVBox()}
	st := u.svc.Settings()
	g.list = newListPicker("Don't block during focus")
	g.list.load(u.svc.BlockLists(), st.FocusBlockListID)
	labels := func(ls []string) []string {
		var out []string
		for _, l := range ls {
			out = append(out, levelLabel(l))
		}
		return out
	}
	g.timer = widget.NewSelect(labels(guideTimerLevels), nil)
	ts, _ := timerKind.stop(st)
	g.timer.SetSelectedIndex(ts)
	g.blocking = widget.NewSelect(labels(guideBlockingLevels), func(string) { g.showPassword() })
	bs, _ := blockingKind.stop(st) // Custom: the stop nearest
	g.blocking.SetSelectedIndex(bs)
	g.name = newEntry()
	g.name.SetText(st.UserName)
	g.name.SetPlaceHolder("Optional")
	g.tone = widget.NewSelect(toneLabels(), nil)
	g.tone.SetSelectedIndex(max(slices.Index(model.Tones, st.NotifyTone), 0))
	g.pw = newNoPastePassword()
	g.pw.SetPlaceHolder("A password to unlock with")
	g.pwRow = container.NewVBox(widget.NewForm(widget.NewFormItem("Password", g.pw)))
	g.m = newModal("Getting started", "Next", "Skip", g.body, func(ok bool) { g.done() }, u.w)
	g.back = widget.NewButtonWithIcon("Back", theme.NavigateBackIcon(), func() { g.show(g.step - 1) })
	g.m.buttons.Objects = append([]fyne.CanvasObject{g.m.buttons.Objects[0], g.back}, g.m.buttons.Objects[1:]...)
	g.m.check = func() error {
		if g.step < 3 {
			if g.step == 0 {
				g.saveYou()
			}
			if g.step == 2 && !g.saveLevels() {
				return errKeepOpen // an unlock is asked for: the guide goes on once it is given
			}
			g.show(g.step + 1)
			return errKeepOpen
		}
		u.svc.FocusStart(-1) // Start a focus session
		return nil
	}
	g.show(0)
	g.m.Show()
}

// show shows step i.
func (g *guide) show(i int) {
	g.step = i
	text := func(s string) fyne.CanvasObject { return dialogText(s) }
	head := func(s string) fyne.CanvasObject {
		return widget.NewLabelWithStyle(s, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	}
	var items []fyne.CanvasObject
	confirm := "Next"
	switch i {
	case 0:
		items = []fyne.CanvasObject{head("1 of 4 · About you"),
			text("When a session or a break ends, No-Game tells you, naming the task you worked on and marking the day: the first " +
				"session, your daily goal, your streak. It can call you by name, and say it calmly, cheer you on, or keep to the facts."),
			widget.NewForm(widget.NewFormItem("Your name", g.name), widget.NewFormItem("Tone", g.tone))}
	case 1:
		items = []fyne.CanvasObject{head("2 of 4 · What to block"),
			text("A focus session blocks one list of programs and websites. “Games” comes ready with the common game " +
				"launchers. Block lists, the eye at the foot of the rail on the left, holds the lists: change them or add others there."),
			widget.NewForm(widget.NewFormItem("Focus sessions block", g.list.sel))}
	case 2:
		items = []fyne.CanvasObject{head("3 of 4 · How hard loosening is"),
			text("Stopping a focus session early, pausing a block or weakening one can ask something first, so a moment's " +
				"impulse passes. Wait counts down before you can confirm; Strict asks you to type random characters too. " +
				"Blocking's Password only and Strict ask for a password."),
			widget.NewForm(widget.NewFormItem("Timer", g.timer), widget.NewFormItem("Blocking", g.blocking)),
			g.pwRow}
	case 3:
		confirm = "Start a focus session"
		items = []fyne.CanvasObject{head("4 of 4 · Start a focus session"),
			text("START SESSION on Home starts a Pomodoro: focus, then a short break; Space starts it too. While you focus, " +
				"the list you picked is blocked."),
			text("Help is on every page: its ? button, or F1. Settings → Instructions has it all, with the keyboard shortcuts.")}
	}
	g.body.Objects = items
	g.body.Refresh()
	setVisible(g.back, i > 0)
	yes := g.m.buttons.Objects[len(g.m.buttons.Objects)-1].(*widget.Button)
	yes.SetText(confirm)
	g.showPassword()
	g.m.relayout()
}

// showPassword shows the password field when the blocking level picked
// needs one and none is set.
func (g *guide) showPassword() {
	if g.pwRow == nil {
		return
	}
	l := guideBlockingLevels[max(g.blocking.SelectedIndex(), 0)]
	setVisible(g.pwRow, blockingKind.needsPassword(l) && g.u.svc.Settings().Password == "")
	if g.m != nil {
		g.m.relayout()
	}
}

// saveYou saves the name and tone step 1 asked.
func (g *guide) saveYou() {
	st := g.u.svc.Settings()
	st.UserName = strings.TrimSpace(g.name.Text)
	st.NotifyTone = model.Tones[max(g.tone.SelectedIndex(), 0)]
	showErr(g.u.w, g.u.svc.SaveSettings(st, ""))
}

// saveLevels makes what steps 2 and 3 picked, and reports whether it is
// made. Lowering a restriction asks for its unlock first, as it does
// anywhere: the guide goes on to the last step once it is given.
func (g *guide) saveLevels() bool {
	u := g.u
	st := u.svc.Settings()
	st.FocusBlockListID = g.list.selected()
	st.TimerLevel = guideTimerLevels[max(g.timer.SelectedIndex(), 0)]
	st.ProtectionLevel = guideBlockingLevels[max(g.blocking.SelectedIndex(), 0)]
	if blockingKind.needsPassword(st.ProtectionLevel) && st.Password == "" {
		if g.pw.Text == "" {
			g.m.showError(errNeedGuidePassword)
			return false
		}
		st.Password, st.RequirePassword = g.pw.Text, true
	}
	if err := u.svc.SaveSettings(st, ""); err == nil {
		return true
	}
	made := false
	withUnlockThen(u.w, u.svc, "Set the restrictions", func(tok string) error {
		err := u.svc.SaveSettings(st, tok)
		made = err == nil
		return err
	}, func() {
		if made {
			g.show(3)
		}
	})
	return false
}

// done marks the guide seen, finished or skipped.
func (g *guide) done() {
	showErr(g.u.w, g.u.svc.SavePref("guide.done", true))
}

// levelLabel names level l for the guide's choices.
func levelLabel(l string) string { return app.LevelLabel(l) }

// errNeedGuidePassword: Password only and Strict need a password to unlock
// with.
var errNeedGuidePassword = errors.New("this level asks for a password: type one to unlock with")
