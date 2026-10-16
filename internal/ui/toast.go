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
}

// toastPlace positions a bar of the given size in the window (window
// coordinates), so it can avoid covering panels.
type toastPlace func(bar fyne.Size) fyne.Position

type undoAction struct {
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
	t.obj = container.New(&toastLayout{t: t}, t.bar)
	return t
}

// show adds an action on task id to the Undo offer and restarts its
// timer. commit (may be nil) runs when the offer ends without Undo: on
// timeout or quit. The same action on the same task replaces the one
// offered, so a task is never counted twice.
func (t *toast) show(verb string, id int64, title string, undo, commit func(), place toastPlace) {
	t.remove(verb, id)
	t.pending = append(t.pending, undoAction{verb: verb, id: id, title: title, undo: undo, commit: commit})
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
	if !t.remove(verb, id) {
		return
	}
	if len(t.pending) == 0 {
		t.gen++ // the running timer has nothing to make final
		t.bar.Hide()
		return
	}
	t.msg.SetText(t.message())
}

// remove takes the action verb on task id out of the pending ones,
// without running it, and reports whether there was one.
func (t *toast) remove(verb string, id int64) bool {
	var kept []undoAction
	for _, a := range t.pending {
		if a.verb != verb || a.id != id {
			kept = append(kept, a)
		}
	}
	found := len(kept) != len(t.pending)
	t.pending = kept
	return found
}

// message is "Completed “Essay”" for one action and a count for several,
// e.g. "Completed 1 · deleted 2 tasks".
func (t *toast) message() string {
	if len(t.pending) == 1 {
		a := t.pending[0]
		return a.verb + " “" + a.title + "”"
	}
	counts := map[string]int{}
	var verbs []string
	for _, a := range t.pending {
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
	return strings.Join(parts, " · ") + " tasks"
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
	for _, o := range objs {
		w := min(max(o.MinSize().Width, 340), 420, size.Width-24)
		bar := fyne.NewSize(w, o.MinSize().Height)
		o.Resize(bar)
		pos := fyne.NewPos((size.Width-w)/2, size.Height-bar.Height-78)
		if l.t.place != nil {
			pos = l.t.place(bar)
		}
		o.Move(pos)
	}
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
