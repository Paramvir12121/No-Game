package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// How a note is written: the title as a heading with no box around it,
// the text on a light page with room around it and between its lines, in
// a column no wider than reads well.
const (
	noteTitleText   = 21  // the title's size: a heading over the text
	notePad         = 15  // between the text and the edge of its page
	noteLineSpacing = 7   // between lines (Fyne's own is 4)
	noteColumnMax   = 780 // the widest the title and text get
	homeNotePad     = 10  // the Home panel's note: a little less room
	homeNoteSpacing = 6
)

// entryLook is the app's theme with an entry's text size, padding, line
// spacing and background changed, for one entry (container.NewThemeOverride).
// The border shows only while the entry has the keyboard.
type entryLook struct {
	text, pad, spacing float32            // 0: the theme's own
	bg                 func() color.Color // nil: the theme's own
	notes              bool               // a note's: the Notes font, and its size unless text is set
}

func (l entryLook) app() fyne.Theme { return fyne.CurrentApp().Settings().Theme() }

func (l entryLook) Color(n fyne.ThemeColorName, v fyne.ThemeVariant) color.Color {
	switch n {
	case theme.ColorNameInputBackground:
		if l.bg != nil {
			return l.bg()
		}
	case theme.ColorNameInputBorder:
		return color.Transparent // the focus colour still marks the entry typed in
	}
	return l.app().Color(n, v)
}

func (l entryLook) Font(s fyne.TextStyle) fyne.Resource {
	if l.notes {
		if f, ok := notesFont(s); ok {
			return f
		}
	}
	return l.app().Font(s)
}

func (l entryLook) Icon(n fyne.ThemeIconName) fyne.Resource { return l.app().Icon(n) }

func (l entryLook) Size(n fyne.ThemeSizeName) float32 {
	switch {
	case n == theme.SizeNameText && l.text > 0:
		return l.text
	case n == theme.SizeNameText && l.notes:
		return notesTextSize()
	case n == theme.SizeNameInnerPadding && l.pad > 0:
		return l.pad
	case n == theme.SizeNameLineSpacing && l.spacing > 0:
		return l.spacing
	}
	return l.app().Size(n)
}

func noBackground() color.Color { return color.Transparent }

// columnLayout centres its objects in a column at most w wide.
type columnLayout struct{ w float32 }

func (c columnLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	w := min(size.Width, c.w)
	for _, o := range objs {
		o.Move(fyne.NewPos((size.Width-w)/2, 0))
		o.Resize(fyne.NewSize(w, size.Height))
	}
}

func (c columnLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var s fyne.Size
	for _, o := range objs {
		s = s.Max(o.MinSize())
	}
	return s
}
