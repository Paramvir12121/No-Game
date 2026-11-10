package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"fyne.io/fyne/v2"

	"nogame/assets"
	"nogame/internal/model"
)

// The fonts (Settings → Appearance): the app's text in Inter, Atkinson
// Hyperlegible or Windows' own Segoe UI; the Notes' text in the app's
// font or one of their own, at a size of their own. Headings and large
// numbers stay in JetBrains Mono.

// fontSet is a font's four styles (a missing one falls back to regular,
// or bold).
type fontSet struct {
	regular, bold, italic, boldItalic fyne.Resource
}

// style is the font for s, of those set has.
func (f fontSet) style(s fyne.TextStyle) fyne.Resource {
	switch {
	case s.Bold && s.Italic && f.boldItalic != nil:
		return f.boldItalic
	case s.Bold && f.bold != nil:
		return f.bold
	case s.Italic && !s.Bold && f.italic != nil:
		return f.italic
	}
	return f.regular
}

var (
	interFonts    = fontSet{assets.InterRegular, assets.InterSemiBold, assets.InterItalic, assets.InterSemiBoldItalic}
	atkinsonFonts = fontSet{assets.AtkinsonRegular, assets.AtkinsonBold, assets.AtkinsonItalic, assets.AtkinsonBoldItalic}
	serifFonts    = fontSet{regular: assets.SerifRegular, bold: assets.SerifBold}
	monoFonts     = fontSet{regular: assets.MonoSemiBold, bold: assets.MonoBold}
)

// systemFonts is Windows' Segoe UI, read from its fonts folder the first
// time it is asked for (not shipped with the app); ok false where there
// is none.
var systemFonts = sync.OnceValues(func() (fontSet, bool) {
	dir := os.Getenv("WINDIR")
	if dir == "" {
		return fontSet{}, false
	}
	read := func(name string) fyne.Resource {
		b, err := os.ReadFile(filepath.Join(dir, "Fonts", name))
		if err != nil {
			return nil
		}
		return fyne.NewStaticResource(name, b)
	}
	f := fontSet{read("segoeui.ttf"), read("seguisb.ttf"), read("segoeuii.ttf"), read("seguisbi.ttf")}
	return f, f.regular != nil
})

// The fonts shown now (setFonts sets them).
var (
	fontsMu    sync.RWMutex
	bodyFonts  = interFonts
	notesFonts *fontSet // nil: the app's
	notesText  float32  = model.NotesTextStd
	fontsKey   string
)

// appFontSet is the set for the app font f (Inter if it can't be had).
func appFontSet(f string) fontSet {
	switch f {
	case model.FontAtkinson:
		return atkinsonFonts
	case model.FontSystem:
		if s, ok := systemFonts(); ok {
			return s
		}
	}
	return interFonts
}

// setFonts shows st's fonts, and reports whether they changed: the theme
// must then be set again for the text to be drawn in them.
func setFonts(st model.Settings) bool {
	key := fmt.Sprintf("%s|%s|%d", st.Font, st.NotesFont, st.NotesTextSize)
	fontsMu.Lock()
	defer fontsMu.Unlock()
	if key == fontsKey {
		return false
	}
	first := fontsKey == ""
	fontsKey = key
	bodyFonts = appFontSet(st.Font)
	var nf *fontSet
	switch st.NotesFont {
	case model.FontAtkinson:
		nf = &atkinsonFonts
	case model.FontSerif:
		nf = &serifFonts
	case model.FontMono:
		nf = &monoFonts
	}
	notesFonts, notesText = nf, float32(st.NotesTextSize)
	return !first || st.Font != model.FontInter || st.NotesFont != "" || st.NotesTextSize != model.NotesTextStd
}

// bodyFont is the app font's style s.
func bodyFont(s fyne.TextStyle) fyne.Resource {
	fontsMu.RLock()
	defer fontsMu.RUnlock()
	return bodyFonts.style(s)
}

// notesFont is the Notes font's style s, and its text size.
func notesFont(s fyne.TextStyle) (fyne.Resource, bool) {
	fontsMu.RLock()
	defer fontsMu.RUnlock()
	if notesFonts == nil {
		return nil, false
	}
	return notesFonts.style(s), true
}

func notesTextSize() float32 {
	fontsMu.RLock()
	defer fontsMu.RUnlock()
	return notesText
}

// appFontLabels and notesFontLabels name the fonts offered, as model's
// lists order them; Segoe UI only where Windows has it.
func appFontLabels() (labels, keys []string) {
	for _, f := range model.AppFonts {
		switch f {
		case model.FontInter:
			labels = append(labels, "Inter (standard)")
		case model.FontAtkinson:
			labels = append(labels, "Atkinson Hyperlegible")
		case model.FontSystem:
			if _, ok := systemFonts(); !ok {
				continue
			}
			labels = append(labels, "Segoe UI (Windows)")
		}
		keys = append(keys, f)
	}
	return labels, keys
}

var notesFontLabels = map[string]string{"": "Same as the app", model.FontAtkinson: "Atkinson Hyperlegible",
	model.FontSerif: "PT Serif", model.FontMono: "JetBrains Mono"}

var notesSizeLabels = map[int]string{12: "Standard", 14: "Large", 16: "Larger", 18: "Largest"}
