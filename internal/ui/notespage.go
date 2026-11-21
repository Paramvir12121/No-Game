package ui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// The Notes page: the notes on the left, newest change first (pinned ones
// on top), with a search box; the note picked on the right, saved as it
// is typed. Deleting puts a note in the trash (Undo for a few seconds,
// Restore from the trash for 30 days).
type notesPage struct {
	u    *UI
	root fyne.CanvasObject

	search   *keyEntry
	list     *widget.List
	shown    []model.Note
	trash    bool // the trash is listed
	trashBtn *widget.Button
	emptyBtn *widget.Button
	newBtn   *widget.Button

	ed        *noteEditor
	title     *keyEntry
	body      *keyEntry
	status    *canvas.Text
	top       *fyne.Container // the title and its buttons
	meta      *widget.Label
	pinBtn    *tipButton
	delBtn    *tipButton
	restore   *widget.Button
	forever   *widget.Button
	editor    fyne.CanvasObject
	none      fyne.CanvasObject
	selecting bool // refresh is selecting the open note in the list
	draft     bool // a new note open, not kept until written in
}

func newNotesPage(u *UI) *notesPage {
	p := &notesPage{u: u}
	p.search = newEntry()
	p.search.SetPlaceHolder("Search notes")
	p.search.OnChanged = func(string) { p.refresh() }

	p.list = widget.NewList(func() int { return len(p.shown) }, p.newRow, p.fillRow)
	p.list.HideSeparators = true // as the Tasks list
	p.list.OnSelected = func(i widget.ListItemID) {
		if !p.selecting && i < len(p.shown) {
			p.open(p.shown[i])
		}
	}

	p.title = newKeyEntry(u.typedKey)
	p.title.SetPlaceHolder("Title")
	p.title.TextStyle = fyne.TextStyle{Bold: true}
	p.body = newKeyMultiLineEntry(u.typedKey)
	p.body.SetPlaceHolder("Write here…")
	p.status = canvas.NewText("", cMuted())
	p.status.TextSize = theme.CaptionTextSize() + 1
	p.meta = widget.NewLabel("")
	p.meta.Importance = widget.LowImportance
	p.meta.Truncation = fyne.TextTruncateEllipsis
	p.ed = newNoteEditor(u, p.title, p.body, p.status)
	p.ed.onGone = func() { p.showNote(model.Note{}) }
	p.ed.onCreate = func(n model.Note) { p.showNote(n) } // a draft written in: a note now

	p.pinBtn = newTipButton(u.tips, iconPin, "Pin to the top of the list", p.togglePin)
	p.delBtn = newTipButton(u.tips, theme.DeleteIcon(), "Move to the trash", p.trashOpen)
	p.restore = widget.NewButtonWithIcon("Restore", theme.ContentUndoIcon(), p.restoreOpen)
	p.forever = widget.NewButtonWithIcon("Delete for good", theme.DeleteIcon(), p.deleteOpen)
	p.forever.Importance = widget.DangerImportance

	// The title a heading with no box; the text on a light page with room
	// around it; both in a column no wider than reads well.
	title := container.NewThemeOverride(p.title, entryLook{text: noteTitleText, bg: noBackground, notes: true})
	body := container.NewThemeOverride(p.body, entryLook{pad: notePad, spacing: noteLineSpacing, bg: tileFill, notes: true})
	tools := container.NewHBox(container.NewCenter(p.status), p.pinBtn, p.delBtn, p.restore, p.forever)
	top := container.NewBorder(nil, nil, nil, tools, title)
	p.top = top
	meta := newTipArea(u.tips, p.meta, p.metaTip)
	p.editor = container.New(columnLayout{noteColumnMax}, container.NewBorder(top, meta, nil, nil, body))
	// Nothing open: an invitation, not a shrug.
	ask := canvas.NewText("Write it down", cInk())
	ask.TextSize, ask.TextStyle, ask.Alignment = theme.Size(theme.SizeNameHeadingText)*0.85, headingStyle, fyne.TextAlignCenter
	hint := canvas.NewText("Pick a note on the left, or start a new one.", cMuted())
	hint.TextSize, hint.Alignment = theme.TextSize(), fyne.TextAlignCenter
	// The header's New note is the page's one primary button.
	start := widget.NewButtonWithIcon("New note", theme.ContentAddIcon(), p.newNote)
	p.none = container.NewCenter(container.New(vstack{gap: 10}, ask, hint, container.NewCenter(start)))

	left := glass(container.NewBorder(p.search, nil, nil, nil, p.list))
	right := glass(container.NewStack(p.editor, p.none))
	split := container.NewHSplit(left, right)
	split.Offset = 0.34

	p.newBtn = widget.NewButtonWithIcon("New note", theme.ContentAddIcon(), p.newNote)
	p.newBtn.Importance = widget.HighImportance
	p.trashBtn = widget.NewButtonWithIcon("Trash", theme.DeleteIcon(), p.toggleTrash)
	p.emptyBtn = widget.NewButton("Empty trash", p.emptyTrash)
	p.emptyBtn.Importance = widget.DangerImportance
	p.root = u.newPageFrame("Notes", "", container.NewHBox(p.emptyBtn, p.trashBtn, p.newBtn, u.helpButton("notes")), split)
	p.showNote(model.Note{})
	return p
}

func (p *notesPage) content() fyne.CanvasObject { return p.root }

// refresh lists the notes (or the trash) anew, keeping the open one
// selected; one deleted meanwhile is closed.
func (p *notesPage) refresh() {
	var err error
	if p.trash {
		p.shown, err = p.u.svc.TrashedNotes()
		if q := strings.ToLower(strings.TrimSpace(p.search.Text)); q != "" && err == nil {
			var kept []model.Note
			for _, n := range p.shown {
				if strings.Contains(strings.ToLower(n.Title+"\n"+n.Body), q) {
					kept = append(kept, n)
				}
			}
			p.shown = kept
		}
	} else {
		p.shown, err = p.u.svc.Notes(p.search.Text)
	}
	if err != nil {
		showErrAt(p.u.w, "Show the notes", err)
		return
	}
	setVisible(p.emptyBtn, p.trash)
	setVisible(p.newBtn, !p.trash)
	if p.trash {
		p.trashBtn.SetText("Back to notes")
		p.trashBtn.SetIcon(theme.NavigateBackIcon())
	} else {
		p.trashBtn.SetText("Trash")
		p.trashBtn.SetIcon(theme.DeleteIcon())
	}
	p.list.Refresh()
	p.selectOpen()
	p.ed.noteChanged()
	if p.ed.id != 0 {
		if n, err := p.u.svc.Note(p.ed.id); err == nil {
			p.showMeta(n)
		}
	}
}

// selectOpen selects the open note in the list, if it is there.
func (p *notesPage) selectOpen() {
	p.selecting = true
	defer func() { p.selecting = false }()
	for i, n := range p.shown {
		if n.ID == p.ed.id {
			p.list.Select(i)
			return
		}
	}
	p.list.UnselectAll()
}

// The list's text sizes: a note's name a little bigger than the rest, over
// when it was edited and its next line, a little smaller.
const (
	noteRowName = 16
	noteRowSub  = 12
)

func (p *notesPage) newRow() fyne.CanvasObject {
	name := widget.NewLabel("")
	name.TextStyle = fyne.TextStyle{Bold: true}
	name.Truncation = fyne.TextTruncateEllipsis
	sub := widget.NewLabel("")
	sub.Importance = widget.LowImportance
	sub.Truncation = fyne.TextTruncateEllipsis
	return container.New(vstack{gap: -6},
		container.NewThemeOverride(name, textSized(noteRowName)),
		container.NewThemeOverride(sub, textSized(noteRowSub)))
}

// rowLabels are a list row's name and the line under it.
func rowLabels(o fyne.CanvasObject) (name, sub *widget.Label) {
	objs := o.(*fyne.Container).Objects
	return objs[0].(*container.ThemeOverride).Content.(*widget.Label),
		objs[1].(*container.ThemeOverride).Content.(*widget.Label)
}

func (p *notesPage) fillRow(i widget.ListItemID, o fyne.CanvasObject) {
	if i >= len(p.shown) {
		return
	}
	n := p.shown[i]
	name, sub := rowLabels(o)
	name.SetText(n.Name())
	h12 := p.u.svc.Settings().Clock12h
	when := whenText(n.UpdatedAt, time.Now(), h12)
	switch {
	case p.trash:
		when = "Deleted " + lowerFirst(whenText(n.DeletedAt, time.Now(), h12))
	case n.Pinned:
		when = "Pinned · " + when
	}
	if prev := notePreview(n); prev != "" {
		when += " · " + prev
	}
	sub.SetText(when)
}

// open shows note n, saving the one open first.
func (p *notesPage) open(n model.Note) {
	if n.ID == p.ed.id {
		return
	}
	if cur, err := p.u.svc.Note(n.ID); err == nil {
		n = cur // the list may be a moment old
	}
	p.showNote(n)
}

// showNote fills the editor with n, or shows the hint with a zero n.
func (p *notesPage) showNote(n model.Note) {
	if n.ID != p.ed.id || n.ID == 0 {
		p.ed.load(n)
	}
	p.draft = false
	setVisible(p.editor, n.ID != 0)
	setVisible(p.none, n.ID == 0)
	p.selectOpen()
	if n.ID == 0 {
		return
	}
	trashed := !n.DeletedAt.IsZero()
	for _, e := range []*keyEntry{p.title, p.body} {
		if trashed {
			e.Disable()
		} else {
			e.Enable()
		}
	}
	setVisible(p.pinBtn, !trashed)
	setVisible(p.delBtn, !trashed)
	setVisible(p.restore, trashed)
	setVisible(p.forever, trashed)
	p.top.Refresh() // the buttons shown changed: lay the row out again
	p.showMeta(n)
}

func (p *notesPage) showMeta(n model.Note) {
	h12 := p.u.svc.Settings().Clock12h
	now := time.Now()
	meta := "Edited " + agoText(n.UpdatedAt, now, h12)
	if !n.DeletedAt.IsZero() {
		meta = fmt.Sprintf("In the trash since %s: deleted for good after 30 days", lowerFirst(whenText(n.DeletedAt, now, h12)))
	}
	p.meta.SetText(meta)
	// Pinned: the pin is lit, and the button unpins.
	tip, imp := "Pin to the top of the list", widget.MediumImportance
	if n.Pinned {
		tip, imp = "Unpin", widget.HighImportance
	}
	if p.pinBtn.Importance != imp {
		p.pinBtn.Tip, p.pinBtn.Importance = tip, imp
		p.pinBtn.Refresh()
	}
}

// refreshMeta brings "Edited 5 min ago" up to date (every minute).
func (p *notesPage) refreshMeta() {
	if p.ed.id == 0 {
		return
	}
	if n, err := p.u.svc.Note(p.ed.id); err == nil {
		p.showMeta(n)
	}
}

// metaTip is the open note's dates in full, for the tooltip.
func (p *notesPage) metaTip() string {
	n, err := p.u.svc.Note(p.ed.id)
	if err != nil || p.ed.id == 0 {
		return ""
	}
	h12 := p.u.svc.Settings().Clock12h
	full := func(t time.Time) string { return t.Format("Mon 2 Jan 2006, ") + hhmm(t, h12) }
	return "Created " + full(n.CreatedAt) + " · edited " + full(n.UpdatedAt)
}

// newNote opens a blank note: it is kept once something is written in it
// (an empty note isn't).
func (p *notesPage) newNote() {
	if p.trash {
		p.toggleTrash()
	}
	p.search.SetText("")
	p.ed.load(model.Note{})
	p.draft = true
	setVisible(p.editor, true)
	setVisible(p.none, false)
	p.selectOpen()
	for _, e := range []*keyEntry{p.title, p.body} {
		e.Enable()
	}
	for _, b := range []fyne.CanvasObject{p.pinBtn, p.delBtn, p.restore, p.forever} {
		setVisible(b, false)
	}
	p.top.Refresh()
	p.meta.SetText("New note: kept once you write something")
	p.u.w.Canvas().Focus(p.title)
}

func (p *notesPage) toggleTrash() {
	p.ed.flush()
	p.trash = !p.trash
	p.showNote(model.Note{})
	p.refresh()
}

func (p *notesPage) togglePin() {
	n, err := p.u.svc.Note(p.ed.id)
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	showErr(p.u.w, p.u.svc.PinNote(n.ID, !n.Pinned))
}

// trashOpen puts the open note in the trash, with Undo. A note with
// everything erased isn't kept: closing it drops it for good (see
// noteEditor.leave), with nothing to undo.
func (p *notesPage) trashOpen() {
	p.ed.flush()
	n, err := p.u.svc.Note(p.ed.id)
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	p.showNote(model.Note{})
	if !n.Empty() {
		p.u.trashNote(n, nil)
	}
}

func (p *notesPage) restoreOpen() {
	id := p.ed.id
	if err := p.u.svc.RestoreNote(id); err != nil {
		showErr(p.u.w, err)
		return
	}
	p.trash = false
	if n, err := p.u.svc.Note(id); err == nil {
		p.showNote(n)
	}
	p.refresh()
}

func (p *notesPage) deleteOpen() {
	n, err := p.u.svc.Note(p.ed.id)
	if err != nil {
		showErr(p.u.w, err)
		return
	}
	dialog.ShowConfirm("Delete for good?", fmt.Sprintf("“%s” will be gone for good: it can't be restored.", n.Name()),
		func(ok bool) {
			if !ok {
				return
			}
			p.showNote(model.Note{})
			showErr(p.u.w, p.u.svc.DeleteNote(n.ID))
		}, p.u.w)
}

func (p *notesPage) emptyTrash() {
	if len(p.shown) == 0 && p.search.Text == "" {
		return
	}
	dialog.ShowConfirm("Empty the trash?", "Every note in the trash will be gone for good: they can't be restored.",
		func(ok bool) {
			if ok {
				p.showNote(model.Note{})
				showErr(p.u.w, p.u.svc.EmptyTrash())
			}
		}, p.u.w)
}

// canLeave saves what was typed (leaving never loses it), or drops the
// note if everything was erased from it.
func (p *notesPage) canLeave(func()) bool {
	p.ed.leave(true)
	if p.draft {
		p.showNote(model.Note{}) // nothing was written: no note
	}
	return true
}

// trashNote puts note n in the trash and offers Undo.
func (u *UI) trashNote(n model.Note, place toastPlace) {
	if err := u.svc.TrashNote(n.ID); err != nil {
		showErr(u.w, err)
		return
	}
	u.toast.offer(undoAction{noun: "note", verb: "Moved to trash", id: n.ID, title: n.Name(),
		undo: func() { showErr(u.w, u.svc.RestoreNote(n.ID)) }}, place)
}

// notePreview is the first line of a note's text after the one its name
// is taken from.
func notePreview(n model.Note) string {
	skip := strings.TrimSpace(n.Title) == ""
	for _, line := range strings.Split(n.Body, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if skip {
			skip = false
			continue
		}
		return line
	}
	return ""
}

// agoText is how long ago t was: "just now", "5 min ago", "3 h ago" today,
// then as whenText ("yesterday 15:04", "2 Jan").
func agoText(t, now time.Time, h12 bool) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d/time.Minute))
	case dayNumber(t) == dayNumber(now):
		return fmt.Sprintf("%d h ago", int(d/time.Hour))
	}
	return lowerFirst(whenText(t, now, h12))
}

// whenText is a time for a list: its time of day today, Yesterday, the day
// this year, or the date.
func whenText(t, now time.Time, h12 bool) string {
	switch dayNumber(now) - dayNumber(t) {
	case 0:
		return "Today " + hhmm(t, h12)
	case 1:
		return "Yesterday " + hhmm(t, h12)
	}
	if t.Year() == now.Year() {
		return t.Format("2 Jan")
	}
	return t.Format("2 Jan 2006")
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// setVisible shows or hides o.
func setVisible(o fyne.CanvasObject, on bool) {
	if on {
		o.Show()
	} else {
		o.Hide()
	}
}
