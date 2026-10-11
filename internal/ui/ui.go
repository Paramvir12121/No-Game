// Package ui is the native Fyne interface: one main window with a sidebar
// of pages, and a system-tray menu. Closing the window hides it to the tray.
package ui

import (
	"errors"
	"fmt"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/stats"
)

type page interface {
	content() fyne.CanvasObject
	refresh()
}

type ticker interface{ tick(now time.Time) }

// UI is the main window plus tray.
type UI struct {
	a       fyne.App
	w       fyne.Window
	svc     *app.Service
	version string
	onQuit  func()

	tabs    *container.AppTabs
	pages   []page
	visible bool
	theme   string

	dash     *dashPage
	focus    *focusPage
	tasks    *tasksPage
	sched    *schedPage
	lists    *listsPage
	stats    *statsPage
	settings *settingsPage

	trayMenu   *fyne.Menu
	trayStatus *fyne.MenuItem
	trayFocus  *fyne.MenuItem
	trayPause  *fyne.MenuItem
}

// Notifier shows Fyne desktop notifications from any goroutine.
type Notifier struct{ App fyne.App }

// Notify implements app.Notifier.
func (n Notifier) Notify(title, body string) {
	fyne.Do(func() { n.App.SendNotification(fyne.NewNotification(title, body)) })
}

// New builds the window and tray. onQuit runs before the app exits.
func New(a fyne.App, svc *app.Service, icon fyne.Resource, version string, onQuit func()) *UI {
	u := &UI{a: a, svc: svc, version: version, onQuit: onQuit}
	u.applyTheme()
	a.SetIcon(icon)
	u.w = a.NewWindow("No-Game")
	u.w.SetIcon(icon)
	u.w.Resize(fyne.NewSize(1100, 760))
	u.w.SetCloseIntercept(u.hide)

	u.dash = newDashPage(u)
	u.focus = newFocusPage(u)
	u.tasks = newTasksPage(u)
	u.sched = newSchedPage(u)
	u.lists = newListsPage(u)
	u.stats = newStatsPage(u)
	u.settings = newSettingsPage(u)
	u.pages = []page{u.dash, u.focus, u.tasks, u.sched, u.lists, u.stats, u.settings}

	u.tabs = container.NewAppTabs(
		container.NewTabItemWithIcon("Dashboard", theme.HomeIcon(), u.dash.content()),
		container.NewTabItemWithIcon("Focus", theme.MediaPlayIcon(), u.focus.content()),
		container.NewTabItemWithIcon("Tasks", theme.ListIcon(), u.tasks.content()),
		container.NewTabItemWithIcon("Schedule", theme.HistoryIcon(), u.sched.content()),
		container.NewTabItemWithIcon("Block lists", theme.VisibilityOffIcon(), u.lists.content()),
		container.NewTabItemWithIcon("Stats", theme.GridIcon(), u.stats.content()),
		container.NewTabItemWithIcon("Settings", theme.SettingsIcon(), u.settings.content()),
	)
	u.tabs.SetTabLocation(container.TabLocationLeading)
	u.tabs.OnSelected = func(*container.TabItem) { u.currentPage().refresh() }
	u.w.SetContent(u.tabs)

	u.setupTray(icon)
	svc.Subscribe(func(e app.Event) { fyne.Do(func() { u.onEvent(e) }) })
	return u
}

func (u *UI) currentPage() page { return u.pages[u.tabs.SelectedIndex()] }

// Show brings the window up.
func (u *UI) Show() {
	u.visible = true
	u.w.Show()
	u.w.RequestFocus()
	u.refreshAll()
}

func (u *UI) hide() {
	u.visible = false
	u.w.Hide()
}

// Run starts the event loop (blocking).
func (u *UI) Run(startHidden bool) {
	if !startHidden {
		u.Show()
	}
	u.updateTray()
	go u.clock()
	u.a.Run()
}

func (u *UI) refreshAll() {
	for _, p := range u.pages {
		// Stats is the expensive page: only refresh it when it is showing.
		if p == page(u.stats) && u.currentPage() != page(u.stats) {
			continue
		}
		p.refresh()
	}
}

func (u *UI) applyTheme() {
	mode := u.svc.Settings().Theme
	if mode == u.theme {
		return
	}
	u.theme = mode
	u.a.Settings().SetTheme(appTheme{mode: mode})
}

func (u *UI) onEvent(e app.Event) {
	u.updateTray()
	if e.Kind == app.EvSettings {
		u.applyTheme()
	}
	if !u.visible {
		return
	}
	switch e.Kind {
	case app.EvFocus:
		u.focus.refresh()
		u.dash.refresh()
	case app.EvPolicy, app.EvBlock:
		u.dash.refresh()
		u.focus.refreshBlocking()
	case app.EvTasks:
		u.tasks.refresh()
		u.focus.refresh()
		u.dash.refresh()
	case app.EvSchedules:
		u.sched.refresh()
		u.dash.refresh()
	case app.EvLists:
		u.lists.refresh()
		u.sched.refresh()
		u.dash.refresh()
	case app.EvSettings:
		u.focus.refresh()
		u.dash.refresh()
	case app.EvTime:
		u.focus.refresh()
		u.dash.refresh()
	}
}

// clock updates countdowns once a second while the window is visible and
// the tray text every few seconds.
func (u *UI) clock() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	n := 0
	for now := range t.C {
		n++
		fyne.Do(func() {
			if u.visible {
				for _, p := range []page{u.dash, u.focus} {
					if tk, ok := p.(ticker); ok {
						tk.tick(now)
					}
				}
			}
			if n%5 == 0 {
				u.updateTray()
			}
		})
	}
}

// ---------------------------------------------------------------- tray

func (u *UI) setupTray(icon fyne.Resource) {
	desk, ok := u.a.(desktop.App)
	if !ok {
		return
	}
	u.trayStatus = fyne.NewMenuItem("Nothing blocked", nil)
	u.trayStatus.Disabled = true
	u.trayFocus = fyne.NewMenuItem("Start focus", u.trayFocusAction)
	u.trayPause = fyne.NewMenuItem("Pause blocking…", func() {
		u.Show()
		u.dash.pauseDialog()
	})
	quit := fyne.NewMenuItem("Quit No-Game", u.requestQuit)
	quit.IsQuit = true
	u.trayMenu = fyne.NewMenu("No-Game",
		fyne.NewMenuItem("Open No-Game", u.Show),
		fyne.NewMenuItemSeparator(),
		u.trayStatus,
		u.trayFocus,
		u.trayPause,
		fyne.NewMenuItemSeparator(),
		quit,
	)
	desk.SetSystemTrayMenu(u.trayMenu)
	desk.SetSystemTrayIcon(icon)
}

func (u *UI) trayFocusAction() {
	fs := u.svc.Focus()
	switch {
	case fs.Running():
		u.svc.FocusPause()
	case fs.Active():
		u.svc.FocusResume()
	default:
		u.svc.FocusStart(-1)
	}
}

func (u *UI) updateTray() {
	if u.trayMenu == nil {
		return
	}
	now := time.Now()
	pol := u.svc.Policy()
	status := "Nothing blocked"
	if len(pol.Active) > 0 {
		src := pol.Active[0]
		status = fmt.Sprintf("Blocking: %s until %s", src.Title, src.Until.Format("15:04"))
		if len(pol.Active) > 1 {
			status = fmt.Sprintf("Blocking: %d sources", len(pol.Active))
		}
	} else if len(pol.Overridden) > 0 {
		status = "Blocking paused"
	}
	fs := u.svc.Focus()
	focus := "Start focus"
	switch {
	case fs.Running():
		focus = fmt.Sprintf("Pause %s (%d min left)", fs.Phase.Label(), int(fs.Remaining(now).Minutes()+0.99))
	case fs.Active():
		focus = "Resume " + fs.Phase.Label()
	case fs.Next.IsBreak():
		focus = "Start " + fs.Next.Label()
	}
	if u.trayStatus.Label == status && u.trayFocus.Label == focus {
		return
	}
	u.trayStatus.Label, u.trayFocus.Label = status, focus
	u.trayMenu.Refresh()
}

// requestQuit enforces strict mode and the password before quitting.
func (u *UI) requestQuit() {
	err := u.svc.CanQuit("")
	switch {
	case err == nil:
		u.quit()
	case errors.Is(err, app.ErrStrict):
		u.Show()
		dialog.ShowInformation("Strict block active", "No-Game can't be closed until the strict block ends.", u.w)
	case errors.Is(err, app.ErrPassword):
		u.Show()
		pw := widget.NewPasswordEntry()
		dialog.ShowForm("Quit No-Game", "Quit", "Cancel", []*widget.FormItem{widget.NewFormItem("Password", pw)}, func(ok bool) {
			if !ok {
				return
			}
			if err := u.svc.CanQuit(pw.Text); err != nil {
				showErr(u.w, err)
				return
			}
			u.quit()
		}, u.w)
	default:
		showErr(u.w, err)
	}
}

func (u *UI) quit() {
	if u.onQuit != nil {
		u.onQuit()
	}
	u.a.Quit()
}

// openTasks returns open tasks for selectors.
func (u *UI) openTasks() []model.Task {
	all, _ := u.svc.Tasks()
	var out []model.Task
	for _, t := range all {
		if t.Status == model.TaskTodo || t.Status == model.TaskDoing {
			out = append(out, t)
		}
	}
	return out
}

// taskPicker is a Select over open tasks with a "No task" option.
type taskPicker struct {
	sel *widget.Select
	ids map[string]int64
}

func newTaskPicker(onChange func(id int64)) *taskPicker {
	p := &taskPicker{ids: map[string]int64{}}
	p.sel = widget.NewSelect(nil, func(s string) {
		if onChange != nil {
			onChange(p.ids[s])
		}
	})
	p.sel.PlaceHolder = "No task"
	return p
}

func (p *taskPicker) load(tasks []model.Task, current int64) {
	opts := []string{"No task"}
	p.ids = map[string]int64{"No task": 0}
	sel := "No task"
	for _, t := range tasks {
		label := t.Title
		for p.ids[label] != 0 { // keep labels unique
			label += " "
		}
		p.ids[label] = t.ID
		opts = append(opts, label)
		if t.ID == current {
			sel = label
		}
	}
	cb := p.sel.OnChanged
	p.sel.OnChanged = nil
	p.sel.Options = opts
	p.sel.SetSelected(sel)
	p.sel.OnChanged = cb
}

func (p *taskPicker) selected() int64 { return p.ids[p.sel.Selected] }

// listPicker is a Select over block lists, optionally with "None".
type listPicker struct {
	sel  *widget.Select
	ids  map[string]int64
	none string
}

func newListPicker(none string) *listPicker {
	return &listPicker{sel: widget.NewSelect(nil, nil), ids: map[string]int64{}, none: none}
}

func (p *listPicker) load(lists []model.BlockList, current int64) {
	var opts []string
	p.ids = map[string]int64{}
	sel := ""
	if p.none != "" {
		opts = append(opts, p.none)
		p.ids[p.none] = 0
		sel = p.none
	}
	for _, l := range lists {
		label := l.Name
		for _, taken := p.ids[label]; taken; _, taken = p.ids[label] {
			label += " "
		}
		p.ids[label] = l.ID
		opts = append(opts, label)
		if l.ID == current {
			sel = label
		}
	}
	p.sel.Options = opts
	if sel != "" {
		p.sel.SetSelected(sel)
	} else {
		p.sel.ClearSelected()
	}
}

func (p *listPicker) selected() int64 { return p.ids[p.sel.Selected] }

// actionNames maps actions to labels.
var actionLabels = map[model.Action]string{
	model.ActionTerminate: "Close the app",
	model.ActionMinimize:  "Minimize it",
	model.ActionNotify:    "Only notify me",
}

func actionOptions() []string {
	var out []string
	for _, a := range model.Actions {
		out = append(out, actionLabels[a])
	}
	return out
}

func actionFromLabel(s string) model.Action {
	for a, l := range actionLabels {
		if l == s {
			return a
		}
	}
	return model.ActionTerminate
}

func fmtDur(secs int) string { return stats.FormatDuration(secs) }
