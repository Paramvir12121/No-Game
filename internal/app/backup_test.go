package app

import (
	"archive/zip"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

var backupNow = time.Date(2026, 10, 18, 9, 0, 0, 0, time.Local)

// dataEnv is a service on a database in its own data folder, as the app
// runs: dir/nogame.db, dir/music, dir/backgrounds.
type dataEnv struct {
	dir string
	st  *store.Store
	s   *Service
}

func newDataEnv(t *testing.T, task string) *dataEnv {
	t.Helper()
	e := &dataEnv{dir: t.TempDir()}
	e.open(t)
	if _, err := e.s.QuickAdd(task); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *dataEnv) unlockFor(t *testing.T, a Action) string {
	t.Helper()
	return unlockService(t, e.s, a)
}

func (e *dataEnv) open(t *testing.T) {
	t.Helper()
	st, err := store.Open(filepath.Join(e.dir, backupDB))
	if err != nil {
		t.Fatal(err)
	}
	e.st = st
	t.Cleanup(func() { st.Close() })
	e.s, err = New(Options{Store: st, Controller: platform.NewFake(), DataDir: e.dir, Now: func() time.Time { return backupNow }})
	if err != nil {
		t.Fatal(err)
	}
	relax(t, e.s)
}

// closeDB closes the database, as the app does before it restarts.
func (e *dataEnv) closeDB(t *testing.T) {
	t.Helper()
	if err := e.st.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// withMedia adds a song with a cover, a song whose file has gone missing,
// a background image and a file the database doesn't refer to.
func (e *dataEnv) withMedia(t *testing.T) {
	t.Helper()
	writeFile(t, filepath.Join(e.dir, "music", "abc.mp3"), "song")
	writeFile(t, filepath.Join(e.dir, "music", "abc.jpg"), "cover")
	writeFile(t, filepath.Join(e.dir, "music", "stray.mp3"), "not in the library")
	for _, tr := range []model.MusicTrack{
		{Title: "Song", File: "abc.mp3", Hash: "abc", Cover: "abc.jpg", AddedAt: backupNow},
		{Title: "Gone", File: "gone.mp3", Hash: "gone", AddedAt: backupNow},
	} {
		if _, err := e.st.AddMusicTrack(tr); err != nil {
			t.Fatal(err)
		}
	}
	bg := filepath.Join(e.dir, "backgrounds", "background-1.jpg")
	writeFile(t, bg, "picture")
	older := filepath.Join(e.dir, "backgrounds", "background-2.jpg")
	writeFile(t, older, "an image used before")
	clip := filepath.Join(e.dir, "backgrounds", "video-3.gif")
	writeFile(t, clip, "video")
	writeFile(t, VideoPoster(clip), "still")
	st := e.s.Settings()
	st.BackgroundImage, st.RecentBackgrounds = bg, []string{bg, older}
	st.BackgroundVideo, st.BackgroundShow = clip, model.BackgroundShowVideo
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
}

func zipNames(t *testing.T, p string) []string {
	t.Helper()
	zr, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var out []string
	for _, f := range zr.File {
		out = append(out, f.Name)
	}
	return out
}

func taskTitles(t *testing.T, dbPath string) []string {
	t.Helper()
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ts, err := st.Tasks()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range ts {
		out = append(out, x.Title)
	}
	return out
}

func TestBackupAndRestore(t *testing.T) {
	from := newDataEnv(t, "From the backup")
	from.withMedia(t)
	if err := from.st.SetKV("sync.epoch", "before"); err != nil { // its change log's name
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), BackupName(backupNow))
	if !strings.HasSuffix(zipPath, "No-Game backup 2026-10-18.zip") {
		t.Fatalf("name: %s", zipPath)
	}
	res, err := from.s.Backup(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if res.Files != 6 || res.Size == 0 || res.Path != zipPath {
		t.Fatalf("result: %+v", res)
	}
	got := strings.Join(zipNames(t, zipPath), " ")
	if got != "nogame.db backgrounds/background-1.jpg backgrounds/background-2.jpg backgrounds/video-3.gif backgrounds/video-3.jpg music/abc.jpg music/abc.mp3" {
		t.Fatalf("in the zip: %s", got)
	}
	if _, err := os.Stat(zipPath + ".partial"); err == nil {
		t.Fatal("the partial file should be gone")
	}
	info, err := ReadBackup(zipPath)
	if err != nil || info.Files != 6 || info.Created.IsZero() {
		t.Fatalf("read: %+v, %v", info, err)
	}

	to := newDataEnv(t, "Current")
	writeFile(t, filepath.Join(to.dir, "music", "old.mp3"), "old song")
	if err := to.s.StageRestore(zipPath, ""); err != nil {
		t.Fatal(err)
	}
	if titles := to.s.mustTitles(t); titles != "Current" {
		t.Fatalf("staging must not change the data in use: %s", titles)
	}
	to.closeDB(t)
	done, err := FinishRestore(to.dir, backupNow.Add(time.Minute))
	if err != nil || !done {
		t.Fatalf("finish: %v, %v", done, err)
	}
	if got := taskTitles(t, filepath.Join(to.dir, backupDB)); len(got) != 1 || got[0] != "From the backup" {
		t.Fatalf("restored tasks: %v", got)
	}
	if got := taskTitles(t, filepath.Join(to.dir, beforeRestore, backupDB)); len(got) != 1 || got[0] != "Current" {
		t.Fatalf("the data before the restore: %v", got)
	}
	// The restored change log has a new name: the phone syncs it all again.
	if st, err := store.Open(filepath.Join(to.dir, backupDB)); err == nil {
		v, ok, _ := st.GetKV("sync.epoch")
		st.Close()
		if !ok || v == "before" {
			t.Fatalf("the restored change log's name: %q", v)
		}
	}
	for _, p := range []string{"music/abc.mp3", "music/abc.jpg", "backgrounds/background-1.jpg", "before-restore/music/old.mp3"} {
		if _, err := os.Stat(filepath.Join(to.dir, p)); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range []string{"music/old.mp3", restoreDir, restorePartial, restoreJournal} {
		if _, err := os.Stat(filepath.Join(to.dir, p)); err == nil {
			t.Errorf("%s should be gone", p)
		}
	}
	to.open(t)
	if bg := to.s.Settings().BackgroundImage; bg != filepath.Join(to.dir, "backgrounds", "background-1.jpg") {
		t.Fatalf("the background should point into this data folder: %s", bg)
	}
	set := to.s.Settings()
	if v, ok := to.s.VideoShown(); !ok || v != filepath.Join(to.dir, "backgrounds", "video-3.gif") ||
		len(set.RecentBackgrounds) != 2 || set.RecentBackgrounds[1] != filepath.Join(to.dir, "backgrounds", "background-2.jpg") {
		t.Fatalf("the video and recent images should point into this data folder: %q %+v", v, set.RecentBackgrounds)
	}
	if n := len(to.s.MusicTracks()); n != 2 {
		t.Fatalf("songs: %d", n)
	}
	// Nothing staged: the next start changes nothing.
	to.closeDB(t)
	if done, err := FinishRestore(to.dir, backupNow.Add(2*time.Minute)); done || err != nil {
		t.Fatalf("second start: %v, %v", done, err)
	}
}

func (s *Service) mustTitles(t *testing.T) string {
	t.Helper()
	ts, err := s.Tasks()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, x := range ts {
		out = append(out, x.Title)
	}
	return strings.Join(out, ",")
}

// makeZip writes a zip with the given entries.
func makeZip(t *testing.T, entries map[string][]byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "backup.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(body)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

// dbBytes is a No-Game database's file, changed by fix.
func dbBytes(t *testing.T, fix func(*sql.DB)) []byte {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.db")
	st, err := store.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if fix != nil {
		fix(st.DB())
	}
	snap := filepath.Join(t.TempDir(), "snap.db")
	if err := st.BackupTo(snap); err != nil {
		t.Fatal(err)
	}
	st.Close()
	b, err := os.ReadFile(snap)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestReadBackupRefusesBadFiles(t *testing.T) {
	good := dbBytes(t, nil)
	newer := dbBytes(t, func(db *sql.DB) {
		if _, err := db.Exec(`INSERT INTO schema_version (version) VALUES (?)`, store.SchemaVersion()+1); err != nil {
			t.Fatal(err)
		}
	})
	other := func() []byte {
		p := filepath.Join(t.TempDir(), "other.db")
		db, _ := sql.Open("sqlite", "file:"+p)
		db.Exec(`CREATE TABLE notes (body TEXT)`)
		db.Close()
		b, _ := os.ReadFile(p)
		return b
	}()
	notZip := filepath.Join(t.TempDir(), "notes.zip")
	writeFile(t, notZip, "just text")
	cases := map[string]struct {
		path string
		want string
	}{
		"not a zip":            {notZip, "isn't a No-Game backup"},
		"no database":          {makeZip(t, map[string][]byte{"photo.jpg": []byte("x")}), "isn't a No-Game backup"},
		"another app's db":     {makeZip(t, map[string][]byte{"nogame.db": other}), "isn't a No-Game backup"},
		"not a database":       {makeZip(t, map[string][]byte{"nogame.db": []byte(strings.Repeat("junk", 100))}), "can't be used"},
		"newer schema":         {makeZip(t, map[string][]byte{"nogame.db": newer}), "newer version"},
		"parent folder":        {makeZip(t, map[string][]byte{"nogame.db": good, "../evil.exe": []byte("x")}), "unsafe name"},
		"parent inside":        {makeZip(t, map[string][]byte{"nogame.db": good, "music/../../evil.exe": []byte("x")}), "unsafe name"},
		"absolute":             {makeZip(t, map[string][]byte{"nogame.db": good, "/etc/evil": []byte("x")}), "unsafe name"},
		"drive letter":         {makeZip(t, map[string][]byte{"nogame.db": good, `C:\evil.exe`: []byte("x")}), "unsafe name"},
		"backslash parent dir": {makeZip(t, map[string][]byte{"nogame.db": good, `music\..\..\evil.exe`: []byte("x")}), "unsafe name"},
	}
	e := newDataEnv(t, "Current")
	for name, c := range cases {
		if _, err := ReadBackup(c.path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: read: %v, want %q", name, err, c.want)
		}
		if err := e.s.StageRestore(c.path, ""); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: stage: %v, want %q", name, err, c.want)
		}
		for _, p := range []string{restoreDir, restorePartial, "evil.exe"} {
			if _, err := os.Stat(filepath.Join(e.dir, p)); err == nil {
				t.Errorf("%s: %s must not exist", name, p)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(e.dir), "evil.exe")); err == nil {
		t.Fatal("a file was written outside the data folder")
	}
	// An older backup is fine: it is brought up to date when it opens.
	older := dbBytes(t, func(db *sql.DB) { db.Exec(`DELETE FROM schema_version WHERE version > 8`) })
	if _, err := ReadBackup(makeZip(t, map[string][]byte{"nogame.db": older, "readme.txt": []byte("ignored")})); err != nil {
		t.Fatalf("an older backup: %v", err)
	}
}

// Restoring replaces block lists, schedules and the password: refused
// while strict, and needs the password while blocking.
func TestRestoreFollowsTheBlockingRules(t *testing.T) {
	from := newDataEnv(t, "From the backup")
	zipPath := filepath.Join(t.TempDir(), "b.zip")
	if _, err := from.s.Backup(zipPath); err != nil {
		t.Fatal(err)
	}
	e := newDataEnv(t, "Current")
	st := e.s.Settings()
	st.Password, st.RequirePassword = "1234", true
	if err := e.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	// An old backup could bring back looser rules: restoring always needs
	// an unlock, blocking or not.
	if err := e.s.CanRestore(""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("nothing blocking: %v", err)
	}
	list := e.s.Settings().FocusBlockListID
	if err := e.s.StartManualFocus(list, 60, "", false); err != nil {
		t.Fatal(err)
	}
	if err := e.s.StageRestore(zipPath, ""); !errors.Is(err, ErrUnlock) {
		t.Fatalf("while blocking, without the password: %v", err)
	}
	if err := e.s.StageRestore(zipPath, "nope"); !errors.Is(err, ErrUnlock) {
		t.Fatalf("a wrong password: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, restoreDir)); err == nil {
		t.Fatal("nothing should be staged without the password")
	}
	if err := e.s.StageRestore(zipPath, e.unlockFor(t, ActRestore)); err != nil {
		t.Fatalf("with the password: %v", err)
	}
	os.RemoveAll(filepath.Join(e.dir, restoreDir))
	if err := e.s.StopManualFocus(e.unlockFor(t, ActStopFocus)); err != nil {
		t.Fatal(err)
	}
	if err := e.s.StartManualFocus(list, 60, "", true); err != nil {
		t.Fatal(err)
	}
	if err := e.s.StageRestore(zipPath, e.unlockFor(t, ActRestore)); !errors.Is(err, ErrStrict) {
		t.Fatalf("while strict: %v", err)
	}
}

// stagedEnv is a data folder with a restore staged, its database closed.
func stagedEnv(t *testing.T) *dataEnv {
	t.Helper()
	from := newDataEnv(t, "From the backup")
	from.withMedia(t)
	zipPath := filepath.Join(t.TempDir(), "b.zip")
	if _, err := from.s.Backup(zipPath); err != nil {
		t.Fatal(err)
	}
	e := newDataEnv(t, "Current")
	writeFile(t, filepath.Join(e.dir, "music", "old.mp3"), "old song")
	if err := e.s.StageRestore(zipPath, ""); err != nil {
		t.Fatal(err)
	}
	e.closeDB(t)
	return e
}

func TestFinishRestoreFailingMidwayKeepsTheData(t *testing.T) {
	e := stagedEnv(t)
	calls, failed := 0, false
	rename = func(from, to string) error {
		// The current data is moved away and the staged database put in
		// place; moving the music in fails (once: putting it back works).
		calls++
		if !failed && strings.HasPrefix(from, filepath.Join(e.dir, restoreDir, "music")) {
			failed = true
			return errors.New("the folder is in use")
		}
		return os.Rename(from, to)
	}
	defer func() { rename = os.Rename }()
	done, err := FinishRestore(e.dir, backupNow.Add(time.Minute))
	if done || err == nil || !strings.Contains(err.Error(), "left as it was") {
		t.Fatalf("finish: %v, %v", done, err)
	}
	if calls < 3 {
		t.Fatalf("it should fail midway: %d renames", calls)
	}
	if got := taskTitles(t, filepath.Join(e.dir, backupDB)); len(got) != 1 || got[0] != "Current" {
		t.Fatalf("the database in place: %v", got)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "music", "old.mp3")); err != nil {
		t.Fatal("the music should be back")
	}
	for _, p := range []string{restoreDir, restoreJournal} {
		if _, err := os.Stat(filepath.Join(e.dir, p)); err == nil {
			t.Errorf("%s should be gone, so the next start doesn't try again", p)
		}
	}
}

// When the first journal can't be written (the disk is full), nothing has
// been moved: the backup isn't restored, the data stays as it was, and the
// next start is a normal one.
func TestFinishRestoreWhenTheJournalCantBeWritten(t *testing.T) {
	e := stagedEnv(t)
	tmp := filepath.Join(e.dir, restoreJournal+".tmp")
	if err := os.Mkdir(tmp, 0o755); err != nil { // so it can't be created
		t.Fatal(err)
	}
	done, err := FinishRestore(e.dir, backupNow.Add(time.Minute))
	var hard *swapError
	if done || err == nil || errors.As(err, &hard) || !strings.Contains(err.Error(), "couldn't be restored") {
		t.Fatalf("finish: %v, %v", done, err)
	}
	if got := taskTitles(t, filepath.Join(e.dir, backupDB)); len(got) != 1 || got[0] != "Current" {
		t.Fatalf("the database in place: %v", got)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "music", "old.mp3")); err != nil {
		t.Fatal("the music should stay")
	}
	for _, p := range []string{restoreDir, restoreJournal} {
		if _, err := os.Stat(filepath.Join(e.dir, p)); err == nil {
			t.Errorf("%s should be gone, so the next start doesn't try again", p)
		}
	}
	if done, err := FinishRestore(e.dir, backupNow.Add(2*time.Minute)); done || err != nil {
		t.Fatalf("next start: %v, %v", done, err)
	}
	if got := taskTitles(t, filepath.Join(e.dir, backupDB)); len(got) != 1 || got[0] != "Current" {
		t.Fatalf("after the next start: %v", got)
	}
}

// A swap cut short (power lost) is undone at the next start, which then
// restores the backup properly.
func TestFinishRestoreAfterAnInterruptedSwap(t *testing.T) {
	e := stagedEnv(t)
	before := filepath.Join(e.dir, beforeRestore)
	os.Mkdir(before, 0o755)
	j := &swapJournal{Moved: []string{backupDB, "music"}, Placed: []string{backupDB}}
	if err := j.save(e.dir); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]string{
		{filepath.Join(e.dir, backupDB), filepath.Join(before, backupDB)},
		{filepath.Join(e.dir, "music"), filepath.Join(before, "music")},
		{filepath.Join(e.dir, restoreDir, backupDB), filepath.Join(e.dir, backupDB)},
	} {
		if err := os.Rename(m[0], m[1]); err != nil {
			t.Fatal(err)
		}
	}
	done, err := FinishRestore(e.dir, backupNow.Add(time.Minute))
	if err != nil || !done {
		t.Fatalf("finish: %v, %v", done, err)
	}
	if got := taskTitles(t, filepath.Join(e.dir, backupDB)); len(got) != 1 || got[0] != "From the backup" {
		t.Fatalf("restored: %v", got)
	}
	if got := taskTitles(t, filepath.Join(before, backupDB)); len(got) != 1 || got[0] != "Current" {
		t.Fatalf("before the restore: %v", got)
	}
	if _, err := os.Stat(filepath.Join(before, "music", "old.mp3")); err != nil {
		t.Fatal("the old music should be kept")
	}
}

func TestFinishRestoreDropsAStaleOrBlockedRestore(t *testing.T) {
	e := stagedEnv(t)
	var skip *RestoreSkipped
	if done, err := FinishRestore(e.dir, backupNow.Add(time.Hour)); done || !errors.As(err, &skip) {
		t.Fatalf("an hour later: %v, %v", done, err)
	}
	if got := taskTitles(t, filepath.Join(e.dir, backupDB)); len(got) != 1 || got[0] != "Current" {
		t.Fatalf("the data must be as it was: %v", got)
	}
	if _, err := os.Stat(filepath.Join(e.dir, restoreDir)); err == nil {
		t.Fatal("a dropped restore should be removed")
	}

	e = stagedEnv(t)
	e.open(t)
	if err := e.s.StartManualFocus(e.s.Settings().FocusBlockListID, 60, "", true); err != nil {
		t.Fatal(err)
	}
	e.closeDB(t)
	if done, err := FinishRestore(e.dir, backupNow.Add(time.Minute)); done || !errors.As(err, &skip) || !strings.Contains(err.Error(), "strict") {
		t.Fatalf("a strict block began meanwhile: %v, %v", done, err)
	}
	if got := taskTitles(t, filepath.Join(e.dir, backupDB)); len(got) != 1 || got[0] != "Current" {
		t.Fatalf("the data must be as it was: %v", got)
	}
}

// When putting the data back fails too, nothing is deleted: the next
// start puts it back from the journal and restores the backup.
func TestFinishRestoreWhenUndoingFailsToo(t *testing.T) {
	e := stagedEnv(t)
	moved := false
	rename = func(from, to string) error {
		// The current music moves away; the backup's, and putting the
		// current one back, fail.
		if strings.HasSuffix(from, string(filepath.Separator)+"music") {
			if moved {
				return errors.New("the folder is in use")
			}
			moved = true
		}
		return os.Rename(from, to)
	}
	done, err := FinishRestore(e.dir, backupNow.Add(time.Minute))
	rename = os.Rename
	if done || err == nil || !strings.Contains(err.Error(), beforeRestore) {
		t.Fatalf("finish: %v, %v", done, err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, restoreJournal)); err != nil {
		t.Fatal("the journal must stay for the next start")
	}
	done, err = FinishRestore(e.dir, backupNow.Add(2*time.Minute))
	if err != nil || !done {
		t.Fatalf("next start: %v, %v", done, err)
	}
	if got := taskTitles(t, filepath.Join(e.dir, backupDB)); len(got) != 1 || got[0] != "From the backup" {
		t.Fatalf("restored: %v", got)
	}
	if got := taskTitles(t, filepath.Join(e.dir, beforeRestore, backupDB)); len(got) != 1 || got[0] != "Current" {
		t.Fatalf("before the restore: %v", got)
	}
}

// A swap record that can't be read with no backup waiting is stray: it is
// dropped, the data in place stays and before-restore (an earlier
// restore's copy, here with a -wal of its own) isn't touched. With a
// backup waiting, a swap may have been under way: nothing is moved and
// the start stops, saying where both copies are.
func TestFinishRestoreWithAnUnreadableRecord(t *testing.T) {
	e := newDataEnv(t, "Current")
	e.closeDB(t)
	old := filepath.Join(e.dir, beforeRestore)
	writeFile(t, filepath.Join(old, backupDB+"-wal"), "an old restore's wal")
	writeFile(t, filepath.Join(e.dir, restoreJournal), "{broken")
	if done, err := FinishRestore(e.dir, backupNow); err != nil || done {
		t.Fatalf("finish: %v, %v", done, err)
	}
	if got := taskTitles(t, filepath.Join(e.dir, backupDB)); len(got) != 1 || got[0] != "Current" {
		t.Fatalf("the data must stay: %v", got)
	}
	if _, err := os.Stat(filepath.Join(old, backupDB+"-wal")); err != nil {
		t.Fatal("before-restore is left alone")
	}
	if _, err := os.Stat(filepath.Join(e.dir, restoreJournal)); err == nil {
		t.Fatal("the record is dropped")
	}

	s := stagedEnv(t)
	writeFile(t, filepath.Join(s.dir, restoreJournal), "\x00\x00")
	done, err := FinishRestore(s.dir, backupNow.Add(time.Minute))
	if done || err == nil || !strings.Contains(err.Error(), beforeRestore) {
		t.Fatalf("with a backup waiting: %v, %v", done, err)
	}
	if got := taskTitles(t, filepath.Join(s.dir, backupDB)); len(got) != 1 || got[0] != "Current" {
		t.Fatalf("nothing moved: %v", got)
	}
}

// A backup from before a password was set doesn't take it away: the
// password and the protection settings stay as they are.
func TestRestoreKeepsTheProtection(t *testing.T) {
	from := newDataEnv(t, "From the backup")
	fst := from.s.Settings()
	fst.Watchdog, fst.FlowMaxBreakMin = false, 60 // the watchdog stays as it is; Flow is the backup's
	if err := from.s.applySettings(fst); err != nil {
		t.Fatal(err)
	}
	// A change waiting in the backup, long due by the time it's restored,
	// and an unlock made then.
	if _, err := from.st.AddPending(model.PendingChange{Kind: model.PendingSetting, Key: "password", Label: "Remove the password",
		Payload: `""`, CreatedAt: backupNow, DueAt: backupNow.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	from.unlockFor(t, ActPause)
	zipPath := filepath.Join(t.TempDir(), "b.zip")
	if _, err := from.s.Backup(zipPath); err != nil {
		t.Fatal(err)
	}
	to := newDataEnv(t, "Current")
	st := to.s.Settings()
	st.Password, st.DailyOverrideBudget, st.CoolOffMin = "1234", 1, 30
	st.TimerLevel, st.TimerWaitSec = model.LevelWait, 90 // the backup's is No restriction
	if err := to.s.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	// Today's pauses used: a restore doesn't give them back (nor carry on
	// the pause itself: the blocks are numbered differently in the backup).
	if _, err := to.st.AddOverride(model.Override{Source: model.SourceSchedule, SourceID: 1, CreatedAt: backupNow,
		Until: backupNow.Add(time.Hour), Reason: "pause"}); err != nil {
		t.Fatal(err)
	}
	if err := to.s.StageRestore(zipPath, to.unlockFor(t, ActRestore)); err != nil {
		t.Fatal(err)
	}
	to.closeDB(t)
	if done, err := FinishRestore(to.dir, backupNow.Add(time.Minute)); err != nil || !done {
		t.Fatalf("finish: %v, %v", done, err)
	}
	if got := taskTitles(t, filepath.Join(to.dir, backupDB)); len(got) != 1 || got[0] != "From the backup" {
		t.Fatalf("restored tasks: %v", got)
	}
	st2, err := store.Open(filepath.Join(to.dir, backupDB))
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	got, _ := st2.Settings()
	if got.Password != "1234" || !got.RequirePassword || got.DailyOverrideBudget != 1 || got.CoolOffMin != 30 ||
		!got.Watchdog || got.TimerLevel != model.LevelWait || got.TimerWaitSec != 90 ||
		got.FlowMaxBreakMin != 60 { // Flow's settings are data: the backup's
		t.Fatalf("protection after the restore: %+v", got)
	}
	if ps, _ := st2.PendingChanges(); len(ps) != 0 {
		t.Fatalf("the backup's waiting changes come back: %+v", ps)
	}
	// The unlocks are today's, not the backup's: the set to type stays as
	// long.
	if us, _ := st2.UnlocksSince(time.Time{}); len(us) != 1 || us[0].Action != string(ActRestore) {
		t.Fatalf("unlocks after the restore: %+v", us)
	}
	if n, _ := st2.CountOverridesSince(backupNow.Add(-time.Minute)); n != 1 {
		t.Fatalf("today's pauses after the restore: %d", n)
	}
	if ov, _ := st2.ActiveOverrides(backupNow.Add(2 * time.Minute)); len(ov) != 0 {
		t.Fatalf("a pause carried on: %+v", ov)
	}
}
