package ui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
)

func container4(o fyne.CanvasObject) fyne.CanvasObject { return container.NewCenter(o) }

// wrapRow lays a chart's legend out in one row. It is short, so it
// never needs to scroll; a wrapping row would put each swatch on its own
// line where it is given only its narrowest width (beside the calendar's
// totals).
func wrapRow(items ...fyne.CanvasObject) fyne.CanvasObject { return container.NewHBox(items...) }

// card is a titled frosted-glass panel.
func card(title string, content fyne.CanvasObject) fyne.CanvasObject {
	return glass(titled(title, content))
}

// Settings' room on the left and right: inside its cards, and between
// them and the panel's sides beyond a page's own margins.
const (
	settingsPad    = 24
	settingsMargin = 16
)

// settingsCard is card with Settings' wider room inside.
func settingsCard(title string, content fyne.CanvasObject) fyne.CanvasObject {
	return glassPad(titled(title, content), 8, 8, settingsPad, settingsPad)
}

// titled puts a card's heading over its content ("" for none).
func titled(title string, content fyne.CanvasObject) fyne.CanvasObject {
	if title == "" {
		return content
	}
	h := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, headingStyle)
	h.SizeName = theme.SizeNameSubHeadingText
	h.Truncation = fyne.TextTruncateEllipsis
	return container.NewBorder(h, nil, nil, nil, content)
}

// shortSelect is a choice as wide as its usual choices, not the card.
func shortSelect(sel fyne.CanvasObject) fyne.CanvasObject {
	return container.NewHBox(container.NewGridWrap(fyne.NewSize(250, 36), sel))
}

// shortField is a number field a few digits wide, what it counts after it.
func shortField(field fyne.CanvasObject, unit string) fyne.CanvasObject {
	return container.NewHBox(container.NewGridWrap(fyne.NewSize(80, 36), field), widget.NewLabel(unit))
}

// statTile is a hero number with a label. Labels use muted ink, not
// low-importance labels, which are too faint on the card background.
// A caption of two parts ("a · b") takes two lines, so neither is cut short.
type statTile struct {
	ink   func() color.Color // what the value means, in colour (nil: plain ink)
	label *canvas.Text
	value *canvas.Text
	sub   *fitLabel       // the caption's first part
	sub2  *fitLabel       // its second, if any
	keep  bool            // the second line's room is kept when empty
	body  *fyne.Container // label, value and caption, without the card
	obj   fyne.CanvasObject
}

// statTileSize and statHeroSize are a tile's number, and the page's one
// big number, as a multiple of the text size.
const statTileSize, statHeroSize = 1.6, 3.4

// hero makes the tile's number the page's peak.
func (t *statTile) hero() *statTile {
	t.value.TextSize = theme.TextSize() * statHeroSize
	t.label.TextStyle.Bold = true
	return t
}

func newStatTile(label string) *statTile {
	l := canvas.NewText(label, cMuted())
	l.TextSize = theme.TextSize()
	v := canvas.NewText("–", theme.Color(theme.ColorNameForeground))
	v.TextSize = theme.TextSize() * statTileSize
	v.TextStyle = headingStyle
	caption := func() *fitLabel {
		c := canvas.NewText("", cMuted())
		c.TextSize = theme.CaptionTextSize()
		return newFitLabel(false, c)
	}
	t := &statTile{label: l, value: v, sub: caption(), sub2: caption()}
	t.sub2.obj.Hide()
	t.body = container.NewVBox(newFitLabel(false, l).obj, v, t.sub.obj, t.sub2.obj)
	t.obj = card("", t.body)
	return t
}

// colored shows the value in the colour of what it means.
func (t *statTile) colored(ink func() color.Color) *statTile {
	t.ink = ink
	return t
}

// twoLines keeps the tile two caption lines tall, so a caption that
// sometimes has a second part doesn't move the tiles around it.
func (t *statTile) twoLines() *statTile {
	t.keep = true
	t.sub2.obj.Show()
	return t
}

func (t *statTile) set(value, sub string) {
	t.value.Text = value
	t.value.Color = theme.Color(theme.ColorNameForeground)
	if t.ink != nil && strings.ContainsAny(value, "123456789") { // a nought stays plain
		t.value.Color = t.ink()
	}
	t.value.Refresh()
	first, second, _ := strings.Cut(sub, " · ")
	t.sub.SetText(first)
	t.sub2.SetText(second)
	if second != "" || t.keep {
		t.sub2.obj.Show()
	} else {
		t.sub2.obj.Hide()
	}
}

// swatch is a small colored square for list colors.
func swatch(hexColor string) fyne.CanvasObject {
	r := canvas.NewRectangle(parseHex(hexColor))
	rounded(r, 3)
	r.SetMinSize(fyne.NewSize(12, 12))
	return container.NewCenter(r)
}

func parseHex(s string) color.Color {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return mutedInk
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return mutedInk
	}
	return hex(uint32(v))
}

// userColors is the palette for schedule blocks and block lists: two
// rows of ten for the colour picker, warm to cool, then the rest.
var userColors = []string{
	"#e34948", "#eb6834", "#eda100", "#c6b600", "#7cb342", "#1baf7a", "#008300", "#14a3a3", "#00acc1", "#2a78d6",
	"#5c9ded", "#3f51b5", "#6250d6", "#8e44c9", "#b04fc0", "#e87ba4", "#d6336c", "#8d6e63", "#607d8b", "#9e9e9e",
}

// nextColor is a colour for the n-th new item, cycling through the palette
// in an order that keeps neighbours apart.
func nextColor(n int) string {
	order := []int{9, 1, 5, 2, 15, 6, 12, 0, 8, 13}
	return userColors[order[n%len(order)]]
}

// clock renders a countdown "MM:SS" or "H:MM:SS".
func clock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Round(time.Second).Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, (s%3600)/60, s%60)
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}

// hhmm is t's time of day, as the clock shows it: 3:04 PM with the
// 12-hour clock (Settings → Appearance), 15:04 without.
func hhmm(t time.Time, h12 bool) string {
	if h12 {
		return t.Format("3:04 PM")
	}
	return t.Format("15:04")
}

func relDay(t, now time.Time) string {
	switch dayNumber(t) - dayNumber(now) {
	case 0:
		return "Today"
	case 1:
		return "Tomorrow"
	case -1:
		return "Yesterday"
	}
	if t.Year() == now.Year() {
		return t.Format("Mon 2 Jan")
	}
	return t.Format("2 Jan 2006")
}

// dayNumber counts calendar days, so differences are whole days even
// across daylight-saving changes (when a day has 23 or 25 hours).
func dayNumber(t time.Time) int64 {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400
}

func dueText(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	s := relDay(t, now)
	if !(t.Hour() == 23 && t.Minute() == 59) {
		s += " " + t.Format("15:04")
	}
	return s
}

// plural is "1 task" or "3 tasks".
func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

func intEntry(v int) *keyEntry {
	e := newEntry()
	e.SetText(strconv.Itoa(v))
	return e
}

func atoi(s string, def int) int {
	v, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return v
}

// keyEntry is a text field that passes the window's own keys on: F11
// (full screen) and Esc (leave it, or close the dialog on top) still work
// while typing. Fyne gives keys to the window only when nothing has the
// focus, and a plain Entry ignores these two. The app's text fields are
// all of this kind (or keySelectEntry, keyDateEntry, noPasteEntry), so
// Esc closes a dialog whichever field has the focus.
type keyEntry struct {
	widget.Entry
	onKey  func(*fyne.KeyEvent) // nil: the window's own key handler
	onSave func()               // Ctrl+S, if set
}

// TypedShortcut takes Ctrl+S for onSave and passes the window's shortcuts
// on (see shortcuts.go); the rest goes to the entry.
func (e *keyEntry) TypedShortcut(s fyne.Shortcut) {
	if cs, ok := s.(*desktop.CustomShortcut); ok && e.onSave != nil && cs.KeyName == fyne.KeyS &&
		cs.Modifier == fyne.KeyModifierShortcutDefault {
		e.onSave()
		return
	}
	if passShortcut(e, s) {
		return
	}
	e.Entry.TypedShortcut(s)
}

func newKeyEntry(onKey func(*fyne.KeyEvent)) *keyEntry {
	e := &keyEntry{onKey: onKey}
	e.ExtendBaseWidget(e)
	return e
}

func newKeyMultiLineEntry(onKey func(*fyne.KeyEvent)) *keyEntry {
	e := newKeyEntry(onKey)
	e.MultiLine = true
	e.Wrapping = fyne.TextWrapWord
	return e
}

// newEntry is the app's plain text field, in place of widget.NewEntry.
func newEntry() *keyEntry {
	e := newKeyEntry(nil)
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip) // as widget.NewEntry
	return e
}

// newMultiLineEntry is newEntry for several lines; Enter starts a new one.
func newMultiLineEntry() *keyEntry {
	e := newEntry()
	e.MultiLine = true
	return e
}

func (e *keyEntry) TypedKey(k *fyne.KeyEvent) {
	if e.onKey != nil && isWindowKey(k) {
		e.onKey(k)
		return
	}
	if !passWindowKey(e, k) {
		e.Entry.TypedKey(k)
	}
}

// keySelectEntry is a widget.SelectEntry that passes the window's keys on
// (see keyEntry).
type keySelectEntry struct{ widget.SelectEntry }

func newKeySelectEntry(options []string) *keySelectEntry {
	e := &keySelectEntry{}
	e.ExtendBaseWidget(e)
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip) // as widget.NewSelectEntry
	e.SetOptions(options)
	return e
}

func (e *keySelectEntry) TypedKey(k *fyne.KeyEvent) {
	if !passWindowKey(e, k) {
		e.SelectEntry.TypedKey(k)
	}
}

// keyDateEntry is a widget.DateEntry that passes the window's keys on
// (see keyEntry).
type keyDateEntry struct{ widget.DateEntry }

func newKeyDateEntry() *keyDateEntry {
	e := &keyDateEntry{}
	e.ExtendBaseWidget(e)
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip) // as widget.NewDateEntry
	return e
}

func (e *keyDateEntry) TypedKey(k *fyne.KeyEvent) {
	if !passWindowKey(e, k) {
		e.DateEntry.TypedKey(k)
	}
}

// keySlider is a widget.Slider that passes the window's keys on (see
// keyEntry): with the slider focused, Esc still closes Settings.
type keySlider struct{ widget.Slider }

func newKeySlider(min, max float64) *keySlider {
	s := &keySlider{}
	s.Min, s.Max, s.Step = min, max, 1
	s.Orientation = widget.Horizontal
	s.ExtendBaseWidget(s)
	return s
}

func (s *keySlider) TypedKey(k *fyne.KeyEvent) {
	if !passWindowKey(s, k) {
		s.Slider.TypedKey(k)
	}
}

// isWindowKey is a key the window handles itself: F11, F1 and Esc.
func isWindowKey(k *fyne.KeyEvent) bool {
	return k.Name == fyne.KeyF11 || k.Name == fyne.KeyF1 || k.Name == fyne.KeyEscape
}

// passWindowKey gives a window key typed in text field o to the window's
// own key handler, which sends it to the dialog on top if one is open
// (see modalKeys). It reports whether k was such a key.
func passWindowKey(o fyne.CanvasObject, k *fyne.KeyEvent) bool {
	if !isWindowKey(k) {
		return false
	}
	if c := fyne.CurrentApp().Driver().CanvasForObject(o); c != nil {
		if h := c.OnTypedKey(); h != nil {
			h(k)
		}
	}
	return true
}

// strictCloses shows, while strict is ticked, that a strict block always
// closes a program it blocks (minimizing and notifying are too easy to get
// round): the action is set to close it and can't be changed.
func strictCloses(strict *kbCheck, action *widget.Select) {
	chosen := action.Selected
	apply := func(on bool) {
		if on {
			if action.Selected != actionLabels[model.ActionTerminate] {
				chosen = action.Selected
			}
			action.SetSelected(actionLabels[model.ActionTerminate])
			action.Disable()
			return
		}
		action.Enable()
		if chosen != "" {
			action.SetSelected(chosen)
		}
	}
	prev := strict.OnChanged
	strict.OnChanged = func(on bool) {
		apply(on)
		if prev != nil {
			prev(on)
		}
	}
	apply(strict.Checked)
}
