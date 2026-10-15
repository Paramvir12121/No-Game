package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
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
