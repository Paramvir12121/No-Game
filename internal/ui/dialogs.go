package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// The app's dialogs replace Fyne's, whose padding and title size are fixed
// in the library: a frosted panel over the dimmed window with a large
// title, roomy padding, the content, and the buttons on the right.

const (
	dialogMinW      = 380 // so selects and entries have room
	dialogPadV      = 20
	dialogPadH      = 24
	dialogGap       = 16 // between the title, the content and the buttons
	dialogTitleSize = 19
)

type modal struct {
	pop      *widget.PopUp
	callback func(bool)
}

// newModal builds a dialog; buttons answer false (dismiss) or true (confirm).
// An empty confirm text leaves only the dismiss button.
func newModal(title, confirm, dismiss string, content fyne.CanvasObject, callback func(bool), w fyne.Window) *modal {
	m := &modal{callback: callback}
	heading := canvas.NewText(title, cInk())
	heading.TextSize = dialogTitleSize
	heading.TextStyle = headingStyle

	no := widget.NewButtonWithIcon(dismiss, theme.CancelIcon(), func() { m.answer(false) })
	buttons := container.NewHBox(layout.NewSpacer(), no)
	if confirm != "" {
		yes := widget.NewButtonWithIcon(confirm, theme.ConfirmIcon(), func() { m.answer(true) })
		yes.Importance = widget.HighImportance
		buttons.Add(yes)
	} else {
		no.SetIcon(nil)
		no.Importance = widget.HighImportance
	}

	minW := canvas.NewRectangle(color.Transparent)
	minW.SetMinSize(fyne.NewSize(dialogMinW, 0))
	body := container.NewBorder(
		container.New(layout.NewCustomPaddedLayout(0, dialogGap, 0, 0), heading),
		container.New(layout.NewCustomPaddedLayout(dialogGap, 0, 0, 0), buttons),
		nil, nil, content)

	blur := canvas.NewBlur(16)
	blur.CornerRadius = glassRadius
	if !blurOn {
		blur.Hide()
	}
	bg := canvas.NewRectangle(dialogFill())
	bg.CornerRadius = glassRadius
	bg.StrokeColor = panelStroke()
	bg.StrokeWidth = 1
	panel := container.NewStack(blur, bg, minW,
		container.New(layout.NewCustomPaddedLayout(dialogPadV, dialogPadV, dialogPadH, dialogPadH), body))
	m.pop = widget.NewModalPopUp(panel, w.Canvas())
	return m
}

// dialogFill is a little more solid than a panel: a dialog sits over
// everything else and must read clearly.
func dialogFill() color.Color {
	return pick(variant(), color.NRGBA{R: 250, G: 248, B: 252, A: 0xf0}, color.NRGBA{R: 30, G: 21, B: 42, A: 0xec})
}

func (m *modal) answer(ok bool) {
	m.Hide()
	if m.callback != nil {
		m.callback(ok)
	}
}

func (m *modal) Show() { m.pop.Show() }
func (m *modal) Hide() { m.pop.Hide() }

// Resize asks for a size; the dialog never gets smaller than its content.
func (m *modal) Resize(s fyne.Size) { m.pop.Resize(s) }

// newForm is a dialog with a form of items.
func newForm(title, confirm, dismiss string, items []*widget.FormItem, callback func(bool), w fyne.Window) *modal {
	return newModal(title, confirm, dismiss, widget.NewForm(items...), callback, w)
}

func showForm(title, confirm, dismiss string, items []*widget.FormItem, callback func(bool), w fyne.Window) {
	newForm(title, confirm, dismiss, items, callback, w).Show()
}

// showConfirm asks a yes-or-no question.
func showConfirm(title, message string, callback func(bool), w fyne.Window) {
	newModal(title, "Yes", "No", dialogText(message), callback, w).Show()
}

// showInfo tells the user something.
func showInfo(title, message string, w fyne.Window) {
	newModal(title, "", "OK", dialogText(message), nil, w).Show()
}

// newCustom shows content with a single button that closes it.
func newCustom(title, dismiss string, content fyne.CanvasObject, w fyne.Window) *modal {
	return newModal(title, "", dismiss, content, nil, w)
}

func showCustom(title, dismiss string, content fyne.CanvasObject, w fyne.Window) {
	newCustom(title, dismiss, content, w).Show()
}

func dialogText(message string) fyne.CanvasObject {
	l := widget.NewLabel(message)
	l.Wrapping = fyne.TextWrapWord
	return l
}
