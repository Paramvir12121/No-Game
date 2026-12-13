package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/sound"
	"nogame/internal/system"
	"nogame/internal/update"
)

type settingsPage struct {
	phone *phoneCard // Tracking & data: the paired phones (phone.go)
	u     *UI
	root  fyne.CanvasObject

	focus, short, long, every    *keyEntry
	flowMaxFocus, flowMaxBreak   *keyEntry
	flowEarn, flowMinFocus       *keyEntry
	flowLong, flowLongAfter      *keyEntry
	flowKeep, flowAway           *keyEntry
	schedTimer                   *widget.Select
	autoBreaks, autoFocus, sound *kbCheck
	userName                     *keyEntry
	tone                         *widget.Select
	toneExample                  *widget.Label
	topTask, nextTask            *kbCheck // the timer's task (FocusTakesTopTask, NextTaskOnDone)
	musicTimer                   *kbCheck
	musicWhen                    *widget.Select
	videoTimer                   *kbCheck
	videoWhen                    *widget.Select
	bgs                          *bgSettings     // background image and video (bgsettings.go)
	accent                       *accentSettings // the accent colour (accentsettings.go)
	volume                       *volumeSettings // the levels (volume.go)
	focusList                    *listPicker
	focusAction                  *widget.Select
	breaks                       *kbCheck
	between                      *kbCheck // block between sessions
	blockPage                    *kbCheck // open a page for a blocked website
	goal, streak                 *keyEntry
	password                     *noPasteEntry // empty: the password stays as it is
	removePw                     *kbButton
	requirePw, allowOv           *kbCheck
	maxOv, budget                *keyEntry
	timerStrip                   *restriction                // the timer's restriction, on Timers (restriction.go)
	restrict                     *restriction                // blocking's, on Blocking
	scrolls                      map[int]*container.Scroll   // each tab's, by its index
	fieldErr                     map[*keyEntry]*widget.Label // under each number: why it can't be saved
	openAdvanced                 func()                      // shows Protection → Advanced
	pendingHead                  fyne.CanvasObject           // over the changes waiting
	// The protection's settings one by one (Advanced): the levels set them.
	waitSec                            *keyEntry // the countdown before an unlock
	advanced                           *fyne.Container
	lead, coolOff, strictCoolOff       *keyEntry
	challengeLen, challengeMax, words  *keyEntry
	reason, nextDay, clockGuard        *kbCheck
	pending                            *fyne.Container // changes waiting, each with Cancel
	autostart, watchdog, track, checkU *kbCheck
	idle, poll                         *keyEntry
	bgName                             *widget.Label
	dim                                *keySlider
	blur                               *kbCheck
	followBg                           *kbCheck // the accent follows the background
	clock12                            *kbCheck
	miniStart                          *kbCheck // open as the mini timer (a preference, saved at once)
	subtasksDone                       *kbCheck // General: the last sub-task ticks its task off (SubtasksCompleteTask)
	clockSize                          *widget.Select
	font, notesFont, notesSize         *widget.Select
	fontKeys                           []string   // the app fonts p.font offers
	scale                              *keySlider // Appearance: Scale
	scaleLbl                           *widget.Label
	corners                            *keySlider // Appearance: Corners
	cornersLbl                         *widget.Label
	apps                               *fyne.Container

	saveBtn  *saveButton    // orange while the tab shown has unsaved changes
	revert   *kbButton      // with Save, shown on Timers and Blocking only
	base     model.Settings // the settings the form was filled in from
	loading  bool           // refresh is filling the form in
	tabs     *pageTabs
	marks    []fieldMark               // the Timers and Blocking fields, coloured while changed
	fieldTab map[fyne.CanvasObject]int // the tab of each of them
	dirty    map[int]bool              // Timers, Blocking: has changes not saved
	saved    *savedNote                // "Saved" on the tabs that save as they change
	// after waits for typing in a Tracking field to rest before saving it;
	// tests run it at once.
	after   func(time.Duration, func())
	idleGen int // bumps on each key in "Idle after": a late save does nothing
	idleErr *widget.Label

	// App and Website tracking cards (activity.go)
	sites, skipPriv, countPriv *kbCheck
	siteRows                   *fyne.Container // the top websites
	never                      []string        // sites never recorded, until saved
	neverBox                   *fyne.Container
	neverEntry                 *keyEntry
}

// musicWhenLabels name the "Music plays" choices, in order.
var musicWhenLabels = map[string]string{
	model.MusicWhenFocus:       "Only while focusing",
	model.MusicWhenFocusBreaks: "While focusing and on breaks",
	model.MusicWhenAlways:      "All the time",
}

// videoWhenLabels name the "Video plays" choices, in order.
var videoWhenLabels = map[string]string{
	model.VideoWhenNotFocus:    "Except while focusing",
	model.VideoWhenFocus:       "Only while focusing",
	model.VideoWhenFocusBreaks: "While focusing and on breaks",
}

func videoWhenOptions() []string {
	return []string{videoWhenLabels[model.VideoWhenNotFocus], videoWhenLabels[model.VideoWhenFocus], videoWhenLabels[model.VideoWhenFocusBreaks]}
}

func musicWhenOptions() []string {
	return []string{musicWhenLabels[model.MusicWhenFocus], musicWhenLabels[model.MusicWhenFocusBreaks], musicWhenLabels[model.MusicWhenAlways]}
}

// setEnabled enables or disables a select.
func setEnabled(s *widget.Select, on bool) {
	if on {
		s.Enable()
	} else {
		s.Disable()
	}
}

var categoryLabels = map[model.Category]string{model.CategoryProductive: "Productive", model.CategoryNeutral: "Neutral", model.CategoryDistracting: "Distracting"}

func newSettingsPage(u *UI) *settingsPage {
	p := &settingsPage{u: u, base: u.svc.Settings(), fieldTab: map[fyne.CanvasObject]int{}, dirty: map[int]bool{}}
	p.focus, p.short, p.long, p.every = intEntry(0), intEntry(0), intEntry(0), intEntry(0)
	p.flowMaxFocus, p.flowMaxBreak, p.flowEarn, p.flowMinFocus = intEntry(0), intEntry(0), intEntry(0), intEntry(0)
	p.flowLong, p.flowLongAfter, p.flowKeep, p.flowAway = intEntry(0), intEntry(0), intEntry(0), intEntry(0)
	p.schedTimer = widget.NewSelect(timerTabs, nil)
	p.autoBreaks = newCheck("Start breaks automatically", nil)
	p.autoFocus = newCheck("Start the next focus session on its own, a minute after a break ends", nil)
	p.sound = newCheck("Play sound cues for the timer", nil)
	p.userName = newEntry()
	p.userName.SetPlaceHolder("Optional")
	p.toneExample = widget.NewLabel("")
	p.toneExample.Wrapping = fyne.TextWrapWord
	p.toneExample.Importance = widget.LowImportance
	p.tone = widget.NewSelect(toneLabels(), func(string) { p.showToneExample() })
	p.userName.OnChanged = func(string) { p.showToneExample() }
	p.topTask = newCheck("A focus session started without a task works on the top task", nil)
	p.nextTask = newCheck("When the current task is ticked off, move on to the next one", nil)
	p.musicWhen = widget.NewSelect(musicWhenOptions(), nil)
	p.musicTimer = newCheck("Play music with the timer", func(on bool) { setEnabled(p.musicWhen, on) })
	p.videoWhen = widget.NewSelect(videoWhenOptions(), nil)
	p.videoTimer = newCheck("Play and pause the background video with the timer", func(on bool) { setEnabled(p.videoWhen, on) })
	p.bgs = newBgSettings(u)
	p.accent = newAccentSettings(u)
	p.volume = newVolumeSettings(u)
	p.focusList = newListPicker("Don't block during focus")
	p.focusAction = widget.NewSelect(actionOptions(), nil)
	p.breaks = newCheck("Keep blocking during breaks", nil)
	p.between = newCheck("Keep blocking after a break until the next session starts", nil)
	p.blockPage = newCheck("Open a page in the browser when a blocked website is tried", nil)
	p.goal, p.streak = intEntry(0), intEntry(0)
	p.password = newNoPastePassword()
	p.removePw = newDangerButton("Remove…", theme.DeleteIcon(), p.removePassword)
	p.lead, p.coolOff, p.strictCoolOff, p.waitSec = intEntry(0), intEntry(0), intEntry(0), intEntry(0)
	p.challengeLen, p.challengeMax, p.words = intEntry(0), intEntry(0), intEntry(0)
	p.reason = newCheck("Ask why, in at least", nil)
	p.nextDay = newCheck("Looser limits (pauses, Flow breaks) apply from the next day", nil)
	p.clockGuard = newCheck("Changing Windows' clock doesn't end blocks or give pauses back", nil)
	p.pending = container.NewVBox()
	p.requirePw = newCheck("Ask for the password to unlock (loosen blocking, quit, restore)", nil)
	p.allowOv = newCheck("Allow pausing blocks", nil)
	p.maxOv, p.budget = intEntry(0), intEntry(0)
	p.autostart = newCheck("Start No-Game when I sign in", nil)
	if !system.AutostartSupported() {
		p.autostart.Disable()
	}
	p.watchdog = newCheck("Restart No-Game if it is closed from Task Manager", nil)
	p.track = newCheck("Record which app is in the foreground (stays on this PC)", nil)
	p.checkU = newCheck("Check for updates at startup", nil)
	p.idle, p.poll = intEntry(0), intEntry(0)
	p.apps = container.NewVBox()

	// Save and Revert act on the tab shown.
	p.saveBtn = newSaveButton("Save settings", func() { p.saveTab(p.tabs.SelectedIndex(), func() {}) })
	save := p.saveBtn.obj
	revert := newButton("Revert", func() { p.reloadTab(p.tabs.SelectedIndex()) })
	p.revert = revert

	cueHelp := p.help("What you'll hear: a soft chime when the first focus session of a set starts; a tick in each of " +
		"a focus session's last three seconds, then a brighter chime when it ends; a soft wooden knock when a short break " +
		"ends; and on a long break, a chime one minute before the end, then a three-second countdown. " +
		"Try them with Hear a sound cue… below.")
	musicHelp := p.help("When this is on, the timer starts and pauses the music player on Home for you. Music plays " +
		"sets when: only while you focus, during focus and breaks, or all the time once you start the timer (it then keeps " +
		"playing even when the timer stops). You can still play or pause the music yourself at any moment; the timer takes " +
		"over again at its next change. The music gets quieter while a timer sound plays, so you never miss one.")
	videoHelp := p.help("When this is on and your background is a video, the timer plays and pauses the video as " +
		"sessions and breaks start and end, and when you pause, resume or stop the timer. Except while focusing keeps " +
		"the video still while you focus, so it doesn't pull your eye. Between timer changes you can still play or pause " +
		"it with the button next to the music player.")

	form := func(items ...*widget.FormItem) fyne.CanvasObject { return widget.NewForm(items...) }
	fi := widget.NewFormItem
	mk := p.mark
	// A number field: a few digits wide, what it counts and its range after
	// it, and under it why it can't be saved, if it can't.
	p.fieldErr = map[*keyEntry]*widget.Label{}
	errUnder := func(row fyne.CanvasObject, es ...*keyEntry) fyne.CanvasObject {
		l := widget.NewLabel("")
		l.Importance = widget.DangerImportance
		l.Hide()
		for _, e := range es {
			p.fieldErr[e] = l
		}
		return container.NewVBox(row, l)
	}
	unit := func(e *keyEntry, key, text string) fyne.CanvasObject {
		f := p.numberField(e)
		return errUnder(shortField(mk(e, key), withRange(text, f.lo, f.hi)), e)
	}
	pomodoro := settingsCard("Pomodoro", form(
		fi("Focus", unit(p.focus, "focus_min", "minutes")), fi("Short break", unit(p.short, "short_break_min", "minutes")),
		fi("Long break", unit(p.long, "long_break_min", "minutes")),
		fi("Long break after", unit(p.every, "long_break_every", "focus sessions")),
		fi("", mk(p.autoBreaks, "auto_start_breaks")), fi("", mk(p.autoFocus, "auto_start_focus")), fi("", mk(p.sound, "sound")),
		fi("", cueHelp), fi("", p.cuePreview()),
		fi("", mk(p.musicTimer, "music_with_timer")), fi("Music plays", shortSelect(mk(p.musicWhen, "music_when"))), fi("", musicHelp),
		fi("", mk(p.videoTimer, "video_with_timer")), fi("Video plays", shortSelect(mk(p.videoWhen, "video_when"))), fi("", videoHelp)))
	flowHelp := p.help("Flow suits long, open-ended work. Instead of counting down, focus counts up from zero, and " +
		"every few minutes of focus earns a minute of break.\n" +
		"• You can take a break once a session has run for the Break available after time. The break lasts as long " +
		"as the break time you've saved up; end it early and the rest is kept for next time.\n" +
		"• Break time you don't use runs out after the Keep break time for hours.\n" +
		"• The long break unlocks once you've focused for the Long break after time since the last one. If you end " +
		"one early, what's left is added to the next.")
	flow := settingsCard("Flow", form(
		fi("Longest session", unit(p.flowMaxFocus, "flow_max_focus_min", "minutes")),
		fi("Longest break", unit(p.flowMaxBreak, "flow_max_break_min", "minutes (the most break time you can save up)")),
		fi("Earn 1 min of break every", unit(p.flowEarn, "flow_earn_every_sec", "minutes of focus (half minutes too, like 3.5)")),
		fi("Break available after", unit(p.flowMinFocus, "flow_min_focus_min", "minutes of focus in a session")),
		fi("Long break", unit(p.flowLong, "flow_long_break_min", "minutes")),
		fi("Long break after", unit(p.flowLongAfter, "flow_long_after_min", "minutes of focus")),
		fi("Keep break time for", unit(p.flowKeep, "flow_keep_hours", "hours")),
		fi("Pause when away for", unit(p.flowAway, "flow_away_min", "minutes with no input (0 = never)")),
		fi("Schedule blocks start the", shortSelect(mk(p.schedTimer, "schedule_timer"))),
		fi("", container.NewVBox(flowHelp, container.NewHBox(u.whatsThis("flow"))))))
	taskHelp := p.help("Time is recorded for a task only while it is the current task and a Pomodoro or Flow focus " +
		"session is running. The top task is the first unfinished task in the Home list. To time a task without the " +
		"timer, use the manual timer on the Stats page.")
	current := settingsCard("Current task", form(fi("", mk(p.topTask, "focus_takes_top_task")),
		fi("", mk(p.nextTask, "next_task_on_done")), fi("", taskHelp)))
	focusBlock := settingsCard("Focus blocking", form(fi("Block list", shortSelect(mk(p.focusList.sel, "focus_block_list_id"))),
		fi("When opened", shortSelect(mk(p.focusAction, "focus_action"))), fi("", mk(p.breaks, "block_during_breaks")),
		fi("", mk(p.between, "block_between_sessions")), fi("", mk(p.blockPage, "block_page")),
		fi("", p.help("With Keep blocking after a break on, the apps and websites a focus session blocked stay blocked "+
			"after a short break until the next session starts, or until you choose Done for now (which needs the same "+
			"unlock as stopping a session). A long break ends the set, so blocking stops after it."))))
	notify := settingsCard("Notifications", form(
		fi("Your name", container.NewHBox(container.NewGridWrap(fyne.NewSize(250, 36), mk(p.userName, "user_name")))),
		fi("Tone", shortSelect(mk(p.tone, "notify_tone"))),
		fi("", p.toneExample),
		fi("", p.help("Notifications tell you when a session or a break ends. They use your name if you enter one, "+
			"mention the task you worked on, and mark milestones: your first session of the day, reaching your daily goal, "+
			"keeping your streak and a new best streak. The tone sets how they sound: Calm is gentle, Encouraging cheers "+
			"you on, and Minimal sticks to the facts. The example above shows one."))))
	goals := settingsCard("Goals", form(fi("Daily focus goal", unit(p.goal, "daily_goal_min", "minutes")),
		fi("A streak day needs", unit(p.streak, "streak_min_min", "minutes of focus"))))
	pwHelp := p.help("The password is a speed bump, not real security: it's stored as plain text on this computer. " +
		"It's never shown here. To change it, type a new one; leave the field empty to keep the current one. " +
		"Pasting is turned off, so it has to be typed.")
	unlockHelp := p.help("How hard it is to loosen blocking is set by the Blocking restriction at the top of this tab. " +
		"On top of that, a block is protected while it is running, paused or about to start: if you weaken it, or the list " +
		"it uses, the change waits a while before it takes effect, and you can cancel it until then. A strict block can't " +
		"be weakened at all while it's protected; at other times, changes to it wait longer, as a password change does.")
	advancedHelp := p.help("The restriction levels above fill these in for you. Changing any of them here switches " +
		"the level to Custom. Making one easier needs an unlock, just like lowering the level, and then applies at once.")
	p.advanced = container.NewVBox(form(
		fi("", advancedHelp),
		fi("Countdown before an unlock", unit(p.waitSec, "wait_sec", "seconds (0 = none)")),
		fi("Characters to type", errUnder(container.NewHBox(container.NewGridWrap(fyne.NewSize(80, 36), mk(p.challengeLen, "challenge_len")),
			widget.NewLabel("at first (0–200), up to"), container.NewGridWrap(fyne.NewSize(80, 36), mk(p.challengeMax, "challenge_max_len")),
			widget.NewLabel("(0–300, 0 = none)")), p.challengeLen, p.challengeMax)),
		fi("", errUnder(container.NewHBox(mk(p.reason, "require_reason"), container.NewGridWrap(fyne.NewSize(80, 36), mk(p.words, "reason_min_words")),
			widget.NewLabel("words (1–20)")), p.words)),
		fi("Protect blocks starting within", unit(p.lead, "protect_lead_min", "minutes")),
		fi("Weakening a protected block waits", unit(p.coolOff, "cool_off_min", "minutes")),
		fi("Changes to strict blocks and protection wait", unit(p.strictCoolOff, "strict_cool_off_min", "minutes")),
		fi("", mk(p.nextDay, "limits_next_day")),
		fi("", mk(p.clockGuard, "clock_guard"))))
	p.advanced.Hide()
	var blocking *fyne.Container // laid out again as Advanced opens and closes
	var advBtn *kbButton
	p.openAdvanced = func() {
		if !p.advanced.Visible() {
			advBtn.OnTapped()
		}
	}
	advBtn = newButtonWithIcon("Advanced", iconChevDown, func() {
		if p.advanced.Visible() {
			p.advanced.Hide()
			advBtn.SetIcon(iconChevDown)
		} else {
			p.advanced.Show()
			advBtn.SetIcon(iconChevUp)
		}
		blocking.Refresh()
	})
	advBtn.Importance = widget.LowImportance
	advBtn.IconPlacement = widget.ButtonIconTrailingText
	pendingHead := widget.NewLabelWithStyle("Waiting to take effect", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	p.pendingHead = pendingHead
	protection := settingsCard("Protection", container.NewVBox(form(
		fi("Password", container.NewBorder(nil, nil, nil, p.removePw, mk(p.password, "password"))), fi("", mk(p.requirePw, "require_password")), fi("", pwHelp),
		fi("", mk(p.allowOv, "allow_overrides")), fi("Longest pause", unit(p.maxOv, "max_override_min", "minutes")),
		fi("Pauses per day", unit(p.budget, "daily_override_budget", "(0 = no limit)")),
		fi("", unlockHelp)),
		container.NewHBox(advBtn), p.advanced,
		container.NewHBox(pendingHead, u.whatsThis("waiting")), p.pending))
	sys := settingsCard("System", form(fi("", mk(p.autostart, "autostart")), fi("", mk(p.watchdog, "watchdog")),
		fi("Check apps every", unit(p.poll, "poll_seconds", "seconds"))))

	// Appearance changes apply immediately (no need to press Save).
	p.bgName = widget.NewLabel("")
	p.bgName.Truncation = fyne.TextTruncateEllipsis
	pickBg := newButtonWithIcon("Choose image…", theme.FileImageIcon(), u.chooseBackground)
	resetBg := newButton("Use gradient", func() { showErr(u.w, u.svc.ClearBackground()) })
	p.dim = newKeySlider(0, 80)
	p.dim.Step = 5
	p.dim.OnChanged = func(v float64) { // live preview
		st := u.svc.Settings()
		st.BackgroundDim = int(v)
		u.bg.apply(st)
	}
	p.dim.OnChangeEnded = func(v float64) { p.saveAppearance(func(st *model.Settings) { st.BackgroundDim = int(v) }) }
	// Scale shows its value while dragged and applies once let go: drawn
	// bigger or smaller under the pointer, the slider would move away.
	p.scaleLbl = widget.NewLabel("")
	p.scale = newKeySlider(model.UIScaleMin, model.UIScaleMax)
	p.scale.Step = model.UIScaleStep
	p.scale.OnChanged = func(v float64) { p.scaleLbl.SetText(fmt.Sprintf("%d%%", int(v))) }
	p.scale.OnChangeEnded = func(v float64) {
		if pct := int(v); pct != u.svc.Settings().UIScale {
			p.saveAppearance(func(st *model.Settings) { st.UIScale = pct })
		}
	}
	// Corners, as Scale, shows its value while dragged and applies once
	// let go: redrawing everything mid-drag would end the drag.
	p.cornersLbl = widget.NewLabel("")
	p.corners = newKeySlider(0, model.CornersMax)
	p.corners.Step = model.CornersStep
	p.corners.OnChanged = func(v float64) { p.cornersLbl.SetText(fmt.Sprintf("%d%%", int(v))) }
	p.corners.OnChangeEnded = func(v float64) {
		if pct := int(v); pct != u.svc.Settings().Corners {
			p.saveAppearance(func(st *model.Settings) { st.Corners = pct })
		}
	}
	p.miniStart = newCheck("Open as the mini timer", func(on bool) {
		if !p.loading {
			showErr(u.w, u.svc.SavePref(miniStartPref, on))
		}
	})
	p.subtasksDone = newCheck("Complete a task when all its sub-tasks are ticked", func(on bool) {
		p.saveAppearance(func(st *model.Settings) { st.SubtasksCompleteTask = on })
	})
	p.clock12 = newCheck("12-hour clock", func(on bool) {
		p.saveAppearance(func(st *model.Settings) { st.Clock12h = on })
	})
	p.clockSize = widget.NewSelect([]string{"Small", "Medium", "Large"}, func(sel string) {
		for size, l := range clockSizes {
			if l == sel && size != u.svc.Settings().ClockSize {
				p.saveAppearance(func(st *model.Settings) { st.ClockSize = size })
			}
		}
	})
	var fontLabels []string
	fontLabels, p.fontKeys = appFontLabels()
	p.font = widget.NewSelect(fontLabels, func(string) {
		if f := p.fontKeys[max(p.font.SelectedIndex(), 0)]; f != u.svc.Settings().Font {
			p.saveAppearance(func(st *model.Settings) { st.Font = f })
		}
	})
	var nfLabels, nsLabels []string
	for _, f := range model.NotesFonts {
		nfLabels = append(nfLabels, notesFontLabels[f])
	}
	for _, n := range model.NotesTextSizes {
		nsLabels = append(nsLabels, notesSizeLabels[n])
	}
	p.notesFont = widget.NewSelect(nfLabels, func(string) {
		if f := model.NotesFonts[max(p.notesFont.SelectedIndex(), 0)]; f != u.svc.Settings().NotesFont {
			p.saveAppearance(func(st *model.Settings) { st.NotesFont = f })
		}
	})
	p.notesSize = widget.NewSelect(nsLabels, func(string) {
		if n := model.NotesTextSizes[max(p.notesSize.SelectedIndex(), 0)]; n != u.svc.Settings().NotesTextSize {
			p.saveAppearance(func(st *model.Settings) { st.NotesTextSize = n })
		}
	})
	p.followBg = newCheck("Match the background whenever it changes", func(on bool) {
		p.saveAppearance(func(st *model.Settings) { st.AccentFollowsBackground = on })
		if on && !p.loading {
			p.accent.follow() // the background now, too
		}
	})
	p.blur = newCheck("Frosted-glass panels (blur what's behind them)", func(on bool) {
		p.saveAppearance(func(st *model.Settings) { st.GlassBlur = on })
	})
	bgHelp := p.help("Use a PNG, JPEG, WebP, GIF or BMP picture. You can also drag an image file onto the window.")
	resetLayout := newButtonWithIcon("Reset panel positions", theme.ViewRestoreIcon(), func() {
		u.dash.resetLayout()
		u.showPage(pageDash)
	})
	layoutHelp := p.help("Move a Home panel by dragging its background or the dots along its top, and resize it from any corner. You can also click a panel and nudge it with the arrow keys. To stop accidental changes, use More → Lock in the dock.")
	// Appearance is three panels, each one kind of setting (uniform
	// connectedness): colour and background, size and text, layout.
	appearanceForm := widget.NewForm(append([]*widget.FormItem{
		fi("Accent colour", p.accent.obj),
		fi("", p.followBg),
		fi("", p.accent.help()),
		fi("Image", container.NewBorder(nil, nil, nil, container.NewHBox(pickBg, resetBg), p.bgName)),
		fi("", bgHelp)}, append(p.bgs.items(),
		fi("Darken background", p.dim),
		fi("", p.blur))...)...)
	p.bgs.attach(appearanceForm)
	appearance := settingsCard("Colour & background", appearanceForm)
	sizeText := settingsCard("Size & text", form(
		fi("Scale", container.NewBorder(nil, nil, nil, p.scaleLbl, p.scale)),
		fi("", p.help(fmt.Sprintf("Makes everything in No-Game bigger or smaller, like Windows' own Scale setting. %d%% is the standard size; smaller fits more in the window, larger is easier to read.", model.UIScaleStd))),
		fi("Corners", container.NewBorder(nil, nil, nil, p.cornersLbl, p.corners)),
		fi("", p.help(fmt.Sprintf("How round the corners of panels, buttons, fields and tiles are. 0%% makes them square, %d%% is the standard look, and higher makes them rounder. Round buttons stay round.", model.CornersStd))),
		fi("Font", shortSelect(p.font)),
		fi("Notes", container.NewHBox(container.NewGridWrap(fyne.NewSize(220, 36), p.notesFont),
			container.NewGridWrap(fyne.NewSize(140, 36), p.notesSize))),
		fi("", p.help("Font sets the typeface of No-Game's text; headings and the large numbers keep their own. Atkinson Hyperlegible "+
			"is designed so that look-alike characters, such as I, l and 1 or O and 0, are easy to tell apart. Notes, on the "+
			"Notes page and on Home, can have their own font and text size: PT Serif reads like a printed book.")),
		fi("Clock", container.NewHBox(p.clock12, container.NewGridWrap(fyne.NewSize(140, 36), p.clockSize)))))
	layoutCard := settingsCard("Layout", form(
		fi("Dashboard", container.NewVBox(container.NewHBox(resetLayout), layoutHelp)),
		fi("Mini timer", container.NewVBox(p.miniStart, p.help("The mini timer is a small window with only the timer: "+
			"what it's doing, the time, and Start or Pause, Stop, in Flow a button that takes a break once you've earned one and a button that plays and pauses your music (once you've added some). At its top right, one button minimizes it (bring it back from the taskbar or the tray icon's Mini timer) and one goes back to No-Game. It's slightly see-through "+
			"(solid while your mouse is over it) and stays on top of other windows, so you can drag it to a corner while you work, and it opens where you last left it. When it has the keyboard, Space starts or pauses the timer, M plays or pauses the music and Esc brings No-Game back. Open it from "+
			"More on Home, from the tray icon, or with Ctrl+M; tick this to have No-Game open as the mini timer.")))))
	volume := settingsCard("Volume", p.volume.obj)

	appTrack := settingsCard("App tracking", p.buildAppTracking())
	webTrack := settingsCard("Website tracking", p.buildWebTracking())
	devices := settingsCard("Phones", p.buildPhone())
	phoneTrack := settingsCard("Phone app tracking", p.phone.buildTracking())

	dir, _ := system.DataDir()
	importBtn := newButtonWithIcon("Import from No-Game-Python…", theme.UploadIcon(), p.importPython)
	updBtn := newButtonWithIcon("Check for updates", theme.ViewRefreshIcon(), func() { p.checkUpdates(true) })
	ver := widget.NewLabel("Version " + u.version + " · data in " + dir)
	ver.Importance = widget.LowImportance
	ver.Wrapping = fyne.TextWrapWord
	backupBtn := newButtonWithIcon("Back up…", theme.DocumentSaveIcon(), p.backup)
	restoreBtn := newButtonWithIcon("Restore…", theme.HistoryIcon(), p.restore)
	backupHelp := p.help("A backup saves all your data in one .zip file: tasks and their history, block lists, schedules, settings, music and your background. Restoring a backup replaces everything currently in No-Game with what's in the file, then restarts the app; your current data is kept in a before-restore folder until the next restore.")
	dataRows := []fyne.CanvasObject{container.NewHBox(backupBtn, restoreBtn), backupHelp}
	if !update.ByStore() { // the Store updates its own installs
		dataRows = append(dataRows, container.NewHBox(updBtn), p.checkU)
	}
	data := settingsCard("Data", container.NewVBox(append(dataRows, ver)...))
	// Rarely needed, so last (Pareto): bringing data over once.
	advanced := settingsCard("Advanced", container.NewVBox(container.NewHBox(importBtn),
		p.help("Brings your schedules, block lists and override password over from No-Game-Python's settings file (.json). It replaces the lists and schedules here, so it asks for the unlock first.")))

	general := container.NewVBox(settingsCard("Tasks", form(fi("", p.subtasksDone),
		fi("", p.help("Sub-tasks break a task into smaller parts. Add one with the small + on a task, on Home or on "+
			"the Tasks page. With this on, ticking a task's last open sub-task ticks the task off as well; "+
			"with it off, the task stays to do until you tick it yourself. The phone has its own setting.")))), volume)
	looks := container.NewVBox(appearance, sizeText, layoutCard)
	p.bgs.relayout = looks.Refresh // the background rows can change height
	// Each restriction at the top of its tab.
	p.timerStrip, p.restrict = newRestriction(p, timerKind), newRestriction(p, blockingKind)
	timers := container.NewVBox(p.timerStrip.obj, pomodoro, flow, current, goals, notify)
	blocking = container.NewVBox(p.restrict.obj, focusBlock, protection, sys)
	relayout := func(tab int, c *fyne.Container) func() {
		return func() {
			if p.tabs != nil && p.tabs.SelectedIndex() == tab { // a tab is laid out as it is shown
				c.Refresh()
			}
		}
	}
	p.timerStrip.relayout, p.restrict.relayout = relayout(tabTimers, timers), relayout(tabBlocking, blocking)
	p.scrolls = map[int]*container.Scroll{}
	tab := func(i int, name string, icon fyne.Resource, content fyne.CanvasObject) *container.TabItem {
		g := scrollGutter(content)
		p.scrolls[i] = g.(*fyne.Container).Objects[0].(*container.Scroll)
		return container.NewTabItemWithIcon(name, icon, g)
	}
	p.tabs = newPageTabs(
		tab(tabTimers, formTitles[tabTimers], iconBreak, timers),
		tab(tabBlocking, formTitles[tabBlocking], theme.VisibilityOffIcon(), blocking),
		tab(tabGeneral, "General", theme.SettingsIcon(), general),
		tab(tabAppearance, "Appearance", theme.ColorPaletteIcon(), looks),
		tab(tabTracking, "Tracking & data", theme.StorageIcon(), container.NewVBox(appTrack, webTrack, phoneTrack, data, advanced)),
		tab(tabDevices, "Devices", iconDevices, container.NewVBox(devices)),
		tab(tabInstructions, "Instructions", theme.HelpIcon(), u.buildInstructions()),
		tab(tabAttributions, "Attributions", theme.InfoIcon(), buildAttributions()),
	)
	p.tabs.SelectIndex(p.lastTab())
	p.tabs.OnSelected = func(*container.TabItem) {
		p.showActions()
		showErr(u.w, u.svc.SavePref("settings.tabName", tabNames[p.tabs.SelectedIndex()]))
	}
	p.saved = newSavedNote()
	p.saved.row = container.New(keepRow{}, p.saved.obj, revert, save)
	// Settings keeps further in from the panel's sides than other pages.
	p.root = container.New(layout.NewCustomPaddedLayout(0, 0, settingsMargin, settingsMargin),
		u.newPageFrame("Settings", "", container.NewHBox(p.saved.row, u.helpButton("settings"), u.closeButton()), p.tabs.obj))
	p.showActions()
	p.watchForChanges()
	p.watchTracking()
	return p
}

// lastTab is the tab Settings was last left on: by name, or by its place
// as it was saved before Timers and Blocking were apart.
func (p *settingsPage) lastTab() int {
	var name string
	if p.u.svc.LoadPref("settings.tabName", &name) {
		for i, n := range tabNames {
			if n == name {
				return i
			}
		}
		return tabAppearance
	}
	var old int
	if p.u.svc.LoadPref("settings.tab", &old) && old >= 0 && old < len(oldTabs) {
		return oldTabs[old]
	}
	return tabAppearance
}

// showActions shows Save and Revert on Timers and Blocking, the tabs that
// wait for them, Save orange while the tab shown has changes.
func (p *settingsPage) showActions() {
	sel := p.tabs.SelectedIndex()
	for _, o := range []fyne.CanvasObject{p.revert, p.saveBtn.obj} {
		if isFormTab(sel) {
			o.Show()
		} else {
			o.Hide()
		}
	}
	p.saveBtn.setDirty(p.dirty[sel])
	p.saved.set(false) // laid out again: the header's buttons changed
}

// settingsSaved shows "Saved" when a change on a tab that saves as it
// changes is saved.
func (p *settingsPage) settingsSaved() {
	if !isFormTab(p.tabs.SelectedIndex()) {
		p.saved.show()
	}
}

// unsaved reports whether Timers or Blocking has changes not saved.
func (p *settingsPage) unsaved() bool { return p.dirty[tabTimers] || p.dirty[tabBlocking] }

func (p *settingsPage) content() fyne.CanvasObject { return p.root }

// refreshAppearance shows the current background. It runs on every
// settings change, since appearance applies without pressing Save.
func (p *settingsPage) refreshAppearance() {
	st := p.u.svc.Settings()
	switch name := p.u.svc.BuiltinBackgroundName(st.BackgroundImage); {
	case st.BackgroundImage == "":
		p.bgName.SetText("Built-in gradient")
	case name != "":
		p.bgName.SetText(name + " (comes with No-Game)")
	default:
		p.bgName.SetText("Your image")
	}
	p.bgs.refresh()
	p.accent.refresh()
	p.volume.refresh()
	p.dim.Value = float64(st.BackgroundDim)
	p.dim.Refresh()
	p.scale.Value = float64(st.UIScale)
	p.scale.Refresh()
	p.scaleLbl.SetText(fmt.Sprintf("%d%%", st.UIScale))
	p.corners.Value = float64(st.Corners)
	p.corners.Refresh()
	p.cornersLbl.SetText(fmt.Sprintf("%d%%", st.Corners))
	bcb := p.blur.OnChanged
	p.blur.OnChanged = nil
	p.blur.SetChecked(st.GlassBlur)
	p.blur.OnChanged = bcb
	ccb := p.clock12.OnChanged
	p.clock12.OnChanged = nil
	p.clock12.SetChecked(st.Clock12h)
	subCb := p.subtasksDone.OnChanged
	p.subtasksDone.OnChanged = nil
	p.subtasksDone.SetChecked(st.SubtasksCompleteTask)
	p.subtasksDone.OnChanged = subCb
	var mini bool
	p.u.svc.LoadPref(miniStartPref, &mini)
	p.miniStart.SetChecked(mini)
	p.clock12.OnChanged = ccb
	fcb := p.followBg.OnChanged
	p.followBg.OnChanged = nil
	p.followBg.SetChecked(st.AccentFollowsBackground)
	p.followBg.OnChanged = fcb
	scb := p.clockSize.OnChanged
	p.clockSize.OnChanged = nil
	p.clockSize.SetSelected(clockSizes[st.ClockSize])
	p.clockSize.OnChanged = scb
	for _, sel := range []struct {
		s *widget.Select
		i int
	}{{p.font, max(slices.Index(p.fontKeys, st.Font), 0)}, {p.notesFont, max(slices.Index(model.NotesFonts, st.NotesFont), 0)},
		{p.notesSize, max(slices.Index(model.NotesTextSizes, st.NotesTextSize), 0)}} {
		cb := sel.s.OnChanged
		sel.s.OnChanged = nil
		sel.s.SetSelectedIndex(sel.i)
		sel.s.OnChanged = cb
	}
}

// refresh shows the saved settings, but on a tab with changes not saved
// yet: coming back to the page, reopening the window or a change made
// elsewhere must not throw them away. Appearance (saved as it changes)
// and the recorded apps and websites are shown either way.
func (p *settingsPage) refresh() {
	if p.phone != nil {
		p.phone.refresh()
	}
	if !p.unsaved() {
		p.reload()
		return
	}
	for _, t := range formTabs {
		if !p.dirty[t] {
			p.reloadTab(t)
		}
	}
	p.focusList.load(p.u.svc.BlockLists(), p.focusList.selected()) // lists may have been added or renamed
	p.refreshAppearance()
	p.refreshPending()
	p.refreshActivity() // saved as they change
	p.checkDirty()      // a change made elsewhere may match the form now
}

// waitShown is the countdown the form shows for st: none but at Wait
// and Custom.
func waitShown(st model.Settings) int { return int(st.UnlockWait() / time.Second) }

// reload fills the form in from the saved settings, dropping any changes.
func (p *settingsPage) reload() {
	p.loading = true
	defer func() {
		p.loading = false
		p.checkDirty() // filled in from the saved settings: nothing to save
	}()
	st := p.u.svc.Settings()
	p.base = st
	p.fillTimers(st)
	p.fillBlocking(st)
	p.refreshAppearance()
	p.refreshActivity()
}

// reloadTab fills tab t in from the saved settings, dropping its changes
// (Revert); the other tab's stay.
func (p *settingsPage) reloadTab(t int) {
	if !isFormTab(t) {
		return
	}
	p.loading = true
	defer func() {
		p.loading = false
		p.checkDirty()
	}()
	st := p.u.svc.Settings()
	p.base = withEdits(p.base, p.base, st, func(k string) bool { return formTabOf(k) == t })
	if t == tabTimers {
		p.fillTimers(st)
	} else {
		p.fillBlocking(st)
	}
}

// fillTimers fills the Timers fields in from st.
func (p *settingsPage) fillTimers(st model.Settings) {
	set := func(e *keyEntry, v int) { e.SetText(fmt.Sprint(v)) }
	set(p.focus, st.FocusMin)
	set(p.short, st.ShortBreakMin)
	set(p.long, st.LongBreakMin)
	set(p.every, st.LongBreakEvery)
	set(p.flowMaxFocus, st.FlowMaxFocusMin)
	set(p.flowMaxBreak, st.FlowMaxBreakMin)
	p.flowEarn.SetText(halfMinField(st.FlowEarnEverySec))
	set(p.flowMinFocus, st.FlowMinFocusMin)
	set(p.flowLong, st.FlowLongBreakMin)
	set(p.flowLongAfter, st.FlowLongAfterMin)
	set(p.flowKeep, st.FlowKeepHours)
	set(p.flowAway, st.FlowAwayMin)
	p.schedTimer.SetSelected(timerTabs[map[bool]int{false: 0, true: 1}[st.ScheduleTimer == model.TimerFlow]])
	p.userName.SetText(st.UserName)
	p.tone.SetSelectedIndex(max(slices.Index(model.Tones, st.NotifyTone), 0))
	p.autoBreaks.SetChecked(st.AutoStartBreaks)
	p.autoFocus.SetChecked(st.AutoStartFocus)
	p.topTask.SetChecked(st.FocusTakesTopTask)
	p.nextTask.SetChecked(st.NextTaskOnDone)
	p.sound.SetChecked(st.Sound)
	p.musicTimer.SetChecked(st.MusicWithTimer)
	p.musicWhen.SetSelected(musicWhenLabels[st.MusicWhen])
	setEnabled(p.musicWhen, st.MusicWithTimer)
	p.videoTimer.SetChecked(st.VideoWithTimer)
	p.videoWhen.SetSelected(videoWhenLabels[st.VideoWhen])
	setEnabled(p.videoWhen, st.VideoWithTimer)
	set(p.goal, st.DailyGoalMin)
	set(p.streak, st.StreakMinMin)
}

// fillBlocking fills the Blocking fields in from st.
func (p *settingsPage) fillBlocking(st model.Settings) {
	set := func(e *keyEntry, v int) { e.SetText(fmt.Sprint(v)) }
	p.focusList.load(p.u.svc.BlockLists(), st.FocusBlockListID)
	p.focusAction.SetSelected(actionLabels[st.FocusAction])
	p.breaks.SetChecked(st.BlockDuringBreaks)
	p.between.SetChecked(st.BlockBetweenSessions)
	p.blockPage.SetChecked(st.BlockPage)
	p.password.SetText("")
	if st.Password != "" {
		p.password.SetPlaceHolder("Set: type a new one to change it")
		p.removePw.Show()
	} else {
		p.password.SetPlaceHolder("No password")
		p.removePw.Hide()
	}
	p.requirePw.SetChecked(st.RequirePassword)
	set(p.waitSec, waitShown(st))
	set(p.lead, st.ProtectLeadMin)
	set(p.coolOff, st.CoolOffMin)
	set(p.strictCoolOff, st.StrictCoolOffMin)
	set(p.challengeLen, st.ChallengeLen)
	set(p.challengeMax, st.ChallengeMaxLen)
	set(p.words, st.ReasonMinWords)
	p.reason.SetChecked(st.RequireReason)
	p.nextDay.SetChecked(st.LimitsNextDay)
	p.clockGuard.SetChecked(st.ClockGuard)
	p.refreshPending()
	p.allowOv.SetChecked(st.AllowOverrides)
	set(p.maxOv, st.MaxOverrideMin)
	set(p.budget, st.DailyOverrideBudget)
	p.autostart.SetChecked(st.Autostart)
	p.watchdog.SetChecked(st.Watchdog)
	set(p.poll, st.PollSeconds)
}

// collect is the settings with the form's changes, on both tabs: those it
// shows differently from when it was filled in (base), on the settings as
// they are now. A setting changed meanwhile (a change that waited coming
// due, the timer's arrows) is kept unless the form changed it too.
func (p *settingsPage) collect() model.Settings {
	return withEdits(p.u.svc.Settings(), p.base, p.formOnto(p.base), nil)
}

// collectTab is the settings with tab t's changes only.
func (p *settingsPage) collectTab(t int) model.Settings {
	return withEdits(p.u.svc.Settings(), p.base, p.formOnto(p.base), func(k string) bool { return formTabOf(k) == t })
}

// withEdits is cur with each setting that form has differently from base,
// of those keep allows (nil: all).
func withEdits(cur, base, form model.Settings, keep func(key string) bool) model.Settings {
	c, b, f := settingsJSON(cur), settingsJSON(base), settingsJSON(form)
	for k, v := range f {
		if string(v) != string(b[k]) && (keep == nil || keep(k)) {
			c[k] = v
		}
	}
	out := cur
	if raw, err := json.Marshal(c); err == nil {
		var merged model.Settings
		if json.Unmarshal(raw, &merged) == nil {
			out = merged
		}
	}
	return out
}

// formOnto is st with the values the form shows.
func (p *settingsPage) formOnto(st model.Settings) model.Settings {
	st.FocusMin = atoi(p.focus.Text, st.FocusMin)
	st.ShortBreakMin = atoi(p.short.Text, st.ShortBreakMin)
	st.LongBreakMin = atoi(p.long.Text, st.LongBreakMin)
	st.LongBreakEvery = atoi(p.every.Text, st.LongBreakEvery)
	st.FlowMaxFocusMin = atoi(p.flowMaxFocus.Text, st.FlowMaxFocusMin)
	st.FlowMaxBreakMin = atoi(p.flowMaxBreak.Text, st.FlowMaxBreakMin)
	if sec, ok := halfMinSec(p.flowEarn.Text); ok {
		st.FlowEarnEverySec = sec
	}
	st.FlowMinFocusMin = atoi(p.flowMinFocus.Text, st.FlowMinFocusMin)
	st.FlowLongBreakMin = atoi(p.flowLong.Text, st.FlowLongBreakMin)
	st.FlowLongAfterMin = atoi(p.flowLongAfter.Text, st.FlowLongAfterMin)
	st.FlowKeepHours = atoi(p.flowKeep.Text, st.FlowKeepHours)
	st.FlowAwayMin = atoi(p.flowAway.Text, st.FlowAwayMin)
	st.UserName = strings.TrimSpace(p.userName.Text)
	if i := p.tone.SelectedIndex(); i >= 0 {
		st.NotifyTone = model.Tones[i]
	}
	st.ScheduleTimer = model.TimerPomodoro
	if p.schedTimer.Selected == timerTabs[1] {
		st.ScheduleTimer = model.TimerFlow
	}
	st.AutoStartBreaks, st.AutoStartFocus, st.Sound = p.autoBreaks.Checked, p.autoFocus.Checked, p.sound.Checked
	st.FocusTakesTopTask, st.NextTaskOnDone = p.topTask.Checked, p.nextTask.Checked
	st.MusicWithTimer = p.musicTimer.Checked
	st.VideoWithTimer = p.videoTimer.Checked
	for k, l := range videoWhenLabels {
		if l == p.videoWhen.Selected {
			st.VideoWhen = k
		}
	}
	for k, l := range musicWhenLabels {
		if l == p.musicWhen.Selected {
			st.MusicWhen = k
		}
	}
	st.FocusBlockListID = p.focusList.selected()
	st.FocusAction = actionFromLabel(p.focusAction.Selected)
	st.BlockDuringBreaks = p.breaks.Checked
	st.BlockBetweenSessions = p.between.Checked
	st.BlockPage = p.blockPage.Checked
	st.DailyGoalMin = atoi(p.goal.Text, st.DailyGoalMin)
	st.StreakMinMin = atoi(p.streak.Text, st.StreakMinMin)
	if p.password.Text != "" { // empty keeps it
		st.Password = p.password.Text
	}
	st.RequirePassword, st.AllowOverrides = p.requirePw.Checked, p.allowOv.Checked
	st.ProtectLeadMin = atoi(p.lead.Text, st.ProtectLeadMin)
	st.CoolOffMin = atoi(p.coolOff.Text, st.CoolOffMin)
	st.StrictCoolOffMin = atoi(p.strictCoolOff.Text, st.StrictCoolOffMin)
	st.ChallengeLen = atoi(p.challengeLen.Text, st.ChallengeLen)
	st.ChallengeMaxLen = atoi(p.challengeMax.Text, st.ChallengeMaxLen)
	st.ReasonMinWords = atoi(p.words.Text, st.ReasonMinWords)
	st.RequireReason, st.LimitsNextDay, st.ClockGuard = p.reason.Checked, p.nextDay.Checked, p.clockGuard.Checked
	// Set one by one, they are no longer a level's: Custom, with the
	// countdown typed (a level's countdown is Wait's own).
	wait := atoi(p.waitSec.Text, waitShown(st))
	if l := st.ProtectionLevel; l != model.LevelCustom && (!st.Fits(l) ||
		(l == model.LevelWait && wait < model.WaitSecMin) || (l != model.LevelWait && wait != waitShown(st))) {
		st.ProtectionLevel = model.LevelCustom
	}
	if l := st.ProtectionLevel; l == model.LevelWait || l == model.LevelCustom {
		st.WaitSec = wait
	}
	st.MaxOverrideMin = atoi(p.maxOv.Text, st.MaxOverrideMin)
	st.DailyOverrideBudget = atoi(p.budget.Text, st.DailyOverrideBudget)
	st.Autostart, st.Watchdog = p.autostart.Checked, p.watchdog.Checked
	st.PollSeconds = atoi(p.poll.Text, st.PollSeconds)
	return st
}

// watchForChanges makes every field that waits for Save settings check
// whether the form now differs from what is saved.
func (p *settingsPage) watchForChanges() {
	fields := []*widget.Entry{&p.password.Entry, &p.userName.Entry}
	for _, e := range []*keyEntry{p.focus, p.short, p.long, p.every, p.flowMaxFocus, p.flowMaxBreak, p.flowEarn,
		p.flowMinFocus, p.flowLong, p.flowLongAfter, p.flowKeep, p.flowAway, p.goal, p.streak, p.maxOv, p.budget,
		p.poll, p.waitSec, p.lead, p.coolOff, p.strictCoolOff, p.challengeLen, p.challengeMax, p.words} {
		fields = append(fields, &e.Entry)
	}
	for _, e := range fields {
		e := e
		prev := e.OnChanged
		e.OnChanged = func(s string) {
			if prev != nil {
				prev(s)
			}
			p.checkDirty()
		}
	}
	for _, f := range p.numberFields() {
		f := f
		prev := f.e.OnChanged
		f.e.OnChanged = func(s string) {
			prev(s)
			p.checkNumber(f)
		}
	}
	for _, c := range []*kbCheck{p.autoBreaks, p.autoFocus, p.topTask, p.nextTask, p.sound, p.musicTimer, p.videoTimer, p.breaks, p.between, p.blockPage, p.requirePw, p.allowOv,
		p.autostart, p.watchdog, p.reason, p.nextDay, p.clockGuard} {
		c := c
		prev := c.OnChanged
		c.OnChanged = func(on bool) {
			if prev != nil {
				prev(on)
			}
			p.checkDirty()
		}
	}
	for _, sel := range []*widget.Select{p.focusList.sel, p.focusAction, p.musicWhen, p.videoWhen, p.schedTimer, p.tone} {
		sel := sel
		prev := sel.OnChanged
		sel.OnChanged = func(v string) {
			if prev != nil {
				prev(v)
			}
			p.checkDirty()
		}
	}
}

// checkDirty turns the Save button orange when the form differs from the
// saved settings, and back when it doesn't. The form is compared as typed:
// a value out of range (Focus 300) is a change too, not the default it
// would be replaced with.
func (p *settingsPage) checkDirty() {
	if p.loading || p.saveBtn == nil {
		return
	}
	saved := p.u.svc.Settings()
	for _, t := range formTabs {
		p.dirty[t] = !reflect.DeepEqual(p.collectTab(t), saved) || p.validateTab(t) != nil
	}
	if p.tabs != nil {
		p.saveBtn.setDirty(p.dirty[p.tabs.SelectedIndex()])
	}
	p.showChanges()
}

// numberField is a number on the form, with its name and the values
// model.Settings.Sanitize keeps. A half one is minutes in half minutes
// (3.5), lo and hi whole minutes.
type numberField struct {
	e      *keyEntry
	name   string
	lo, hi int
	half   bool
}

func (p *settingsPage) numberFields() []numberField {
	return []numberField{
		{p.focus, "Focus", 1, 240, false}, {p.short, "Short break", 1, 60, false}, {p.long, "Long break", 1, 120, false},
		{p.every, "Long break after", 1, 12, false},
		{p.flowMaxFocus, "Longest session", 5, 480, false}, {p.flowMaxBreak, "Longest break", 1, 120, false},
		{p.flowEarn, "Earn 1 min of break every", model.FlowEarnMinSec / 60, model.FlowEarnMaxSec / 60, true},
		{p.flowMinFocus, "Break available after", 0, 120, false},
		{p.flowLong, "Long break", 1, 120, false}, {p.flowLongAfter, "Long break after", 5, 24 * 60, false},
		{p.flowKeep, "Keep break time for", 1, 48, false}, {p.flowAway, "Pause when away for", 0, 120, false},
		{p.goal, "Daily focus goal", 0, 24 * 60, false},
		{p.streak, "A streak day needs", 1, 24 * 60, false}, {p.maxOv, "Longest pause", 1, 24 * 60, false},
		{p.budget, "Pauses per day", 0, 100, false}, {p.poll, "Check apps every", 1, 10, false},
		{p.waitSec, "Countdown before an unlock", 0, model.WaitSecMax, false},
		{p.lead, "Protect blocks starting within", 0, 24 * 60, false}, {p.coolOff, "Weakening a protected block waits", 0, 24 * 60, false},
		{p.strictCoolOff, "Changes to strict blocks and protection wait", 0, 7 * 24 * 60, false},
		{p.challengeLen, "Characters to type", 0, 200, false}, {p.challengeMax, "Up to", 0, 300, false},
		{p.words, "Words in the reason", 1, 20, false},
	}
}

// numberField is e's entry in numberFields.
func (p *settingsPage) numberField(e *keyEntry) numberField {
	for _, f := range p.numberFields() {
		if f.e == e {
			return f
		}
	}
	panic("not a number field")
}

// withRange puts the range lo–hi in a number's unit: "minutes (1–240)",
// "minutes (0–120, 0 = never)".
func withRange(unit string, lo, hi int) string {
	r := fmt.Sprintf("%d–%d", lo, hi)
	if i := strings.LastIndex(unit, "("); i >= 0 && strings.HasSuffix(unit, ")") {
		return unit[:i+1] + r + ", " + unit[i+1:]
	}
	return strings.TrimSpace(unit + " (" + r + ")")
}

// numberOK reports whether f holds a whole number in its range (a half
// one: a number of half minutes).
func numberOK(f numberField) bool {
	if f.half {
		sec, ok := halfMinSec(f.e.Text)
		return ok && sec >= f.lo*60 && sec <= f.hi*60
	}
	v, err := strconv.Atoi(strings.TrimSpace(f.e.Text))
	return err == nil && v >= f.lo && v <= f.hi
}

// numberRule is what f must hold, for its error: "a whole number from 1
// to 240".
func numberRule(f numberField) string {
	if f.half {
		return fmt.Sprintf("from %d to %d minutes, in whole or half minutes (3.5)", f.lo, f.hi)
	}
	return fmt.Sprintf("a whole number from %d to %d", f.lo, f.hi)
}

// halfMinSec reads minutes in half minutes, "3", "3.5", "3,5" or "3½",
// as seconds.
func halfMinSec(s string) (int, bool) {
	s = strings.TrimSpace(s)
	half := 0
	switch {
	case strings.HasSuffix(s, "½"):
		s, half = strings.TrimSpace(strings.TrimSuffix(s, "½")), 30
		if s == "" {
			return half, true
		}
	case strings.ContainsAny(s, ".,"):
		i := strings.IndexAny(s, ".,")
		frac := strings.TrimRight(s[i+1:], "0")
		switch frac {
		case "":
		case "5":
			half = 30
		default:
			return 0, false
		}
		s = s[:i]
		if s == "" {
			s = "0"
		}
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, false
	}
	return v*60 + half, true
}

// halfMinField is seconds as typed in a half-minute field: "3.5", "5".
func halfMinField(sec int) string {
	if (sec+15)/30%2 == 1 {
		return fmt.Sprintf("%d.5", (sec+15)/60)
	}
	return fmt.Sprint((sec + 15) / 60)
}

// checkNumber says under f's row, as it is typed, why it can't be saved
// (and nothing once it can). A row with two numbers says the first wrong.
func (p *settingsPage) checkNumber(f numberField) {
	l := p.fieldErr[f.e]
	if l == nil {
		return
	}
	for _, g := range p.numberFields() {
		if p.fieldErr[g.e] == l && !numberOK(g) {
			l.SetText(fmt.Sprintf("“%s” must be %s.", g.name, numberRule(g)))
			if !l.Visible() {
				l.Show()
				p.relayoutTab(p.fieldTab[f.e])
			}
			return
		}
	}
	if l.Visible() {
		l.Hide()
		p.relayoutTab(p.fieldTab[f.e])
	}
}

// relayoutTab lays tab t out again (a row shown or hidden, help opened),
// if it shows: its scroll takes the new height.
func (p *settingsPage) relayoutTab(t int) {
	if p.tabs != nil && p.tabs.SelectedIndex() == t {
		if s := p.scrolls[t]; s != nil {
			s.Refresh()
			s.Content.Refresh()
		}
	}
}

// help is a Settings help text, shown whole (see helpText).
func (p *settingsPage) help(text string) fyne.CanvasObject { return helpText(text) }

// showNumberErrors says under each number of tab t that can't be saved
// why, and shows the first of them.
func (p *settingsPage) showNumberErrors(t int) {
	var first *keyEntry
	for _, f := range p.numberFields() {
		if p.fieldTab[f.e] != t {
			continue
		}
		p.checkNumber(f)
		if first == nil && !numberOK(f) {
			first = f.e
		}
	}
	if first != nil {
		if slices.Contains([]*keyEntry{p.waitSec, p.challengeLen, p.challengeMax, p.words, p.lead, p.coolOff, p.strictCoolOff}, first) {
			p.openAdvanced() // under Advanced: shown first
		}
		p.u.revealSetting(t, first)
	}
}

// validateTab is validate for tab t's numbers.
func (p *settingsPage) validateTab(t int) error {
	for _, f := range p.numberFields() {
		if p.fieldTab[f.e] != t {
			continue
		}
		if !numberOK(f) {
			return fmt.Errorf("“%s” must be %s", f.name, numberRule(f))
		}
	}
	return nil
}

// saveThen saves the changes of both tabs, Timers first, and calls then
// once they are all saved (not if one isn't).
func (p *settingsPage) saveThen(then func()) {
	var tabs []int
	for _, t := range formTabs {
		if p.dirty[t] {
			tabs = append(tabs, t)
		}
	}
	var next func(i int)
	next = func(i int) {
		if i == len(tabs) {
			then()
			return
		}
		p.saveTab(tabs[i], func() { next(i + 1) })
	}
	next(0)
}

// saveTab saves tab t's changes and calls then once they are saved.
func (p *settingsPage) saveTab(t int, then func()) {
	if !isFormTab(t) {
		then()
		return
	}
	if err := p.validateTab(t); err != nil {
		p.showNumberErrors(t) // under the fields, not in a dialog
		return
	}
	p.saveNow(t, then)
}

// saveNow saves tab t's changes. Loosening the protection or blocking
// asks for an unlock, and some of it waits (said so after). The form is
// read on each try: settings changed meanwhile (a video done copying)
// aren't put back.
func (p *settingsPage) saveNow(t int, then func()) {
	title := "Save settings that loosen blocking"
	if t == tabTimers {
		title = "Save settings that loosen the timer"
	}
	withUnlock(p.u.w, p.u.svc, title, func(tok string) error {
		err := p.u.svc.SaveSettings(p.collectTab(t), tok)
		if err != nil && !errors.Is(err, app.ErrQueued) {
			return err
		}
		p.reloadTab(t) // its Save goes back to normal: no message needed
		then()
		return err // what waits, if anything
	})
}

// canLeave says whether the page can be left now. With changes not saved
// it asks first (one question for both tabs), and calls then once they
// are saved or discarded.
func (p *settingsPage) canLeave(then func()) bool {
	if !p.unsaved() {
		return true
	}
	var names []string
	for _, t := range formTabs {
		if p.dirty[t] {
			names = append(names, formTitles[t])
		}
	}
	askUnsaved("Your changes to "+strings.Join(names, " and ")+" aren't saved yet.", p.saveThen, p.reload, then, p.u.w)
	return false
}

func (p *settingsPage) importPython() {
	fd := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil || r == nil {
			return
		}
		path := localPath(r.URI())
		r.Close()
		// Importing replaces lists and schedules: it takes an unlock.
		withUnlock(p.u.w, p.u.svc, "Import settings", func(pw string) error {
			res, err := p.u.svc.ImportPython(path, pw)
			if err != nil {
				return err
			}
			p.reload() // show the imported settings, so a later Save keeps them
			msg := fmt.Sprintf("Imported %s and %s.", plural(res.Schedules, "schedule"), plural(res.Lists, "block list"))
			if res.PasswordImported {
				msg += " The override password was imported too."
			}
			if len(res.Warnings) > 0 {
				msg += "\n\nSkipped:\n• " + strings.Join(res.Warnings, "\n• ")
			}
			showInfo("Import finished", msg, p.u.w)
			return nil
		})
	}, p.u.w)
	fd.SetFilter(storage.NewExtensionFileFilter([]string{".json"}))
	fd.Show()
}

// saveAppearance saves one appearance change right away.
func (p *settingsPage) saveAppearance(change func(*model.Settings)) { p.saveField(change) }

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
				showCustom("Update available", "Later", content, p.u.w)
				p.u.a.SendNotification(fyne.NewNotification("Update available", "No-Game "+rel.Version+" is available."))
			case loud:
				showInfo("Up to date", "You have the latest version.", p.u.w)
			}
		})
	}()
}

// CheckUpdatesQuietly is called at startup when enabled.
func (u *UI) CheckUpdatesQuietly() {
	if u.svc.Settings().CheckUpdates && !update.ByStore() {
		u.settings.checkUpdates(false)
	}
}

var clockSizes = map[int]string{model.ClockSmall: "Small", model.ClockMedium: "Medium", model.ClockLarge: "Large"}

// cuePreview plays a timer sound cue, as it sounds at that moment of a
// session (countdowns included), to hear what the cues are like.
func (p *settingsPage) cuePreview() fyne.CanvasObject {
	tick := func(t, end sound.Cue) []sound.Cue { return []sound.Cue{t, t, t, end} }
	previews := []struct {
		name string
		cues []sound.Cue // one a second
	}{
		{"First focus session starts", []sound.Cue{sound.CueStart}},
		{"Focus session ends", tick(sound.CueFocusTick, sound.CueFocusEnd)},
		{"Short break ends", []sound.Cue{sound.CueShortBreakEnd}},
		{"Long break: a minute left", []sound.Cue{sound.CueLongBreakSoon}},
		{"Long break ends", tick(sound.CueBreakTick, sound.CueLongBreakEnd)},
	}
	var names []string
	for _, pv := range previews {
		names = append(names, pv.name)
	}
	sel := widget.NewSelect(names, nil)
	sel.PlaceHolder = "Hear a sound cue…"
	sel.OnChanged = func(name string) {
		for _, pv := range previews {
			if pv.name != name {
				continue
			}
			for i, c := range pv.cues {
				c := c
				time.AfterFunc(time.Duration(i)*time.Second, func() { p.u.playCue(c) })
			}
		}
		sel.ClearSelected() // so the same one can be picked again
	}
	return shortSelect(sel)
}

// removePassword asks to remove the password: it takes an unlock, and
// waits like any loosening of the protection.
func (p *settingsPage) removePassword() {
	withUnlock(p.u.w, p.u.svc, "Remove the password", func(tok string) error {
		st := p.u.svc.Settings()
		st.Password = ""
		return p.u.svc.SaveSettings(st, tok)
	})
}

// revealSetting opens Settings at tab t, scrolled to o, and gives o the
// focus if it takes it.
func (u *UI) revealSetting(t int, o fyne.CanvasObject) {
	if u.current != pageSettings {
		u.showPage(pageSettings)
	}
	p := u.settings
	p.tabs.SelectIndex(t)
	if s := p.scrolls[t]; s != nil {
		d := fyne.CurrentApp().Driver()
		y := d.AbsolutePositionForObject(o).Y - d.AbsolutePositionForObject(s.Content).Y
		s.ScrollToOffset(fyne.NewPos(0, max(y-2*pageGap, 0)))
	}
	if f, ok := o.(fyne.Focusable); ok {
		u.w.Canvas().Focus(f)
	}
}

// showWaiting shows the changes waiting to take effect (Settings →
// Blocking → Protection).
func (u *UI) showWaiting() { u.revealSetting(tabBlocking, u.settings.pendingHead) }

// showPasswordField shows the password field (Settings → Blocking →
// Protection), with the focus.
func (u *UI) showPasswordField() { u.revealSetting(tabBlocking, u.settings.password) }

// refreshPending lists the changes waiting to take effect, each with
// Cancel (keeping things as they are needs no unlock).
func (p *settingsPage) refreshPending() {
	p.timerStrip.refresh()
	p.restrict.refresh()
	p.pending.Objects = nil
	ps := p.u.svc.PendingChanges()
	if len(ps) == 0 {
		none := widget.NewLabel("Nothing is waiting.")
		none.Importance = widget.LowImportance
		p.pending.Add(none)
	}
	for _, c := range ps {
		id := c.ID
		when := widget.NewLabel(pendingWhen(c.DueAt, p.u.svc.Now()))
		when.Importance = widget.LowImportance
		cancel := newButtonWithIcon("Cancel", theme.CancelIcon(), func() {
			showErr(p.u.w, p.u.svc.CancelPending(id))
		})
		label := widget.NewLabel(c.Label)
		label.Truncation = fyne.TextTruncateEllipsis
		p.pending.Add(container.NewBorder(nil, nil, nil, container.NewHBox(when, cancel), label))
	}
	p.pending.Refresh()
}

// pendingWhen says when a waiting change takes effect.
func pendingWhen(due, now time.Time) string {
	left := due.Sub(now).Round(time.Minute)
	switch {
	case left < time.Minute:
		return "any moment"
	case left < time.Hour:
		return fmt.Sprintf("in %d min (%s)", int(left.Minutes()), due.Format("15:04"))
	case due.YearDay() == now.YearDay() && due.Year() == now.Year():
		return "at " + due.Format("15:04")
	}
	return due.Format("Mon 2 Jan, 15:04")
}

// toneLabels name the notifications' tones, as model.Tones orders them.
func toneLabels() []string { return []string{"Calm", "Encouraging", "Minimal"} }

// showToneExample shows what a notification looks like in the tone and
// with the name on the form.
func (p *settingsPage) showToneExample() {
	if p.tone == nil || p.toneExample == nil {
		return
	}
	tone := model.Tones[max(p.tone.SelectedIndex(), 0)]
	title, body := app.NotifyExample(tone, p.userName.Text)
	p.toneExample.SetText("For example: " + title + " · " + body)
}
