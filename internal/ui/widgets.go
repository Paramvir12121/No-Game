package ui

import (
	"errors"
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
)

func container4(o fyne.CanvasObject) fyne.CanvasObject { return container.NewCenter(o) }

func wrapRow(items ...fyne.CanvasObject) fyne.CanvasObject { return container.NewHBox(items...) }

// card is a titled frosted-glass panel.
func card(title string, content fyne.CanvasObject) fyne.CanvasObject {
	var body fyne.CanvasObject = content
	if title != "" {
		h := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, headingStyle)
		body = container.NewBorder(h, nil, nil, nil, content)
	}
	return glass(body)
}

// statTile is a hero number with a label. Labels use muted ink, not
// low-importance labels, which are too faint on the card background.
type statTile struct {
	label *canvas.Text
	value *canvas.Text
	sub   *canvas.Text
	obj   fyne.CanvasObject
}

func newStatTile(label string) *statTile {
	l := canvas.NewText(label, cMuted())
	l.TextSize = theme.TextSize()
	v := canvas.NewText("–", theme.Color(theme.ColorNameForeground))
	v.TextSize = theme.TextSize() * 1.9
	v.TextStyle = headingStyle
	sub := canvas.NewText("", cMuted())
	sub.TextSize = theme.CaptionTextSize()
	t := &statTile{label: l, value: v, sub: sub}
	t.obj = card("", container.NewVBox(l, v, sub))
	return t
}

func (t *statTile) set(value, sub string) {
	t.value.Text = value
	t.value.Color = theme.Color(theme.ColorNameForeground)
	t.value.Refresh()
	t.sub.Text = sub
	t.sub.Refresh()
}

// header is a page title drawn on the backdrop (always light, shadowed).
func header(title, subtitle string) fyne.CanvasObject {
	_, _, t := shadowText(title, theme.TextSize()*1.7, headingStyle)
	if subtitle == "" {
		return container.NewPadded(t)
	}
	_, _, s := shadowText(subtitle, theme.TextSize()*0.95, fyne.TextStyle{})
	return container.NewPadded(container.NewVBox(t, s))
}

// swatch is a small colored square for list colors.
func swatch(hexColor string) fyne.CanvasObject {
	r := canvas.NewRectangle(parseHex(hexColor))
	r.CornerRadius = 3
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

// palette for user-chosen colors (schedules, lists, projects).
var userColors = []string{"#2a78d6", "#eb6834", "#1baf7a", "#eda100", "#e87ba4", "#008300", "#6250d6", "#e34948"}

func showErr(w fyne.Window, err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	if len(msg) > 0 {
		msg = strings.ToUpper(msg[:1]) + msg[1:]
	}
	dialog.ShowInformation("Can't do that", msg, w)
}

// withPassword runs fn("") and, if the service answers that the password
// is needed, asks for it and runs fn again.
func withPassword(w fyne.Window, svc *app.Service, title string, fn func(pw string) error) {
	err := fn("")
	if !errors.Is(err, app.ErrPassword) {
		showErr(w, err)
		return
	}
	pw := widget.NewPasswordEntry()
	pw.SetPlaceHolder("Password")
	d := dialog.NewForm(title, "OK", "Cancel", []*widget.FormItem{widget.NewFormItem("Password", pw)}, func(ok bool) {
		if !ok {
			return
		}
		if err := fn(pw.Text); errors.Is(err, app.ErrPassword) {
			showErr(w, fmt.Errorf("wrong password"))
		} else {
			showErr(w, err)
		}
	}, w)
	d.Resize(fyne.NewSize(360, 180))
	d.Show()
	w.Canvas().Focus(pw)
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

func spacer() fyne.CanvasObject { return layout.NewSpacer() }

func intEntry(v int) *widget.Entry {
	e := widget.NewEntry()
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
