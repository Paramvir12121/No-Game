package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// strikeText is a single line of text, ellipsized to fit, with an optional
// line through it (Fyne text has no strikethrough style).
type strikeText struct {
	widget.BaseWidget
	text   string
	struck bool
	size   float32 // 0: the theme's text size
	bold   bool
}

// emphasis sets the text's size, larger than the theme's, and weight.
func (s *strikeText) emphasis(size float32, bold bool) *strikeText {
	s.size, s.bold = size, bold
	return s
}

func (s *strikeText) textSize() float32 {
	if s.size > 0 {
		return s.size
	}
	return theme.TextSize()
}

func newStrikeText() *strikeText {
	s := &strikeText{}
	s.ExtendBaseWidget(s)
	return s
}

func (s *strikeText) set(text string, struck bool) {
	if s.text == text && s.struck == struck {
		return
	}
	s.text, s.struck = text, struck
	s.Refresh()
}

func (s *strikeText) CreateRenderer() fyne.WidgetRenderer {
	r := &strikeRenderer{s: s, txt: canvas.NewText("", nil), line: canvas.NewLine(nil)}
	r.line.StrokeWidth = 1.5
	r.Refresh()
	return r
}

// The renderer keeps no size of its own (see rowsRenderer): a new one
// would show one letter and "…" until the text changed size.
type strikeRenderer struct {
	s    *strikeText
	txt  *canvas.Text
	line *canvas.Line
}

func (r *strikeRenderer) Layout(fyne.Size) { r.fit() }

// fit ellipsizes the text to the width and places the strike line.
func (r *strikeRenderer) fit() {
	size := r.s.Size()
	ts := r.s.textSize()
	r.txt.TextSize = ts
	r.txt.TextStyle.Bold = r.s.bold
	full := []rune(r.s.text)
	shown := r.s.text
	for n := len(full); n > 1 && fyne.MeasureText(shown, ts, r.txt.TextStyle).Width > size.Width; n-- {
		shown = string(full[:n-1]) + "…"
	}
	r.txt.Text = shown
	w := fyne.MeasureText(shown, ts, r.txt.TextStyle).Width
	h := fyne.MeasureText("Hg", ts, r.txt.TextStyle).Height
	y := (size.Height - h) / 2
	r.txt.Move(fyne.NewPos(0, y))
	r.txt.Resize(fyne.NewSize(w, h))
	mid := y + h*0.55
	r.line.Position1, r.line.Position2 = fyne.NewPos(0, mid), fyne.NewPos(w, mid)
}

func (r *strikeRenderer) MinSize() fyne.Size {
	return fyne.NewSize(40, fyne.MeasureText("Hg", r.s.textSize(), fyne.TextStyle{Bold: r.s.bold}).Height+theme.InnerPadding())
}

func (r *strikeRenderer) Refresh() {
	fg := theme.Color(theme.ColorNameForeground)
	if r.s.struck {
		fg = cMuted()
	}
	r.txt.Color, r.line.StrokeColor = fg, fg
	if r.s.struck {
		r.line.Show()
	} else {
		r.line.Hide()
	}
	r.fit()
	r.txt.Refresh()
	r.line.Refresh()
}

func (r *strikeRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.txt, r.line} }
func (r *strikeRenderer) Destroy()                     {}
