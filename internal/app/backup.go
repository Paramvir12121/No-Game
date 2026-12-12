package app

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"nogame/internal/stats"
	"nogame/internal/store"
	"nogame/internal/syncer"
)

// A backup is one .zip: a snapshot of the database (nogame.db) and the
// files it refers to in the data folder, under the same names: songs and
// their covers in music/, the background image in backgrounds/.
//
// Restoring happens in two steps, because the running app holds the
// database open. StageRestore unpacks a checked backup into the data
// folder's "restore" folder; the app then restarts, and FinishRestore, run
// before the database is opened, moves the current data to
// "before-restore" and the staged data into its place.

const (
	backupDB       = "nogame.db"
	restoreDir     = "restore"           // a staged restore, applied at the next start
	restorePartial = "restore.partial"   // a restore being staged
	restoreReady   = "restore-ready"     // in restoreDir, written last: when it was staged
	beforeRestore  = "before-restore"    // the data as it was before the last restore
	restoreJournal = "restore-swap.json" // what a swap in progress has moved
	restoreMaxAge  = 10 * time.Minute    // a staged restore older than this is dropped
	backupMusic    = "music"
	backupBgs      = "backgrounds"
	backupMaxEntry = 2 << 30 // bytes; no file of ours is bigger
	dirPerm        = 0o755
)

// restoreItems are what a restore replaces, in the data folder.
var restoreItems = []string{backupDB, backupDB + "-wal", backupDB + "-shm", backupMusic, backupBgs}

// ErrNotBackup is returned for a file that isn't a No-Game backup.
var ErrNotBackup = errors.New("this file isn't a No-Game backup")

// BackupResult is what Backup wrote.
type BackupResult struct {
	Path  string
	Size  int64 // bytes
	Files int   // songs, covers and background images in it
}

// BackupInfo describes a backup file.
type BackupInfo struct {
	Created time.Time // when it was made
	Files   int       // songs, covers and background images in it
}

// Backup writes a backup of all data to path (a .zip). It reads the
// database as of one moment, while the app keeps running, and can take a
// while with a lot of music: call it off the UI thread.
func (s *Service) Backup(dst string) (BackupResult, error) {
	tmp, err := os.MkdirTemp("", "nogame-backup-")
	if err != nil {
		return BackupResult{}, err
	}
	defer os.RemoveAll(tmp)
	snap := filepath.Join(tmp, backupDB)
	if err := s.st.BackupTo(snap); err != nil {
		return BackupResult{}, err
	}
	files, err := backupFiles(snap, s.dataDir)
	if err != nil {
		return BackupResult{}, err
	}
	// Written next to the destination and renamed at the end, so a backup
	// that fails halfway leaves no broken .zip behind.
	part := dst + ".partial"
	n, err := writeBackup(part, snap, s.dataDir, files, s.now())
	if err == nil {
		err = os.Rename(part, dst)
	}
	if err != nil {
		os.Remove(part)
		return BackupResult{}, fmt.Errorf("writing the backup: %w", err)
	}
	res := BackupResult{Path: dst, Files: n}
	if fi, err := os.Stat(dst); err == nil {
		res.Size = fi.Size()
	}
	s.log.Info("backup written", "path", dst, "size", res.Size, "files", n)
	return res, nil
}

// backupFiles lists the data-folder files the snapshot refers to, as
// slash-separated paths relative to the data folder.
func backupFiles(snap, dataDir string) ([]string, error) {
	st, err := store.Open(snap) // a copy of our own: opening it changes nothing that matters
	if err != nil {
		return nil, err
	}
	defer st.Close()
	tracks, err := st.MusicTracks()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range tracks {
		for _, f := range []string{t.File, t.Cover} {
			if f != "" && filepath.IsLocal(f) {
				out = append(out, backupMusic+"/"+filepath.ToSlash(f))
			}
		}
	}
	set, err := st.Settings()
	if err != nil {
		return nil, err
	}
	for _, p := range backgroundFiles(set) {
		if rel, ok := managedBackground(dataDir, p); ok {
			out = append(out, backupBgs+"/"+rel)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// managedBackground returns a background's name in the backgrounds
// folder, if it is one of our copies there.
func managedBackground(dataDir, p string) (string, bool) {
	if p == "" {
		return "", false
	}
	rel, err := filepath.Rel(filepath.Join(dataDir, backupBgs), p)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// writeBackup writes the zip and returns how many data files are in it. A
// file the database refers to but that is missing is left out.
func writeBackup(dst, snap, dataDir string, files []string, now time.Time) (int, error) {
	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	zw := zip.NewWriter(out)
	add := func(name, src string, method uint16) error {
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer in.Close()
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: now})
		if err != nil {
			return err
		}
		_, err = io.Copy(w, in)
		return err
	}
	n := 0
	err = add(backupDB, snap, zip.Deflate)
	for _, f := range files {
		if err != nil {
			break
		}
		// Songs and pictures are compressed already.
		if err = add(f, filepath.Join(dataDir, filepath.FromSlash(f)), zip.Store); errors.Is(err, fs.ErrNotExist) {
			slog.Warn("backup: file missing", "file", f)
			err = nil
			continue
		}
		n++
	}
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return n, err
}

// backupEntry checks a zip entry's name. It returns the entry's path
// relative to the data folder ("" for one a backup doesn't restore, such as
// a folder entry), or an error for a name that could point outside the
// folder it is unpacked into ("../x", "/x", "C:\x").
func backupEntry(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, `\:`) || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("this backup has a file with an unsafe name (%q), so it wasn't used", name)
	}
	parts := strings.Split(strings.TrimSuffix(name, "/"), "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return "", fmt.Errorf("this backup has a file with an unsafe name (%q), so it wasn't used", name)
		}
	}
	switch {
	case strings.HasSuffix(name, "/"):
		return "", nil
	case name == backupDB:
		return name, nil
	case len(parts) > 1 && (parts[0] == backupMusic || parts[0] == backupBgs):
		return name, nil
	}
	return "", nil
}

// openBackup opens a backup and checks every name in it. It returns the
// zip and its database entry.
func openBackup(p string) (*zip.ReadCloser, *zip.File, error) {
	zr, err := zip.OpenReader(p)
	if err != nil {
		return nil, nil, ErrNotBackup
	}
	var db *zip.File
	for _, f := range zr.File {
		rel, err := backupEntry(f.Name)
		if err != nil {
			zr.Close()
			return nil, nil, err
		}
		if rel == backupDB {
			db = f
		}
	}
	if db == nil {
		zr.Close()
		return nil, nil, ErrNotBackup
	}
	return zr, db, nil
}

// extract writes one zip entry to dst.
func extract(f *zip.File, dst string) error {
	if f.UncompressedSize64 > backupMaxEntry {
		return fmt.Errorf("%s is too big", f.Name)
	}
	if err := os.MkdirAll(filepath.Dir(dst), dirPerm); err != nil {
		return err
	}
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.LimitReader(in, backupMaxEntry)); err != nil {
		out.Close()
		return fmt.Errorf("unpacking %s: %w", f.Name, err)
	}
	return out.Close()
}

// checkBackupDB makes sure an unpacked database is No-Game's and not from
// a newer version (an older one is brought up to date when it opens).
func checkBackupDB(p string) error {
	v, err := store.Inspect(p)
	if errors.Is(err, store.ErrNotNoGame) {
		return ErrNotBackup
	}
	if err != nil {
		return fmt.Errorf("the backup's database can't be used: %w", err)
	}
	if v > store.SchemaVersion() {
		return errors.New("this backup was made by a newer version of No-Game. Update No-Game, then restore it")
	}
	return nil
}

// ReadBackup checks a backup file without changing anything, and describes
// it.
func ReadBackup(p string) (BackupInfo, error) {
	zr, db, err := openBackup(p)
	if err != nil {
		return BackupInfo{}, err
	}
	defer zr.Close()
	tmp, err := os.MkdirTemp("", "nogame-restore-")
	if err != nil {
		return BackupInfo{}, err
	}
	defer os.RemoveAll(tmp)
	dbPath := filepath.Join(tmp, backupDB)
	if err := extract(db, dbPath); err != nil {
		return BackupInfo{}, err
	}
	if err := checkBackupDB(dbPath); err != nil {
		return BackupInfo{}, err
	}
	info := BackupInfo{Created: db.Modified}
	for _, f := range zr.File {
		if rel, _ := backupEntry(f.Name); rel != "" && rel != backupDB {
			info.Files++
		}
	}
	return info, nil
}

// CanRestore says whether restoring a backup is allowed now. It replaces
// block lists and schedules, as deleting them would: so it is refused while
// a strict block is protected (on, paused or about to start), and needs an
// unlock, as quitting does. The password and the protection settings stay
// as they are now (see keepProtection).
func (s *Service) CanRestore(token string) error {
	if s.strictProtected() {
		return s.strictErr(anyStrict)
	}
	return s.proof(token, ActRestore)
}

// protectionKeys are the settings a restore keeps as they are now: an old
// backup can't take the password away or loosen the protection, the
// timer's restriction, blocking's limits or what keeps No-Game running.
// The level comes first: it sets some of the others.
var protectionKeys = []string{"protection_level", "wait_sec", "password", "require_password", "allow_overrides", "max_override_min",
	"daily_override_budget", "protect_lead_min", "cool_off_min", "strict_cool_off_min", "limits_next_day",
	"challenge_len", "challenge_max_len", "require_reason", "reason_min_words", "clock_guard",
	"autostart", "watchdog", "poll_seconds", "timer_level", "timer_wait_sec"}

// keepProtection reads the protection of the database at p (its settings,
// the unlocks so far, today's pauses and skips, and the clock guard's
// record), and returns a function that writes it into the database there
// after the swap, in one go (nothing to keep if the settings can't be
// read; a part that can't be read is left as restored). The changes
// waiting in the backup are dropped: long due, they would all be made at
// once; those waiting now are for blocks and lists the backup numbers
// differently, so they go too.
func keepProtection(p string, now time.Time) func() error {
	none := func() error { return nil }
	if _, err := os.Stat(p); err != nil {
		return none
	}
	st, err := store.Open(p)
	if err != nil {
		return none
	}
	cur, err := st.Settings()
	if err != nil {
		st.Close()
		return none
	}
	c := store.Carry{Since: stats.StartOfDay(now), RestoredAt: now, ClockKey: kvClock}
	if us, err := st.UnlocksSince(time.Time{}); err == nil {
		c.Unlocks, c.HaveUnlocks = us, true
	} else {
		slog.Warn("restore: reading the unlocks", "err", err)
	}
	if ovs, err := st.OverridesSince(c.Since); err == nil {
		c.Overrides, c.HaveOverrides = ovs, true
	} else {
		slog.Warn("restore: reading today's pauses", "err", err)
	}
	if v, ok, err := st.GetKV(kvClock); err == nil {
		c.Clock, c.ClockSet, c.HaveClock = v, ok, true
	} else {
		slog.Warn("restore: reading the clock guard's record", "err", err)
	}
	st.Close()
	keep := settingsMap(cur)
	return func() error {
		st, err := store.Open(p)
		if err != nil {
			return err
		}
		defer st.Close()
		got, err := st.Settings()
		if err != nil {
			return err
		}
		for _, k := range protectionKeys {
			if got, err = withSetting(got, k, keep[k]); err != nil {
				return err
			}
		}
		c.Settings = got
		return st.CarryProtection(c)
	}
}

// StageRestore checks a backup and unpacks it into the data folder, to be
// swapped in by FinishRestore when the app next starts (restart it right
// away). Nothing in use is changed. It can take a while: call it off the
// UI thread.
func (s *Service) StageRestore(zipPath, password string) error {
	if err := s.CanRestore(password); err != nil {
		return err
	}
	zr, _, err := openBackup(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	part := filepath.Join(s.dataDir, restorePartial)
	if err := os.RemoveAll(part); err != nil {
		return err
	}
	fail := func(err error) error {
		os.RemoveAll(part)
		return err
	}
	for _, f := range zr.File {
		rel, _ := backupEntry(f.Name) // checked by openBackup
		if rel == "" {
			continue
		}
		if err := extract(f, filepath.Join(part, filepath.FromSlash(rel))); err != nil {
			return fail(err)
		}
	}
	dbPath := filepath.Join(part, backupDB)
	if err := checkBackupDB(dbPath); err != nil {
		return fail(err)
	}
	if err := relinkBackground(dbPath, part, s.dataDir); err != nil {
		return fail(fmt.Errorf("preparing the backup: %w", err))
	}
	if err := os.WriteFile(filepath.Join(part, restoreReady), []byte(s.now().Format(time.RFC3339)), 0o644); err != nil {
		return fail(err)
	}
	stage := filepath.Join(s.dataDir, restoreDir)
	if err := os.RemoveAll(stage); err != nil {
		return fail(err)
	}
	if err := os.Rename(part, stage); err != nil {
		return fail(err)
	}
	s.log.Info("restore staged", "from", zipPath)
	return nil
}

// relinkBackground points the restored settings at the restored background
// image: the setting holds a full path, which may be another PC's.
func relinkBackground(dbPath, stage, dataDir string) error {
	st, err := store.Open(dbPath) // also brings an older backup up to date
	if err != nil {
		return err
	}
	defer st.Close()
	set, err := st.Settings()
	if err != nil {
		return err
	}
	// Our copies are named background-<time>.jpg (video-<time>.<ext>),
	// whatever the folder; one missing from the backup is dropped.
	relink := func(p string) string {
		if p == "" {
			return ""
		}
		name := filepath.Base(strings.ReplaceAll(p, `\`, "/"))
		if filepath.IsLocal(name) {
			if _, err := os.Stat(filepath.Join(stage, backupBgs, name)); err == nil {
				return filepath.Join(dataDir, backupBgs, name)
			}
		}
		return ""
	}
	set.BackgroundImage, set.BackgroundVideo = relink(set.BackgroundImage), relink(set.BackgroundVideo)
	var recent []string
	for _, p := range set.RecentBackgrounds {
		if q := relink(p); q != "" {
			recent = append(recent, q)
		}
	}
	set.RecentBackgrounds = recent
	var videos []string
	for _, p := range set.RecentVideos {
		if q := relink(p); q != "" {
			videos = append(videos, q)
		}
	}
	set.RecentVideos = videos
	set.Sanitize() // no video: the image shows
	return st.SaveSettings(set)
}

// RestoreSkipped is returned by FinishRestore when a staged restore was
// dropped instead of applied. The data is as it was, and the app can
// start.
type RestoreSkipped struct{ Reason string }

func (e *RestoreSkipped) Error() string { return "the backup wasn't restored: " + e.Reason }

// FinishRestore swaps a staged restore in. Call it at startup, holding the
// single-instance lock, before the database (dataDir/nogame.db) is
// opened. It returns true when the data was replaced. Any error leaves
// the data as it was, unless it says otherwise.
func FinishRestore(dataDir string, now time.Time) (bool, error) {
	os.RemoveAll(filepath.Join(dataDir, restorePartial)) // staging that never finished
	stage := filepath.Join(dataDir, restoreDir)
	if _, err := os.Stat(filepath.Join(dataDir, restoreJournal)); err == nil {
		// A swap was cut short (the PC lost power): put the data back.
		if err := rollbackSwap(dataDir); err != nil {
			return false, interruptedError(dataDir, err)
		}
		slog.Warn("restore: an interrupted restore was undone")
	}
	b, err := os.ReadFile(filepath.Join(stage, restoreReady))
	if err != nil {
		if _, serr := os.Stat(stage); serr == nil {
			os.RemoveAll(stage) // not staged completely
		}
		return false, nil
	}
	drop := func(reason string) (bool, error) {
		slog.Warn("restore dropped", "reason", reason)
		os.RemoveAll(stage)
		return false, &RestoreSkipped{Reason: reason}
	}
	staged, _ := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	if age := now.Sub(staged); staged.IsZero() || age > restoreMaxAge || age < -time.Minute {
		return drop("No-Game wasn't restarted soon enough after the backup was chosen. Restore it again from Settings → Data.")
	}
	if err := checkBackupDB(filepath.Join(stage, backupDB)); err != nil {
		return drop(err.Error() + ".")
	}
	// The password and strict blocks were checked when the backup was
	// chosen; a strict block that began since still holds.
	if strictNow(filepath.Join(dataDir, backupDB), now) {
		return drop("a strict block started before No-Game restarted. Restore it again once the block ends.")
	}
	restoreProtection := keepProtection(filepath.Join(dataDir, backupDB), now)
	if err := swapIn(dataDir); err != nil {
		var hard *swapError
		if errors.As(err, &hard) {
			return false, err
		}
		os.RemoveAll(stage) // so the next start doesn't try again
		return false, fmt.Errorf("the backup couldn't be restored (%w). Your data was left as it was; start No-Game again to use it, or restore the backup again", err)
	}
	os.RemoveAll(stage)
	if err := restoreProtection(); err != nil {
		slog.Error("restore: keeping the protection settings", "err", err)
	}
	if err := newSyncEpoch(filepath.Join(dataDir, backupDB)); err != nil {
		slog.Error("restore: telling the phone the change log went back", "err", err)
	}
	slog.Info("restore finished", "previous data", filepath.Join(dataDir, beforeRestore))
	return true, nil
}

// newSyncEpoch renames the restored database's change log, which went
// back to the backup's: the paired phone, seeing the new name, syncs
// everything again both ways rather than read on from where it was.
func newSyncEpoch(p string) error {
	st, err := store.Open(p)
	if err != nil {
		return err
	}
	defer st.Close()
	return syncer.ResetEpoch(st)
}

// strictNow reports whether a strict block is on in the database at p. A
// database that can't be opened has nothing to protect (and restoring may
// be what fixes it).
func strictNow(p string, now time.Time) bool {
	if _, err := os.Stat(p); err != nil {
		return false
	}
	st, err := store.Open(p)
	if err != nil {
		slog.Warn("restore: current database", "err", err)
		return false
	}
	defer st.Close()
	strict, err := StrictActive(st, now)
	return err == nil && strict
}

// swapJournal records what a swap is about to move, before it moves it,
// so a swap cut short can be undone (rollbackSwap).
type swapJournal struct {
	Moved  []string `json:"moved"`  // current data moved to before-restore
	Placed []string `json:"placed"` // staged data moved into place
}

// save writes the journal whole: to a file of its own, flushed to the disk
// before it replaces the last one, so a power cut leaves one or the other.
func (j *swapJournal) save(dataDir string) error {
	p := filepath.Join(dataDir, restoreJournal)
	b, _ := json.Marshal(j)
	f, err := os.Create(p + ".tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if serr := f.Sync(); err == nil {
		err = serr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// swapError is a swap that failed and couldn't be undone either.
type swapError struct{ err error }

func (e *swapError) Error() string { return e.err.Error() }
func (e *swapError) Unwrap() error { return e.err }

func interruptedError(dataDir string, err error) error {
	return &swapError{fmt.Errorf("restoring a backup was interrupted, and putting your data back failed (%v). "+
		"Your data is in the data folder %s: the folder %q holds it as it was before the restore, %q the backup",
		err, dataDir, beforeRestore, restoreDir)}
}

// swapIn moves the current data to before-restore and the staged data
// into its place. On failure it puts everything back.
func swapIn(dataDir string) error {
	stage := filepath.Join(dataDir, restoreDir)
	before := filepath.Join(dataDir, beforeRestore)
	// Only the last restore's copy is kept.
	if err := os.RemoveAll(before); err != nil {
		return err
	}
	if err := os.Mkdir(before, dirPerm); err != nil {
		return err
	}
	j := &swapJournal{}
	saved := false // every move waits for the journal to be saved first
	err := func() error {
		for _, it := range restoreItems {
			if !exists(filepath.Join(dataDir, it)) {
				continue
			}
			j.Moved = append(j.Moved, it)
			if err := j.save(dataDir); err != nil {
				return err
			}
			saved = true
			if err := rename(filepath.Join(dataDir, it), filepath.Join(before, it)); err != nil {
				return err
			}
		}
		for _, it := range restoreItems {
			if !exists(filepath.Join(stage, it)) {
				continue
			}
			j.Placed = append(j.Placed, it)
			if err := j.save(dataDir); err != nil {
				return err
			}
			saved = true
			if err := rename(filepath.Join(stage, it), filepath.Join(dataDir, it)); err != nil {
				return err
			}
		}
		return os.Remove(filepath.Join(dataDir, restoreJournal)) // done: nothing to undo
	}()
	if err == nil {
		return nil
	}
	if !saved {
		// The first journal couldn't be written (the disk is full, say):
		// nothing was moved, so there is nothing to undo, and no journal
		// to undo it from.
		return err
	}
	if rerr := rollbackSwap(dataDir); rerr != nil {
		return interruptedError(dataDir, rerr)
	}
	return err
}

// rename is os.Rename; tests replace it to fail midway.
var rename = os.Rename

// rollbackSwap undoes a swap from its journal: staged data goes back to the
// restore folder and the data before it back into place. Each step checks
// where things are, so it is safe to run again after being cut short.
func rollbackSwap(dataDir string) error {
	p := filepath.Join(dataDir, restoreJournal)
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var j swapJournal
	if err := json.Unmarshal(b, &j); err != nil {
		if exists(filepath.Join(dataDir, restoreDir, restoreReady)) {
			// A swap may have been under way: what is where can't be told,
			// so nothing is moved (the error says where both copies are).
			return fmt.Errorf("reading %s: %w", restoreJournal, err)
		}
		// No backup was waiting, so no swap was under way: the record is
		// stray. The data in place stays, and before-restore (an earlier
		// restore's copy) is left alone.
		slog.Warn("restore: dropping a swap record that can't be read, with no restore waiting", "err", err)
		return os.Remove(p)
	}
	stage := filepath.Join(dataDir, restoreDir)
	before := filepath.Join(dataDir, beforeRestore)
	var errs []error
	for _, it := range slices.Backward(j.Placed) {
		if exists(filepath.Join(dataDir, it)) && !exists(filepath.Join(stage, it)) && slices.Contains(restoreItems, it) {
			os.MkdirAll(stage, dirPerm)
			if err := rename(filepath.Join(dataDir, it), filepath.Join(stage, it)); err != nil {
				errs = append(errs, err)
			}
		}
	}
	for _, it := range slices.Backward(j.Moved) {
		if exists(filepath.Join(before, it)) && !exists(filepath.Join(dataDir, it)) && slices.Contains(restoreItems, it) {
			if err := rename(filepath.Join(before, it), filepath.Join(dataDir, it)); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return os.Remove(p)
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// BackupName is the suggested file name for a backup made at t.
func BackupName(t time.Time) string {
	return "No-Game backup " + t.Format("2006-01-02") + ".zip"
}
