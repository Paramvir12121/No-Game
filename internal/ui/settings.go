package ui

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
	"nogame/internal/system"
	"nogame/internal/update"
)

type settingsPage struct {
	u    *UI
	root fyne.CanvasObject

	focus, short, long, every          *widget.Entry
	autoBreaks, autoFocus, sound       *widget.Check
	focusList                          *listPicker
	focusAction                        *widget.Select
	breaks                             *widget.Check
	goal, streak                       *widget.Entry
	password                           *widget.Entry
	requirePw, allowOv                 *widget.Check
	maxOv, budget                      *widget.Entry
	autostart, watchdog, track, checkU *widget.Check
	idle, poll                         *widget.Entry
	themeSel                           *widget.Select
	bgName                             *widget.Label
	dim                                *widget.Slider
	blur                               *widget.Check
	clock12                            *widget.Check
	clockSize                          *widget.Select
	apps                               *fyne.Container
}

var themeLabels = map[string]string{model.ThemeSystem: "Follow Windows", model.ThemeLight: "Light", model.ThemeDark: "Dark"}
var categoryLabels = map[model.Category]string{model.CategoryProductive: "Productive", model.CategoryNeutral: "Neutral", model.CategoryDistracting: "Distracting"}

func newSettingsPage(u *UI) *settingsPage {
	p := &settingsPage{u: u}
	p.focus, p.short, p.long, p.every = intEntry(0), intEntry(0), intEntry(0), intEntry(0)
	p.autoBreaks = widget.NewCheck("Start breaks automatically", nil)
	p.autoFocus = widget.NewCheck("Start the next focus session automatically", nil)
	p.sound = widget.NewCheck("Play a sound when a phase ends", nil)
	p.focusList = newListPicker("Don't block during focus")
	p.focusAction = widget.NewSelect(actionOptions(), nil)
	p.breaks = widget.NewCheck("Keep blocking during breaks", nil)
	p.goal, p.streak = intEntry(0), intEntry(0)
	p.password = widget.NewPasswordEntry()
	p.password.SetPlaceHolder("No password")
	p.requirePw = widget.NewCheck("Ask for the password to pause blocking or quit while blocking", nil)
	p.allowOv = widget.NewCheck("Allow pausing blocks (overrides)", nil)
	p.maxOv, p.budget = intEntry(0), intEntry(0)
	p.autostart = widget.NewCheck("Start No-Game when I sign in", nil)
	if !system.AutostartSupported() {
		p.autostart.Disable()
	}
	p.watchdog = widget.NewCheck("Restart No-Game if it is closed from Task Manager", nil)
	p.track = widget.NewCheck("Record which app is in the foreground (stays on this PC)", nil)
	p.checkU = widget.NewCheck("Check for updates at startup", nil)
	p.idle, p.poll = intEntry(0), intEntry(0)
	var themeOpts []string
	for _, k := range []string{model.ThemeSystem, model.ThemeLight, model.ThemeDark} {
		themeOpts = append(themeOpts, themeLabels[k])
	}
	p.themeSel = widget.NewSelect(themeOpts, nil)
	p.apps = container.NewVBox()

	save := widget.NewButtonWithIcon("Save settings", theme.DocumentSaveIcon(), p.save)
	save.Importance = widget.HighImportance
	revert := widget.NewButton("Revert", p.refresh)

	form := func(items ...*widget.FormItem) fyne.CanvasObject { return widget.NewForm(items...) }
	fi := widget.NewFormItem
	pomodoro := card("Pomodoro", form(
		fi("Focus (minutes)", p.focus), fi("Short break", p.short), fi("Long break", p.long),
		fi("Long break after", container.NewHBox(container.NewGridWrap(fyne.NewSize(80, 36), p.every), widget.NewLabel("focus sessions"))),
		fi("", p.autoBreaks), fi("", p.autoFocus), fi("", p.sound)))
	focusBlock := card("Focus blocking", form(fi("Block list", p.focusList.sel), fi("When opened", p.focusAction), fi("", p.breaks)))
	goals := card("Goals", form(fi("Daily focus goal (min)", p.goal), fi("Streak day needs (min)", p.streak)))
	pwHelp := widget.NewLabel("The password is stored as plain text on this computer. It adds friction, it isn't security.")
	pwHelp.Wrapping = fyne.TextWrapWord
	pwHelp.Importance = widget.LowImportance
	protection := card("Protection", form(fi("Password", p.password), fi("", p.requirePw), fi("", pwHelp), fi("", p.allowOv),
		fi("Longest pause (min)", p.maxOv), fi("Pauses per day (0 = no limit)", p.budget)))
	sys := card("System", form(fi("", p.autostart), fi("", p.watchdog), fi("", p.checkU), fi("Check apps every (s)", p.poll)))

	// Appearance changes apply immediately (no need to press Save).
	p.bgName = widget.NewLabel("")
	p.bgName.Truncation = fyne.TextTruncateEllipsis
	pickBg := widget.NewButtonWithIcon("Choose image…", theme.FileImageIcon(), u.chooseBackground)
	resetBg := widget.NewButton("Use default", func() { showErr(u.w, u.svc.ClearBackground()) })
	p.dim = widget.NewSlider(0, 80)
	p.dim.Step = 5
	p.dim.OnChanged = func(v float64) { // live preview
		st := u.svc.Settings()
		st.BackgroundDim = int(v)
		u.bg.apply(st)
	}
	p.dim.OnChangeEnded = func(v float64) { p.saveAppearance(func(st *model.Settings) { st.BackgroundDim = int(v) }) }
	p.clock12 = widget.NewCheck("12-hour clock", func(on bool) {
		p.saveAppearance(func(st *model.Settings) { st.Clock12h = on })
	})
	p.clockSize = widget.NewSelect([]string{"Small", "Medium", "Large"}, func(sel string) {
		for size, l := range clockSizes {
			if l == sel && size != u.svc.Settings().ClockSize {
				p.saveAppearance(func(st *model.Settings) { st.ClockSize = size })
			}
		}
	})
	p.blur = widget.NewCheck("Frosted-glass panels (blur what's behind them)", func(on bool) {
		p.saveAppearance(func(st *model.Settings) { st.GlassBlur = on })
	})
	p.themeSel.OnChanged = func(sel string) {
		for k, l := range themeLabels {
			if l == sel && k != u.svc.Settings().Theme {
				p.saveAppearance(func(st *model.Settings) { st.Theme = k })
			}
		}
	}
	bgHelp := widget.NewLabel("PNG, JPEG, WebP, GIF or BMP. You can also drop an image file onto the window.")
	bgHelp.Wrapping = fyne.TextWrapWord
	bgHelp.Importance = widget.LowImportance
	resetLayout := widget.NewButtonWithIcon("Reset panel positions", theme.ViewRestoreIcon(), func() {
		u.dash.resetLayout()
		u.showPage(pageDash)
	})
	layoutHelp := widget.NewLabel("Drag panels by their background or the dots on top; resize from the bottom-right corner. Click a panel to move it with the arrow keys. The lock in the dock stops changes.")
	layoutHelp.Wrapping = fyne.TextWrapWord
	layoutHelp.Importance = widget.LowImportance
	appearance := card("Appearance", form(
		fi("Theme", p.themeSel),
		fi("Background", container.NewBorder(nil, nil, nil, container.NewHBox(pickBg, resetBg), p.bgName)),
		fi("", bgHelp),
		fi("Darken background", p.dim),
		fi("", p.blur),
		fi("Clock", container.NewHBox(p.clock12, container.NewGridWrap(fyne.NewSize(140, 36), p.clockSize))),
		fi("Dashboard", container.NewVBox(container.NewHBox(resetLayout), layoutHelp))))

	delHistory := widget.NewButtonWithIcon("Delete activity history", theme.DeleteIcon(), func() {
		dialog.ShowConfirm("Delete activity history", "Remove all recorded app usage?", func(ok bool) {
			if ok {
				showErr(u.w, u.svc.DeleteActivityHistory())
				p.refresh()
			}
		}, u.w)
	})
	activity := card("Activity tracking", container.NewVBox(
		form(fi("", p.track), fi("Idle after (min)", p.idle)),
		widget.NewLabelWithStyle("App categories (used in Stats)", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		p.apps, delHistory))

	dir, _ := system.DataDir()
	importBtn := widget.NewButtonWithIcon("Import from No-Game-Python…", theme.UploadIcon(), p.importPython)
	updBtn := widget.NewButtonWithIcon("Check for updates", theme.ViewRefreshIcon(), func() { p.checkUpdates(true) })
	ver := widget.NewLabel("Version " + u.version + " · data in " + dir)
	ver.Importance = widget.LowImportance
	ver.Wrapping = fyne.TextWrapWord
	data := card("Data", container.NewVBox(container.NewHBox(importBtn, updBtn), ver))

	p.root = container.NewVScroll(container.NewPadded(container.NewVBox(
		container.NewBorder(nil, nil, nil, container.NewHBox(revert, save), header("Settings", "")),
		appearance, pomodoro, focusBlock, goals, protection, sys, activity, data,
	)))
	return p
}

func (p *settingsPage) content() fyne.CanvasObject { return p.root }

// refreshAppearance shows the current theme and background. It runs on
// every settings change, since appearance applies without pressing Save.
func (p *settingsPage) refreshAppearance() {
	st := p.u.svc.Settings()
	cb := p.themeSel.OnChanged
	p.themeSel.OnChanged = nil
	p.themeSel.SetSelected(themeLabels[st.Theme])
	p.themeSel.OnChanged = cb
	if st.BackgroundImage == "" {
		p.bgName.SetText("Built-in gradient")
	} else {
		p.bgName.SetText("Your image")
	}
	p.dim.Value = float64(st.BackgroundDim)
	p.dim.Refresh()
	bcb := p.blur.OnChanged
	p.blur.OnChanged = nil
	p.blur.SetChecked(st.GlassBlur)
	p.blur.OnChanged = bcb
	ccb := p.clock12.OnChanged
	p.clock12.OnChanged = nil
	p.clock12.SetChecked(st.Clock12h)
	p.clock12.OnChanged = ccb
	scb := p.clockSize.OnChanged
	p.clockSize.OnChanged = nil
	p.clockSize.SetSelected(clockSizes[st.ClockSize])
	p.clockSize.OnChanged = scb
}

func (p *settingsPage) refresh() {
	st := p.u.svc.Settings()
	set := func(e *widget.Entry, v int) { e.SetText(fmt.Sprint(v)) }
	set(p.focus, st.FocusMin)
	set(p.short, st.ShortBreakMin)
	set(p.long, st.LongBreakMin)
	set(p.every, st.LongBreakEvery)
	p.autoBreaks.SetChecked(st.AutoStartBreaks)
	p.autoFocus.SetChecked(st.AutoStartFocus)
	p.sound.SetChecked(st.Sound)
	p.focusList.load(p.u.svc.BlockLists(), st.FocusBlockListID)
	p.focusAction.SetSelected(actionLabels[st.FocusAction])
	p.breaks.SetChecked(st.BlockDuringBreaks)
	set(p.goal, st.DailyGoalMin)
	set(p.streak, st.StreakMinMin)
	p.password.SetText(st.Password)
	p.requirePw.SetChecked(st.RequirePassword)
	p.allowOv.SetChecked(st.AllowOverrides)
	set(p.maxOv, st.MaxOverrideMin)
	set(p.budget, st.DailyOverrideBudget)
	p.autostart.SetChecked(st.Autostart)
	p.watchdog.SetChecked(st.Watchdog)
	p.track.SetChecked(st.TrackActivity)
	p.checkU.SetChecked(st.CheckUpdates)
	set(p.idle, st.IdleMin)
	set(p.poll, st.PollSeconds)
	p.refreshAppearance()

	p.apps.RemoveAll()
	apps, _ := p.u.svc.Apps()
	if len(apps) == 0 {
		l := widget.NewLabel("Apps appear here once activity tracking has seen them.")
		l.Importance = widget.LowImportance
		p.apps.Add(l)
	}
	opts := []string{categoryLabels[model.CategoryProductive], categoryLabels[model.CategoryNeutral], categoryLabels[model.CategoryDistracting]}
	grid := container.NewGridWithColumns(2)
	for _, a := range apps {
		a := a
		sel := widget.NewSelect(opts, nil)
		sel.SetSelected(categoryLabels[a.Category])
		sel.OnChanged = func(s string) {
			for c, l := range categoryLabels {
				if l == s {
					showErr(p.u.w, p.u.svc.SetAppCategory(a.ExeName, c))
				}
			}
		}
		grid.Add(container.NewBorder(nil, nil, nil, container.NewGridWrap(fyne.NewSize(150, 36), sel), widget.NewLabel(a.ExeName)))
	}
	p.apps.Add(grid)
}

func (p *settingsPage) save() {
	st := p.u.svc.Settings()
	st.FocusMin = atoi(p.focus.Text, st.FocusMin)
	st.ShortBreakMin = atoi(p.short.Text, st.ShortBreakMin)
	st.LongBreakMin = atoi(p.long.Text, st.LongBreakMin)
	st.LongBreakEvery = atoi(p.every.Text, st.LongBreakEvery)
	st.AutoStartBreaks, st.AutoStartFocus, st.Sound = p.autoBreaks.Checked, p.autoFocus.Checked, p.sound.Checked
	st.FocusBlockListID = p.focusList.selected()
	st.FocusAction = actionFromLabel(p.focusAction.Selected)
	st.BlockDuringBreaks = p.breaks.Checked
	st.DailyGoalMin = atoi(p.goal.Text, st.DailyGoalMin)
	st.StreakMinMin = atoi(p.streak.Text, st.StreakMinMin)
	st.Password = p.password.Text
	st.RequirePassword, st.AllowOverrides = p.requirePw.Checked, p.allowOv.Checked
	st.MaxOverrideMin = atoi(p.maxOv.Text, st.MaxOverrideMin)
	st.DailyOverrideBudget = atoi(p.budget.Text, st.DailyOverrideBudget)
	st.Autostart, st.Watchdog, st.TrackActivity, st.CheckUpdates = p.autostart.Checked, p.watchdog.Checked, p.track.Checked, p.checkU.Checked
	st.IdleMin = atoi(p.idle.Text, st.IdleMin)
	st.PollSeconds = atoi(p.poll.Text, st.PollSeconds)
	for k, l := range themeLabels {
		if l == p.themeSel.Selected {
			st.Theme = k
		}
	}
	// Loosening protection while blocking asks for the current password.
	withPassword(p.u.w, p.u.svc, "Current password", func(pw string) error {
		if err := p.u.svc.SaveSettings(st, pw); err != nil {
			return err
		}
		p.refresh()
		dialog.ShowInformation("Saved", "Settings saved.", p.u.w)
		return nil
	})
}

func (p *settingsPage) importPython() {
	fd := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil || r == nil {
			return
		}
		path := localPath(r.URI())
		r.Close()
		res, err := p.u.svc.ImportPython(path)
		if err != nil {
			showErr(p.u.w, err)
			return
		}
		msg := fmt.Sprintf("Imported %d schedules and %d block lists.", res.Schedules, res.Lists)
		if res.PasswordImported {
			msg += " The override password was imported too."
		}
		if len(res.Warnings) > 0 {
			msg += "\n\nSkipped:\n• " + strings.Join(res.Warnings, "\n• ")
		}
		dialog.ShowInformation("Import finished", msg, p.u.w)
	}, p.u.w)
	fd.SetFilter(storage.NewExtensionFileFilter([]string{".json"}))
	fd.Show()
}

// saveAppearance saves one appearance change right away.
func (p *settingsPage) saveAppearance(change func(*model.Settings)) {
	st := p.u.svc.Settings()
	change(&st)
	showErr(p.u.w, p.u.svc.SaveSettings(st, ""))
}

// checkUpdates queries GitHub; quiet suppresses "up to date" messages.
func (p *settingsPage) checkUpdates(loud bool) {
	go func() {
		rel, err := update.Check(context.Background(), update.ReleasesURL, p.u.version)
		fyne.Do(func() {
			switch {
			case err != nil:
				if loud {
					showErr(p.u.w, fmt.Errorf("couldn't check for updates: %v", err))
				}
			case rel.Newer:
				link, _ := url.Parse(rel.URL)
				content := container.NewVBox(widget.NewLabel("No-Game "+rel.Version+" is available."), widget.NewHyperlink("Open the release page", link))
				dialog.ShowCustom("Update available", "Later", content, p.u.w)
				p.u.a.SendNotification(fyne.NewNotification("Update available", "No-Game "+rel.Version+" is available."))
			case loud:
				dialog.ShowInformation("Up to date", "You have the latest version.", p.u.w)
			}
		})
	}()
}

// CheckUpdatesQuietly is called at startup when enabled.
func (u *UI) CheckUpdatesQuietly() {
	if u.svc.Settings().CheckUpdates {
		u.settings.checkUpdates(false)
	}
}

var clockSizes = map[int]string{model.ClockSmall: "Small", model.ClockMedium: "Medium", model.ClockLarge: "Large"}
