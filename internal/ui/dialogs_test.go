package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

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

	name, note := newEntry(), newEntry()
	showForm("Rename", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Name", name), widget.NewFormItem("Note", note)}, answer, u.w)
	if c.Focused() != name {
		t.Fatalf("the first field should have the focus, not %v", c.Focused())
	}
	pressKey(c, fyne.KeyReturn)
	if len(got) != 3 || !got[2] || c.Overlays().Top() != nil {
		t.Fatalf("Enter in a field saves: %v", got)
	}

	// A field that uses Enter itself keeps it.
	step := newEntry()
	added := false
	step.OnSubmitted = func(string) { added = true }
	showForm("Edit to-do", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Step", step)}, answer, u.w)
	pressKey(c, fyne.KeyReturn)
	if !added || len(got) != 3 || c.Overlays().Top() == nil {
		t.Fatalf("Enter in the step field adds a step, the dialog stays: added=%v %v", added, got)
	}
	if c.Focused() != step {
		t.Fatalf("the step field should still have the focus, not %v", c.Focused())
	}
	pressKey(c, fyne.KeyEscape)
	if len(got) != 4 || got[3] || c.Overlays().Top() != nil {
		t.Fatalf("Esc in the field cancels: %v", got)
	}

	// With no dialog, the window's own keys still work.
	u.setFullScreen(true)
	pressKey(c, fyne.KeyEscape)
	if u.w.FullScreen() {
		t.Error("Esc leaves full screen when no dialog is open")
	}
}

// Esc closes a dialog while its first field has the focus, whatever kind
// of field it is: Fyne gives the key to the field, not the window.
func TestEscClosesDialogsFromTheirFields(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	c := u.w.Canvas()
	escCloses := func(what string) {
		t.Helper()
		if c.Overlays().Top() == nil {
			t.Fatalf("%s: no dialog", what)
		}
		if c.Focused() == nil {
			t.Fatalf("%s: no field has the focus", what)
		}
		pressKey(c, fyne.KeyEscape)
		if c.Overlays().Top() != nil {
			t.Fatalf("%s: Esc in %T should close the dialog", what, c.Focused())
		}
	}

	// A form's fields: the answer is No.
	var got []bool
	answer := func(ok bool) { got = append(got, ok) }
	for _, f := range []fyne.CanvasObject{newEntry(), newKeySelectEntry([]string{"Interrupted"}), newKeyDateEntry(), newNoPasteEntry()} {
		showForm("Edit", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Field", f)}, answer, u.w)
		if c.Focused() != f.(fyne.Focusable) {
			t.Fatalf("%T should have the focus, not %v", f, c.Focused())
		}
		escCloses(fmt.Sprintf("%T", f))
		if len(got) == 0 || got[len(got)-1] {
			t.Fatalf("Esc in %T answers Cancel: %v", f, got)
		}
	}

	// Enter in a multi-line field still starts a new line.
	notes := newMultiLineEntry()
	showForm("Edit", "Save", "Cancel", []*widget.FormItem{widget.NewFormItem("Notes", notes)}, answer, u.w)
	n := len(got)
	test.Type(notes, "one")
	pressKey(c, fyne.KeyReturn)
	test.Type(notes, "two")
	if notes.Text != "one\ntwo" || len(got) != n || c.Overlays().Top() == nil {
		t.Fatalf("Enter in notes starts a line, the dialog stays: %q %v", notes.Text, got)
	}
	escCloses("notes")

	// The app's own dialogs.
	u.focusNowDialog()
	escCloses("Focus now")
	st := u.svc.Settings()
	st.ChallengeLen = 10
	u.svc.SaveSettings(st, "")
	unlocked := false
	showUnlock(u.w, u.svc, app.ActChange, "Change a block", func(string) { unlocked = true })
	escCloses("unlock")
	if unlocked {
		t.Error("Esc must not unlock")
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
	st := u.svc.Settings()
	st.ChallengeLen = 10
	u.svc.SaveSettings(st, "")
	d := newCheckedForm("New block", "Save", []*widget.FormItem{widget.NewFormItem("Title", title)}, func(tok string) error {
		pws = append(pws, tok)
		switch {
		case title.Text == "":
			return errors.New("a schedule needs a title")
		case tok == "":
			return &app.NeedUnlock{Action: app.ActChange}
		}
		saved = true
		return nil
	}, u.svc, u.w)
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
	form := c.Overlays().Top()
	test.Tap(dialogButton(t, u, "Save"))
	unlock := c.Overlays().Top()
	if unlock == form || saved {
		t.Fatal("an unlock is asked for over the form")
	}
	typed, _ := c.Focused().(*noPasteEntry)
	if typed == nil {
		t.Fatal("the field to type in has the focus")
	}
	set := ""
	for _, txt := range deepFind[*canvas.Text](unlock) {
		if txt.TextSize == 17 { // the set's lines, not the title
			set += strings.ReplaceAll(txt.Text, " ", "")
		}
	}
	test.Type(typed, set)
	pressKey(c, fyne.KeyReturn)
	if !saved || c.Overlays().Top() != nil || title.Text != "Study" || pws[len(pws)-1] == "" {
		t.Fatalf("saved with the unlock and closed: %v %q", saved, pws)
	}
}

// A wrong password keeps the unlock dialog open to try again; the right
// one does the action and closes it. A typo is pointed out, to fix with
// Backspace; unlocking with one brings a new set to type.
func TestUnlockDialogStaysOpenOnAWrongPassword(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	st := u.svc.Settings()
	st.Password, st.ChallengeLen, st.RequireReason = "1234", 10, true
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	done := 0
	withUnlock(u.w, u.svc, "Stop the focus session", func(tok string) error {
		if tok == "" {
			return &app.NeedUnlock{Action: app.ActStopFocus}
		}
		done++
		return nil
	})
	top := u.w.Canvas().Overlays().Top()
	typed := deepFind[*noPasteEntry](top)[0]
	shownSet := func() string {
		set := ""
		for _, txt := range deepFind[*canvas.Text](top) {
			if txt.TextSize == 17 {
				set += txt.Text
			}
		}
		return set
	}
	first := shownSet()
	test.Type(typed, "~") // never in a set
	if typed.Text != "~" || !strings.Contains(dialogError(u), "Character 1") || shownSet() != first {
		t.Fatalf("a typo, kept to fix: %q, %q", typed.Text, dialogError(u))
	}
	typed.TypedKey(&fyne.KeyEvent{Name: fyne.KeyBackspace})
	if typed.Text != "" || dialogError(u) != "" {
		t.Fatalf("fixed: %q, %q", typed.Text, dialogError(u))
	}
	test.Type(typed, "~")
	test.Tap(dialogButton(t, u, "Unlock"))
	if typed.Text != "" || !strings.Contains(dialogError(u), "new set") || shownSet() == first {
		t.Fatalf("unlocking with a typo: %q, %q", typed.Text, dialogError(u))
	}
	answerUnlock(t, u, "nope")
	if u.w.Canvas().Overlays().Top() == nil || done != 0 || !strings.Contains(dialogError(u), "Wrong password") {
		t.Fatalf("a wrong password: open=%v done=%d error=%q", u.w.Canvas().Overlays().Top() != nil, done, dialogError(u))
	}
	answerUnlock(t, u, "1234")
	if done != 1 || u.w.Canvas().Overlays().Top() != nil {
		t.Fatalf("the right password: done=%d, still open=%v, error %q", done, u.w.Canvas().Overlays().Top() != nil, dialogError(u))
	}
	if us, _ := u.svc.Unlocks(time.Now().Add(-time.Hour)); len(us) != 1 || us[0].Label != "Stop the focus session" {
		t.Fatalf("recorded: %+v", us)
	}
}

// What must be typed can't be pasted.
func TestNoPasteEntry(t *testing.T) {
	u := newTestUI(t)
	e := newNoPasteEntry()
	u.w.Clipboard().SetContent("pasted")
	e.TypedShortcut(&fyne.ShortcutPaste{Clipboard: u.w.Clipboard()})
	if e.Text != "" {
		t.Fatalf("pasted %q", e.Text)
	}
}

// After wrong passwords the dialog counts the lock down, second by
// second, Unlock off until it is over.
func TestUnlockLockCountsDown(t *testing.T) {
	u, c := newFlowUI(t)
	st := u.svc.Settings()
	st.Password, st.RequirePassword = "1234", true
	if err := u.svc.SaveSettings(st, ""); err != nil {
		t.Fatal(err)
	}
	var ticks []func()
	confirmTick = func(f func()) { ticks = append(ticks, f) }
	withUnlock(u.w, u.svc, "Quit No-Game", func(tok string) error {
		if tok == "" {
			return &app.NeedUnlock{Action: app.ActQuit}
		}
		return nil
	})
	for i := 0; i < 3; i++ {
		answerUnlock(t, u, "nope")
	}
	ok := dialogButton(t, u, "Unlock")
	if !ok.Disabled() || !strings.Contains(dialogError(u), "try again in 0:30") {
		t.Fatalf("locked: %v %q", ok.Disabled(), dialogError(u))
	}
	for i := 0; i < 10; i++ {
		f := ticks[len(ticks)-1]
		ticks = ticks[:len(ticks)-1]
		f()
	}
	if !strings.Contains(dialogError(u), "try again in 0:20") {
		t.Fatalf("counting: %q", dialogError(u))
	}
	for len(ticks) > 0 {
		f := ticks[len(ticks)-1]
		ticks = ticks[:len(ticks)-1]
		f()
	}
	if ok.Disabled() || dialogError(u) != "" {
		t.Fatalf("over: %v %q", ok.Disabled(), dialogError(u))
	}
	c.run(u, 30*time.Second)
	answerUnlock(t, u, "1234")
	if top := u.w.Canvas().Overlays().Top(); top != nil && strings.Contains(labelsText(top), "Wrong") {
		t.Fatal("the right password after the lock")
	}
}
