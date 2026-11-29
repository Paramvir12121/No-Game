package ui

import (
	"slices"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"nogame/assets"
	"nogame/internal/model"
)

// The app font is the body text's, in its styles; headings keep IBM Plex
// Mono. Notes' entries take the Notes font and size, a set size (the
// title's) staying; with "Same as the app" they keep the app's.
func TestFontsChosen(t *testing.T) {
	test.NewTempApp(t).Settings().SetTheme(appTheme{})
	t.Cleanup(func() { setFonts(model.DefaultSettings()) })
	st := model.DefaultSettings()
	setFonts(st)
	th := appTheme{}
	if th.Font(fyne.TextStyle{}) != assets.SansRegular || th.Font(headingStyle) != assets.MonoBold {
		t.Fatal("standard: IBM Plex Sans, headings in IBM Plex Mono")
	}
	st.Font, st.NotesFont, st.NotesTextSize = model.FontAtkinson, model.FontSerif, 16
	if !setFonts(st) || setFonts(st) {
		t.Fatal("changed once")
	}
	if th.Font(fyne.TextStyle{}) != assets.AtkinsonRegular || th.Font(fyne.TextStyle{Bold: true, Italic: true}) != assets.AtkinsonBoldItalic ||
		th.Font(headingStyle) != assets.MonoBold {
		t.Fatal("Atkinson Hyperlegible for the text, not the headings")
	}
	body, title := entryLook{notes: true}, entryLook{text: noteTitleText, notes: true}
	if body.Font(fyne.TextStyle{}) != assets.SerifRegular || body.Size(theme.SizeNameText) != 16 ||
		title.Size(theme.SizeNameText) != noteTitleText || title.Font(fyne.TextStyle{Bold: true}) != assets.SerifBold {
		t.Fatal("Notes: PT Serif at 16, the title at its own size")
	}
	if body.Font(fyne.TextStyle{Italic: true}) != assets.SerifRegular {
		t.Fatal("a style the font lacks: its regular")
	}
	st.NotesFont = ""
	setFonts(st)
	if body.Font(fyne.TextStyle{}) != assets.AtkinsonRegular || (entryLook{}).Font(fyne.TextStyle{}) != assets.AtkinsonRegular {
		t.Fatal("Same as the app")
	}
	// Windows' own font, where there is none: IBM Plex Sans, and not offered.
	if _, ok := systemFonts(); !ok {
		st.Font = model.FontSystem
		setFonts(st)
		if th.Font(fyne.TextStyle{}) != assets.SansRegular {
			t.Fatal("no Segoe UI: IBM Plex Sans")
		}
		if _, keys := appFontLabels(); slices.Contains(keys, model.FontSystem) {
			t.Fatal("Segoe UI offered where there is none")
		}
	}
}

// Settings → Appearance: the font, the Notes font and size apply at once.
func TestFontSettings(t *testing.T) {
	t.Cleanup(func() { setFonts(model.DefaultSettings()) })
	u := newTestUI(t)
	u.Show()
	p := u.settings
	p.refreshAppearance()
	if p.font.Selected != "IBM Plex Sans (standard)" || p.notesFont.Selected != "Same as the app" || p.notesSize.Selected != "Standard" {
		t.Fatalf("at first: %q %q %q", p.font.Selected, p.notesFont.Selected, p.notesSize.Selected)
	}
	p.font.SetSelected("Atkinson Hyperlegible")
	p.notesFont.SetSelected("PT Serif")
	p.notesSize.SetSelected("Larger")
	if st := u.svc.Settings(); st.Font != model.FontAtkinson || st.NotesFont != model.FontSerif || st.NotesTextSize != 16 {
		t.Fatalf("saved %q %q %d", st.Font, st.NotesFont, st.NotesTextSize)
	}
	u.applyTheme()
	if (appTheme{}).Font(fyne.TextStyle{}) != assets.AtkinsonRegular {
		t.Fatal("shown at once")
	}
}
