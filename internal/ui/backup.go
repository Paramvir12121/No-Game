package ui

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"

	"nogame/internal/app"
)

// Settings → Data: Back up… writes all data to one .zip; Restore… puts a
// backup back in place of all data, which needs a restart (app/backup.go).

// SetRelaunch sets how No-Game starts again after this instance exits, to
// finish restoring a backup. Without it, restoring asks the user to start
// the app again.
func (u *UI) SetRelaunch(fn func() error) { u.relaunch = fn }

// documentsFolder is where backups are saved and looked for first.
func documentsFolder() fyne.ListableURI {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	for _, dir := range []string{filepath.Join(home, "Documents"), filepath.Join(home, "OneDrive", "Documents"), home} {
		if l, err := storage.ListerForURI(storage.NewFileURI(dir)); err == nil {
			return l
		}
	}
	return nil
}

func (p *settingsPage) backup() {
	d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil {
			showErrAt(p.u.w, "Save the backup", err)
			return
		}
		if w == nil { // cancelled
			return
		}
		path := localPath(w.URI())
		w.Close() // the backup is written next to it and renamed over it
		p.u.runBackup(path)
	}, p.u.w)
	d.SetFileName(app.BackupName(time.Now()))
	if l := documentsFolder(); l != nil {
		d.SetLocation(l)
	}
	d.Show()
	d.Resize(fyne.NewSize(820, 560)) // after Show (see chooseBackground)
}

// runBackup writes the backup off the UI thread, with a notice meanwhile.
func (u *UI) runBackup(path string) {
	u.toast.noteUntilReplaced("Backing up…")
	u.background(func() {
		res, err := u.svc.Backup(path)
		fyne.Do(func() {
			u.toast.hideNote()
			if err != nil {
				if fi, serr := os.Stat(path); serr == nil && fi.Size() == 0 {
					os.Remove(path) // the empty file the save dialog made
				}
				showErrAt(u.w, "Save the backup", err)
				return
			}
			what := "your data"
			if res.Files > 0 {
				what = fmt.Sprintf("your data and %s (music, covers and the background)", plural(res.Files, "file"))
			}
			showInfo("Backup saved", fmt.Sprintf("The backup has %s, %s, and is saved as\n%s", what, sizeText(res.Size), res.Path), u.w)
		})
	})
}

// sizeText is a file size in plain words ("4.2 MB").
func sizeText(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

func (p *settingsPage) restore() {
	if p.u.restoreRefused() {
		return
	}
	fd := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil {
			showErrAt(p.u.w, "Open the backup", err)
			return
		}
		if r == nil { // cancelled
			return
		}
		path := localPath(r.URI())
		r.Close()
		p.u.readBackup(path)
	}, p.u.w)
	fd.SetFilter(storage.NewExtensionFileFilter([]string{".zip"}))
	if l := documentsFolder(); l != nil {
		fd.SetLocation(l)
	}
	fd.Show()
	fd.Resize(fyne.NewSize(820, 560))
}

// restoreRefused says so when a strict block rules restoring out, before
// anything is picked.
func (u *UI) restoreRefused() bool {
	if errors.Is(u.svc.CanRestore(""), app.ErrStrict) {
		showInfo("Strict block active", "A backup can't be restored until the strict block ends.", u.w)
		return true
	}
	return false
}

// readBackup checks the file off the UI thread and, if it is a backup this
// version can restore, asks to confirm.
func (u *UI) readBackup(path string) {
	if u.restoreRefused() {
		return
	}
	u.toast.noteUntilReplaced("Checking the backup…")
	u.background(func() {
		info, err := app.ReadBackup(path)
		fyne.Do(func() {
			u.toast.hideNote()
			if err != nil {
				showErrAt(u.w, "Open the backup", err)
				return
			}
			u.confirmRestore(path, info)
		})
	})
}

// confirmRestore says what restoring replaces and, while blocking with a
// password set, asks for the password (as quitting does) before staging.
func (u *UI) confirmRestore(path string, info app.BackupInfo) {
	when := "this backup"
	if !info.Created.IsZero() {
		when = "the backup from " + info.Created.Local().Format("2 Jan 2006, 15:04")
	}
	msg := fmt.Sprintf("All of your current data will be replaced with %s: tasks and their history, recorded time, "+
		"block lists, schedules, settings (the password too), music and the background. No-Game then restarts.\n\n"+
		"Your current data is kept in the “before-restore” folder in the data folder, until the next restore.", when)
	newModal("Restore this backup?", "Restore", "Cancel", dialogText(msg), func(ok bool) {
		if !ok {
			return
		}
		withUnlock(u.w, u.svc, "Password", func(pw string) error {
			if err := u.svc.CanRestore(pw); err != nil {
				return err
			}
			u.stageRestore(path, pw)
			return nil
		})
	}, u.w).Show()
}

// stageRestore unpacks the backup off the UI thread, then restarts.
func (u *UI) stageRestore(path, pw string) {
	u.toast.noteUntilReplaced("Preparing the restore…")
	u.background(func() {
		err := u.svc.StageRestore(path, pw)
		fyne.Do(func() {
			u.toast.hideNote()
			if err != nil {
				showErrAt(u.w, "Restore the backup", err)
				return
			}
			u.restart()
		})
	})
}

// restartApp quits so the next start swaps the backup in: a new instance
// is started first when that works, otherwise the user starts it again.
func (u *UI) restartApp() {
	if u.relaunch == nil {
		u.closeToRestore("No-Game closes now. Start it again within 10 minutes to finish restoring the backup.")
		return
	}
	if err := u.relaunch(); err != nil {
		slog.Error("restart", "err", err)
		u.closeToRestore(fmt.Sprintf("No-Game couldn't restart itself (%v). It closes now: start it again within 10 minutes to finish restoring the backup.", err))
		return
	}
	u.toast.noteUntilReplaced("Restarting…")
	u.quit()
}

func (u *UI) closeToRestore(msg string) {
	newModal("Start No-Game again", "", "Close No-Game", dialogText(msg), func(bool) { u.quit() }, u.w).Show()
}
