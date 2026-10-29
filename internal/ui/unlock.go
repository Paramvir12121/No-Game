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
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
)

// Loosening blocking asks for an unlock (see internal/app/protection.go):
// a countdown (Wait), the characters shown typed in (no pasting), the
// password if one is asked for, and why, as the restriction level says.
// The service checks it all, the countdown on its own clock, and returns a
// token for the action, which is then done again with it.

// noPasteEntry is a text field that can't be pasted into: what is asked
// for must be typed.
type noPasteEntry struct {
	widget.Entry
	onEnter func() // Enter in a multi-line one: this instead of a new line
}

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

// AcceptsTab is false: Tab goes on to the next field even when the field
// is multi-line (the characters to type wrap), as in a one-line one.
func (e *noPasteEntry) AcceptsTab() bool { return false }

// TappedSecondary shows no menu: its Paste would get round the above.
func (e *noPasteEntry) TappedSecondary(*fyne.PointEvent) {}

// TypedKey passes the window's keys on (see keyEntry): Esc closes the
// dialog.
func (e *noPasteEntry) TypedKey(k *fyne.KeyEvent) {
	if e.onEnter != nil && (k.Name == fyne.KeyReturn || k.Name == fyne.KeyEnter) {
		e.onEnter()
		return
	}
	if !passWindowKey(e, k) {
		e.Entry.TypedKey(k)
	}
}

// withUnlock runs fn with no token and, when the service answers that an
// unlock is needed, asks for one and runs fn again with its token. A
// change that then waits is said so; another error is shown.
func withUnlock(w fyne.Window, svc *app.Service, title string, fn func(token string) error) {
	withUnlockThen(w, svc, title, fn, func() {})
}

// withUnlockThen is withUnlock, calling after once it is over: done,
// refused, or the unlock not given.
func withUnlockThen(w fyne.Window, svc *app.Service, title string, fn func(token string) error, after func()) {
	withUnlockWhat(w, svc, title, "", fn, after)
}

// withUnlockWhat is withUnlockThen with what the change is said in the
// unlock (what: "" for none).
func withUnlockWhat(w fyne.Window, svc *app.Service, title, what string, fn func(token string) error, after func()) {
	err := fn("")
	again := func() { withUnlockWhat(w, svc, title, what, fn, after) }
	var need *app.NeedUnlock
	if !errors.As(err, &need) {
		showErrRetry(w, title, err, again)
		after()
		return
	}
	d := showUnlockWhat(w, svc, need.Action, title, what, func(tok string) {
		showErrRetry(w, title, fn(tok), again)
		after()
	})
	d.onClose = after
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
	wait      *widget.Label // the countdown, at Wait
	waitLeft  int           // its seconds left, as counted here (the service has the last word)
	lockLeft  int           // seconds left of a lock after wrong passwords
	confirm   *widget.Button
	onClose   func() // the unlock not given: dismissed, or not confirmed after the password
	rows      int    // the rows the typing takes, the field as tall
}

// showUnlock asks for an unlock for action a (title says what it is for),
// and calls done with the token.
func showUnlock(w fyne.Window, svc *app.Service, a app.Action, title string, done func(tok string)) *unlockDialog {
	return showUnlockWhat(w, svc, a, title, "", done)
}

// showUnlockWhat is showUnlock saying what the change is (what: "" for
// none).
func showUnlockWhat(w fyne.Window, svc *app.Service, a app.Action, title, what string, done func(tok string)) *unlockDialog {
	d := &unlockDialog{svc: svc, action: a}
	d.ch = svc.NewChallenge(a)
	closed := func() {
		if d.onClose != nil {
			d.onClose()
		}
	}
	if d.ch.Password && d.ch.Wait == 0 {
		// With the password given, a moment to think it over: asked again
		// after confirmWait, and nothing happens unless it is confirmed. A
		// countdown has given it already.
		goOn := done
		done = func(tok string) { confirmAfterWait(w, title, func() { goOn(tok) }, closed) }
	}
	// Which restriction asks it, and at what level.
	which := "Blocking restriction"
	intro := "This loosens blocking. "
	if d.ch.Timer {
		which, intro = "Timer restriction", "This ends a focus session or loosens the timer. "
	}
	from := widget.NewLabel(which + " · " + app.LevelLabel(d.ch.Level))
	from.Importance = widget.LowImportance
	items := []fyne.CanvasObject{from}
	if d.ch.Wait > 0 {
		intro += "Take a moment over it: you can confirm once the countdown is over."
		if d.ch.Password {
			intro += " Then give the password."
		}
		if d.ch.Text != "" {
			intro += " "
		}
	}
	if d.ch.Text != "" {
		intro += "Type the characters below to go on (the spaces don't matter). Pasting is off. Backspace fixes " +
			"a typo; unlocking with a wrong character brings a new set."
		if d.ch.Today > 0 {
			intro += fmt.Sprintf(" Each unlock today makes the next longer: this is the %s.", ordinal(d.ch.Today+1))
		}
	}
	if what != "" {
		items = append(items, dialogText(what))
	}
	items = append(items, dialogText(intro))
	if d.ch.Text != "" {
		d.set = container.NewVBox()
		// The field grows a row at a time as what is typed wraps, in the
		// set's own type: no scroll bar to lose track of it in.
		d.typed = newNoPasteEntry()
		d.typed.MultiLine, d.typed.Wrapping = true, fyne.TextWrapBreak
		d.typed.TextStyle = fyne.TextStyle{Monospace: true}
		d.typed.SetMinRowsVisible(1)
		d.rows = 1
		d.typed.SetPlaceHolder("Type the characters here")
		d.typed.OnChanged = func(s string) {
			d.typing(s)
			d.fitTyped()
		}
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
	if d.ch.Wait > 0 {
		d.wait = widget.NewLabelWithStyle("", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
		items = append(items, d.wait)
	}
	var tok string
	confirm := "Unlock"
	if d.ch.Text == "" && d.ch.Wait > 0 {
		confirm = "Confirm"
	}
	d.m = newModal(title, confirm, "Cancel", container.NewVBox(items...), func(ok bool) {
		if ok {
			done(tok)
		} else {
			closed()
		}
	}, w)
	d.confirm = d.m.buttons.Objects[len(d.m.buttons.Objects)-1].(*widget.Button)
	if d.typed != nil {
		d.typed.onEnter = func() { d.m.answer(true) } // Enter unlocks, as in a one-line field
	}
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
		var early *app.WaitError
		var locked *app.LockedError
		switch {
		case errors.As(err, &early): // the service's clock: count on from it
			d.countFrom(early.Until)
		case errors.Is(err, app.ErrMistyped):
			d.newSet()
		case errors.Is(err, app.ErrPassword):
			d.pw.SetText("")
			w.Canvas().Focus(d.pw)
		case errors.As(err, &locked):
			d.pw.SetText("")
			d.lockFrom(locked.Until)
			return errKeepOpen // the countdown says it
		}
		if err != nil {
			return err
		}
		tok = t
		return nil
	}
	if d.ch.LockedUntil.After(svc.Now()) {
		d.lockFrom(d.ch.LockedUntil)
	}
	if d.ch.Wait > 0 {
		d.countFrom(d.ch.Ready)
	}
	d.m.Show()
	return d
}

// countFrom counts down to ready (the service's clock), a second a tick,
// with Confirm off until it is over.
func (d *unlockDialog) countFrom(ready time.Time) {
	running := d.waitLeft > 0
	d.waitLeft = int((ready.Sub(d.svc.Now()) + time.Second - 1) / time.Second)
	if !running {
		d.tick()
	}
}

func (d *unlockDialog) tick() {
	if d.m.overlay != nil && !d.m.pop.Visible() {
		return // dismissed meanwhile
	}
	if d.waitLeft > 0 {
		d.wait.SetText("You can confirm in " + clock(time.Duration(d.waitLeft) * time.Second)[1:])
		d.confirm.Disable()
		d.waitLeft--
		confirmTick(d.tick)
		return
	}
	d.wait.SetText("You can confirm now.")
	if d.lockLeft <= 0 {
		d.confirm.Enable()
	}
	if d.m.errText.Visible() && errors.Is(d.m.lastErr, app.ErrTooSoon) {
		d.m.errText.Hide()
		d.m.relayout()
	}
}

// lockFrom counts down a lock after wrong passwords to until (the
// service's clock), a second a tick, with Unlock off until it is over.
func (d *unlockDialog) lockFrom(until time.Time) {
	running := d.lockLeft > 0
	d.lockLeft = int((until.Sub(d.svc.Now()) + time.Second - 1) / time.Second)
	if !running {
		d.lockTick()
	}
}

func (d *unlockDialog) lockTick() {
	if d.m.overlay != nil && !d.m.pop.Visible() {
		return // dismissed meanwhile
	}
	if d.lockLeft > 0 {
		d.m.showError(fmt.Errorf("too many wrong passwords: you can try again in %s", clock(time.Duration(d.lockLeft) * time.Second)[1:]))
		d.confirm.Disable()
		d.lockLeft--
		confirmTick(d.lockTick)
		return
	}
	d.m.errText.Hide()
	d.m.relayout()
	if d.waitLeft <= 0 {
		d.confirm.Enable()
	}
}

// confirmWait is how long, after the password, before the change can be
// confirmed.
const confirmWait = 10 * time.Second

// confirmTick runs f a second from now (tests replace it).
var confirmTick = func(f func()) { time.AfterFunc(time.Second, func() { fyne.Do(f) }) }

// errNotYet keeps the confirmation open while it counts down.
var errNotYet = errors.New("take a few more seconds")

// confirmAfterWait asks whether to go ahead with title, once confirmWait
// has passed (Yes counts down until then); goOn runs only on Yes, no (if
// set) on No.
func confirmAfterWait(w fyne.Window, title string, goOn, no func()) *modal {
	return countdown(w, title, "Take a moment before you go on. Do you really want to make this change?",
		"Yes, go ahead", "No", "You can answer Yes in %d s.", confirmWait, goOn, no)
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
	d.progress.Importance = widget.LowImportance
	d.progress.SetText(fmt.Sprintf("%d of %d typed", n, len(d.ch.Text)))
}

// typing checks the characters as they come: a typo is pointed out, to
// fix with Backspace (only unlocking with one brings a new set).
func (d *unlockDialog) typing(s string) {
	if d.resetting {
		return
	}
	t := strings.Join(strings.Fields(s), "")
	if len(t) > 0 && d.m.errText.Visible() && errors.Is(d.m.lastErr, app.ErrMistyped) {
		d.m.errText.Hide() // typing the new set
		d.m.relayout()
	}
	for i := range t {
		if i >= len(d.ch.Text) || t[i] != d.ch.Text[i] {
			d.progress.Importance = widget.DangerImportance
			d.progress.SetText(fmt.Sprintf("Character %d isn't the one shown: Backspace to fix it.", i+1))
			return
		}
	}
	d.showProgress(len(t))
}

// newSet shows a new set to type, from the start (the countdown going on).
func (d *unlockDialog) newSet() {
	d.ch = d.svc.NewSet(d.action)
	d.resetting = true
	d.typed.SetText("")
	d.resetting = false
	d.showSet()
	d.fitTyped()
	d.m.relayout()
}

// fitTyped makes the typing field as many rows tall as what is typed
// wraps onto.
func (d *unlockDialog) fitTyped() {
	th := d.typed.Theme()
	w := d.typed.Size().Width - 2*th.Size(theme.SizeNameInnerPadding)
	if n := wrappedRows(d.typed.Text, w, th.Size(theme.SizeNameText), d.typed.TextStyle); n != d.rows {
		d.rows = n
		d.typed.SetMinRowsVisible(n)
		d.m.relayout()
	}
}

// wrappedRows is how many rows text takes wrapped at any character in
// width w, as Fyne wraps it: the most that fits on each row.
func wrappedRows(text string, w, size float32, style fyne.TextStyle) int {
	r := []rune(text)
	rows := 1
	for len(r) > 0 && w > 0 {
		fits := 1 // at least one, as Fyne puts a character too wide on a row of its own
		for lo, hi := 2, len(r); lo <= hi; {
			mid := (lo + hi) / 2
			if fyne.MeasureText(string(r[:mid]), size, style).Width <= w {
				fits, lo = mid, mid+1
			} else {
				hi = mid - 1
			}
		}
		if r = r[fits:]; len(r) > 0 {
			rows++
		}
	}
	return rows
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
