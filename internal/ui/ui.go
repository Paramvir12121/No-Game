// Package ui is the native Fyne interface: one main window with a sidebar
// of pages, and a system-tray menu. Closing the window hides it to the tray.
package ui

import (
	"errors"
	"fmt"
	"image/color"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/sound"
	"nogame/internal/stats"
	"nogame/internal/video"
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

	background func(func()) // runs slow work off the UI thread
	bgShown    string       // what the background shows (shownBackground), to tell when it changes

	mini    *miniTimer // the small always-on-top timer window, once opened (mini.go)
	widgets *widgetSet // the desktop widgets (deskwidget.go)

	relaunch func() error // starts No-Game again once this instance exits; nil: can't
	restart  func()       // quits to finish a restore (tests replace it)

	toast     *toast
	tips      *tipLayer              // tooltips (tips.go)
	shortcuts map[appShortcut]func() // the window's keyboard shortcuts (shortcuts.go)
	instr     instructions           // Settings → Instructions (help.go)
	guideDue  bool                   // the getting-started guide waits for the window (guide.go)
	sound     soundPlayer
	cues      *cuePlayer
	music     *musicCtl
	// songList is the song list while it is open.
	songList *songList

	pages       []page
	navs        []*navButton
	current     int
	under       int               // with Block or Settings open over a page (sheet.go), that page
	sheet       *sheetLayer       // Block or Settings over the page shown
	railFoot    fyne.CanvasObject // the rail's strip of Settings
	rail        fyne.CanvasObject // both strips: clear of a panel's backdrop
	scalePct    int               // the Scale the window is drawn at (scale.go)
	visible     bool
	accent      string          // the accent colour setting applied
	drawnAccent color.NRGBA     // the accent, as last drawn
	pageArea    *fyne.Container // holds the page shown
	root        *fyne.Container // the window's content: backdrop, rail and page, Undo bar, tooltips, cursor shield
	accentSave  accentSaver     // saves the accent colour chosen
	pageLook    []look          // each page's look when last drawn
	bg          *backdrop

	dash     *dashPage
	tasks    *tasksPage
	notes    *notesPage
	sched    *schedPage
	lists    *listsPage
	stats    *statsPage
	settings *settingsPage

	trayMenu     *fyne.Menu
	trayStatus   *fyne.MenuItem
	trayFocus    *fyne.MenuItem
	trayPause    *fyne.MenuItem
	trayFocusNow *fyne.MenuItem // Focus now…, or Stop focus now
	trayMusic    *fyne.MenuItem
	trayNext     *fyne.MenuItem
	trayBreak    *fyne.MenuItem // Flow: take a break (only in the menu during a Flow session)
	trayDone     *fyne.MenuItem // Done for now (only in the menu while waiting after a break)

	awayPending bool // welcomeBack waits for the window to be opened
	trayItems   []*fyne.MenuItem

	video *videoCtl // when the background video plays (videobg.go)
}

// Notifier shows Fyne desktop notifications from any goroutine.
type Notifier struct{ App fyne.App }

// Notify implements app.Notifier.
func (n Notifier) Notify(title, body string) {
	fyne.Do(func() { n.App.SendNotification(fyne.NewNotification(title, body)) })
}

// New builds the window and tray. onQuit runs before the app exits.
func New(a fyne.App, svc *app.Service, icon fyne.Resource, version string, onQuit func()) *UI {
	u := &UI{a: a, svc: svc, version: version, onQuit: onQuit, bgShown: shownBackground(svc.Settings())}
	u.applyTheme()
	u.toast = newToast()
	u.tips = newTipLayer()
	player := sound.NewPlayer(func(id string) ([]byte, error) { return assets.Sounds.ReadFile("sounds/" + id + ".ogg") })
	u.sound = player
	u.applyVolume(svc.Settings())
	u.cues = newCuePlayer(u.playCue, func() bool { return u.svc.Settings().Sound })
	u.cues.flow = svc.FocusFlow
	u.background = func(f func()) { go f() }
	u.restart = u.restartApp
	u.music = newMusicCtl(u)
	u.widgets = newWidgetSet(u)
	u.music.setPlayer(player)
	a.SetIcon(icon)
	f := u.startScale(svc.Settings().UIScale) // before the window, so it opens at it
	setCorners(svc.Settings().Corners)        // before anything is built
	u.w = a.NewWindow("No-Game")
	mainCanvas = u.w.Canvas // keys a control doesn't take go to it (passKey)
	uiOf.Store(u.w, u)
	u.w.SetIcon(icon)
	u.w.Resize(fyne.NewSize(1100/f, 760/f)) // as big on the screen at any Scale
	u.w.SetCloseIntercept(u.hide)

	u.video = newVideoCtl(u) // its dock button sits by the music player
	u.dash = newDashPage(u)
	u.tasks = newTasksPage(u)
	u.notes = newNotesPage(u)
	u.sched = newSchedPage(u)
	u.lists = newListsPage(u)
	u.stats = newStatsPage(u)
	u.settings = newSettingsPage(u)
	u.pages = []page{u.dash, u.tasks, u.notes, u.sched, u.lists, u.stats, u.settings}

	// Shell: backdrop (image or gradient) under a rail of round icon
	// buttons and the page area; only the current page is visible.
	icons := []fyne.Resource{theme.HomeIcon(), theme.ListIcon(), theme.DocumentIcon(), theme.CalendarIcon(),
		theme.VisibilityOffIcon(), theme.GridIcon(), theme.SettingsIcon()}
	names := []string{"Home", "Tasks", "Notes", "Calendar", "Block", "Stats", "Settings"}
	// The rail: the pages on a strip of glass at the top, each an icon
	// over its name, the one shown bright with a dot under it, the most
	// used first and last (serial position): Home, Tasks, Notes,
	// Calendar, Stats. Settings sits apart on a strip at the foot, level
	// with the dock buttons on Home. The rail is padded, so its foot is
	// that much above the page area's bottom. Block lists have no button
	// here: Calendar's Block lists button opens them, next to Schedule
	// blocks (its rail button is kept, never shown, so the pages and
	// their buttons stay in step).
	for i := range u.pages {
		i := i
		nb := newNavButton(icons[i], names[i], func() { u.navTapped(i) })
		nb.flat, nb.dimOff = true, true
		if i == pageSettings {
			nb.tips, nb.tip = u.tips, names[i] // "Close Settings" while it is open
		}
		nb.onHover = func() {
			if u.dash != nil {
				u.dash.board.clearHot()
			}
		}
		u.navs = append(u.navs, nb)
	}
	pages, feet := container.NewVBox(), container.NewVBox(u.navs[pageSettings])
	for _, i := range railOrder {
		pages.Add(u.navs[i])
	}
	const stripPad = 4
	u.railFoot = glassPad(feet, stripPad, stripPad, 2, 2)
	u.rail = container.New(railStrips{settings: u.navs[pageSettings], footTop: stripPad,
		footMid: func() float32 { return u.dash.dockMid() - theme.Padding() },
		moved: func() { // the panel's backdrop leaves the foot strip clear
			if u.sheet != nil && u.sheet.on {
				u.sheet.relayout()
			}
		}},
		glassPad(pages, stripPad, stripPad, 2, 2), u.railFoot)
	rail := u.rail
	// Only the page shown is in the window: a new accent colour redraws
	// every widget in it, so a page left out costs nothing until it is
	// shown (see showPage).
	u.pageArea = container.New(pageLayout{u}, u.pages[0].content())
	u.pageLook = make([]look, len(u.pages))
	for i := range u.pageLook {
		u.pageLook[i] = currentLook()
	}
	u.navs[0].setSelected(true)
	u.bg = newBackdrop()
	u.bg.player.plays = func() videoPlay { return playFor(u.svc.Settings()) }
	u.applyAppearance()
	u.sheet = newSheetLayer(u)
	shell := container.NewBorder(nil, nil, container.NewPadded(rail), nil, u.pageArea)
	shield = newCursorShield()
	u.root = container.NewStack(u.bg.obj, shell, u.toast.obj, u.tips.obj, shield)
	u.w.SetContent(u.root)
	u.w.SetOnDropped(u.onDropped)
	u.w.Canvas().SetOnTypedKey(u.typedKey)
	u.dash.board.onKey = u.typedKey
	u.addShortcuts()
	var full bool
	svc.LoadPref("window.fullscreen", &full)
	if full {
		u.w.SetFullScreen(true)
	}
	// The pointer can leave the window without any panel hearing it; hide
	// the drag grips when the window loses focus.
	u.a.Lifecycle().SetOnExitedForeground(func() {
		u.dash.board.clearHot()
		if u.mini != nil { // a click off the mini timer closes its task list
			u.mini.closeList()
		}
	})

	u.setupTray()
	svc.Subscribe(u.serviceEvent)
	u.cues.update(svc.Focus(), nil) // a phase still running from before a restart
	return u
}

// serviceEvent receives the service's events, on a service goroutine.
func (u *UI) serviceEvent(e app.Event) {
	// Cues are planned at once, whether or not the window is open.
	switch e.Kind {
	case app.EvFocus:
		fs := e.Focus
		if fs.Phase == "" { // an event without the timer's state: don't cancel the cues
			fs = u.svc.Focus()
		}
		u.cues.update(fs, e.Transition)
	case app.EvSettings: // sound cues turned on or off
		u.cues.update(u.svc.Focus(), nil)
	}
	fyne.Do(func() { u.onEvent(e) })
}

// playCue plays a timer sound cue without holding anything up (the audio
// device may take a moment to open). If it can't be played, the end of a
// phase still gets the system's beep.
func (u *UI) playCue(c sound.Cue) {
	go func() {
		if err := u.sound.Cue(c); err != nil {
			switch c {
			case sound.CueFocusEnd, sound.CueShortBreakEnd, sound.CueLongBreakEnd:
				u.svc.Beep()
			}
		}
	}()
}

func (u *UI) currentPage() page { return u.pages[u.current] }

// railOrder is the rail's top strip, top to bottom (Settings is at its
// foot; Block lists open from Calendar): the order of use, not of the
// page indexes.
var railOrder = []int{pageDash, pageTasks, pageNotes, pageSched, pageStats}

// Page indexes for showPage.
const (
	pageDash = iota
	pageTasks
	pageNotes
	pageSched
	pageLists
	pageStats
	pageSettings
)

// showPage switches the visible page.
// navTapped answers a rail button: its page, or, the button of the panel
// open (Block, Settings) tapped again, the panel closed, as ✕ and Esc do.
func (u *UI) navTapped(i int) {
	if isSheet(i) && i == u.current {
		u.closeSheet()
		return
	}
	u.showPage(i)
}

func (u *UI) showPage(i int) {
	u.dash.dropMore() // More's column belongs to Home
	if i == u.current {
		u.pages[i].refresh()
		return
	}
	// A page with changes not saved asks first: Save, Discard or Cancel.
	if g, ok := u.pages[u.current].(interface{ canLeave(then func()) bool }); ok && !g.canLeave(func() { u.showPage(i) }) {
		return
	}
	// Block and Settings open over the page shown (sheet.go); leaving one
	// shows that page again first.
	if u.sheetOpen() {
		u.dropSheet()
		if i != u.current {
			u.showPage(i) // from the page under it, as from any page
		}
		return
	}
	if isSheet(i) {
		u.openSheet(i)
		return
	}
	// What had the keyboard is on the page being left: a selected Home
	// panel would go on taking the arrow keys, a field the typing. The
	// Undo offer ends too, as its bar belongs to that page.
	u.w.Canvas().Unfocus()
	u.tips.hideAll()
	u.toast.flush()
	u.navs[u.current].setSelected(false)
	u.current = i
	u.navs[i].setSelected(true)
	u.pageArea.Objects = []fyne.CanvasObject{u.pages[i].content()}
	u.pageArea.Refresh()
	// The theme changed while the page was out of the window: draw it
	// anew (only the window's widgets are redrawn, now with this page).
	if u.pageLook[i] != currentLook() {
		u.a.Settings().SetTheme(appTheme{})
		u.pageLook[i] = currentLook()
	}
	u.pages[i].refresh()
}

// look is what a theme change draws: the accent (the look is always dark).
type look struct{ accent color.NRGBA }

func currentLook() look { return look{chosenAccent} }

// chooseBackground lets the user pick a background image. It opens in the
// Pictures folder and lists every format the app can read.
func (u *UI) chooseBackground() {
	fd := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			showErrAt(u.w, "Open the image", err)
			return
		}
		if r == nil { // cancelled
			return
		}
		path := localPath(r.URI())
		r.Close()
		u.setBackground(path)
	}, u.w)
	fd.SetFilter(storage.NewExtensionFileFilter(app.BackgroundExts))
	if home, err := os.UserHomeDir(); err == nil {
		for _, dir := range []string{filepath.Join(home, "Pictures"), filepath.Join(home, "OneDrive", "Pictures"), home} {
			if l, err := storage.ListerForURI(storage.NewFileURI(dir)); err == nil {
				fd.SetLocation(l)
				break
			}
		}
	}
	fd.Show()
	// Resize only after Show: on Fyne 2.8 resizing a file dialog that
	// isn't showing yet dereferences nil and crashes the app.
	fd.Resize(fyne.NewSize(820, 560))
}

// setBackground imports the image off the UI thread (big photos take a
// moment to scale) and reports any problem.
func (u *UI) setBackground(path string) {
	u.background(func() {
		err := u.svc.SetBackground(path)
		fyne.Do(func() { showErrAt(u.w, "Set the background", err) })
	})
}

// onDropped handles files dropped on the window: an image or a video (an
// animated GIF too) becomes the background, and songs and folders of songs
// are added to the music.
func (u *UI) onDropped(_ fyne.Position, uris []fyne.URI) {
	var songs []string
	background := false
	for _, uri := range uris {
		p := localPath(uri)
		switch {
		case video.IsVideo(p) && (strings.ToLower(filepath.Ext(p)) != ".gif" || video.Animated(p)):
			if !background {
				u.chooseVideoFile(p)
				background = true
			}
		case app.IsBackgroundFile(p):
			if !background {
				u.setBackground(p)
				background = true
			}
		case app.IsAudioFile(p):
			songs = append(songs, p)
		default:
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				songs = append(songs, p) // the music in it
			}
		}
	}
	if len(songs) > 0 {
		u.importMusic(songs, 0)
	}
}

// localPath turns a file URI into an OS path ("/C:/x" → "C:\x" on Windows).
func localPath(uri fyne.URI) string {
	p := uri.Path()
	if runtime.GOOS == "windows" {
		if len(p) > 2 && p[0] == '/' && p[2] == ':' {
			p = p[1:]
		}
		p = filepath.FromSlash(p)
	}
	return p
}

// applyAppearance applies the background and glass settings.
func (u *UI) applyAppearance() {
	st := u.svc.Settings()
	u.bg.apply(st)
	if u.video != nil {
		u.video.update()
	}
	restyleGlass(st.GlassBlur)
	u.applyScale(st.UIScale)
	u.applyCorners(st.Corners)
	// Another background: the accent colour follows it, if it should.
	if shown := shownBackground(st); shown != u.bgShown {
		u.bgShown = shown
		if st.AccentFollowsBackground && u.settings != nil {
			u.settings.accent.follow()
		}
	}
}

// shownBackground names what the background shows: the video, the image
// or the built-in gradient.
func shownBackground(st model.Settings) string {
	if v := st.BackgroundVideo; st.BackgroundShow == model.BackgroundShowVideo && v != "" {
		return "video " + v
	}
	return "image " + st.BackgroundImage
}

// setFullScreen fills the screen with the window, with no title bar or
// taskbar, or puts it back in a window. The choice is remembered.
func (u *UI) setFullScreen(on bool) {
	u.w.SetFullScreen(on)
	showErr(u.w, u.svc.SavePref("window.fullscreen", on))
}

func (u *UI) toggleFullScreen() { u.setFullScreen(!u.w.FullScreen()) }

// typedKey handles the window's own keys: F11 switches full screen on and
// off, and Esc leaves it (unless a dialog is open); F1 opens the page's
// instructions, and Space starts, pauses or resumes the timer (with no
// text field to type it in).
func (u *UI) typedKey(e *fyne.KeyEvent) {
	switch e.Name {
	case fyne.KeyF11:
		u.toggleFullScreen()
	case fyne.KeyF1:
		if !u.dialogOpen() {
			u.showHelp(pageHelp[u.current])
		}
	case fyne.KeySpace:
		if !u.dialogOpen() {
			u.trayFocusAction()
		}
	case fyne.KeyEscape:
		switch {
		case u.dash.moreOpen && u.w.Canvas().Overlays().Top() == u.dash.moreLayer:
			u.dash.closeMore()
		case u.w.Canvas().Overlays().Top() != nil && u.w.Canvas().Overlays().Top() != u.sheet.obj: // a dialog's own
		case u.sheetOpen(): // Block or Settings first, then full screen
			u.closeSheet()
		case u.w.FullScreen():
			u.setFullScreen(false)
		}
	}
}

// Show brings the window up.
func (u *UI) Show() {
	if u.mini != nil && u.mini.shown { // the full window takes the mini timer's place
		u.closeMini()
	}
	u.visible = true
	u.w.Show()
	u.w.RequestFocus()
	u.refreshAll()
	u.video.update()
	if u.awayPending {
		u.askAway()
	}
	if u.guideDue { // a new user: the window opens on the getting-started guide
		u.guideDue = false
		u.showGuide()
	}
}

func (u *UI) hide() {
	u.flushNotes()
	u.tips.hideAll()
	u.visible = false
	u.w.Hide()
	u.video.update() // nothing to see: paused
}

// Run starts the event loop (blocking).
func (u *UI) Run(startHidden bool) {
	var seen bool
	u.svc.LoadPref("guide.done", &seen)
	u.guideDue = u.svc.FirstRun() && !seen
	var mini bool
	u.svc.LoadPref(miniStartPref, &mini)
	switch {
	case startHidden:
	case mini && !u.guideDue: // a new user meets the full window and its guide first
		u.openMini()
	default:
		u.Show()
	}
	u.widgets.restore() // those left on the desktop, whatever the window does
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
	st := u.svc.Settings()
	accent := st.AccentColor
	if u.accentSave.busy() { // a newer choice, shown already, is being saved
		accent = u.accent
	}
	fonts := setFonts(st)
	if accent != u.accent || fonts {
		u.accent = accent
		setAccent(accent)
		u.a.Settings().SetTheme(appTheme{}) // every widget redraws
	}
	u.restyle()
}

// restyle redraws what keeps its colours once built (glass panels, tiles,
// reused task rows, the rail, the built-in background) if the accent
// colour changed since it was last drawn, and reports whether it did.
func (u *UI) restyle() bool {
	if u.pageLook != nil {
		u.pageLook[u.current] = currentLook() // drawn with the window
		if u.sheetOpen() {
			u.pageLook[u.under] = currentLook() // in the window too, under it
		}
	}
	if chosenAccent == u.drawnAccent {
		return false
	}
	u.drawnAccent = chosenAccent
	if u.dash != nil { // reused task rows keep their colours: build them anew
		u.dash.rowCache = newRowCache()
		u.tasks.rows = newRowCache()
		u.dash.refreshChecklist()
		u.tasks.refresh()
		u.dash.music.recolor()
	}
	if u.bg != nil {
		u.bg.recolor()
		restyleGlass(u.svc.Settings().GlassBlur)
		for _, n := range u.navs {
			n.Refresh()
		}
	}
	return true
}

func (u *UI) onEvent(e app.Event) {
	switch e.Kind {
	case app.EvMusic:
		u.music.libraryChanged()
	case app.EvFocus: // the music (and a background video) follow the timer, window open or not
		fs := e.Focus
		if fs.Phase == "" { // an event without the timer's state
			fs = u.svc.Focus()
		}
		u.music.followTimer(fs)
		u.video.followTimer(fs)
		u.video.update()
	case app.EvSettings:
		u.music.timerSettingChanged()
	case app.EvAway:
		u.welcomeBack(e.Away)
	case app.EvPending:
		u.settings.refreshPending()
		u.dash.refreshGuard()
	case app.EvNotes: // window open or not: Home's note follows the Notes page
		u.notes.refresh()
		u.dash.notesChanged()
	}
	u.updateTray()
	if m := u.mini; m != nil && m.shown { // the mini timer follows the timer, tasks and settings
		switch e.Kind {
		case app.EvFocus, app.EvTasks, app.EvTime, app.EvSettings:
			m.refresh()
		}
	}
	if e.Kind == app.EvSettings {
		u.applyTheme()
		u.applyAppearance()
		u.applyVolume(u.svc.Settings())
		u.settings.refreshAppearance()
		u.dash.refreshGuard()
		// Settings saved elsewhere (an import, the timer's steppers…): show
		// them, keeping the form's own edits, so a later Save can't put back
		// what they replaced.
		u.settings.refresh()
		if u.current == pageSettings {
			u.settings.settingsSaved()
		}
	}
	if !u.visible {
		return
	}
	// The calendar shows tasks, focus time and blocks: keep it current
	// while it is open (it refreshes when opened anyway).
	switch e.Kind {
	case app.EvFocus, app.EvTasks, app.EvTime:
		if u.current == pageSched {
			u.sched.refresh()
		}
		if u.current == pageStats { // the tiles and charts, not only Today's log
			u.stats.refreshSoon()
		}
	}
	// The Block page says which lists are blocking now: blocks start and
	// end, pause, and change.
	switch e.Kind {
	case app.EvPolicy, app.EvFocus, app.EvSchedules, app.EvSettings, app.EvPending:
		if u.current == pageLists {
			u.lists.refreshStatus()
		}
	}
	switch e.Kind {
	case app.EvFocus:
		u.stats.log.refresh()
		u.dash.refresh()
	case app.EvPolicy, app.EvBlock:
		u.dash.refresh()
	case app.EvTasks:
		u.tasks.refresh()
		u.stats.log.refresh()
		u.dash.refresh()
	case app.EvSchedules:
		u.sched.refresh()
		u.dash.refresh()
	case app.EvLists:
		u.lists.refresh()
		u.sched.refresh()
		u.dash.refresh()
	case app.EvSettings:
		u.dash.refresh()
	case app.EvTime:
		u.stats.log.refresh()
		u.dash.refresh()
	case app.EvUnlocks:
		if u.current == pageStats {
			u.stats.refreshSoon()
		}
	}
}

// flushNotes saves what was typed in the notes, before the window goes or
// the app quits.
func (u *UI) flushNotes() {
	u.notes.ed.leave(true)
	u.dash.noteEd.leave(true)
}

// clock updates countdowns once a second while the window is visible and
// the tray text every few seconds; after the computer slept it redraws the
// window.
func (u *UI) clock() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	n := 0
	minute := time.Now().Truncate(time.Minute)
	last := time.Now()
	for now := range t.C {
		n++
		// Decided here, not in the closure: it runs later on the UI thread,
		// while this goroutine goes on counting.
		tray := n%5 == 0
		newMinute := !now.Truncate(time.Minute).Equal(minute)
		minute = now.Truncate(time.Minute)
		slept, woke := sleptBetween(last, now)
		last = now
		fyne.Do(func() {
			if woke {
				u.woke(slept)
			}
			if u.mini != nil {
				u.mini.update() // shown or not: it checks
			}
			if u.visible {
				for _, p := range []page{u.dash, u.stats} {
					if tk, ok := p.(ticker); ok {
						tk.tick(now)
					}
				}
				if newMinute {
					u.everyMinute()
				}
			}
			if tray {
				u.updateTray()
				u.video.update() // on battery, another app full screen…
			}
		})
	}
}

// wakeGap: ticks this far apart mean the computer slept (or the app was
// stopped) in between.
const wakeGap = 30 * time.Second

// sleptBetween reports how long the computer slept between two ticks, by
// the clock (Go's timers can leave sleep out), and whether it did.
func sleptBetween(prev, now time.Time) (time.Duration, bool) {
	d := now.Round(0).Sub(prev.Round(0))
	return d, d > wakeGap
}

// woke redraws the whole window after the computer slept, as a change of
// theme does: cached text and pictures are drawn again, since a graphics
// driver can lose them while it sleeps and the window would then stay as
// it was whatever happens. Should it still not change, Restart No-Game in
// the tray starts the app afresh.
func (u *UI) woke(slept time.Duration) {
	slog.Info("the computer woke", "after", slept.Round(time.Second), "window shown", u.visible)
	u.a.Settings().SetTheme(appTheme{})
	if u.mini != nil && u.mini.shown && !u.mini.minimized {
		u.closeMini() // a new window, drawn afresh, where it was
		u.openMini()
	}
}

// restartFresh starts No-Game again: the way out should its window stop
// changing (a graphics driver can lose it while the computer sleeps). It is
// in the tray, which works on. Unlike quitting it asks nothing: the new
// instance blocks as this one did, at once.
func (u *UI) restartFresh() {
	if err := u.relaunch(); err != nil {
		slog.Error("restart", "err", err)
		u.a.SendNotification(fyne.NewNotification("No-Game couldn't restart itself", err.Error()))
		return
	}
	u.quit()
}

// everyMinute redraws the task list on screen, so due dates move on at
// midnight ("Tomorrow" becomes "Today") and tasks turn overdue when their
// due time passes. Unchanged rows are reused, so this is cheap.
func (u *UI) everyMinute() {
	u.minuteOf(u.current)
	if u.sheetOpen() {
		u.minuteOf(u.under) // in sight, under Block or Settings
	}
}

func (u *UI) minuteOf(page int) {
	switch page {
	case pageTasks:
		u.tasks.refresh()
	case pageDash:
		u.dash.refreshChecklist()
		u.dash.refreshToday() // focus time running, a new day
	case pageSched:
		u.sched.refresh() // the line at the current time, the running focus time
	case pageNotes:
		u.notes.refreshMeta() // "Edited 5 min ago"
	case pageLists:
		u.lists.refreshStatus() // a block soon to start, which no event tells
	}
}

// ---------------------------------------------------------------- tray

func (u *UI) setupTray() {
	desk, ok := u.a.(desktop.App)
	if !ok {
		return
	}
	desk.SetSystemTrayMenu(u.buildTrayMenu())
	desk.SetSystemTrayIcon(assets.TrayIcon)
}

// buildTrayMenu makes the tray's menu, kept current by updateTray.
func (u *UI) buildTrayMenu() *fyne.Menu {
	u.trayStatus = fyne.NewMenuItem("Nothing blocked", nil)
	u.trayStatus.Disabled = true
	u.trayFocus = fyne.NewMenuItem("Start focus", u.trayFocusAction)
	// Each asks in a dialog (or for the unlock): the window comes first.
	u.trayFocusNow = fyne.NewMenuItem("Focus now…", func() {
		u.Show()
		u.focusNowAction()
	})
	u.trayPause = fyne.NewMenuItem("Pause blocking…", func() {
		u.Show()
		u.pauseAction()
	})
	// Music plays on with the window closed; it can be paused from here.
	u.trayMusic = fyne.NewMenuItem("Play music", func() { u.music.toggle() })
	u.trayNext = fyne.NewMenuItem("Next song", func() { u.music.next() })
	u.trayBreak = fyne.NewMenuItem("Take a break", func() { u.svc.FocusTakeBreak(false) })
	u.trayDone = fyne.NewMenuItem("Done for now…", func() { // it may ask for the unlock: the window comes first
		u.Show()
		u.doneForNow()
	})
	quit := fyne.NewMenuItem("Quit No-Game", u.requestQuit)
	quit.IsQuit = true
	end := []*fyne.MenuItem{quit}
	if u.relaunch != nil {
		end = []*fyne.MenuItem{fyne.NewMenuItem("Restart No-Game", u.restartFresh), quit}
	}
	u.trayItems = []*fyne.MenuItem{
		fyne.NewMenuItem("Open No-Game", u.fromMini),
		fyne.NewMenuItem("Mini timer", u.openMini),
		fyne.NewMenuItemSeparator(),
		u.trayStatus,
		u.trayFocus,
		u.trayDone,
		u.trayBreak,
		u.trayFocusNow,
		u.trayPause,
		fyne.NewMenuItemSeparator(),
		u.trayMusic,
		u.trayNext,
		fyne.NewMenuItemSeparator(),
	}
	u.trayItems = append(u.trayItems, end...)
	u.trayMenu = fyne.NewMenu("No-Game")
	u.music.onChange(u.updateTray)
	u.updateTray()
	return u.trayMenu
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
	now, at := time.Now(), u.svc.Now() // the computer's time, the app's (see dashPage.tick)
	pol := u.svc.Policy()
	status := "Nothing blocked"
	if len(pol.Active) > 0 {
		src := pol.Active[0]
		status = fmt.Sprintf("Blocking: %s until %s", src.Title, src.Until.Add(now.Sub(at)).Format("15:04"))
		if src.Title == policy.BetweenSessions {
			status = "Blocking until the next session"
		}
		if len(pol.Active) > 1 {
			status = "Blocking: " + plural(len(pol.Active), "source")
		}
	} else if len(pol.Overridden) > 0 {
		status = "Blocking paused"
	}
	fs := u.svc.Focus()
	focusLabel := "Start focus"
	flowFocus := fs.Mode == focus.ModeFlow && fs.Phase == model.PhaseFocus
	switch {
	case fs.Running() && flowFocus:
		focusLabel = fmt.Sprintf("Pause %s (%d min in)", fs.Phase.Label(), int(fs.Elapsed(at).Minutes()))
	case fs.Running():
		focusLabel = fmt.Sprintf("Pause %s (%d min left)", fs.Phase.Label(), int(fs.Remaining(at).Minutes()+0.99))
	case fs.Active():
		focusLabel = "Resume " + fs.Phase.Label()
	case fs.Next.IsBreak():
		focusLabel = "Start " + fs.Next.Label()
	}
	// After a break: back to focus, saying how long it has been (in whole
	// minutes: the menu changes rarely).
	waiting := !fs.Active() && fs.Wait.On()
	if waiting {
		focusLabel = "Back to focus (break over " + minutesAgo(at.Sub(fs.Wait.EndedAt)) + ")"
		if !fs.Wait.RestartAt.IsZero() {
			focusLabel = "Back to focus now (it starts on its own in a minute)"
		}
	}
	musicLabel := "Play music"
	if t, ok := u.music.track(); ok {
		verb := "Play"
		if u.music.playing {
			verb = "Pause"
		}
		musicLabel = verb + " “" + ellipsize(t.Title, 32) + "”"
	}
	noMusic := u.music.empty()
	// During a Flow session the menu can take a break too.
	var items []*fyne.MenuItem
	breakLabel, breakOff := "Take a break", true
	for _, it := range u.trayItems {
		if (it != u.trayBreak || flowFocus) && (it != u.trayDone || waiting) {
			items = append(items, it)
		}
	}
	if flowFocus {
		v := u.svc.FocusFlow()
		breakOff = !v.CanBreak
		breakLabel = fmt.Sprintf("Take a break (%d min)", int(v.Break/time.Minute)) // whole minutes: the menu changes rarely
		if v.Break < time.Minute {
			breakLabel = "Take a break (under a minute)"
		}
		if v.BreakIn > 0 {
			breakLabel = "Take a break (after " + mins(v.BreakIn) + " more focus)"
		}
	}
	nowLabel, pauseLabel, pauseOff := u.blockingNow().trayLabels()
	if u.trayStatus.Label == status && u.trayFocus.Label == focusLabel && u.trayMusic.Label == musicLabel && u.trayMusic.Disabled == noMusic &&
		len(items) == len(u.trayMenu.Items) && u.trayBreak.Label == breakLabel && u.trayBreak.Disabled == breakOff &&
		u.trayFocusNow.Label == nowLabel && u.trayPause.Label == pauseLabel && u.trayPause.Disabled == pauseOff {
		return
	}
	u.trayFocusNow.Label, u.trayPause.Label, u.trayPause.Disabled = nowLabel, pauseLabel, pauseOff
	u.trayStatus.Label, u.trayFocus.Label, u.trayMusic.Label = status, focusLabel, musicLabel
	u.trayMusic.Disabled, u.trayNext.Disabled = noMusic, noMusic
	u.trayBreak.Label, u.trayBreak.Disabled = breakLabel, breakOff
	u.trayMenu.Items = items
	u.trayMenu.Refresh()
}

// welcomeBack asks, once input comes again after a Flow session paused
// itself, whether the time away was focus after all (reading, thinking);
// either way the session runs on. With the window closed it doesn't pop
// up over what you came back to (a game, say): a notification says so,
// and the question waits for the window.
func (u *UI) welcomeBack(time.Duration) {
	u.awayPending = true
	if !u.visible {
		u.a.SendNotification(fyne.NewNotification("Flow session paused",
			"It paused while you were away. Open No-Game to count that time or leave it out."))
		return
	}
	u.askAway()
}

// askAway asks welcomeBack's question, if the session is still paused
// from then.
func (u *UI) askAway() {
	u.awayPending = false
	fs := u.svc.Focus()
	if fs.Mode != focus.ModeFlow || fs.Phase != model.PhaseFocus || !fs.Paused {
		return // resumed or stopped meanwhile
	}
	paused := fs.PausedAt
	away := time.Since(paused).Round(time.Minute)
	msg := fmt.Sprintf("The Flow session paused itself after %d minutes without keyboard, mouse or controller input, "+
		"%s ago. Count that time as focus?", u.svc.Settings().FlowAwayMin, mins(away))
	newModal("Welcome back", "Count it", "Leave it out", dialogText(msg), func(count bool) {
		if fs := u.svc.Focus(); !fs.Paused || !fs.PausedAt.Equal(paused) {
			return // resumed or stopped meanwhile
		}
		if count {
			u.svc.FocusResumeCounting()
		} else {
			u.svc.FocusResume()
		}
	}, u.w).Show()
}

// requestQuit enforces strict mode and asks for an unlock before
// quitting: nothing blocks once the app is closed.
func (u *UI) requestQuit() {
	err := u.svc.CanQuit("")
	var need *app.NeedUnlock
	switch {
	case err == nil:
		u.quit()
	case errors.Is(err, app.ErrStrict):
		u.Show()
		showInfo("Strict block", "No-Game can't be closed while a strict block is on, paused or about to start.", u.w)
	case errors.As(err, &need):
		u.Show()
		showUnlock(u.w, u.svc, need.Action, "Quit No-Game", func(tok string) {
			if err := u.svc.CanQuit(tok); err != nil {
				showErrAt(u.w, "Quit No-Game", err)
				return
			}
			u.quit()
		})
	default:
		showErrAt(u.w, "Quit No-Game", err)
	}
}

func (u *UI) quit() {
	u.flushNotes()
	u.toast.flush() // a delete waiting for Undo becomes final
	u.music.save()  // where the song was
	u.widgets.saveAll()
	if u.onQuit != nil {
		u.onQuit()
	}
	u.a.Quit()
}

// taskEntry is a text field for a task: what you type is matched to an
// open task with that title, or creates a new one (quick-add syntax such
// as "~2 tomorrow" works).
type taskEntry struct {
	e   *keyEntry
	w   fyne.Window
	svc *app.Service
}

func newTaskEntry(w fyne.Window, svc *app.Service, placeholder string) *taskEntry {
	e := newEntry()
	e.SetPlaceHolder(placeholder)
	return &taskEntry{e: e, w: w, svc: svc}
}

// show displays the title of task id, unless the user is typing in it.
func (t *taskEntry) show(id int64) {
	if t.w.Canvas().Focused() == t.e {
		return
	}
	t.e.SetText(t.svc.TaskTitle(id))
}

// resolve returns the task ID for the typed text (0 when empty).
func (t *taskEntry) resolve() (int64, error) { return t.svc.ResolveTask(t.e.Text) }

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
