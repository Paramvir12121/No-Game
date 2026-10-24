package ui

import (
	"errors"
	"fmt"
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
)

// Loosening blocking asks for an unlock (see internal/app/protection.go):
// the characters shown typed in (no pasting), the password if one is
// asked for, and why. The service checks it all and returns a token for
// the action, which is then done again with it.

// noPasteEntry is a text field that can't be pasted into: what is asked
// for must be typed.
type noPasteEntry struct{ widget.Entry }

func newNoPasteEntry() *noPasteEntry {
	e := &noPasteEntry{}
	e.ExtendBaseWidget(e)
	return e
}

// newNoPastePassword is a password field with no paste and no button to
// show what was typed (Fyne adds one when the field has no action item).
func newNoPastePassword() *noPasteEntry {
	e := newNoPasteEntry()
	e.Password = true
	e.ActionItem = canvas.NewRectangle(color.Transparent)
	return e
}

func (e *noPasteEntry) TypedShortcut(s fyne.Shortcut) {
	if _, ok := s.(*fyne.ShortcutPaste); ok {
		return
	}
	e.Entry.TypedShortcut(s)
}

// TappedSecondary shows no menu: its Paste would get round the above.
func (e *noPasteEntry) TappedSecondary(*fyne.PointEvent) {}

// TypedKey passes the window's keys on (see keyEntry): Esc closes the
// dialog.
func (e *noPasteEntry) TypedKey(k *fyne.KeyEvent) {
	if !passWindowKey(e, k) {
		e.Entry.TypedKey(k)
	}
}

// withUnlock runs fn with no token and, when the service answers that an
// unlock is needed, asks for one and runs fn again with its token. A
// change that then waits is said so; another error is shown.
func withUnlock(w fyne.Window, svc *app.Service, title string, fn func(token string) error) {
	err := fn("")
	var need *app.NeedUnlock
	if !errors.As(err, &need) {
		showErr(w, err)
		return
	}
	showUnlock(w, svc, need.Action, title, func(tok string) { showErr(w, fn(tok)) })
}

// errKeepOpen keeps a checked form open, saying nothing: an unlock is
// being asked for over it.
var errKeepOpen = errors.New("")

// groupSet spaces a set to type in groups of five, five groups a line.
func groupSet(s string) []string {
	var lines []string
	for len(s) > 0 {
		n := min(25, len(s))
		line := s[:n]
		var groups []string
		for len(line) > 0 {
			g := min(5, len(line))
			groups = append(groups, line[:g])
			line = line[g:]
		}
		lines = append(lines, strings.Join(groups, " "))
		s = s[n:]
	}
	return lines
}

// unlockDialog is the dialog an unlock is asked for in.
type unlockDialog struct {
	svc       *app.Service
	action    app.Action
	ch        app.Challenge
	set       *fyne.Container // the set, a line of text each
	typed     *noPasteEntry
	progress  *widget.Label
	pw        *noPasteEntry
	reason    *keyEntry
	m         *modal
	resetting bool
}

// showUnlock asks for an unlock for action a (title says what it is for),
// and calls done with the token.
func showUnlock(w fyne.Window, svc *app.Service, a app.Action, title string, done func(tok string)) *unlockDialog {
	d := &unlockDialog{svc: svc, action: a}
	d.ch = svc.NewChallenge(a)
	if d.ch.Password {
		// With the password given, a moment to think it over: asked again
		// after confirmWait, and nothing happens unless it is confirmed.
		goOn := done
		done = func(tok string) { confirmAfterWait(w, title, func() { goOn(tok) }) }
	}
	var items []fyne.CanvasObject
	intro := "This loosens blocking. "
	if d.ch.Text != "" {
		intro += "Type the characters below to go on (the spaces don't matter). Pasting is off, and a wrong " +
			"character brings a new set."
		if d.ch.Today > 0 {
			intro += fmt.Sprintf(" Each unlock today makes the next longer: this is the %s.", ordinal(d.ch.Today+1))
		}
	}
	items = append(items, dialogText(intro))
	if d.ch.Text != "" {
		d.set = container.NewVBox()
		d.typed = newNoPasteEntry()
		d.typed.SetPlaceHolder("Type the characters here")
		d.typed.OnChanged = d.typing
		d.progress = widget.NewLabel("")
		d.progress.Importance = widget.LowImportance
		d.showSet()
		bg := canvas.NewRectangle(tileFill())
		bg.CornerRadius = 8
		items = append(items, container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(8, 8, 12, 12), d.set)),
			d.typed, d.progress)
	}
	var form []*widget.FormItem
	if d.ch.Password {
		d.pw = newNoPastePassword()
		form = append(form, widget.NewFormItem("Password", d.pw))
	}
	if d.ch.Reason {
		d.reason = newEntry()
		d.reason.SetPlaceHolder(fmt.Sprintf("Why? At least %d words", d.ch.MinWords))
		form = append(form, widget.NewFormItem("Why", d.reason))
	}
	if len(form) > 0 {
		items = append(items, widget.NewForm(form...))
	}
	var tok string
	d.m = newModal(title, "Unlock", "Cancel", container.NewVBox(items...), func(ok bool) {
		if ok {
			done(tok)
		}
	}, w)
	d.m.check = func() error {
		var typed, pw, reason string
		if d.typed != nil {
			typed = d.typed.Text
		}
		if d.pw != nil {
			pw = d.pw.Text
		}
		if d.reason != nil {
			reason = d.reason.Text
		}
		t, err := svc.Unlock(a, title, typed, pw, reason)
		switch {
		case errors.Is(err, app.ErrMistyped):
			d.newSet()
		case errors.Is(err, app.ErrPassword):
			d.pw.SetText("")
			w.Canvas().Focus(d.pw)
		}
		if err != nil {
			return err
		}
		tok = t
		return nil
	}
	if d.ch.LockedUntil.After(svc.Now()) {
		d.m.showError(&app.LockedError{Until: d.ch.LockedUntil})
	}
	d.m.Show()
	return d
}

// confirmWait is how long, after the password, before the change can be
// confirmed.
const confirmWait = 10 * time.Second

// confirmTick runs f a second from now (tests replace it).
var confirmTick = func(f func()) { time.AfterFunc(time.Second, func() { fyne.Do(f) }) }

// errNotYet keeps the confirmation open while it counts down.
var errNotYet = errors.New("take a few more seconds")

// confirmAfterWait asks whether to go ahead with title, once confirmWait
// has passed (Yes counts down until then); goOn runs only on Yes.
func confirmAfterWait(w fyne.Window, title string, goOn func()) *modal {
	return countdown(w, title, "Take a moment before you go on. Do you really want to make this change?",
		"Yes, go ahead", "No", "You can answer Yes in %d s.", confirmWait, goOn, nil)
}

// countdown is a dialog whose confirm button can be pressed (or Enter
// used) only once wait has passed, counting down the seconds left (count
// says it, with a %d); goOn runs on confirm, cancel (if set) on dismiss.
func countdown(w fyne.Window, title, text, confirm, dismiss, count string, wait time.Duration, goOn, cancel func()) *modal {
	left := int((wait + time.Second - 1) / time.Second)
	label := widget.NewLabel("")
	label.Importance = widget.LowImportance
	m := newModal(title, confirm, dismiss, container.NewVBox(dialogText(text), label), func(ok bool) {
		if ok {
			goOn()
		} else if cancel != nil {
			cancel()
		}
	}, w)
	yes := m.buttons.Objects[len(m.buttons.Objects)-1].(*widget.Button)
	m.check = func() error {
		if left > 0 {
			return errNotYet
		}
		return nil
	}
	var tick func()
	tick = func() {
		if m.overlay != nil && !m.pop.Visible() {
			return // answered No (or closed) meanwhile
		}
		if left > 0 {
			label.SetText(fmt.Sprintf(count, left))
			yes.Disable()
			left--
			confirmTick(tick)
			return
		}
		label.SetText("")
		yes.Enable()
		if m.errText.Visible() {
			m.errText.Hide()
			m.relayout()
		}
	}
	tick()
	m.Show()
	return m
}

// showSet draws the set to type, and how much of it is typed.
func (d *unlockDialog) showSet() {
	d.set.Objects = nil
	for _, line := range groupSet(d.ch.Text) {
		t := canvas.NewText(line, cInk())
		t.TextStyle = fyne.TextStyle{Monospace: true, Bold: true}
		t.TextSize = 17
		d.set.Add(t)
	}
	d.set.Refresh()
	d.showProgress(0)
}

func (d *unlockDialog) showProgress(n int) {
	d.progress.SetText(fmt.Sprintf("%d of %d typed", n, len(d.ch.Text)))
}

// typing checks each character as it comes: one wrong brings a new set.
func (d *unlockDialog) typing(s string) {
	if d.resetting {
		return
	}
	t := strings.Join(strings.Fields(s), "")
	if strings.HasPrefix(d.ch.Text, t) {
		d.showProgress(len(t))
		if len(t) > 0 && d.m.errText.Visible() {
			d.m.errText.Hide() // typing right again
			d.m.relayout()
		}
		return
	}
	d.newSet()
	d.m.showError(errors.New("a wrong character: here is a new set"))
}

// newSet shows a new set to type, from the start.
func (d *unlockDialog) newSet() {
	d.ch = d.svc.NewChallenge(d.action)
	d.resetting = true
	d.typed.SetText("")
	d.resetting = false
	d.showSet()
	d.m.relayout()
}

// ordinal is 2nd, 3rd, 4th…
func ordinal(n int) string {
	switch {
	case n%100 >= 11 && n%100 <= 13:
		return fmt.Sprintf("%dth", n)
	case n%10 == 1:
		return fmt.Sprintf("%dst", n)
	case n%10 == 2:
		return fmt.Sprintf("%dnd", n)
	case n%10 == 3:
		return fmt.Sprintf("%drd", n)
	}
	return fmt.Sprintf("%dth", n)
}
