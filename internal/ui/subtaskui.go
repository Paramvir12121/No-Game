package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

// subtaskView shows a task's sub-tasks under its row, on Home and on the
// Tasks page: the row gets a count that opens and closes them ("2/4"),
// and a small + that opens them with a field to add one. Open, they are
// indented under the task, each with its tick box and a button to
// remove it. The timer's task opens by itself until closed.
type subtaskView struct {
	u       *UI
	open    map[int64]bool // opened or closed by hand
	adding  int64          // the task whose add field shows (0: none)
	focus   bool           // focus that field once it is built
	toFocus *keyEntry      // that field, built, to focus once its row is shown (focusField)
	counts  map[int64][2]int
	subs    map[int64][]model.Subtask // the open tasks'
	// refresh builds the page's rows again.
	refresh func()
}

// subtaskButton dresses a row's button for controls: low key, its text
// (the count) before its icon.
func subtaskButton(b *widget.Button, text string) {
	b.Importance = widget.LowImportance
	if text != "" {
		b.Text, b.IconPlacement = text, widget.ButtonIconTrailingText
	}
}

func newSubtaskView(u *UI, refresh func()) *subtaskView {
	return &subtaskView{u: u, open: map[int64]bool{}, refresh: refresh}
}

// load reads the counts, and the sub-tasks of the tasks shown open.
func (v *subtaskView) load(ids []int64, current int64) {
	v.counts, _ = v.u.svc.SubtaskCounts()
	v.subs = map[int64][]model.Subtask{}
	for _, id := range ids {
		if v.isOpen(id, current) {
			v.subs[id], _ = v.u.svc.Subtasks(id)
		}
	}
}

// isOpen: the task's sub-tasks show.
func (v *subtaskView) isOpen(id, current int64) bool {
	if v.adding == id {
		return true
	}
	if o, set := v.open[id]; set {
		return o && v.counts[id][1] > 0
	}
	return id == current && v.counts[id][1] > 0
}

// sig is everything the task's sub-tasks show, for the row cache.
func (v *subtaskView) sig(id int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%v|%v|", v.counts[id], v.adding == id)
	for _, s := range v.subs[id] {
		fmt.Fprintf(&b, "%d:%s:%v;", s.ID, s.Title, s.Done)
	}
	if _, ok := v.subs[id]; ok {
		b.WriteString("open")
	}
	return b.String()
}

// controls are what the task's row shows on its right: the count, which
// opens and closes the sub-tasks (none without any), and the small + to
// add one. mk makes a row's button (Home's and the Tasks page's differ),
// with its text after the icon if it has any.
func (v *subtaskView) controls(id int64, current int64, done bool, mk func(name, text string, icon fyne.Resource, tap func()) fyne.CanvasObject) []fyne.CanvasObject {
	var out []fyne.CanvasObject
	if c := v.counts[id]; c[1] > 0 {
		icon := theme.MenuExpandIcon() // closed: ▸
		name := "Show the sub-tasks"
		if v.isOpen(id, current) {
			icon, name = theme.MenuDropDownIcon(), "Hide the sub-tasks"
		}
		b := mk(name, fmt.Sprintf("%d/%d", c[0], c[1]), icon, func() {
			v.open[id] = !v.isOpen(id, current)
			if !v.open[id] && v.adding == id {
				v.adding = 0
			}
			v.refresh()
		})
		out = append(out, b)
	}
	if !done {
		out = append(out, mk("Add a sub-task", "", theme.ContentAddIcon(), func() {
			if v.adding == id {
				v.adding = 0
			} else {
				v.adding, v.focus = id, true
				v.open[id] = true // and the sub-tasks stay open after
			}
			v.refresh()
		}))
	}
	return out
}

// block is the task's sub-tasks, indented under its row, and the add
// field while it is open; nil when closed.
func (v *subtaskView) block(id int64, indent float32) fyne.CanvasObject {
	subs, open := v.subs[id]
	if !open && v.adding != id {
		return nil
	}
	list := container.NewVBox()
	for _, s := range subs {
		s := s
		txt := newStrikeText()
		txt.set(s.Title, s.Done)
		chk := newCheck("", func(on bool) {
			txt.set(s.Title, on)
			showErrAt(v.u.w, "Tick the sub-task", v.u.svc.SetSubtaskDone(s.ID, on))
		})
		chk.Checked = s.Done
		x := newIconButton("Remove the sub-task "+s.Title, theme.ContentClearIcon(), func() {
			showErrAt(v.u.w, "Remove the sub-task", v.u.svc.DeleteSubtask(s.ID))
		})
		x.Importance = widget.LowImportance
		list.Add(container.NewBorder(nil, nil, chk, x, txt))
	}
	if v.adding == id {
		e := newEntry()
		e.SetPlaceHolder("New sub-task, then Enter")
		e.OnSubmitted = func(text string) {
			if strings.TrimSpace(text) == "" {
				v.adding = 0
				v.refresh()
				return
			}
			v.focus = true // the list is built again: the new field gets the keyboard
			if _, err := v.u.svc.AddSubtask(id, text); err != nil {
				showErrAt(v.u.w, "Add the sub-task", err)
			}
		}
		list.Add(e)
		if v.focus {
			v.focus, v.toFocus = false, e
		}
	}
	// The sub-tasks sit on one faint band of the panels' hue, so they read
	// as one group with their task (uniform connectedness).
	band := canvas.NewRectangle(withAlpha(lightInk(0xff), 0x0c))
	band.CornerRadius = roundness(6)
	inner := container.New(layout.NewCustomPaddedLayout(2, 2, 4, 2), list)
	return container.New(layout.NewCustomPaddedLayout(0, 4, indent, 0), container.NewStack(band, inner))
}

// focusField gives the add field the keyboard, once the page has put the
// rows in place (a field not yet shown can't take it).
func (v *subtaskView) focusField() {
	if e := v.toFocus; e != nil {
		v.toFocus = nil
		v.u.w.Canvas().Focus(e)
	}
}
