package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// threeSongs adds three songs, and a playlist "Mix" of the last two in the
// other order. It returns the songs' ids and the playlist's.
func threeSongs(t *testing.T, u *UI) (ids []int64, mix int64) {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	for i, name := range []string{"one", "two", "three"} {
		p := filepath.Join(dir, name+".wav")
		writeTestTone(t, p, 300+float64(i)*60)
		paths = append(paths, p)
	}
	res := u.svc.ImportMusic(paths, nil)
	if len(res.Added) != 3 {
		t.Fatal(res)
	}
	p, err := u.svc.CreateMusicPlaylist("Mix")
	if err != nil {
		t.Fatal(err)
	}
	if err := u.svc.AddToMusicPlaylist(p.ID, res.Songs[2], res.Songs[1]); err != nil {
		t.Fatal(err)
	}
	u.music.libraryChanged()
	return res.Songs, p.ID
}

// The player plays from one list: All songs, Favourites or a playlist.
// Played, a playlist goes on with its own songs; one deleted leaves All
// songs playing; an empty one plays nothing. The list is remembered, and
// "Play favourites only" of before becomes Favourites.
func TestMusicPlaysFromAPlaylist(t *testing.T) {
	u, _ := musicUI(t)
	ids, mix := threeSongs(t, u)
	c := u.music
	if c.src != srcAll || c.q.Len() != 3 {
		t.Fatalf("at first: All songs (%d), %d songs", c.src, c.q.Len())
	}
	c.playSource(mix)
	if c.src != mix || c.cur != ids[2] || !c.playing || c.q.Len() != 2 {
		t.Fatalf("Mix: from %d, song %d, playing %v, %d songs", c.src, c.cur, c.playing, c.q.Len())
	}
	c.next()
	if c.cur != ids[1] {
		t.Fatal("Mix goes on in its order")
	}
	var p musicPrefs
	u.svc.LoadPref(musicPrefKey, &p)
	if p.Source != mix {
		t.Fatalf("the list is remembered: %d", p.Source)
	}
	if u.svc.MusicPlaylists()[0].ID != mix {
		t.Fatal("played: the most recent")
	}

	// Picked from All songs, a song plays and All songs goes on after it.
	c.pickFrom(srcAll, ids[0])
	if c.src != srcAll || c.q.Len() != 3 {
		t.Fatal("picked in All songs: All songs goes on")
	}

	// Deleted while it plays: All songs, the song playing on.
	c.playSource(mix)
	playing := c.cur
	if err := u.svc.DeleteMusicPlaylist(mix); err != nil {
		t.Fatal(err)
	}
	c.libraryChanged()
	if c.src != srcAll || c.cur != playing || !c.playing {
		t.Fatalf("Mix deleted: from %d, song %d (was %d), playing %v", c.src, c.cur, playing, c.playing)
	}

	// Favourites with none starred plays nothing.
	c.pause()
	c.playSource(srcFavourites)
	if c.playing || c.src != srcFavourites {
		t.Fatal("no favourites: nothing plays")
	}

	// Before playlists, "Play favourites only" was on: Favourites now.
	u.svc.SavePref(musicPrefKey, musicPrefs{FavOnly: true, Volume: 0.5})
	if c2 := newMusicCtl(u); c2.src != srcFavourites {
		t.Fatalf("old favourites only: from %d", c2.src)
	}
}

// The Music dialog: the lists to play from on top (All songs, Favourites,
// the playlists, the most recent first, New playlist), Add songs at the
// title's right, and a one-line footer with the songs' count beside Close.
func TestMusicDialogLayout(t *testing.T) {
	u, _ := musicUI(t)
	_, mix := threeSongs(t, u)
	if _, err := u.svc.CreateMusicPlaylist("Rain"); err != nil { // newer than Mix
		t.Fatal(err)
	}
	u.music.libraryChanged()
	u.showMusicList()
	l := u.songList
	top := u.w.Canvas().Overlays().Top()
	chipNames := func() (out []string) {
		for _, o := range u.songList.chips.Objects {
			out = append(out, o.(*listChip).name)
		}
		return out
	}
	if got := strings.Join(chipNames(), ", "); got != "All songs, Favourites, Rain, Mix, New playlist" {
		t.Fatalf("the row: %s", got)
	}
	if ch := l.chips.Objects[0].(*listChip); !ch.selected || ch.count != 3 {
		t.Fatalf("All songs shown, 3 songs: %v %d", ch.selected, ch.count)
	}

	abs := func(o fyne.CanvasObject) fyne.Position {
		return fyne.CurrentApp().Driver().AbsolutePositionForObject(o)
	}
	var add fyne.CanvasObject // the button as placed (dialogButton gives Fyne's, inside it)
	for _, b := range deepFind[*kbButton](top) {
		if b.Text == "Add songs" {
			add = b
		}
	}
	if add == nil {
		t.Fatal("no Add songs")
	}
	var title *canvas.Text
	for _, x := range deepFind[*canvas.Text](top) {
		if x.Text == "Music" {
			title = x
		}
	}
	if title == nil || abs(add).Y > abs(title).Y+title.Size().Height || abs(add).X < abs(l.chips).X+400 {
		t.Fatalf("Add songs at the title's right: %v, the title at %v", abs(add), abs(title))
	}
	if abs(add).Y > abs(l.chips).Y {
		t.Fatal("Add songs is above the lists")
	}
	for _, b := range deepFind[*widget.Button](top) {
		if strings.HasPrefix(b.Text, "Add a folder") {
			t.Fatal("no Add a folder button: Add songs offers it")
		}
	}
	closeBtn := dialogButton(t, u, "Close")
	if l.count.Text != "3 songs · 3s" && !strings.HasPrefix(l.count.Text, "3 songs · ") {
		t.Fatalf("the footer: %q", l.count.Text)
	}
	if d := abs(l.count).Y - abs(closeBtn).Y; d < 0 || d > closeBtn.Size().Height {
		t.Fatal("the count is beside Close, in one row")
	}
	for _, lbl := range deepFind[*widget.Label](top) {
		if strings.Contains(lbl.Text, "Click a song") || strings.Contains(lbl.Text, "data folder") {
			t.Fatalf("no long footer: %q", lbl.Text)
		}
	}

	// Mix picked: its two songs, Play plays it (after Rain was made), its
	// chip marked playing.
	time.Sleep(5 * time.Millisecond)
	test.Tap(l.chips.Objects[3].(*listChip))
	if l.view != mix || len(l.sort.keys) != 2 || !l.more.Visible() {
		t.Fatalf("Mix shown: view %d, %d songs", l.view, len(l.sort.keys))
	}
	test.Tap(l.play)
	if u.music.src != mix || !u.music.playing {
		t.Fatal("Play plays the list shown")
	}
	if ch := l.chips.Objects[3].(*listChip); !ch.playing || ch.name != "Mix" {
		t.Fatal("the row stays as it was while open, Mix marked playing")
	}
	closeDialogs(u)
	u.songList = nil
	u.music.listChanged = nil
	u.showMusicList()
	if got := strings.Join(chipNames(), ", "); got != "All songs, Favourites, Mix, Rain, New playlist" || u.songList.view != mix {
		t.Fatalf("opened again: %s, showing %d", got, u.songList.view)
	}
}

// From a song's row: put it in a playlist or take it off one, or make a
// new playlist with it. In a playlist, its row takes it off the playlist
// only; New playlist, Rename and Delete work on the row of lists; a folder
// added opens its playlist.
func TestMusicDialogPlaylistActions(t *testing.T) {
	u, _ := musicUI(t)
	ids, mix := threeSongs(t, u)
	u.showMusicList()
	l := u.songList
	tracks := func(id int64) []int64 {
		p, _ := u.music.playlist(id)
		return p.Tracks
	}
	menuItem := func(m *fyne.Menu, label string) *fyne.MenuItem {
		t.Helper()
		for _, it := range m.Items {
			if it.Label == label {
				return it
			}
		}
		t.Fatalf("no %q", label)
		return nil
	}
	refresh := func() { u.music.libraryChanged() } // the service's event, now

	m := l.playlistsMenu(ids[0])
	if menuItem(m, "Mix").Checked {
		t.Fatal("one isn't in Mix")
	}
	menuItem(m, "Mix").Action()
	refresh()
	if !slices.Equal(tracks(mix), []int64{ids[2], ids[1], ids[0]}) || !menuItem(l.playlistsMenu(ids[0]), "Mix").Checked {
		t.Fatalf("put in Mix: %v", tracks(mix))
	}
	menuItem(l.playlistsMenu(ids[0]), "Mix").Action()
	refresh()
	if len(tracks(mix)) != 2 {
		t.Fatal("ticked again: taken off Mix")
	}

	// A new playlist with the song in it, shown.
	menuItem(l.playlistsMenu(ids[0]), "New playlist…").Action()
	name := deepFind[*widget.Entry](u.w.Canvas().Overlays().Top())[0]
	name.SetText("mix")
	test.Tap(dialogButton(t, u, "Make"))
	if !strings.Contains(labelsText(u.w.Canvas().Overlays().Top()), "already a playlist") {
		t.Fatal("a name taken keeps the dialog open and says so")
	}
	name.SetText("Focus")
	test.Tap(dialogButton(t, u, "Make"))
	focus := u.music.lists[0]
	if focus.Name != "Focus" || !slices.Equal(focus.Tracks, []int64{ids[0]}) || l.view != focus.ID {
		t.Fatalf("made and shown: %+v, showing %d", focus, l.view)
	}

	// In a playlist, a song's row takes it off the playlist, not the music.
	l.showView(mix)
	off := findAll[*musicButton](l.sort.rows.Objects[0])
	test.Tap(off[len(off)-1])
	refresh()
	if len(tracks(mix)) != 1 || len(u.music.tracks()) != 3 {
		t.Fatalf("taken off Mix only: %v, %d songs", tracks(mix), len(u.music.tracks()))
	}

	// Rename and Delete.
	p, _ := u.music.playlist(mix)
	menuItem(l.listMenu(p), "Rename…").Action()
	deepFind[*widget.Entry](u.w.Canvas().Overlays().Top())[0].SetText("Evening")
	test.Tap(dialogButton(t, u, "Rename"))
	refresh()
	if p, _ := u.music.playlist(mix); p.Name != "Evening" {
		t.Fatalf("renamed: %q", p.Name)
	}
	menuItem(l.listMenu(p), "Delete playlist…").Action()
	test.Tap(dialogButton(t, u, "Yes"))
	refresh()
	if _, ok := u.music.playlist(mix); ok || l.view != srcAll || len(u.music.tracks()) != 3 {
		t.Fatal("deleted: All songs shown, the songs kept")
	}

	// A folder added as a new playlist: it is shown.
	dir := filepath.Join(t.TempDir(), "Lo-fi")
	os.Mkdir(dir, 0o755)
	writeTestTone(t, filepath.Join(dir, "four.wav"), 520)
	u.importMusic([]string{dir}, 0)
	folderAnswer(t, u, "A new playlist, “Lo-fi”", "Add")
	p, ok := u.music.playlist(l.view)
	if !ok || p.Name != "Lo-fi" || len(p.Tracks) != 1 {
		t.Fatalf("the folder's playlist shown: %+v", p)
	}
	// A song file added while a playlist is open goes in it too.
	song := filepath.Join(t.TempDir(), "five.wav")
	writeTestTone(t, song, 560)
	u.importMusic([]string{song}, l.view)
	refresh()
	if p, _ := u.music.playlist(l.view); len(p.Tracks) != 2 {
		t.Fatalf("added while Lo-fi is open: %v", p.Tracks)
	}
}

// folderAnswer picks choice in the question asked for folders being
// added, and taps button.
func folderAnswer(t *testing.T, u *UI, choice, button string) {
	t.Helper()
	radios := deepFind[*widget.RadioGroup](u.w.Canvas().Overlays().Top())
	if len(radios) != 1 || !slices.Contains(radios[0].Options, choice) {
		t.Fatalf("no %q to pick", choice)
	}
	radios[0].SetSelected(choice)
	test.Tap(dialogButton(t, u, button))
}

// Adding folders asks where their songs go besides All songs: a new
// playlist named after each, the current playlist (the one open in Music,
// else the one playing) or nowhere else. The last answer is offered first;
// Cancel adds nothing.
func TestMusicFolderAsksWhere(t *testing.T) {
	u, _ := musicUI(t)
	_, mix := threeSongs(t, u)
	c := u.music
	folder := func(name string, freq float64) string {
		dir := filepath.Join(t.TempDir(), name)
		os.Mkdir(dir, 0o755)
		writeTestTone(t, filepath.Join(dir, name+".wav"), freq)
		return dir
	}
	options := func() []string {
		t.Helper()
		radios := deepFind[*widget.RadioGroup](u.w.Canvas().Overlays().Top())
		if len(radios) != 1 {
			t.Fatal("no question asked")
		}
		return append(radios[0].Options, "selected: "+radios[0].Selected)
	}
	names := func() (out []string) {
		for _, p := range u.svc.MusicPlaylists() {
			out = append(out, p.Name)
		}
		slices.Sort(out)
		return out
	}

	// Mix open in Music: it is the current playlist.
	u.showMusicList()
	u.songList.showView(mix)
	u.importMusic([]string{folder("Lo-fi", 500)}, 0)
	if got := strings.Join(options(), " | "); got != "A new playlist, “Lo-fi” | The current playlist, “Mix” | All songs only | selected: A new playlist, “Lo-fi”" {
		t.Fatalf("asked: %s", got)
	}
	folderAnswer(t, u, "The current playlist, “Mix”", "Add")
	if p, _ := c.playlist(mix); len(p.Tracks) != 3 || !slices.Equal(names(), []string{"Mix"}) {
		t.Fatalf("into Mix: %v, playlists %v", p.Tracks, names())
	}
	if u.toast.noteMsg.Text != "Added 1 song · in the playlist “Mix”" {
		t.Fatalf("notice %q", u.toast.noteMsg.Text)
	}

	// The last answer comes first; All songs only makes no playlist.
	u.importMusic([]string{folder("Rainy", 540)}, 0)
	if got := options(); got[len(got)-1] != "selected: The current playlist, “Mix”" {
		t.Fatalf("the last answer first: %v", got)
	}
	folderAnswer(t, u, "All songs only", "Add")
	if p, _ := c.playlist(mix); len(c.tracks()) != 5 || len(p.Tracks) != 3 || len(names()) != 1 {
		t.Fatalf("All songs only: %d songs, Mix %v, playlists %v", len(c.tracks()), p.Tracks, names())
	}
	if u.toast.noteMsg.Text != "Added 1 song" {
		t.Fatalf("notice %q", u.toast.noteMsg.Text)
	}

	// Cancel adds nothing.
	u.importMusic([]string{folder("Night", 580)}, 0)
	test.Tap(dialogButton(t, u, "Cancel"))
	if len(c.tracks()) != 5 {
		t.Fatal("cancelled: nothing added")
	}

	// Music closed, All songs playing: no current playlist. Two folders,
	// each its own playlist; a folder named as a playlist is goes in it.
	closeDialogs(u)
	u.songList, c.listChanged = nil, nil
	c.setSource(srcAll)
	u.importMusic([]string{folder("Dawn", 620), folder("Dusk", 660)}, 0)
	if got := strings.Join(options(), " | "); got != "A new playlist for each folder, named after it | All songs only | selected: All songs only" {
		t.Fatalf("asked: %s", got)
	}
	folderAnswer(t, u, "A new playlist for each folder, named after it", "Add")
	if !slices.Equal(names(), []string{"Dawn", "Dusk", "Mix"}) || u.toast.noteMsg.Text != "Added 2 songs · in 2 playlists" {
		t.Fatalf("a playlist each: %v, %q", names(), u.toast.noteMsg.Text)
	}
	u.importMusic([]string{folder("Mix", 700)}, 0)
	folderAnswer(t, u, "The playlist “Mix” (named after the folder)", "Add")
	if p, _ := c.playlist(mix); len(p.Tracks) != 4 || len(names()) != 3 {
		t.Fatalf("into the playlist named as the folder: %v, %v", p.Tracks, names())
	}
}
