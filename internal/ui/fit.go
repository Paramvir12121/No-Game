package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// A page can't be narrower than what its widgets ask for: when that is
// more than the window, Fyne makes the window bigger than the screen and
// the right of the page is cut off. Texts that can be long (names of apps
// and websites, descriptions) therefore ask for little width and are
// shortened with "…" to the width they get instead.

// fitMinW is the most width a shortened text asks for.
const fitMinW = 80

// ellipsizeTo shortens s with "…" so it is at most width wide.
func ellipsizeTo(s string, width, size float32, style fyne.TextStyle) string {
	if fyne.MeasureText(s, size, style).Width <= width {
		return s
	}
	r := []rune(s)
	lo, hi := 0, len(r) // the longest prefix that fits is in [lo, hi)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if fyne.MeasureText(string(r[:mid])+"…", size, style).Width <= width {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo == 0 && fyne.MeasureText("…", size, style).Width > width {
		return ""
	}
	return strings.TrimRight(string(r[:lo]), " ") + "…"
}

// fitLabel is canvas text shortened to its width. Its texts are copies of
// one another drawn on top of each other: with shadow, the first is a
// shadow offset like shadowLayout's.
type fitLabel struct {
	full   string
	texts  []*canvas.Text
	shadow bool
	obj    *fyne.Container
}

func newFitLabel(shadow bool, texts ...*canvas.Text) *fitLabel {
	f := &fitLabel{full: texts[len(texts)-1].Text, texts: texts, shadow: shadow}
	objs := make([]fyne.CanvasObject, len(texts))
	for i, t := range texts {
		objs[i] = t
	}
	f.obj = container.New(f, objs...)
	return f
}

// SetText changes the text, shortened to the width it has.
func (f *fitLabel) SetText(s string) {
	f.full = s
	f.Layout(f.obj.Objects, f.obj.Size())
}

func (f *fitLabel) extra() float32 {
	if f.shadow {
		return 2
	}
	return 0
}

func (f *fitLabel) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	for i, t := range f.texts {
		s := ellipsizeTo(f.full, size.Width-f.extra(), t.TextSize, t.TextStyle)
		if s != t.Text {
			t.Text = s
			t.Refresh()
		}
		off := float32(0)
		if f.shadow && i == 0 {
			off = 1.5
		}
		t.Move(fyne.NewPos(off, off))
		t.Resize(fyne.NewSize(size.Width-f.extra(), size.Height-f.extra()))
	}
}

func (f *fitLabel) MinSize([]fyne.CanvasObject) fyne.Size {
	t := f.texts[len(f.texts)-1]
	full := fyne.MeasureText(f.full, t.TextSize, t.TextStyle)
	h := fyne.MeasureText("Ag", t.TextSize, t.TextStyle).Height
	return fyne.NewSize(min(full.Width, fitMinW)+f.extra(), h+f.extra())
}

// fitButton is a button whose text is shortened to the button's width,
// so a long name (an app or a website) doesn't widen the page.
type fitButton struct {
	widget.Button
	full string
}

func newFitButton(text string, onTap func()) *fitButton {
	b := &fitButton{full: text}
	b.Text, b.OnTapped = text, onTap
	b.ExtendBaseWidget(b)
	return b
}

// buttonTextStyle is the style Fyne draws button text in.
var buttonTextStyle = fyne.TextStyle{Bold: true}

// padding is the button's width other than its text.
func (b *fitButton) padding() float32 {
	return b.Button.MinSize().Width - fyne.MeasureText(b.Text, theme.TextSize(), buttonTextStyle).Width
}

func (b *fitButton) MinSize() fyne.Size {
	m := b.Button.MinSize()
	full := fyne.MeasureText(b.full, theme.TextSize(), buttonTextStyle).Width
	m.Width = b.padding() + min(full, fitMinW)
	return m
}

func (b *fitButton) Resize(size fyne.Size) {
	text := ellipsizeTo(b.full, size.Width-b.padding(), theme.TextSize(), buttonTextStyle)
	b.Button.Resize(size)
	if text != b.Text {
		b.Text = text
		b.Refresh()
	}
}

// truncLabel is a label shortened with "…" to its width.
func truncLabel(s string) *widget.Label {
	l := widget.NewLabel(s)
	l.Truncation = fyne.TextTruncateEllipsis
	return l
}
