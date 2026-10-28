package ui

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/music"
)

// songList is the open list of songs (see showMusicList).
type songList struct {
	u    *UI
	sort *sortable // the songs; drag to reorder, click to play
	rows *rowCache
}

// showMusicList opens the list of songs: click one to play it, drag one
// to put it elsewhere in the order, star or remove it, add more, or play
// only the starred ones.
func (u *UI) showMusicList() {
	c := u.music
	l := &songList{u: u, rows: newRowCache()}
	l.sort = newSortable(func() bool { return true }, func(keys []int64, id int64, to int) {
		showErr(u.w, u.svc.MoveMusicTrack(id, to)) // the library event redraws
	})
	l.sort.tap = c.pick

	summary := widget.NewLabel("")
	summary.Wrapping = fyne.TextWrapWord
	favOnly := widget.NewCheck("Play favourites only", c.setFavouritesOnly)
	favOnly.SetChecked(c.q.FavouritesOnly())
	// Shuffle and repeat are here too: a narrow bar has no room for them.
	shuffle := widget.NewCheck("Shuffle", c.setShuffle)
	shuffle.SetChecked(c.q.Shuffle())
	repeatNames := []string{"Repeat off", "Repeat all", "Repeat one"}
	repeat := widget.NewSelect(repeatNames, func(s string) {
		for i, n := range repeatNames {
			if n == s && music.Repeat(i) != c.q.Repeat {
				c.q.Repeat = music.Repeat(i)
				c.save()
				c.changed()
			}
		}
	})
	repeat.SetSelected(repeatNames[c.q.Repeat])
	var refresh func()
	refresh = func() {
		if l.sort.deferRefresh(refresh) { // not under a song being dragged
			return
		}
		tracks := c.tracks()
		l.show(tracks)
		shuffle.SetChecked(c.q.Shuffle()) // changed on the bar meanwhile
		repeat.SetSelected(repeatNames[c.q.Repeat])
		if len(tracks) == 0 {
			summary.SetText("No songs yet. Drop music files or folders on the window, or add them here. " +
				"MP3, Ogg and WAV files play; other kinds need converting first.")
			return
		}
		var total time.Duration
		for _, t := range tracks {
			total += t.Duration
		}
		summary.SetText(fmt.Sprintf("%s · %s. Click a song to play it; drag it to change the order. "+
			"Songs are copied into No-Game's data folder, so they play on if you move the originals.",
			plural(len(tracks), "song"), fmtDur(int(total.Seconds()))))
	}
	refresh()
	c.listChanged = refresh
	u.songList = l

	add := widget.NewButtonWithIcon("Add songs…", theme.ContentAddIcon(), u.chooseMusicFile)
	folder := widget.NewButtonWithIcon("Add a folder…", theme.FolderOpenIcon(), u.chooseMusicFolder)
	size := canvas.NewRectangle(color.Transparent)
	size.SetMinSize(fyne.NewSize(540, 320))
	content := container.NewBorder(
		container.NewVBox(container.NewHBox(add, folder), container.NewHBox(favOnly, shuffle, repeat)),
		summary, nil, nil,
		container.NewStack(size, l.sort.scroll))
	m := newModal("Music", "", "Close", content, func(bool) {
		c.listChanged = nil
		u.songList = nil
	}, u.w)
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
		sig := fmt.Sprint(t.Title, "\x00", t.Artist, "\x00", t.Duration, t.Favourite, current, current && c.playing)
		keys = append(keys, t.ID)
		objs = append(objs, l.rows.get(t.ID, sig, func() fyne.CanvasObject { return l.row(t, current) }))
	}
	l.rows.end()
	l.sort.set(keys, objs)
}

// row is one song: a mark on the one playing or paused, its title
// and artist, its length, a star and Remove.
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
	star := newMusicButton(icon, 28, func() { c.toggleFavourite(id) })
	star.lit = t.Favourite
	del := newMusicButton(theme.DeleteIcon(), 28, func() {
		showConfirm("Remove song", fmt.Sprintf("Remove “%s” from your music? No-Game deletes the copy it keeps; "+
			"your own file isn't touched.", t.Title), func(ok bool) {
			if ok {
				c.remove(id)
			}
		}, u.w)
	})
	bg := canvas.NewRectangle(color.Transparent)
	bg.CornerRadius = 6
	styleRow(bg, current, false)
	held := func(on bool) { styleRow(bg, current, on) } // the row lifts while dragged
	return l.sort.row(t.ID, bg, held, container.NewBorder(nil, nil, now,
		container.NewHBox(dur, star, del), title))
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

// chooseMusicFile adds a song picked in a file dialog.
func (u *UI) chooseMusicFile() {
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
		u.importMusic([]string{path})
	}, u.w)
	fd.SetFilter(storage.NewExtensionFileFilter(app.AudioExts)) // those that can't play too, to say so
	if l := musicDir(); l != nil {
		fd.SetLocation(l)
	}
	fd.Show()
	fd.Resize(fyne.NewSize(820, 560)) // only after Show (see chooseBackground)
}

// chooseMusicFolder adds the music in a folder (and its subfolders).
func (u *UI) chooseMusicFolder() {
	fd := dialog.NewFolderOpen(func(l fyne.ListableURI, err error) {
		if err != nil {
			showErrAt(u.w, "Add the folder", err)
			return
		}
		if l == nil {
			return
		}
		u.importMusic([]string{localPath(l)})
	}, u.w)
	if l := musicDir(); l != nil {
		fd.SetLocation(l)
	}
	fd.Show()
	fd.Resize(fyne.NewSize(820, 560))
}

// importMusic adds songs off the UI thread (each is decoded once) and says
// how it went.
func (u *UI) importMusic(paths []string) {
	u.toast.noteUntilReplaced("Adding music…")
	u.background(func() {
		res := u.svc.ImportMusic(paths, func(done, total int) {
			if total > 1 && done < total {
				fyne.Do(func() { u.toast.noteUntilReplaced(fmt.Sprintf("Adding songs… %d of %d", done, total)) })
			}
		})
		fyne.Do(func() { u.musicAdded(res) })
	})
}

// musicAdded reports an import: a notice for what was added, and a dialog
// listing what wasn't.
func (u *UI) musicAdded(res app.MusicImport) {
	var parts []string
	if n := len(res.Added); n > 0 {
		parts = append(parts, "Added "+plural(n, "song"))
	}
	if res.Already > 0 {
		parts = append(parts, fmt.Sprintf("%s already in your music", plural(res.Already, "song")))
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
