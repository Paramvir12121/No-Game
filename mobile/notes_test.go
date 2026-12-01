package mobile

import (
	"testing"

	"nogame/internal/model"
)

// A note with no title is named by its first line, as on the desktop; its
// text (and the list's preview) is what comes after.
func TestNoteNamedByItsFirstLine(t *testing.T) {
	for _, c := range []struct {
		note        model.Note
		title, text string
	}{
		{model.Note{Body: "Essay outline\nIntro: the claim.\nThree reasons."}, "Essay outline", "Intro: the claim.\nThree reasons."},
		{model.Note{Body: "\n\n  Shopping  \n\nmilk\neggs"}, "Shopping", "milk\neggs"},
		{model.Note{Title: "Ideas", Body: "first\nsecond"}, "Ideas", "first\nsecond"},
		{model.Note{Body: "Just one line"}, "Just one line", ""},
		{model.Note{}, "", ""},
	} {
		if got := noteTitle(c.note); got != c.title {
			t.Errorf("title of %q: %q, want %q", c.note.Body, got, c.title)
		}
		if got := noteText(c.note); got != c.text {
			t.Errorf("text of %q: %q, want %q", c.note.Body, got, c.text)
		}
	}
}
