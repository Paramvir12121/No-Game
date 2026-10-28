package ui

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
)

// Errors are said in a dialog of their own: a title saying what couldn't
// be done, what happened in plain words, and a way on where there is one
// (a button). When the words aren't the error's own, the error itself is
// kept under Details, for a bug report.

// uiOf finds the UI of a window, for the ways on (a page to open).
var uiOf sync.Map // fyne.Window → *UI

// errWayOn is a way on from an error: its dialog's main button.
type errWayOn struct {
	label string
	do    func()
}

// errSaid is an error put for people.
type errSaid struct {
	title, text string
	details     string    // the error itself, when text rewords it
	wayOn       *errWayOn // nil: only OK
	retry       bool      // may go through if tried again (a file or the database was busy)
}

// showErr says why something couldn't be done (see showErrAt).
func showErr(w fyne.Window, err error) { showErrAt(w, "", err) }

// showErrAt says why what couldn't be done; what is the action as a
// button or dialog names it ("Save the list"), "" if there is none.
func showErrAt(w fyne.Window, what string, err error) { showErrRetry(w, what, err, nil) }

// showErrRetry is showErrAt offering Try again (retry) when it may go
// through then.
func showErrRetry(w fyne.Window, what string, err error, retry func()) {
	if err == nil {
		return
	}
	e := explainErr(w, what, err)
	if e.wayOn == nil && e.retry && retry != nil {
		e.wayOn = &errWayOn{"Try again", retry}
	}
	items := []fyne.CanvasObject{dialogText(e.text)}
	if e.details != "" {
		d := widget.NewLabel(e.details)
		d.Wrapping = fyne.TextWrapWord
		d.Importance = widget.LowImportance
		items = append(items, widget.NewAccordion(widget.NewAccordionItem("Details", d)))
	}
	if e.wayOn == nil {
		newModal(e.title, "", "OK", container.NewVBox(items...), nil, w).Show()
		return
	}
	do := e.wayOn.do
	newModal(e.title, e.wayOn.label, "Close", container.NewVBox(items...), func(ok bool) {
		if ok {
			do()
		}
	}, w).Show()
}

// explainErr puts err for people, what (if set) being what was tried.
func explainErr(w fyne.Window, what string, err error) errSaid {
	raw := capitalize(err.Error())
	title := "Can't do that"
	if what != "" {
		title = "Couldn't " + lowerFirst(what)
	}
	u, _ := uiOf.Load(w)
	ui, _ := u.(*UI)
	var (
		strict *app.StrictError
		queued *app.Queued
		locked *app.LockedError
	)
	switch {
	case errors.As(err, &queued): // not a refusal: it waits
		e := errSaid{title: "The change waits", text: raw + "."}
		if ui != nil {
			e.wayOn = &errWayOn{"See what waits", ui.showWaiting}
		}
		return e
	case errors.As(err, &strict):
		e := errSaid{title: "A strict block is on", text: strictText(ui, strict)}
		if strict.Later != nil && ui != nil {
			e.text += " You can have this change made when it ends instead: it waits until then, after an unlock now."
			later, block := strict.Later, strict.Block
			e.wayOn = &errWayOn{"Do it then", func() {
				withUnlock(w, ui.svc, "Make the change when “"+block+"” ends", later)
			}}
		}
		return e
	case errors.As(err, &locked):
		left := time.Until(locked.Until).Round(time.Second)
		return errSaid{title: "Unlocking is locked", text: fmt.Sprintf("Too many wrong passwords: try again in %s.", spokenDur(left))}
	case errors.Is(err, app.ErrNeedPassword):
		e := errSaid{title: "A password is needed", text: raw + ". Set one under Settings → Blocking → Protection."}
		if ui != nil {
			e.wayOn = &errWayOn{"Set a password", ui.showPasswordField}
		}
		return e
	case errors.Is(err, app.ErrNoOverrides):
		e := errSaid{title: "Pausing is turned off", text: raw + "."}
		if ui != nil {
			e.wayOn = &errWayOn{"Open Protection", ui.showPasswordField}
		}
		return e
	case errors.Is(err, app.ErrBudget):
		return errSaid{title: "No pauses left today", text: raw + ". Tomorrow brings new ones."}
	case errors.Is(err, fs.ErrNotExist):
		return errSaid{title: title, details: raw, retry: true,
			text: "No-Game couldn't find a file it needed: it may have been moved, renamed or deleted."}
	case errors.Is(err, fs.ErrPermission):
		return errSaid{title: title, details: raw, retry: true,
			text: "Windows didn't let No-Game open or change a file: it may be read-only, or in use by another program."}
	}
	low := strings.ToLower(err.Error())
	switch {
	case strings.Contains(low, "no space left") || strings.Contains(low, "disk is full") || strings.Contains(low, "database or disk is full"):
		return errSaid{title: title, details: raw, retry: true, text: "The disk is full: free some space, then try again."}
	case strings.Contains(low, "database is locked") || strings.Contains(low, "sqlite_busy") || strings.Contains(low, "disk i/o error"):
		return errSaid{title: title, details: raw, retry: true,
			text: "No-Game couldn't write its data just now. Try again in a moment; if it keeps happening, restart No-Game."}
	case strings.Contains(low, "malformed") || strings.Contains(low, "not a database"):
		return errSaid{title: title, details: raw,
			text: "No-Game's data file is damaged. Restore a backup (Settings → Tracking & data → Restore…)."}
	}
	return errSaid{title: title, text: raw}
}

// strictText says which strict block is in the way, and until when.
func strictText(u *UI, e *app.StrictError) string {
	block := "A strict block"
	if e.Block != "" {
		block = "“" + e.Block + "”"
	}
	if e.Until.IsZero() {
		return block + " is strict: it can't be weakened, paused or stopped until it ends."
	}
	h12, now := false, time.Now()
	if u != nil {
		h12, now = u.svc.Settings().Clock12h, u.svc.Now()
	}
	when := hhmm(e.Until, h12)
	if d := dayNumber(e.Until) - dayNumber(now); d != 0 {
		when = lowerDay(relDay(e.Until, now)) + " at " + when
	}
	return fmt.Sprintf("%s is strict until %s: it can't be weakened, paused or stopped until then.", block, when)
}

// spokenDur is a short wait for a sentence: "45 s", "2 min", "1 h 5 min".
func spokenDur(d time.Duration) string {
	s := int(max(d, time.Second).Seconds() + 0.5)
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s < 3600:
		return fmt.Sprintf("%d min", (s+59)/60)
	}
	m := (s + 59) / 60
	if m%60 == 0 {
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}
