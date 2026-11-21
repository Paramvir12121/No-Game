package ui

import (
	"errors"
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
	"nogame/internal/model"
)

// The Home notes panel: one note at a time, saved as you type. Its name
// opens a menu of the notes (pinned first, then the latest), + starts a
// new one and the other button opens it on the Notes page. Typing with no
// note open starts one. The note shown is remembered.

// homeNotePref remembers the note the Home panel shows.
const homeNotePref = "dash.note"

// homeNoteMenu is how many notes the menu lists.
const homeNoteMenu = 15

func (p *dashPage) buildNotes() fyne.CanvasObject {
	p.notes = newKeyMultiLineEntry(p.u.typedKey)
	p.notes.SetMinRowsVisible(5)
	p.notes.SetPlaceHolder("Write a note…")
	p.noteEd = newNoteEditor(p.u, nil, p.notes, nil)
	p.noteEd.onGone = func() { p.showHomeNote(model.Note{}) }
	p.noteEd.onCreate = func(n model.Note) { p.rememberHomeNote(n) }

	p.pick = newIconButton("Choose a note", theme.MenuDropDownIcon(), p.noteMenu)
	p.pick.Importance = widget.LowImportance
	p.pick.Alignment = widget.ButtonAlignLeading
	p.pick.IconPlacement = widget.ButtonIconTrailingText
	add := newIconButton("New note", theme.ContentAddIcon(), p.newHomeNote)
	open := newIconButton("Open in Notes", theme.DocumentIcon(), p.openHomeNote)
	title := panelTitle("Notes")
	header := container.NewBorder(nil, nil, title, container.NewHBox(add, open), p.pick)

	var id int64
	p.u.svc.LoadPref(homeNotePref, &id)
	n, err := p.u.svc.Note(id)
	if err != nil || !n.DeletedAt.IsZero() {
		n = model.Note{}
		if ns, err := p.u.svc.Notes(""); err == nil && len(ns) > 0 {
			n = ns[0] // the latest (or a pinned one)
		}
	}
	p.showHomeNote(n)
	body := container.NewThemeOverride(p.notes, entryLook{pad: homeNotePad, spacing: homeNoteSpacing, notes: true})
	return glassTop(container.NewBorder(header, nil, nil, nil, body), titledPadTop)
}

// showHomeNote shows note n on Home (none with a zero n: typing starts one).
func (p *dashPage) showHomeNote(n model.Note) {
	if n.ID != 0 {
		cur, err := p.u.svc.Note(n.ID) // the copy given may be a moment old
		if err != nil || !cur.DeletedAt.IsZero() {
			cur = model.Note{}
		}
		n = cur
	}
	p.noteEd.load(n)
	p.setPickName(n)
	if n.ID != 0 {
		p.rememberHomeNote(n)
	}
}

func (p *dashPage) rememberHomeNote(n model.Note) {
	p.setPickName(n)
	if err := p.u.svc.SavePref(homeNotePref, n.ID); err != nil {
		showErr(p.u.w, err)
	}
}

func (p *dashPage) setPickName(n model.Note) {
	name := "New note"
	if n.ID != 0 {
		name = shorten(n.Name(), 24)
	}
	if p.pick.Text != name {
		p.pick.SetText(name)
	}
}

// notesChanged follows changes made on the Notes page: the note's text and
// name, or none if it was deleted.
func (p *dashPage) notesChanged() {
	p.noteEd.noteChanged()
	if p.noteEd.id == 0 {
		p.setPickName(model.Note{})
		return
	}
	if n, err := p.u.svc.Note(p.noteEd.id); err == nil {
		p.setPickName(n)
	} else if errors.Is(err, app.ErrNoNote) {
		p.showHomeNote(model.Note{})
	}
}

// noteMenu lists the notes to switch to.
func (p *dashPage) noteMenu() {
	ns, err := p.u.svc.Notes("")
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	var items []*fyne.MenuItem
	for i, n := range ns {
		if i == homeNoteMenu {
			break
		}
		n := n
		label := shorten(n.Name(), 40)
		if n.Pinned {
			label = "Pinned · " + label
		}
		it := fyne.NewMenuItem(label, func() { p.showHomeNote(n) })
		it.Checked = n.ID == p.noteEd.id
		items = append(items, it)
	}
	if len(items) == 0 {
		items = append(items, &fyne.MenuItem{Label: "No notes yet", Disabled: true})
	}
	items = append(items, fyne.NewMenuItemSeparator(),
		fyne.NewMenuItem("New note", p.newHomeNote),
		fyne.NewMenuItem(fmt.Sprintf("All notes (%d)…", len(ns)), func() { p.u.showPage(pageNotes) }))
	c := p.u.w.Canvas()
	pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(p.pick).AddXY(0, p.pick.Size().Height)
	widget.ShowPopUpMenuAtPosition(fyne.NewMenu("", items...), c, pos)
}

// newHomeNote shows a blank note: it is kept once something is written.
func (p *dashPage) newHomeNote() {
	p.showHomeNote(model.Note{})
	p.u.w.Canvas().Focus(p.notes)
}

// openHomeNote opens the Home note on the Notes page.
func (p *dashPage) openHomeNote() {
	p.noteEd.leave(true)
	id := p.noteEd.id
	p.u.showPage(pageNotes)
	if n, err := p.u.svc.Note(id); err == nil {
		p.u.notes.open(n)
	}
}

// canLeave saves what was typed in the Home note (or drops it if emptied).
func (p *dashPage) canLeave(func()) bool {
	p.noteEd.leave(true)
	return true
}

// shorten cuts s to n characters, with an ellipsis.
func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
