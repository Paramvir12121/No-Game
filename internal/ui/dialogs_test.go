package ui

import (
	"errors"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
)

func TestDialogsAreRoomyAndAnswer(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	reason := widget.NewSelectEntry([]string{"Interrupted"})
	reason.SetPlaceHolder("Optional")
	var got []bool
	showForm("Stop focus session", "Stop", "Keep going", []*widget.FormItem{
		widget.NewFormItem("Why did you stop?", reason),
	}, func(ok bool) { got = append(got, ok) }, u.w)

	top := u.w.Canvas().Overlays().Top()
	pop := deepFind[*widget.PopUp](top)[0]
	if w := pop.Content.MinSize().Width; w < dialogMinW {
		t.Errorf("dialog is %v wide, want at least %v", w, dialogMinW)
	}
	var title *canvas.Text
	for _, x := range deepFind[*canvas.Text](top) {
		if x.Text == "Stop focus session" {
			title = x
		}
	}
	if title == nil || title.TextSize < 18 {
		t.Fatalf("the title should be large, got %+v", title)
	}
	// The title sits inside the padding, not against the edge.
	off := fyne.CurrentApp().Driver().AbsolutePositionForObject(title).Subtract(
		fyne.CurrentApp().Driver().AbsolutePositionForObject(pop.Content))
	if off.X < dialogPadH || off.Y < dialogPadV {
		t.Errorf("title at %v inside the dialog, want padding of at least %v×%v", off, dialogPadH, dialogPadV)
	}
	// The reason box has room for its placeholder.
	if w := reason.Size().Width; w < 150 {
		t.Errorf("reason box only %v wide", w)
	}

	button := func(text string) *widget.Button {
		for _, b := range deepFind[*widget.Button](u.w.Canvas().Overlays().Top()) {
			if b.Text == text {
				return b
			}
		}
		t.Fatalf("no %q button", text)
		return nil
	}
	test.Tap(button("Stop"))
	if len(got) != 1 || !got[0] || u.w.Canvas().Overlays().Top() != nil {
		t.Fatalf("Stop answers true and closes: %v", got)
	}
	showConfirm("Delete list", "Delete it?", func(ok bool) { got = append(got, ok) }, u.w)
	test.Tap(button("No"))
	if len(got) != 2 || got[1] || u.w.Canvas().Overlays().Top() != nil {
		t.Fatalf("No answers false and closes: %v", got)
	}
	showInfo("Up to date", "You have the latest version.", u.w)
	test.Tap(button("OK"))
	if u.w.Canvas().Overlays().Top() != nil {
		t.Fatal("OK closes")
	}
}

// pressKey sends a key the way the window does: to the focused widget, or
// else to the window's own handler.
func pressKey(c fyne.Canvas, name fyne.KeyName) {
	e := &fyne.KeyEvent{Name: name}
	if f := c.Focused(); f != nil {
		f.TypedKey(e)
	} else if h := c.OnTypedKey(); h != nil {
		h(e)
	}
}

func dialogButton(t *testing.T, u *UI, text string) *widget.Button {
	t.Helper()
	for _, b := range deepFind[*widget.Button](u.w.Canvas().Overlays().Top()) {
		if b.Text == text {
			return b
		}
	}
	t.Fatalf("no %q button", text)
	return nil
}

// A dialog taller than the window scrolls its content; the buttons stay
// on screen.
func TestLongDialogsScroll(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 700))
	rows := container.NewVBox()
	for i := 0; i < 60; i++ {
		rows.Add(widget.NewLabel("A step of the task"))
	}
	last := widget.NewEntry()
	last.SetPlaceHolder("Add a step")
	rows.Add(last)
	showForm("Edit to-do", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Steps", rows)}, nil, u.w)

	win := u.w.Canvas().Size()
	pop := deepFind[*widget.PopUp](u.w.Canvas().Overlays().Top())[0]
	if h := pop.Content.MinSize().Height; h > win.Height*0.9 {
		t.Errorf("the dialog wants %v of the window's %v", h, win.Height)
	}
	d := fyne.CurrentApp().Driver()
	for _, b := range []string{"Save", "Cancel"} {
		btn := dialogButton(t, u, b)
		if y := d.AbsolutePositionForObject(btn).Y + btn.Size().Height; y > win.Height {
			t.Errorf("%s ends at %v, below the window (%v)", b, y, win.Height)
		}
	}
	if len(deepFind[*container.Scroll](pop)) == 0 {
		t.Error("the content should scroll")
	}
}

// Esc dismisses a dialog and Enter confirms it, from a text field too; the
// first field has the focus.
func TestDialogKeys(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	c := u.w.Canvas()
	var got []bool
	answer := func(ok bool) { got = append(got, ok) }

	showConfirm("Delete list", "Delete it?", answer, u.w)
	pressKey(c, fyne.KeyEscape)
	if len(got) != 1 || got[0] || c.Overlays().Top() != nil {
		t.Fatalf("Esc answers No and closes: %v", got)
	}
	showConfirm("Delete list", "Delete it?", answer, u.w)
	pressKey(c, fyne.KeyReturn)
	if len(got) != 2 || !got[1] || c.Overlays().Top() != nil {
		t.Fatalf("Enter answers Yes and closes: %v", got)
	}
	showInfo("Up to date", "You have the latest version.", u.w)
	pressKey(c, fyne.KeyEnter)
	if c.Overlays().Top() != nil {
		t.Fatal("Enter closes a message")
	}

	name, note := widget.NewEntry(), widget.NewEntry()
	showForm("Rename", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Name", name), widget.NewFormItem("Note", note)}, answer, u.w)
	if c.Focused() != name {
		t.Fatalf("the first field should have the focus, not %v", c.Focused())
	}
	pressKey(c, fyne.KeyReturn)
	if len(got) != 3 || !got[2] || c.Overlays().Top() != nil {
		t.Fatalf("Enter in a field saves: %v", got)
	}

	// A field that uses Enter itself keeps it.
	step := widget.NewEntry()
	added := false
	step.OnSubmitted = func(string) { added = true }
	showForm("Edit to-do", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Step", step)}, answer, u.w)
	pressKey(c, fyne.KeyReturn)
	if !added || len(got) != 3 || c.Overlays().Top() == nil {
		t.Fatalf("Enter in the step field adds a step, the dialog stays: added=%v %v", added, got)
	}
	c.Unfocus()
	pressKey(c, fyne.KeyEscape)
	if len(got) != 4 || got[3] || c.Overlays().Top() != nil {
		t.Fatalf("Esc cancels: %v", got)
	}

	// With no dialog, the window's own keys still work.
	u.setFullScreen(true)
	pressKey(c, fyne.KeyEscape)
	if u.w.FullScreen() {
		t.Error("Esc leaves full screen when no dialog is open")
	}
}

// A checked form stays open with what was typed when saving fails, and
// asks for the password inside the form when blocking needs it.
func TestCheckedFormKeepsInputOnError(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	c := u.w.Canvas()
	title := widget.NewEntry()
	var pws []string
	saved := false
	d := newCheckedForm("New block", "Save", []*widget.FormItem{widget.NewFormItem("Title", title)}, func(pw string) error {
		pws = append(pws, pw)
		switch {
		case title.Text == "":
			return errors.New("a schedule needs a title")
		case pw != "1234":
			return app.ErrPassword
		}
		saved = true
		return nil
	}, u.w)
	d.Show()
	test.Tap(dialogButton(t, u, "Save"))
	if c.Overlays().Top() == nil {
		t.Fatal("an error must not close the form")
	}
	var shown []string
	for _, l := range deepFind[*widget.Label](c.Overlays().Top()) {
		if l.Visible() && l.Importance == widget.DangerImportance {
			shown = append(shown, l.Text)
		}
	}
	if len(shown) != 1 || shown[0] != "A schedule needs a title" {
		t.Fatalf("the error should show in the form: %q", shown)
	}
	title.SetText("Study")
	test.Tap(dialogButton(t, u, "Save"))
	pw, _ := c.Focused().(*widget.Entry)
	if c.Overlays().Top() == nil || pw == nil || !pw.Password {
		t.Fatal("the form asks for the password and focuses it")
	}
	test.Type(pw, "0000")
	pressKey(c, fyne.KeyReturn)
	if c.Overlays().Top() == nil || saved || pw.Text != "" {
		t.Fatalf("a wrong password keeps the form open: saved=%v", saved)
	}
	test.Type(pw, "1234")
	pressKey(c, fyne.KeyReturn)
	if !saved || c.Overlays().Top() != nil || title.Text != "Study" {
		t.Fatalf("saved with the right password and closed: %v %q", saved, pws)
	}
}

// A wrong password keeps the password dialog open to try again; the right
// one does the action and closes it.
func TestPasswordDialogStaysOpenOnAWrongPassword(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	done := 0
	withPassword(u.w, u.svc, "Stop the focus session", func(pw string) error {
		if pw != "1234" {
			return app.ErrPassword
		}
		done++
		return nil
	})
	pw := deepFind[*widget.Entry](u.w.Canvas().Overlays().Top())[0]
	test.Type(pw, "nope")
	test.Tap(dialogButton(t, u, "OK"))
	if u.w.Canvas().Overlays().Top() == nil || done != 0 || !strings.Contains(dialogError(u), "Wrong password") {
		t.Fatalf("a wrong password: open=%v done=%d error=%q", u.w.Canvas().Overlays().Top() != nil, done, dialogError(u))
	}
	test.Type(pw, "1234")
	test.Tap(dialogButton(t, u, "OK"))
	if done != 1 || u.w.Canvas().Overlays().Top() != nil {
		t.Fatalf("the right password: done=%d, still open=%v", done, u.w.Canvas().Overlays().Top() != nil)
	}
}
