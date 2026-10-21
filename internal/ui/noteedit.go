package ui

import (
	"errors"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
)

// noteSaveDelay is how long after the last key a note is saved.
const noteSaveDelay = 600 * time.Millisecond

// noteEditor saves a note as it is typed: noteSaveDelay after the last
// key, and at once on Ctrl+S, on switching to another note and on leaving.
// The Home panel and the Notes page each have one; a note changed by the
// other is shown anew, unless this one is being typed in.
type noteEditor struct {
	u       *UI
	id      int64     // the note shown; 0: none
	title   *keyEntry // nil on Home: the panel has no title field
	body    *keyEntry
	status  *widget.Label // "Saving…", "Saved"; may be nil
	dirty   bool          // typed since the last save
	gen     int           // bumps on each change: a save timer from before does nothing
	after   func(time.Duration, func())
	onGone  func() // the note was deleted meanwhile
	filling bool   // load is setting the fields: not typing
	// onCreate, if set, makes typing with no note open start one: it is
	// told the note made.
	onCreate func(model.Note)
}

func newNoteEditor(u *UI, title, body *keyEntry, status *widget.Label) *noteEditor {
	ed := &noteEditor{u: u, title: title, body: body, status: status,
		after: func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }}
	for _, e := range []*keyEntry{title, body} {
		if e == nil {
			continue
		}
		e.OnChanged = func(string) { ed.changed() }
		e.onSave = func() { ed.flush() }
	}
	return ed
}

// load shows note n (saving the one shown first, or dropping it if it
// was emptied), or a blank one with a zero n: with onCreate, a draft kept
// once something is written in it.
func (ed *noteEditor) load(n model.Note) {
	if n.ID != ed.id {
		ed.leave(false)
	}
	ed.id, ed.dirty = n.ID, false
	ed.gen++
	ed.filling = true
	if ed.title != nil {
		ed.title.SetText(n.Title)
	}
	ed.body.SetText(n.Body)
	ed.filling = false
	ed.setStatus("")
}

func (ed *noteEditor) changed() {
	if ed.filling {
		return
	}
	if ed.id == 0 {
		// A draft: kept as a note once something is written in it.
		title := ""
		if ed.title != nil {
			title = ed.title.Text
		}
		if ed.onCreate == nil || (strings.TrimSpace(title) == "" && strings.TrimSpace(ed.body.Text) == "") {
			return
		}
		n, err := ed.u.svc.NewNote(title, ed.body.Text)
		if err != nil {
			showErr(ed.u.w, err)
			return
		}
		ed.id = n.ID
		ed.setStatus("Saved")
		ed.onCreate(n)
		return
	}
	ed.dirty = true
	ed.gen++
	gen := ed.gen
	ed.setStatus("Saving…")
	ed.after(noteSaveDelay, func() {
		if ed.gen == gen {
			ed.flush()
		}
	})
}

// flush saves what was typed, if anything.
func (ed *noteEditor) flush() {
	if !ed.dirty || ed.id == 0 {
		return
	}
	ed.dirty = false
	ed.gen++
	title := ""
	if ed.title != nil {
		title = ed.title.Text
	} else if n, err := ed.u.svc.Note(ed.id); err == nil {
		title = n.Title // Home has no title field: the title stays
	}
	err := ed.u.svc.SaveNote(ed.id, title, ed.body.Text)
	switch {
	case errors.Is(err, app.ErrNoNote):
		ed.gone()
	case err != nil:
		ed.dirty = true // kept, to try again on the next key or flush
		ed.setStatus("Not saved")
		showErr(ed.u.w, err)
	default:
		ed.setStatus("Saved")
	}
}

// leave saves what was typed and, if everything was erased from the note,
// deletes it: an empty note isn't kept. With notify, the editor is told it
// has no note any more (onGone).
func (ed *noteEditor) leave(notify bool) {
	ed.flush()
	if ed.id == 0 {
		return
	}
	id := ed.id
	if n, err := ed.u.svc.Note(id); err != nil || !n.Empty() {
		return
	}
	ed.id = 0 // first: the deletion's event finds no note here
	if _, err := ed.u.svc.DropIfEmpty(id); err != nil {
		showErr(ed.u.w, err)
	}
	if notify && ed.onGone != nil {
		ed.onGone()
	}
}

// noteChanged shows the note anew after a change made elsewhere, unless it
// is being typed in (that typing is saved over it).
func (ed *noteEditor) noteChanged() {
	if ed.id == 0 || ed.dirty || ed.typing() {
		return
	}
	n, err := ed.u.svc.Note(ed.id)
	switch {
	case errors.Is(err, app.ErrNoNote) || (err == nil && !n.DeletedAt.IsZero()):
		ed.gone()
	case err == nil:
		if (ed.title == nil || ed.title.Text == n.Title) && ed.body.Text == n.Body {
			return
		}
		status := ""
		if ed.status != nil {
			status = ed.status.Text
		}
		ed.load(n)
		ed.setStatus(status)
	}
}

// typing reports whether one of the fields has the keyboard.
func (ed *noteEditor) typing() bool {
	f := ed.u.w.Canvas().Focused()
	return f != nil && (f == fyne.Focusable(ed.body) || (ed.title != nil && f == fyne.Focusable(ed.title)))
}

func (ed *noteEditor) gone() {
	ed.id, ed.dirty = 0, false
	ed.gen++
	if ed.onGone != nil {
		ed.onGone()
	}
}

func (ed *noteEditor) setStatus(s string) {
	if ed.status != nil && ed.status.Text != s {
		ed.status.SetText(s)
	}
}
