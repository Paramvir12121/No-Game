package ui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// toastFor is how long Undo is offered: long enough to notice the bar
// and reach it.
const toastFor = 8 * time.Second

// toast is the bar that offers Undo for a few seconds after tasks are
// completed or deleted, instead of asking first. Actions taken while it
// shows stack up ("Deleted 2 tasks"): Undo reverts them all, and they all
// become final together when the offer ends.
type toast struct {
	obj     *fyne.Container // full-window layer; empty space lets clicks through
	bar     fyne.CanvasObject
	msg     *widget.Label
	gen     int // bumped on every show/undo so stale timers do nothing
	pending []undoAction
	place   toastPlace                  // where the bar goes; nil = bottom centre
	after   func(time.Duration, func()) // a timer; tests replace it

	// A notice ("Added 3 songs"): a message for a few seconds, without
	// Undo, above the Undo bar when both show.
	noteBar fyne.CanvasObject
	noteMsg *widget.Label
	noteGen int
}

// noteFor is how long a notice shows.
const noteFor = 5 * time.Second

// toastPlace positions a bar of the given size in the window (window
// coordinates), so it can avoid covering panels.
type toastPlace func(bar fyne.Size) fyne.Position

type undoAction struct {
	noun   string // what id is: "task" or "note"
	verb   string // "Completed" or "Deleted"
	id     int64  // the task
	title  string
	undo   func()
	commit func() // may be nil
}

func newToast() *toast {
	t := &toast{after: func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }}
	t.msg = widget.NewLabel("")
	t.msg.Truncation = fyne.TextTruncateEllipsis
	btn := widget.NewButtonWithIcon("UNDO", theme.ContentUndoIcon(), t.doUndo)
	btn.Importance = widget.HighImportance
	t.bar = glass(container.NewBorder(nil, nil, nil, btn, t.msg))
	t.bar.Hide()
	t.noteMsg = widget.NewLabel("")
	t.noteMsg.Wrapping = fyne.TextWrapWord
	t.noteBar = glass(t.noteMsg)
	t.noteBar.Hide()
	t.obj = container.New(&toastLayout{t: t}, t.bar, t.noteBar)
	return t
}

// note shows a message for a few seconds.
func (t *toast) note(msg string) {
	gen := t.showNote(msg)
	t.after(noteFor, func() {
		if t.noteGen == gen {
			t.noteBar.Hide()
		}
	})
}

// noteUntilReplaced shows a message until the next one (work in
// progress: "Adding songs… 4 of 12").
func (t *toast) noteUntilReplaced(msg string) { t.showNote(msg) }

// hideNote takes the notice away now.
func (t *toast) hideNote() {
	t.noteGen++
	t.noteBar.Hide()
}

func (t *toast) showNote(msg string) int {
	t.noteMsg.SetText(msg)
	t.noteBar.Show()
	t.noteGen++
	t.obj.Refresh()
	return t.noteGen
}

// show adds an action on task id to the Undo offer and restarts its
// timer. commit (may be nil) runs when the offer ends without Undo: on
// timeout or quit. The same action on the same task replaces the one
// offered, so a task is never counted twice.
func (t *toast) show(verb string, id int64, title string, undo, commit func(), place toastPlace) {
	t.offer(undoAction{noun: "task", verb: verb, id: id, title: title, undo: undo, commit: commit}, place)
}

// offer adds a to the Undo offer, as show does for a task.
func (t *toast) offer(a undoAction, place toastPlace) {
	t.remove(a.noun, a.verb, a.id)
	t.pending = append(t.pending, a)
	t.place = place
	t.gen++
	gen := t.gen
	t.msg.SetText(t.message())
	t.bar.Show()
	t.obj.Refresh()
	t.after(toastFor, func() {
		if t.gen == gen {
			t.flush()
		}
	})
}

// drop withdraws the action verb on task id from the offer, e.g.
// "Completed" when the task is unticked again: there is nothing left to
// undo. The bar goes when nothing else is offered.
func (t *toast) drop(verb string, id int64) {
	if !t.remove("task", verb, id) {
		return
	}
	if len(t.pending) == 0 {
		t.gen++ // the running timer has nothing to make final
		t.bar.Hide()
		return
	}
	t.msg.SetText(t.message())
}

// remove takes the action verb on the noun id out of the pending ones,
// without running it, and reports whether there was one.
func (t *toast) remove(noun, verb string, id int64) bool {
	var kept []undoAction
	for _, a := range t.pending {
		if a.noun != noun || a.verb != verb || a.id != id {
			kept = append(kept, a)
		}
	}
	found := len(kept) != len(t.pending)
	t.pending = kept
	return found
}

// message is "Completed “Essay”" for one action and a count for several,
// e.g. "Completed 1 · deleted 2 tasks" ("items" when tasks and notes mix).
func (t *toast) message() string {
	if len(t.pending) == 1 {
		a := t.pending[0]
		return a.verb + " “" + a.title + "”"
	}
	counts := map[string]int{}
	var verbs []string
	noun := t.pending[0].noun + "s"
	for _, a := range t.pending {
		if a.noun+"s" != noun {
			noun = "items"
		}
		if counts[a.verb] == 0 {
			verbs = append(verbs, a.verb)
		}
		counts[a.verb]++
	}
	var parts []string
	for i, v := range verbs {
		label := v
		if i > 0 {
			label = strings.ToLower(v)
		}
		parts = append(parts, fmt.Sprintf("%s %d", label, counts[v]))
	}
	return strings.Join(parts, " · ") + " " + noun
}

// flush makes the pending actions final.
func (t *toast) flush() {
	acts := t.pending
	t.pending = nil
	t.bar.Hide()
	for _, a := range acts {
		if a.commit != nil {
			a.commit()
		}
	}
}

// doUndo reverts every pending action, newest first.
func (t *toast) doUndo() {
	acts := t.pending
	t.pending = nil
	t.gen++
	t.bar.Hide()
	for i := len(acts) - 1; i >= 0; i-- {
		if acts[i].undo != nil {
			acts[i].undo()
		}
	}
}

// toastLayout puts the bar where its source asks, or bottom centre.
type toastLayout struct{ t *toast }

func (l *toastLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	t := l.t
	w := min(max(t.bar.MinSize().Width, 340), 420, size.Width-24)
	bar := fyne.NewSize(w, t.bar.MinSize().Height)
	t.bar.Resize(bar)
	pos := fyne.NewPos((size.Width-w)/2, size.Height-bar.Height-78)
	if t.place != nil {
		pos = t.place(bar)
	}
	t.bar.Move(pos)

	// The notice is as wide as the Undo bar, and as tall as its text
	// wraps to; above the Undo bar when that shows.
	nw := min(420, size.Width-24)
	t.noteBar.Resize(fyne.NewSize(nw, 1)) // lets the label wrap to the width
	note := fyne.NewSize(nw, t.noteBar.MinSize().Height)
	t.noteBar.Resize(note)
	bottom := size.Height - 78
	if t.bar.Visible() {
		bottom = pos.Y - 8
	}
	t.noteBar.Move(fyne.NewPos((size.Width-nw)/2, bottom-note.Height))
}

func (*toastLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

// ---------------------------------------------------------------- task actions

// completeTask ticks a task and offers Undo; place says where the Undo bar
// goes (near the list it came from).
func (u *UI) completeTask(t model.Task, place toastPlace) {
	c, err := u.svc.CompleteTaskUndoable(t.ID)
	if err != nil {
		showErr(u.w, err)
		return
	}
	u.toast.show("Completed", t.ID, t.Title, func() { showErr(u.w, u.svc.UndoComplete(c)) }, nil, place)
}

// reopenTask unticks a task. Its "Completed" leaves the Undo bar: there
// is nothing left to undo, and ticking it again must count it once.
func (u *UI) reopenTask(id int64) {
	u.toast.drop("Completed", id)
	showErr(u.w, u.svc.ReopenTask(id))
}

// deleteTask hides a task at once and deletes it when the Undo offer ends,
// so Undo keeps its steps, history and recorded time attached. The service
// hides it, so that every view (the calendar and stats too) and the
// timer's lookup by title leave it out meanwhile.
func (u *UI) deleteTask(t model.Task, place toastPlace) {
	wasCurrent := u.svc.Focus().TaskID == t.ID
	if wasCurrent {
		u.svc.FocusSetTask(0)
	}
	u.svc.HideTask(t.ID, true) // the views refresh on its event
	u.toast.show("Deleted", t.ID, t.Title, func() {
		u.svc.HideTask(t.ID, false)
		if wasCurrent && u.svc.Focus().TaskID == 0 {
			u.svc.FocusSetTask(t.ID)
		}
	}, func() {
		showErr(u.w, u.svc.DeleteTask(t.ID))
	}, place)
}
