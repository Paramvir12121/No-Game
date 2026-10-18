package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// backupUI is a test UI whose slow work runs at once and whose restart is
// only counted.
func backupUI(t *testing.T) (*UI, *int) {
	t.Helper()
	u := newTestUI(t)
	u.background = func(f func()) { f() }
	u.toast.after = func(time.Duration, func()) {}
	restarts := 0
	u.restart = func() { restarts++ }
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageSettings)
	return u, &restarts
}

func settingsButton(t *testing.T, u *UI, text string) *widget.Button {
	t.Helper()
	for _, b := range deepFind[*widget.Button](u.settings.root) {
		if b.Text == text {
			return b
		}
	}
	t.Fatalf("no %q button in Settings", text)
	return nil
}

func dialogTitleShown(u *UI, title string) bool {
	top := u.w.Canvas().Overlays().Top()
	if top == nil {
		return false
	}
	for _, l := range deepFind[*widget.Label](top) {
		if strings.Contains(l.Text, title) {
			return true
		}
	}
	return false
}

func TestSettingsBackUpAndRestore(t *testing.T) {
	u, restarts := backupUI(t)
	dataDir := filepath.Dir(u.svc.MusicDir())
	staged := filepath.Join(dataDir, "restore")

	test.Tap(settingsButton(t, u, "Back up…"))
	if len(u.w.Canvas().Overlays().List()) == 0 {
		t.Fatal("Back up… should open a save dialog")
	}
	u.w.Canvas().Overlays().Top().Hide()
	u.w.Canvas().Overlays().Remove(u.w.Canvas().Overlays().Top())

	zipPath := filepath.Join(t.TempDir(), "No-Game backup.zip")
	os.WriteFile(zipPath, nil, 0o644) // as the save dialog leaves it
	u.runBackup(zipPath)
	if !dialogTitleShown(u, zipPath) {
		t.Fatal("the result should say where the backup is")
	}
	if fi, err := os.Stat(zipPath); err != nil || fi.Size() == 0 {
		t.Fatalf("backup: %v", err)
	}
	test.Tap(dialogButton(t, u, "OK"))

	test.Tap(settingsButton(t, u, "Restore…"))
	if len(u.w.Canvas().Overlays().List()) == 0 {
		t.Fatal("Restore… should open a file dialog")
	}
	u.w.Canvas().Overlays().Remove(u.w.Canvas().Overlays().Top())

	// Cancelling the confirmation changes nothing.
	u.readBackup(zipPath)
	if !dialogTitleShown(u, "will be replaced") {
		t.Fatal("restoring should ask first, saying what it replaces")
	}
	test.Tap(dialogButton(t, u, "Cancel"))
	if _, err := os.Stat(staged); err == nil || *restarts != 0 {
		t.Fatal("cancelled: nothing should be staged")
	}

	// While blocking with a password, it is asked for; a wrong one keeps
	// the dialog open.
	st := u.svc.Settings()
	st.Password, st.RequirePassword = "1234", true
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	if err := u.svc.StartManualFocus(st.FocusBlockListID, 60, "", false); err != nil {
		t.Fatal(err)
	}
	u.readBackup(zipPath)
	test.Tap(dialogButton(t, u, "Restore"))
	pw := deepFind[*widget.Entry](u.w.Canvas().Overlays().Top())
	if len(pw) != 1 || !pw[0].Password {
		t.Fatal("the password should be asked for")
	}
	test.Type(pw[0], "nope")
	test.Tap(dialogButton(t, u, "OK"))
	if !strings.Contains(dialogError(u), "Wrong password") {
		t.Fatalf("a wrong password: %q", dialogError(u))
	}
	if _, err := os.Stat(staged); err == nil || *restarts != 0 {
		t.Fatal("a wrong password must not stage the restore")
	}
	test.Type(pw[0], "1234")
	test.Tap(dialogButton(t, u, "OK"))
	if _, err := os.Stat(filepath.Join(staged, "nogame.db")); err != nil {
		t.Fatalf("the backup should be staged: %v", err)
	}
	if *restarts != 1 {
		t.Fatalf("restarts: %d", *restarts)
	}
}

func TestRestoreRefusedWhileStrict(t *testing.T) {
	u, restarts := backupUI(t)
	if err := u.svc.StartManualFocus(u.svc.Settings().FocusBlockListID, 60, "", true); err != nil {
		t.Fatal(err)
	}
	test.Tap(settingsButton(t, u, "Restore…"))
	if !dialogTitleShown(u, "until the strict block ends") || *restarts != 0 {
		t.Fatal("restoring during a strict block should be refused")
	}
}

func TestRestoreSaysWhatIsWrongWithAFile(t *testing.T) {
	u, _ := backupUI(t)
	p := filepath.Join(t.TempDir(), "photos.zip")
	os.WriteFile(p, []byte("not a zip"), 0o644)
	u.readBackup(p)
	if !dialogTitleShown(u, "isn't a No-Game backup") {
		t.Fatal("a file that isn't a backup should say so")
	}
}
