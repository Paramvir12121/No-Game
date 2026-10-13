package ui

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// toastFor is how long Undo is offered.
const toastFor = 5 * time.Second

// toast is the bar at the bottom of the window that offers Undo for a few
// seconds after a task is completed or deleted, instead of asking first.
type toast struct {
	obj    *fyne.Container // full-window layer; empty space lets clicks through
	bar    fyne.CanvasObject
	msg    *widget.Label
	gen    int // bumped on every show/undo so stale timers do nothing
	undo   func()
	commit func()
	after  func(time.Duration, func()) // a timer; tests replace it
}

func newToast() *toast {
	t := &toast{after: func(d time.Duration, f func()) { time.AfterFunc(d, func() { fyne.Do(f) }) }}
	t.msg = widget.NewLabel("")
	t.msg.Truncation = fyne.TextTruncateEllipsis
	btn := widget.NewButtonWithIcon("UNDO", theme.ContentUndoIcon(), t.doUndo)
	btn.Importance = widget.HighImportance
	t.bar = glass(container.NewBorder(nil, nil, nil, btn, t.msg))
	t.bar.Hide()
	t.obj = container.New(toastLayout{}, t.bar)
	return t
}

// show offers Undo for msg. commit (may be nil) runs when the offer ends
// without Undo: on timeout, when another toast replaces it, or on quit.
func (t *toast) show(msg string, undo, commit func()) {
	t.flush()
	t.undo, t.commit = undo, commit
	t.gen++
	gen := t.gen
	t.msg.SetText(msg)
	t.bar.Show()
	t.obj.Refresh()
	t.after(toastFor, func() {
		if t.gen == gen {
			t.flush()
		}
	})
}

// flush makes the pending action final.
func (t *toast) flush() {
	c := t.commit
	t.undo, t.commit = nil, nil
	t.bar.Hide()
	if c != nil {
		c()
	}
}

func (t *toast) doUndo() {
	u := t.undo
	t.undo, t.commit = nil, nil
	t.gen++
	t.bar.Hide()
	if u != nil {
		u()
	}
}

// toastLayout centres the bar near the bottom, clear of the dock.
type toastLayout struct{}

func (toastLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		w := min(max(o.MinSize().Width, 360), 480, size.Width-24)
		h := o.MinSize().Height
		o.Resize(fyne.NewSize(w, h))
		o.Move(fyne.NewPos((size.Width-w)/2, size.Height-h-78))
	}
}

func (toastLayout) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.Size{} }

// ---------------------------------------------------------------- task actions

// completeTask ticks a task and offers Undo.
func (u *UI) completeTask(t model.Task) {
	c, err := u.svc.CompleteTaskUndoable(t.ID)
	if err != nil {
		showErr(u.w, err)
		return
	}
	u.toast.show("Completed “"+t.Title+"”", func() { showErr(u.w, u.svc.UndoComplete(c)) }, nil)
}

// deleteTask hides a task at once and deletes it when the Undo offer ends,
// so Undo keeps its recorded time attached.
func (u *UI) deleteTask(t model.Task) {
	wasCurrent := u.svc.Focus().TaskID == t.ID
	u.pendingDelete[t.ID] = true
	if wasCurrent {
		u.svc.FocusSetTask(0)
	}
	u.refreshTaskViews()
	u.toast.show("Deleted “"+t.Title+"”", func() {
		delete(u.pendingDelete, t.ID)
		if wasCurrent && u.svc.Focus().TaskID == 0 {
			u.svc.FocusSetTask(t.ID)
		}
		u.refreshTaskViews()
	}, func() {
		delete(u.pendingDelete, t.ID)
		showErr(u.w, u.svc.DeleteTask(t.ID))
	})
}

func (u *UI) refreshTaskViews() {
	u.dash.refresh()
	u.tasks.refresh()
	u.focus.refresh()
}
