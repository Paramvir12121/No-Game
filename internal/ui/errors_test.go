package ui

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/app"
)

// An error is said for people: a title naming what couldn't be done, the
// words plain (the error itself under Details), and a way on where there
// is one.
func TestErrorsSayWhatAndAWayOn(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	title := func() string {
		for _, txt := range deepFind[*canvas.Text](u.w.Canvas().Overlays().Top()) {
			if txt.TextSize == dialogTitleSize {
				return txt.Text
			}
		}
		return ""
	}

	// A file gone: what was tried, plain words, the error under Details,
	// and Try again.
	tries := 0
	showErrRetry(u.w, "Save the backup", fmt.Errorf("open C:\\x.zip: %w", fs.ErrNotExist), func() { tries++ })
	top := u.w.Canvas().Overlays().Top()
	if title() != "Couldn't save the backup" || !strings.Contains(labelsText(top), "moved, renamed or deleted") ||
		len(deepFind[*widget.Accordion](top)) != 1 || !strings.Contains(labelsText(top), "C:\\\\x.zip") && !strings.Contains(labelsText(top), "x.zip") {
		t.Fatalf("file gone: %q · %q", title(), labelsText(top))
	}
	test.Tap(dialogButton(t, u, "Try again"))
	if tries != 1 {
		t.Fatal("Try again")
	}

	// A strict block: which, until when, and Do it then when the change
	// can wait.
	// (Today at 23:59 whatever the time: two hours on is tomorrow after 22:00.)
	later := 0
	now := u.svc.Now()
	until := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 0, 0, now.Location())
	showErr(u.w, &app.StrictError{Block: "Exam", Until: until, Later: func(string) error { later++; return nil }})
	top = u.w.Canvas().Overlays().Top()
	if title() != "A strict block is on" || !strings.Contains(labelsText(top), "“Exam” is strict until 23:59:") {
		t.Fatalf("strict: %q · %q", title(), labelsText(top))
	}
	test.Tap(dialogButton(t, u, "Do it then"))
	if later != 1 {
		t.Fatal("Do it then")
	}
	if got := strictText(u, &app.StrictError{Block: "Exam", Until: until.Add(2 * time.Hour)}); !strings.Contains(got, "until tomorrow at 01:59:") {
		t.Fatalf("a block ending the next day: %q", got)
	}

	// No password for a level that needs one: Set a password opens the
	// field.
	showErr(u.w, app.ErrNeedPassword)
	test.Tap(dialogButton(t, u, "Set a password"))
	if u.current != pageSettings || u.settings.tabs.SelectedIndex() != tabBlocking || u.w.Canvas().Focused() != u.settings.password {
		t.Fatalf("the password field: page %d, tab %d", u.current, u.settings.tabs.SelectedIndex())
	}
	closeDialogs(u)

	// Anything else: what was tried, and the error.
	showErrAt(u.w, "Add the task", fmt.Errorf("a task needs a title"))
	if title() != "Couldn't add the task" || !strings.Contains(labelsText(u.w.Canvas().Overlays().Top()), "A task needs a title") {
		t.Fatalf("plain: %q", title())
	}
}
