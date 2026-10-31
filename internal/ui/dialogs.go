package ui

import (
	"errors"
	"image/color"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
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
	canvas   fyne.Canvas
	overlay  fyne.CanvasObject // the pop-up's overlay while it shows
	callback func(bool)
	confirm  bool              // has a confirm button: Enter confirms
	check    func() error      // a checked form's confirm; an error keeps it open
	errText  *widget.Label     // the error that kept it open
	lastErr  error             // what it says
	content  fyne.CanvasObject // walked for the fields to focus and submit
	buttons  *fyne.Container
	top      *fyne.Container // the title row
	heading  *canvas.Text
}

// dialogMaxH is the share of the window a dialog may take; taller content
// scrolls, so the buttons and the fields at the end stay in view.
const dialogMaxH = 0.85

// newModal builds a dialog; buttons answer false (dismiss) or true (confirm).
// An empty confirm text leaves only the dismiss button. Esc dismisses it,
// Enter confirms it (in a one-line field too), and the first text field
// has the focus.
func newModal(title, confirm, dismiss string, content fyne.CanvasObject, callback func(bool), w fyne.Window) *modal {
	m := &modal{canvas: w.Canvas(), callback: callback, confirm: confirm != "", content: content}
	heading := canvas.NewText(title, cInk())
	heading.TextSize = dialogTitleSize
	heading.TextStyle = headingStyle

	no := widget.NewButtonWithIcon(dismiss, theme.CancelIcon(), func() { m.answer(false) })
	buttons := container.NewHBox(layout.NewSpacer(), no)
	m.buttons = buttons
	if confirm != "" {
		yes := widget.NewButtonWithIcon(confirm, theme.ConfirmIcon(), func() { m.answer(true) })
		yes.Importance = widget.HighImportance
		buttons.Add(yes)
	} else {
		no.SetIcon(nil)
		no.Importance = widget.HighImportance
	}
	m.errText = widget.NewLabel("")
	m.errText.Importance = widget.DangerImportance
	m.errText.Wrapping = fyne.TextWrapWord
	m.errText.Hide()

	minW := canvas.NewRectangle(color.Transparent)
	minW.SetMinSize(fyne.NewSize(dialogMinW, 0))
	top := container.New(layout.NewCustomPaddedLayout(0, dialogGap, 0, 0), heading)
	m.top, m.heading = top, heading
	bottom := container.NewVBox(m.errText, container.New(layout.NewCustomPaddedLayout(dialogGap, 0, 0, 0), buttons))
	// The title, the error and the buttons stay put; the content scrolls
	// when the window is too short for it.
	room := func() float32 {
		h := m.canvas.Size().Height
		if h <= 0 {
			return 0 // not shown yet: no limit
		}
		return max(h*dialogMaxH-top.MinSize().Height-bottom.MinSize().Height-2*dialogPadV, 80)
	}
	scroll := container.NewVScroll(content)
	body := container.NewBorder(top, bottom, nil, nil, container.New(&cappedLayout{room: room}, scroll))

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
	if m.confirm {
		// Enter in a one-line field confirms, unless the field does
		// something of its own with it (such as adding a step).
		eachEntry(content, func(e *widget.Entry) {
			if !e.MultiLine && e.OnSubmitted == nil {
				e.OnSubmitted = func(string) { m.answer(true) }
			}
		})
	}
	return m
}

// cappedLayout gives a scroll its content's height, up to room (0 = no
// limit), so a short dialog fits its content and a long one scrolls.
type cappedLayout struct{ room func() float32 }

func (l *cappedLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	s := objs[0].(*container.Scroll).Content.MinSize()
	if r := l.room(); r > 0 && s.Height > r {
		s.Height = r
	}
	return s
}

func (l *cappedLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	objs[0].Move(fyne.NewPos(0, 0))
	objs[0].Resize(size)
}

// eachEntry calls f for every text field in o, a dialog's content.
func eachEntry(o fyne.CanvasObject, f func(*widget.Entry)) {
	switch x := o.(type) {
	case *widget.Entry:
		f(x)
	case *widget.SelectEntry:
		f(&x.Entry)
	case *widget.DateEntry:
		f(&x.Entry)
	case *keyEntry:
		f(&x.Entry)
	case *keySelectEntry:
		f(&x.Entry)
	case *keyDateEntry:
		f(&x.Entry)
	case *noPasteEntry:
		f(&x.Entry)
	case *fyne.Container:
		for _, k := range x.Objects {
			eachEntry(k, f)
		}
	case *widget.Form:
		for _, it := range x.Items {
			eachEntry(it.Widget, f)
		}
	case *container.Scroll:
		eachEntry(x.Content, f)
	}
}

// firstField is the first text field in o that can take the focus.
func firstField(o fyne.CanvasObject) fyne.Focusable {
	var found fyne.Focusable
	var walk func(o fyne.CanvasObject)
	walk = func(o fyne.CanvasObject) {
		if found != nil || !o.Visible() {
			return
		}
		switch x := o.(type) {
		case *widget.Entry, *widget.SelectEntry, *widget.DateEntry,
			*keyEntry, *keySelectEntry, *keyDateEntry, *noPasteEntry:
			if d, ok := o.(fyne.Disableable); ok && d.Disabled() {
				return
			}
			found = x.(fyne.Focusable)
		case *fyne.Container:
			for _, k := range x.Objects {
				walk(k)
			}
		case *widget.Form:
			for _, it := range x.Items {
				walk(it.Widget)
			}
		case *container.Scroll:
			walk(x.Content)
		}
	}
	walk(o)
	return found
}

// dialogFill is a little more solid than a panel: a dialog sits over
// everything else and must read clearly.
func dialogFill() color.Color {
	return tint(color.NRGBA{R: 30, G: 21, B: 42, A: 0xec})
}

func (m *modal) answer(ok bool) {
	if ok && m.check != nil {
		if err := m.check(); err != nil {
			if !errors.Is(err, errKeepOpen) {
				m.showError(err)
			}
			return // stays open with everything typed
		}
	}
	m.Hide()
	if m.callback != nil {
		m.callback(ok)
	}
}

// headRight puts o at the right end of the title row: an action for the
// whole dialog (the Music dialog's Add songs).
func (m *modal) headRight(o fyne.CanvasObject) {
	m.top.Objects = []fyne.CanvasObject{container.NewBorder(nil, nil, nil, o, m.heading)}
	m.top.Refresh()
}

// footLeft puts o at the left end of the buttons' row: a line about the
// content (the Music dialog's song count) instead of one under it.
func (m *modal) footLeft(o fyne.CanvasObject) {
	m.buttons.Objects = append([]fyne.CanvasObject{o}, m.buttons.Objects...)
	m.buttons.Refresh()
}

// showError shows why a checked form can't be saved yet, under the form.
func (m *modal) showError(err error) {
	msg := err.Error()
	if len(msg) > 0 {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	m.errText.SetText(msg)
	m.errText.Show()
	m.lastErr = err
	m.relayout()
}

// relayout fits and centres the dialog again after its content grew.
func (m *modal) relayout() {
	if m.overlay != nil {
		m.overlay.Refresh()
	}
}

func (m *modal) Show() {
	m.pop.Show()
	m.overlay = m.canvas.Overlays().Top()
	modalKeys.open(m)
	if f := firstField(m.content); f != nil {
		m.canvas.Focus(f)
	}
}

func (m *modal) Hide() {
	modalKeys.close(m)
	m.pop.Hide()
}

// typedKey answers the dialog from the keyboard. A text field with the
// focus gets the keys itself: it passes Esc on to here (see keyEntry),
// and Enter there is set up in newModal.
func (m *modal) typedKey(e *fyne.KeyEvent) {
	switch e.Name {
	case fyne.KeyEscape:
		m.answer(false)
	case fyne.KeyReturn, fyne.KeyEnter:
		m.answer(m.confirm) // a dialog with one button: Enter is that button
	}
}

// modalKeys sends the window's keys to the dialog on top. The window's own
// key handler is kept for everything else.
var modalKeys = &keyRouter{open_: map[fyne.CanvasObject]*modal{}, hooked: map[fyne.Canvas]bool{}}

type keyRouter struct {
	mu     sync.Mutex
	open_  map[fyne.CanvasObject]*modal // by the overlay showing them
	hooked map[fyne.Canvas]bool
}

func (k *keyRouter) open(m *modal) {
	k.mu.Lock()
	k.open_[m.overlay] = m
	hook := !k.hooked[m.canvas]
	k.hooked[m.canvas] = true
	k.mu.Unlock()
	if !hook {
		return
	}
	c := m.canvas
	prev := c.OnTypedKey()
	c.SetOnTypedKey(func(e *fyne.KeyEvent) {
		if top := k.top(c); top != nil {
			top.typedKey(e)
			return
		}
		if prev != nil {
			prev(e)
		}
	})
}

func (k *keyRouter) close(m *modal) {
	k.mu.Lock()
	delete(k.open_, m.overlay)
	k.mu.Unlock()
}

// top is the dialog on top of the canvas, if the top overlay is one.
func (k *keyRouter) top(c fyne.Canvas) *modal {
	o := c.Overlays().Top()
	if o == nil {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.open_[o]
}

// Resize asks for a size; the dialog never gets smaller than its content.
func (m *modal) Resize(s fyne.Size) { m.pop.Resize(s) }

// newForm is a dialog with a form of items.
func newForm(title, confirm, dismiss string, items []*widget.FormItem, callback func(bool), w fyne.Window) *modal {
	return newModal(title, confirm, dismiss, widget.NewForm(items...), callback, w)
}

// newCheckedForm is a form whose confirm button runs save. If save fails
// the dialog stays open, with everything typed, and says why under the
// form. When the change loosens blocking, an unlock is asked for over the
// form (see showUnlock) and save gets its token; a change that then waits
// closes the form and says so.
func newCheckedForm(title, confirm string, items []*widget.FormItem, save func(token string) error, svc *app.Service, w fyne.Window) *modal {
	form := widget.NewForm(items...)
	m := newModal(title, confirm, "Cancel", form, nil, w)
	m.check = func() error {
		err := save("")
		var need *app.NeedUnlock
		switch {
		case errors.As(err, &need):
			showUnlock(w, svc, need.Action, title, func(tok string) {
				err := save(tok)
				if err != nil && !errors.Is(err, app.ErrQueued) {
					m.showError(err)
					return
				}
				m.Hide()
				showErr(w, err) // the wait, if any
			})
			return errKeepOpen
		case errors.Is(err, app.ErrQueued):
			showErr(w, err)
			return nil
		}
		return err
	}
	return m
}

func showForm(title, confirm, dismiss string, items []*widget.FormItem, callback func(bool), w fyne.Window) {
	newForm(title, confirm, dismiss, items, callback, w).Show()
}

// askUnsaved asks what to do with changes not saved yet before going on:
// Save them (going on once they are saved), Discard them, or Cancel and
// stay. save calls its argument only when saving worked.
func askUnsaved(message string, save func(then func()), discard func(), then func(), w fyne.Window) {
	var m *modal
	m = newModal("Unsaved changes", "Save", "Cancel", dialogText(message), func(ok bool) {
		if ok {
			save(then)
		}
	}, w)
	drop := widget.NewButtonWithIcon("Discard", theme.DeleteIcon(), func() {
		m.Hide()
		discard()
		then()
	})
	// Between Cancel and Save.
	n := len(m.buttons.Objects)
	m.buttons.Objects = append(m.buttons.Objects[:n-1:n-1], drop, m.buttons.Objects[n-1])
	m.Show()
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
