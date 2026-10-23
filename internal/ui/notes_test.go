package ui

import (
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

func noteNames(t *testing.T, u *UI) (out []string) {
	t.Helper()
	ns, err := u.svc.Notes("")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range ns {
		out = append(out, n.Name())
	}
	return out
}

// Notes are made, titled, written, found, pinned, put in the trash (with
// Undo) and taken out again on the Notes page.
func TestNotesPage(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	p := u.notes
	u.showPage(pageNotes)
	if !p.none.Visible() || p.editor.Visible() {
		t.Fatal("no note open at first")
	}
	test.Tap(p.newBtn)
	if p.ed.id != 0 || !p.editor.Visible() {
		t.Fatal("New note opens a blank note, kept once written in")
	}
	test.Type(p.title, "Shopping")
	test.Type(p.body, "milk\neggs")
	shop := p.ed.id
	if n, _ := u.svc.Note(shop); n.Title != "Shopping" || n.Body != "milk\neggs" {
		t.Fatalf("saved: %+v", n)
	}
	test.Tap(p.newBtn)
	test.Type(p.body, "An idea\nfor later")
	idea := p.ed.id
	if got := noteNames(t, u); len(got) != 2 || got[0] != "An idea" || got[1] != "Shopping" {
		t.Fatalf("listed: %v", got)
	}
	if len(p.shown) != 2 || p.shown[0].ID != idea {
		t.Fatalf("the list: %+v", p.shown)
	}
	// Search.
	p.search.SetText("EGGS")
	if len(p.shown) != 1 || p.shown[0].ID != shop {
		t.Fatalf("search: %+v", p.shown)
	}
	p.search.SetText("")
	// Opening another note shows it; pinning puts it on top.
	p.list.Select(1)
	if p.ed.id != shop || p.title.Text != "Shopping" {
		t.Fatalf("opened %d %q", p.ed.id, p.title.Text)
	}
	test.Tap(p.pinBtn)
	if p.shown[0].ID != shop || p.pinBtn.Importance != widget.HighImportance || p.pinBtn.Tip != "Unpin" {
		t.Fatal("pinned on top, the pin lit")
	}
	// Trash, Undo.
	test.Tap(p.delBtn)
	if len(p.shown) != 1 || p.ed.id != 0 {
		t.Fatal("moved to the trash")
	}
	if p.u.toast.msg.Text != "Moved to trash “Shopping”" {
		t.Fatalf("toast: %q", p.u.toast.msg.Text)
	}
	u.toast.doUndo()
	if len(p.shown) != 2 {
		t.Fatal("Undo brings it back")
	}
	// The trash: restore, delete for good.
	p.list.Select(0)
	test.Tap(p.delBtn)
	u.toast.flush()
	test.Tap(p.trashBtn)
	if !p.trash || len(p.shown) != 1 || p.shown[0].ID != shop {
		t.Fatalf("trash: %+v", p.shown)
	}
	p.list.Select(0)
	if p.title.Disabled() == false || !p.restore.Visible() {
		t.Fatal("a note in the trash is read-only, with Restore")
	}
	test.Tap(p.restore)
	if p.trash || p.ed.id != shop {
		t.Fatal("restored and open")
	}
	if n, _ := u.svc.Note(shop); !n.DeletedAt.IsZero() {
		t.Fatal("out of the trash")
	}
	if err := u.svc.TrashNote(idea); err != nil {
		t.Fatal(err)
	}
	if err := u.svc.DeleteNote(idea); err != nil {
		t.Fatal(err)
	}
	if got := noteNames(t, u); len(got) != 1 {
		t.Fatalf("left: %v", got)
	}
}

// Typing is saved a moment after the last key, or at once with Ctrl+S or
// on leaving the page; a note changed on Home shows on the Notes page.
func TestNoteSaving(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	p := u.notes
	var timers []func()
	p.ed.after = func(_ time.Duration, f func()) { timers = append(timers, f) }
	n, err := u.svc.NewNote("Plan", "")
	if err != nil {
		t.Fatal(err)
	}
	u.showPage(pageNotes)
	p.open(n)
	test.Type(p.body, "Mon")
	if got, _ := u.svc.Note(n.ID); got.Body != "" || p.status.Text != "Saving…" {
		t.Fatalf("saved before the pause: %q (%s)", got.Body, p.status.Text)
	}
	for _, f := range timers[:len(timers)-1] {
		f() // timers of earlier keys: superseded
	}
	if got, _ := u.svc.Note(n.ID); got.Body != "" {
		t.Fatal("an older timer saved")
	}
	timers[len(timers)-1]()
	if got, _ := u.svc.Note(n.ID); got.Body != "Mon" || p.status.Text != "Saved" {
		t.Fatalf("after the pause: %q (%s)", got.Body, p.status.Text)
	}
	test.Type(p.body, " Tue")
	p.body.TypedShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyS, Modifier: fyne.KeyModifierShortcutDefault})
	if got, _ := u.svc.Note(n.ID); got.Body != "Mon Tue" {
		t.Fatalf("Ctrl+S: %q", got.Body)
	}
	test.Type(p.body, " Wed")
	u.showPage(pageDash)
	if got, _ := u.svc.Note(n.ID); got.Body != "Mon Tue Wed" {
		t.Fatalf("on leaving: %q", got.Body)
	}
	// Changed on Home: the Notes page shows it.
	d := u.dash
	d.showHomeNote(n)
	test.Type(d.notes, "!")
	u.w.Canvas().Unfocus()
	u.showPage(pageNotes)
	if p.body.Text != "!Mon Tue Wed" { // typed where the cursor is: at the start
		t.Fatalf("Notes page: %q", p.body.Text)
	}
}

// Home shows one note: typing with none starts one, the menu switches,
// + makes a new one, and a note deleted elsewhere leaves Home empty.
func TestHomeNotes(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	d := u.dash
	if d.noteEd.id != 0 || d.pick.Text != "New note" {
		t.Fatalf("no notes yet: %d %q", d.noteEd.id, d.pick.Text)
	}
	test.Type(d.notes, "Call Sam")
	first := d.noteEd.id
	if first == 0 || d.pick.Text != "Call Sam" {
		t.Fatalf("typing starts a note: %d %q", first, d.pick.Text)
	}
	if n, _ := u.svc.Note(first); n.Body != "Call Sam" {
		t.Fatalf("saved: %+v", n)
	}
	d.newHomeNote()
	second := d.noteEd.id
	if second == first || d.notes.Text != "" {
		t.Fatal("+ starts a new note")
	}
	test.Type(d.notes, "Ideas")
	d.showHomeNote(mustNote(t, u, first))
	if d.notes.Text != "Call Sam" {
		t.Fatalf("switched: %q", d.notes.Text)
	}
	// A new window shows the same note.
	u2 := New(test.NewTempApp(t), u.svc, nil, "test", nil)
	if u2.dash.noteEd.id != first {
		t.Fatal("the Home note is remembered")
	}
	// Renamed on the Notes page: Home's menu button follows.
	if err := u.svc.SaveNote(first, "Calls", "Call Sam"); err != nil {
		t.Fatal(err)
	}
	if d.pick.Text != "Calls" {
		t.Fatalf("name: %q", d.pick.Text)
	}
	// Moved to the trash: Home is empty again.
	if err := u.svc.TrashNote(first); err != nil {
		t.Fatal(err)
	}
	if d.noteEd.id != 0 || d.notes.Text != "" || d.pick.Text != "New note" {
		t.Fatalf("after the trash: %d %q %q", d.noteEd.id, d.notes.Text, d.pick.Text)
	}
}

func mustNote(t *testing.T, u *UI, id int64) model.Note {
	t.Helper()
	n, err := u.svc.Note(id)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A note is only kept with something in it: New note left blank leaves
// nothing behind, and a note erased is deleted on leaving it.
func TestEmptyNotesAreNotKept(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	p := u.notes
	u.showPage(pageNotes)
	test.Tap(p.newBtn)
	if !p.editor.Visible() || p.ed.id != 0 || p.pinBtn.Visible() {
		t.Fatal("New note opens a blank draft")
	}
	u.showPage(pageTasks)
	u.showPage(pageNotes)
	if got := noteNames(t, u); len(got) != 0 || p.editor.Visible() {
		t.Fatalf("a blank note was kept: %v", got)
	}
	// Written in: kept. Erased, then left: gone.
	test.Tap(p.newBtn)
	test.Type(p.body, "x")
	id := p.ed.id
	if id == 0 || !p.pinBtn.Visible() || len(noteNames(t, u)) != 1 {
		t.Fatal("written in: a note")
	}
	p.body.SetText("")
	if len(noteNames(t, u)) != 1 {
		t.Fatal("kept while it is open (it may be written in again)")
	}
	test.Tap(p.newBtn) // leaves it
	if got := noteNames(t, u); len(got) != 0 {
		t.Fatalf("an erased note was kept: %v", got)
	}
	// Home: + leaves nothing until written in.
	d := u.dash
	u.showPage(pageDash)
	d.newHomeNote()
	d.newHomeNote()
	if d.noteEd.id != 0 || len(noteNames(t, u)) != 0 {
		t.Fatal("Home's + keeps nothing until written in")
	}
	test.Type(d.notes, "y")
	d.notes.SetText(" \n ")
	u.flushNotes() // closing the window
	if got := noteNames(t, u); len(got) != 0 || d.noteEd.id != 0 || d.pick.Text != "New note" {
		t.Fatalf("Home's erased note: %v", got)
	}
}

// A note erased and then put in the trash is simply gone: no error, and
// nothing in the trash to undo.
func TestTrashingAnErasedNote(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	p := u.notes
	u.showPage(pageNotes)
	test.Tap(p.newBtn)
	test.Type(p.body, "x")
	id := p.ed.id
	if id == 0 {
		t.Fatal("written in: a note")
	}
	p.body.SetText("")
	test.Tap(p.delBtn)
	if top := u.w.Canvas().Overlays().Top(); top != nil {
		var said []string
		for _, l := range deepFind[*widget.Label](top) {
			said = append(said, l.Text)
		}
		t.Fatalf("no dialog should show: %q", said)
	}
	if _, err := u.svc.Note(id); err == nil {
		t.Fatal("the erased note should be gone")
	}
	if got := noteNames(t, u); len(got) != 0 || p.ed.id != 0 || p.editor.Visible() {
		t.Fatalf("left: %v, open %d", got, p.ed.id)
	}
	if len(u.toast.pending) != 0 {
		t.Fatalf("nothing to undo: %q", u.toast.msg.Text)
	}
}

// The editor's line: "Edited …" for how long ago, the dates in full in
// its tooltip; "Saved" fades a moment after saving.
func TestNoteMetaAndStatus(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	p := u.notes
	var fades []func()
	p.ed.fade = func(_ time.Duration, f func()) { fades = append(fades, f) }
	n, _ := u.svc.NewNote("Plan", "x")
	u.showPage(pageNotes)
	p.open(n)
	if p.meta.Text != "Edited just now" {
		t.Fatalf("meta: %q", p.meta.Text)
	}
	if tip := p.metaTip(); !strings.HasPrefix(tip, "Created ") || !strings.Contains(tip, " · edited ") {
		t.Fatalf("tooltip: %q", tip)
	}
	test.Type(p.body, "y")
	if p.status.Text != "Saved" || len(fades) != 1 {
		t.Fatalf("status %q, %d fades", p.status.Text, len(fades))
	}
	test.Type(p.body, "z") // a newer save: the first fade does nothing
	fades[0]()
	if c := toNRGBA(p.status.Color); c.A == 0 {
		t.Fatal("an old fade hid the newer status")
	}
	now := time.Date(2026, 10, 21, 15, 0, 0, 0, time.Local)
	for _, c := range []struct {
		t    time.Time
		want string
	}{{now.Add(-20 * time.Second), "just now"}, {now.Add(-5 * time.Minute), "5 min ago"}, {now.Add(-3 * time.Hour), "3 h ago"},
		{now.AddDate(0, 0, -1), "yesterday 15:00"}, {now.AddDate(0, -2, 0), "21 Aug"}} {
		if got := agoText(c.t, now, false); got != c.want {
			t.Errorf("%v: %q, want %q", c.t, got, c.want)
		}
	}
}

// A tooltip goes with its page.
func TestTooltipGoesWithThePage(t *testing.T) {
	u := newTestUI(t)
	u.visible = true
	n, _ := u.svc.NewNote("Plan", "x")
	u.showPage(pageNotes)
	u.notes.open(n)
	u.tips.showFor(u.notes.pinBtn, u.notes.pinBtn.Tip)
	if !u.tips.txt.Visible() || u.tips.txt.Text != "Pin to the top of the list" {
		t.Fatalf("tooltip: %v %q", u.tips.txt.Visible(), u.tips.txt.Text)
	}
	u.showPage(pageDash)
	if u.tips.txt.Visible() {
		t.Fatal("the tooltip stays after leaving the page")
	}
}
