package ui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/music"
)

// songList is the open Music dialog (see showMusicList).
type songList struct {
	u       *UI
	view    int64   // the list shown: srcAll, srcFavourites or a playlist's id
	order   []int64 // the playlists on the row as the dialog opened, the most recent first
	chips   *fyne.Container
	sort    *sortable // the songs; drag to reorder, click to play
	rows    *rowCache
	empty   *widget.Label // said in place of the songs when there are none
	count   *canvas.Text  // in the footer: how many songs, how long
	play    *widget.Button
	more    *namedButton // a playlist's Rename and Delete
	shuffle *widget.Check
	repeat  *widget.Select
	refresh func()
}

var repeatNames = []string{"Repeat off", "Repeat all", "Repeat one"}

// showMusicList opens the Music dialog. On top, the lists to play from:
// All songs, Favourites and the playlists, the most recent first, and New
// playlist. Below, the songs of the one picked: click one to play it (the
// list goes on after it), drag one to put it elsewhere, star it, put it in
// a playlist, or take it off. Add songs is at the top right; a folder
// added becomes a playlist.
func (u *UI) showMusicList() {
	c := u.music
	c.lists = u.svc.MusicPlaylists() // the ones played since come first now
	l := &songList{u: u, rows: newRowCache(), view: c.src}
	for _, p := range c.lists {
		l.order = append(l.order, p.ID)
	}
	l.sort = newSortable(func() bool { return l.view != srcFavourites }, func(keys []int64, id int64, to int) {
		if l.view == srcAll {
			showErr(u.w, u.svc.MoveMusicTrack(id, to)) // the library event redraws
		} else {
			showErr(u.w, u.svc.MoveInMusicPlaylist(l.view, id, to))
		}
	})
	l.sort.tap = func(id int64) { c.pickFrom(l.view, id) }

	l.chips = container.NewHBox()
	l.play = widget.NewButtonWithIcon("Play", theme.MediaPlayIcon(), func() { c.playSource(l.view) })
	l.more = newIconButton("More", theme.MoreHorizontalIcon(), nil)
	l.more.Importance = widget.LowImportance
	l.more.OnTapped = func() {
		if p, ok := c.playlist(l.view); ok {
			widget.ShowPopUpMenuAtRelativePosition(l.listMenu(p), u.w.Canvas(), fyne.NewPos(0, l.more.Size().Height), l.more)
		}
	}
	l.shuffle = widget.NewCheck("Shuffle", c.setShuffle)
	l.repeat = widget.NewSelect(repeatNames, func(s string) {
		for i, n := range repeatNames {
			if n == s && music.Repeat(i) != c.q.Repeat {
				c.q.Repeat = music.Repeat(i)
				c.save()
				c.changed()
			}
		}
	})
	bar := container.NewBorder(nil, nil, container.NewHBox(l.play, l.more), container.NewHBox(l.shuffle, l.repeat))
	l.empty = widget.NewLabel("")
	l.empty.Wrapping = fyne.TextWrapWord
	l.count = smallGrey("")

	l.refresh = func() {
		if l.sort.deferRefresh(l.refresh) { // not under a song being dragged
			return
		}
		if _, ok := c.playlist(l.view); l.view > 0 && !ok {
			l.view = srcAll // deleted
		}
		l.showChips()
		tracks := c.tracksOf(l.view)
		l.show(tracks)
		l.shuffle.SetChecked(c.q.Shuffle()) // changed on the bar meanwhile
		l.repeat.SetSelected(repeatNames[c.q.Repeat])
		setVisible(l.more, l.view > 0)
		if len(tracks) == 0 {
			l.play.Disable()
		} else {
			l.play.Enable()
		}
		switch {
		case len(tracks) > 0:
		case c.empty():
			l.empty.SetText("No songs yet. Drop music files or folders on the window, or use Add songs. " +
				"MP3, Ogg and WAV files play.")
		case l.view == srcFavourites:
			l.empty.SetText("No favourites yet. Star a song to put it here.")
		default:
			l.empty.SetText("No songs in this playlist yet. Put songs in it with the playlist button on a song " +
				"in All songs, or use Add songs while it is open.")
		}
		setVisible(l.empty, len(tracks) == 0)
		var total time.Duration
		for _, t := range tracks {
			total += t.Duration
		}
		l.count.Text = ""
		if len(tracks) > 0 {
			l.count.Text = plural(len(tracks), "song") + " · " + fmtDur(int(total.Seconds()))
		}
		l.count.Refresh()
	}
	l.refresh()
	c.listChanged = l.refresh
	u.songList = l

	size := canvas.NewRectangle(color.Transparent)
	size.SetMinSize(fyne.NewSize(560, 320))
	// Room under the lists for the row's scroll bar when they overflow.
	chipRow := container.NewHScroll(container.New(layout.NewCustomPaddedLayout(0, 8, 0, 0), l.chips))
	content := container.NewBorder(container.NewVBox(chipRow, bar), nil, nil, nil,
		container.NewStack(size, l.sort.scroll, container.NewVBox(l.empty)))
	m := newModal("Music", "", "Close", content, func(bool) {
		c.listChanged = nil
		u.songList = nil
	}, u.w)
	var add *widget.Button
	add = widget.NewButtonWithIcon("Add songs", theme.ContentAddIcon(), func() {
		menu := fyne.NewMenu("",
			fyne.NewMenuItem("A song file…", func() { u.chooseMusicFile(max(l.view, 0)) }),
			fyne.NewMenuItem("A folder…", u.chooseMusicFolder))
		widget.ShowPopUpMenuAtRelativePosition(menu, u.w.Canvas(), fyne.NewPos(0, add.Size().Height), add)
	})
	m.headRight(add)
	m.footLeft(l.count)
	m.Show()
}

// showView shows the songs of list src.
func (l *songList) showView(src int64) {
	l.view = src
	l.sort.scroll.ScrollToTop()
	l.refresh()
}

// recent are the playlists in the row's order: as they were when the
// dialog opened (a playlist played doesn't jump to the front under the
// pointer), new ones first.
func (l *songList) recent() []model.MusicPlaylist {
	at := map[int64]int{}
	for i, id := range l.order {
		at[id] = i
	}
	var fresh, kept []model.MusicPlaylist
	for _, p := range l.u.music.lists {
		if _, ok := at[p.ID]; ok {
			kept = append(kept, p)
		} else {
			fresh = append(fresh, p)
		}
	}
	slices.SortFunc(kept, func(a, b model.MusicPlaylist) int { return at[a.ID] - at[b.ID] })
	return append(fresh, kept...)
}

// showChips lays out the row of lists.
func (l *songList) showChips() {
	c := l.u.music
	var objs []fyne.CanvasObject
	chip := func(src int64, icon fyne.Resource, name string, menu func() *fyne.Menu) {
		ch := newListChip(icon, name, len(c.songsOf(src)), func() { l.showView(src) })
		ch.selected, ch.playing = src == l.view, src == c.src && c.playing
		ch.menu = func() *fyne.Menu {
			items := []*fyne.MenuItem{fyne.NewMenuItem("Play", func() { l.showView(src); c.playSource(src) })}
			if menu != nil {
				items = append(append(items, fyne.NewMenuItemSeparator()), menu().Items...)
			}
			return fyne.NewMenu("", items...)
		}
		objs = append(objs, ch)
	}
	chip(srcAll, theme.MediaMusicIcon(), "All songs", nil)
	chip(srcFavourites, iconFavouriteOn, "Favourites", nil)
	for _, p := range l.recent() {
		p := p
		chip(p.ID, nil, p.Name, func() *fyne.Menu { return l.listMenu(p) })
	}
	newChip := newListChip(theme.ContentAddIcon(), "New playlist", -1, func() { l.newPlaylist() })
	l.chips.Objects = append(objs, newChip)
	l.chips.Refresh()
}

// listMenu is a playlist's Rename and Delete.
func (l *songList) listMenu(p model.MusicPlaylist) *fyne.Menu {
	u := l.u
	return fyne.NewMenu("",
		fyne.NewMenuItem("Rename…", func() {
			l.askName("Rename playlist", "Rename", p.Name, func(name string) error {
				return u.svc.RenameMusicPlaylist(p.ID, name)
			})
		}),
		fyne.NewMenuItem("Delete playlist…", func() {
			showConfirm("Delete playlist", fmt.Sprintf("Delete the playlist “%s”? Its songs stay in your music.", p.Name),
				func(ok bool) {
					if ok {
						showErr(u.w, u.svc.DeleteMusicPlaylist(p.ID))
					}
				}, u.w)
		}))
}

// newPlaylist asks for a name, makes the playlist with songs in it, and
// shows it.
func (l *songList) newPlaylist(songs ...int64) {
	u := l.u
	l.askName("New playlist", "Make", "", func(name string) error {
		p, err := u.svc.CreateMusicPlaylist(name)
		if err != nil {
			return err
		}
		if len(songs) > 0 {
			if err := u.svc.AddToMusicPlaylist(p.ID, songs...); err != nil {
				return err
			}
		}
		u.music.libraryChanged() // now: its event comes later
		if u.songList == l {
			l.showView(p.ID)
		}
		return nil
	})
}

// askName asks for a playlist's name; save's error (a name taken) keeps
// the dialog open and says why.
func (l *songList) askName(title, confirm, name string, save func(string) error) {
	e := widget.NewEntry()
	e.SetText(name)
	e.SetPlaceHolder("Lo-fi, Deep work, Rain…")
	m := newForm(title, confirm, "Cancel", []*widget.FormItem{widget.NewFormItem("Name", e)}, nil, l.u.w)
	m.check = func() error { return save(e.Text) }
	m.Show()
}

// show lists the songs, keeping the rows that haven't changed.
func (l *songList) show(tracks []model.MusicTrack) {
	c := l.u.music
	keys := make([]int64, 0, len(tracks))
	objs := make([]fyne.CanvasObject, 0, len(tracks))
	l.rows.begin()
	for _, t := range tracks {
		t := t
		current := t.ID == c.cur
		sig := fmt.Sprint(t.Title, "\x00", t.Artist, "\x00", t.Duration, t.Favourite, current, current && c.playing, l.view)
		keys = append(keys, t.ID)
		objs = append(objs, l.rows.get(t.ID, sig, func() fyne.CanvasObject { return l.row(t, current) }))
	}
	l.rows.end()
	l.sort.set(keys, objs)
}

// row is one song: a mark on the one playing or paused, its title and
// artist, its length, a star, the playlists it is in, and a way off: off
// the playlist shown, or out of the music.
func (l *songList) row(t model.MusicTrack, current bool) fyne.CanvasObject {
	u, c := l.u, l.u.music
	now := widget.NewIcon(nil)
	switch {
	case !current:
	case c.playing:
		now.SetResource(theme.NewColoredResource(theme.MediaPlayIcon(), theme.ColorNamePrimary))
	default:
		now.SetResource(theme.MediaPauseIcon())
	}
	name := t.Title
	if t.Artist != "" {
		name += " — " + t.Artist
	}
	title := widget.NewLabelWithStyle(name, fyne.TextAlignLeading, fyne.TextStyle{Bold: current})
	title.Truncation = fyne.TextTruncateEllipsis
	dur := widget.NewLabel(songTime(t.Duration))
	dur.Importance = widget.LowImportance
	icon := iconFavourite
	if t.Favourite {
		icon = iconFavouriteOn
	}
	id := t.ID
	star := newMusicButton(icon, 28, func() { c.toggleFavourite(id) }).named("Favourite")
	star.lit = t.Favourite
	var lists *musicButton
	lists = newMusicButton(iconPlaylist, 28, func() {
		widget.ShowPopUpMenuAtRelativePosition(l.playlistsMenu(id), u.w.Canvas(), fyne.NewPos(0, lists.Size().Height), lists)
	}).named("Add to a playlist")
	var off *musicButton
	if list := l.view; list > 0 {
		off = newMusicButton(theme.ContentRemoveIcon(), 28, func() { showErr(u.w, u.svc.RemoveFromMusicPlaylist(list, id)) }).named("Take off this playlist")
	} else {
		off = newMusicButton(theme.DeleteIcon(), 28, func() {
			showConfirm("Remove song", fmt.Sprintf("Remove “%s” from your music and its playlists? No-Game deletes "+
				"the copy it keeps; your own file isn't touched.", t.Title), func(ok bool) {
				if ok {
					c.remove(id)
				}
			}, u.w)
		}).named("Remove song")
	}
	bg := canvas.NewRectangle(color.Transparent)
	bg.CornerRadius = 6
	styleRow(bg, current, false)
	held := func(on bool) { styleRow(bg, current, on) } // the row lifts while dragged
	return l.sort.row(t.ID, bg, held, container.NewBorder(nil, nil, now,
		container.NewHBox(dur, star, lists, off), title))
}

// playlistsMenu puts song id in a playlist or takes it off one (those it
// is in are ticked), or makes a new playlist with it.
func (l *songList) playlistsMenu(id int64) *fyne.Menu {
	u := l.u
	var items []*fyne.MenuItem
	for _, p := range l.recent() {
		p := p
		in := slices.Contains(p.Tracks, id)
		it := fyne.NewMenuItem(p.Name, func() {
			if in {
				showErr(u.w, u.svc.RemoveFromMusicPlaylist(p.ID, id))
			} else {
				showErr(u.w, u.svc.AddToMusicPlaylist(p.ID, id))
			}
		})
		it.Checked = in
		items = append(items, it)
	}
	if len(items) > 0 {
		items = append(items, fyne.NewMenuItemSeparator())
	}
	items = append(items, fyne.NewMenuItem("New playlist…", func() { l.newPlaylist(id) }))
	return fyne.NewMenu("", items...)
}

// musicDir is the folder the add dialogs open in: Music, if there is one.
func musicDir() fyne.ListableURI {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	for _, dir := range []string{filepath.Join(home, "Music"), filepath.Join(home, "OneDrive", "Music"), home} {
		if l, err := storage.ListerForURI(storage.NewFileURI(dir)); err == nil {
			return l
		}
	}
	return nil
}

// chooseMusicFile adds a song picked in a file dialog, and puts it in
// playlist into too, if it isn't 0.
func (u *UI) chooseMusicFile(into int64) {
	fd := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			showErrAt(u.w, "Add the song", err)
			return
		}
		if r == nil {
			return
		}
		path := localPath(r.URI())
		r.Close()
		u.importMusic([]string{path}, into)
	}, u.w)
	fd.SetFilter(storage.NewExtensionFileFilter(app.AudioExts)) // those that can't play too, to say so
	if l := musicDir(); l != nil {
		fd.SetLocation(l)
	}
	fd.Show()
	fd.Resize(fyne.NewSize(820, 560)) // only after Show (see chooseBackground)
}

// chooseMusicFolder adds the music in a folder (and its subfolders),
// asking where its songs go (askFolders).
func (u *UI) chooseMusicFolder() {
	fd := dialog.NewFolderOpen(func(l fyne.ListableURI, err error) {
		if err != nil {
			showErrAt(u.w, "Add the folder", err)
			return
		}
		if l == nil {
			return
		}
		u.importMusic([]string{localPath(l)}, 0)
	}, u.w)
	if l := musicDir(); l != nil {
		fd.SetLocation(l)
	}
	fd.Show()
	fd.Resize(fyne.NewSize(820, 560))
}

// folderChoice is where the songs of folders being added go, besides All
// songs. It is asked as they are added (askFolders); the last answer is
// offered first the next time.
type folderChoice string

const (
	folderPlaylist folderChoice = "playlist" // a playlist named after each folder
	folderCurrent  folderChoice = "current"  // the current playlist
	folderLibrary  folderChoice = "library"  // All songs only

	folderChoicePref = "music.folders"
)

// importMusic adds songs: files, and the music in folders. With folders
// among them, it asks first where their songs go (askFolders); Cancel adds
// nothing. The files' songs go in playlist into too, if it isn't 0.
func (u *UI) importMusic(paths []string, into int64) {
	var folders []string
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			folders = append(folders, p)
		}
	}
	if len(folders) == 0 {
		u.runImport(paths, into, folderLibrary, 0)
		return
	}
	cur, ok := u.currentPlaylist(into)
	u.askFolders(folders, cur, ok, func(choice folderChoice) { u.runImport(paths, into, choice, cur.ID) })
}

// currentPlaylist is the playlist the current one is, for songs being
// added: into, or the one open in the Music dialog, or the one playing.
func (u *UI) currentPlaylist(into int64) (model.MusicPlaylist, bool) {
	c, open := u.music, int64(0)
	if u.songList != nil {
		open = u.songList.view
	}
	for _, id := range []int64{into, open, c.src} {
		if p, ok := c.playlist(id); ok && id > 0 {
			return p, true
		}
	}
	return model.MusicPlaylist{}, false
}

// askFolders asks where the songs of folders being added go, besides All
// songs: a playlist named after each folder, the current playlist cur (if
// there is one, ok), or nowhere else. then gets the answer; Cancel adds
// nothing.
func (u *UI) askFolders(folders []string, cur model.MusicPlaylist, ok bool, then func(folderChoice)) {
	choices := []folderChoice{folderPlaylist}
	var labels []string
	title, intro := fmt.Sprintf("Add %d folders", len(folders)), "Where should the songs of these folders go?"
	if len(folders) == 1 {
		name := app.MusicFolderName(folders[0])
		title, intro = "Add a folder", "Where should the songs of “"+name+"” go?"
		label := "A new playlist, “" + name + "”"
		for _, p := range u.music.lists {
			if strings.EqualFold(p.Name, name) {
				label = "The playlist “" + p.Name + "” (named after the folder)"
			}
		}
		labels = append(labels, label)
	} else {
		labels = append(labels, "A new playlist for each folder, named after it")
	}
	if ok {
		choices, labels = append(choices, folderCurrent), append(labels, "The current playlist, “"+cur.Name+"”")
	}
	choices, labels = append(choices, folderLibrary), append(labels, "All songs only")

	radio := widget.NewRadioGroup(labels, nil)
	radio.Required = true
	var last string
	u.svc.LoadPref(folderChoicePref, &last)
	radio.SetSelected(labels[max(slices.Index(choices, folderChoice(last)), 0)])
	m := newModal(title, "Add", "Cancel", container.NewVBox(
		dialogText(intro+" They are in All songs either way."), radio), func(add bool) {
		if !add {
			return
		}
		choice := choices[max(slices.Index(labels, radio.Selected), 0)]
		if err := u.svc.SavePref(folderChoicePref, string(choice)); err != nil {
			fyne.LogError("saving where folders' songs go", err)
		}
		then(choice)
	}, u.w)
	m.Show()
}

// runImport adds songs off the UI thread (each is decoded once) and says
// how it went. The files' songs go in playlist into too, if it isn't 0;
// the folders' go as choice says, cur being the current playlist.
func (u *UI) runImport(paths []string, into int64, choice folderChoice, cur int64) {
	u.toast.noteUntilReplaced("Adding music…")
	u.background(func() {
		res := u.svc.ImportMusic(paths, func(done, total int) {
			if total > 1 && done < total {
				fyne.Do(func() { u.toast.noteUntilReplaced(fmt.Sprintf("Adding songs… %d of %d", done, total)) })
			}
		})
		var lists []int64 // the playlists the songs went in, a folder's first
		put := func(id int64, songs []int64) {
			if id == 0 || len(songs) == 0 {
				return
			}
			if err := u.svc.AddToMusicPlaylist(id, songs...); err != nil {
				res.Problems = append(res.Problems, "Putting the songs in the playlist: "+err.Error())
			} else if !slices.Contains(lists, id) {
				lists = append(lists, id)
			}
		}
		switch choice {
		case folderCurrent:
			songs := res.Songs
			for _, f := range res.Folders {
				songs = append(songs, f.Songs...)
			}
			put(cur, songs)
		case folderPlaylist:
			for _, f := range res.Folders {
				if p, err := u.svc.FolderPlaylist(f.Name, f.Songs); err != nil {
					res.Problems = append(res.Problems, f.Name+": no playlist made: "+err.Error())
				} else if !slices.Contains(lists, p.ID) {
					lists = append(lists, p.ID)
				}
			}
			put(into, res.Songs)
		default:
			put(into, res.Songs)
		}
		fyne.Do(func() { u.musicAdded(res, lists) })
	})
}

// musicAdded reports an import: a notice for what was added (and into
// which playlists), and a dialog listing what wasn't. The Music dialog,
// open, shows the playlist the songs went in.
func (u *UI) musicAdded(res app.MusicImport, lists []int64) {
	var parts []string
	if n := len(res.Added); n > 0 {
		parts = append(parts, "Added "+plural(n, "song"))
	}
	if res.Already > 0 {
		parts = append(parts, fmt.Sprintf("%s already in your music", plural(res.Already, "song")))
	}
	if len(lists) > 0 {
		u.music.libraryChanged() // now: the playlists' events come later
		if p, ok := u.music.playlist(lists[0]); ok && len(lists) == 1 {
			parts = append(parts, "in the playlist “"+p.Name+"”")
		} else if len(lists) > 1 {
			parts = append(parts, "in "+plural(len(lists), "playlist"))
		}
		if l := u.songList; l != nil {
			l.showView(lists[0])
		}
	}
	if len(parts) == 0 && len(res.Problems) == 0 {
		parts = append(parts, "No music was added")
	}
	if len(parts) > 0 {
		u.toast.note(strings.Join(parts, " · "))
	} else {
		u.toast.hideNote() // "Adding…"; the dialog below says what went wrong
	}
	if len(res.Problems) > 0 {
		lines := res.Problems
		if len(lines) > 8 {
			lines = append(append([]string(nil), lines[:8]...), fmt.Sprintf("…and %d more", len(res.Problems)-8))
		}
		title := "Some music wasn't added"
		if len(res.Added) == 0 && res.Already == 0 {
			title = "No music was added"
		}
		showInfo(title, strings.Join(lines, "\n"), u.w)
	}
}

// listChip is a list on the Music dialog's row (All songs, Favourites, a
// playlist, New playlist): an icon, its name and how many songs, in a
// pill. The one shown below is filled with the accent, and the one playing
// has a play mark. A right click opens its menu.
type listChip struct {
	widget.BaseWidget
	keyFocus
	icon              fyne.Resource // nil for a playlist
	name              string
	count             int // -1 for none (New playlist)
	selected, playing bool
	hovered           bool
	onTap             func()
	menu              func() *fyne.Menu
	tips              *tipLayer // with tip: shown while the pointer is on it
	tip               string
	slim              bool // less room above and below the name (the Sounds panel's mixes)
}

func newListChip(icon fyne.Resource, name string, count int, onTap func()) *listChip {
	c := &listChip{icon: icon, name: name, count: count, onTap: onTap}
	c.ExtendBaseWidget(c)
	return c
}

func (c *listChip) Tapped(*fyne.PointEvent) { c.onTap() }
func (c *listChip) TappedSecondary(e *fyne.PointEvent) {
	if c.tips != nil {
		c.tips.hide(c) // the menu says it now
	}
	if c.menu != nil {
		widget.ShowPopUpMenuAtPosition(c.menu(), fyne.CurrentApp().Driver().CanvasForObject(c), e.AbsolutePosition)
	}
}
func (c *listChip) Cursor() desktop.Cursor { return desktop.PointerCursor }
func (c *listChip) MouseIn(*desktop.MouseEvent) {
	c.hovered = true
	c.Refresh()
	if c.tips != nil && c.tip != "" {
		c.tips.showFor(c, c.tip)
	}
}
func (c *listChip) MouseMoved(*desktop.MouseEvent) {}
func (c *listChip) MouseOut() {
	c.hovered = false
	c.Refresh()
	if c.tips != nil {
		c.tips.hide(c)
	}
}

func (c *listChip) CreateRenderer() fyne.WidgetRenderer {
	c.focusable(c, func() string { return c.name }, func() { c.Tapped(nil) })
	return focusRinged(&c.keyFocus, c.drawn(), 100)
}

func (c *listChip) drawn() fyne.WidgetRenderer {
	r := &listChipRenderer{c: c, bg: canvas.NewRectangle(color.Transparent), img: canvas.NewImageFromResource(nil),
		name: canvas.NewText(c.name, cInk()), count: canvas.NewText("", cMuted()),
		mark: canvas.NewImageFromResource(nil)}
	r.bg.StrokeWidth = 1
	r.img.FillMode, r.mark.FillMode = canvas.ImageFillContain, canvas.ImageFillContain
	r.count.TextSize = theme.CaptionTextSize()
	r.Refresh()
	return r
}

type listChipRenderer struct {
	c         *listChip
	bg        *canvas.Rectangle
	img, mark *canvas.Image
	name      *canvas.Text
	count     *canvas.Text
}

const (
	chipPadH, chipPadV, chipGap = 12, 6, 6
	chipSlimPadV                = 4
	chipIcon, chipMark          = 16, 12
)

// parts are the widths of what shows, left to right: icon, name, count,
// play mark (0 for one not shown).
func (r *listChipRenderer) parts() (icon, name, count, mark float32) {
	if r.c.icon != nil {
		icon = chipIcon
	}
	name = r.name.MinSize().Width
	if r.c.count >= 0 {
		count = r.count.MinSize().Width
	}
	if r.c.playing {
		mark = chipMark
	}
	return
}

func (r *listChipRenderer) Layout(size fyne.Size) {
	r.bg.Resize(size)
	r.bg.CornerRadius = size.Height / 2
	icon, name, count, mark := r.parts()
	x := float32(chipPadH)
	place := func(o fyne.CanvasObject, w, h float32) {
		if w == 0 {
			o.Hide()
			return
		}
		o.Show()
		o.Move(fyne.NewPos(x, (size.Height-h)/2))
		o.Resize(fyne.NewSize(w, h))
		x += w + chipGap
	}
	place(r.img, icon, chipIcon)
	place(r.name, name, r.name.MinSize().Height)
	place(r.count, count, r.count.MinSize().Height)
	place(r.mark, mark, chipMark)
}

func (r *listChipRenderer) MinSize() fyne.Size {
	icon, name, count, mark := r.parts()
	w, n := float32(2*chipPadH), float32(-chipGap)
	for _, p := range []float32{icon, name, count, mark} {
		if p > 0 {
			w, n = w+p, n+chipGap
		}
	}
	padV := float32(chipPadV)
	if r.c.slim {
		padV = chipSlimPadV
	}
	return fyne.NewSize(w+max(n, 0), max(r.name.MinSize().Height, chipIcon)+2*padV)
}

func (r *listChipRenderer) Refresh() {
	c := r.c
	r.name.Text = c.name
	r.count.Text = fmt.Sprint(c.count)
	ink, muted, fill, stroke := cInk(), cMuted(), tileFill(), panelStroke()
	iconColor := theme.ColorNameForeground
	switch {
	case c.selected:
		on := theme.Color(theme.ColorNameForegroundOnPrimary)
		ink, muted, fill, stroke = on, withAlpha(on, 0xb0), accent(), accent()
		iconColor = theme.ColorNameForegroundOnPrimary
	case c.hovered:
		fill = color.NRGBA{R: 255, G: 255, B: 255, A: 0x1c}
	}
	r.bg.FillColor, r.bg.StrokeColor = fill, stroke
	r.name.Color, r.count.Color = ink, muted
	if c.icon != nil {
		r.img.Resource = theme.NewColoredResource(c.icon, iconColor)
	}
	r.mark.Resource = theme.NewColoredResource(theme.MediaPlayIcon(), iconColor)
	r.Layout(c.Size())
	for _, o := range r.Objects() {
		o.Refresh()
	}
}

func (r *listChipRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.img, r.name, r.count, r.mark}
}
func (r *listChipRenderer) Destroy() {}
