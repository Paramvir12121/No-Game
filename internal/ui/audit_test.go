package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"nogame/internal/app"
	"nogame/internal/colors"
	"nogame/internal/model"
)

// focusRing is the ring a control shows while it has the keyboard.
func focusRing(t *testing.T, w fyne.Widget) *canvas.Rectangle {
	t.Helper()
	r, ok := test.WidgetRenderer(w).(*ringRenderer)
	if !ok {
		t.Fatalf("%T has no focus ring", w)
	}
	return r.ring
}

// Tab reaches the app's own controls: the rail, the dock, the steppers,
// the Pomodoro | Flow tabs. Enter presses one, a ring shows which has the
// keyboard, and the keys it doesn't take (Esc, F1…) still reach the
// window.
func TestKeyboardReachesOwnControls(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	c := u.w.Canvas()
	seen := map[string]bool{}
	for i := 0; i < 300; i++ {
		c.FocusNext()
		switch c.Focused().(type) {
		case *navButton:
			seen["nav"] = true
		case *chevButton:
			seen["stepper"] = true
		case *segTabs:
			seen["tabs"] = true
		case *namedButton:
			seen["icon button"] = true
		}
	}
	for _, k := range []string{"nav", "stepper", "tabs", "icon button"} {
		if !seen[k] {
			t.Errorf("Tab never reaches a %s", k)
		}
	}

	var tasks *navButton
	for _, b := range deepFind[*navButton](u.w.Content()) {
		if b.label == "Tasks" && !b.fit { // the rail's, not the dock's
			tasks = b
		}
	}
	if tasks == nil {
		t.Fatal("no Tasks button in the rail")
	}
	c.Focus(tasks)
	if !focusRing(t, tasks).Visible() {
		t.Fatal("no ring while it has the keyboard")
	}
	tasks.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if u.current != pageTasks {
		t.Fatal("Enter didn't open Tasks")
	}
	c.Focus(tasks)
	var got fyne.KeyName
	c.SetOnTypedKey(func(e *fyne.KeyEvent) { got = e.Name })
	tasks.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if got != fyne.KeyEscape {
		t.Fatal("Esc didn't reach the window")
	}
	c.Unfocus()
	if focusRing(t, tasks).Visible() {
		t.Fatal("the ring stays after the keyboard left")
	}

	// Space presses a stepper's arrow; Left and Right switch the tabs.
	d := u.dash
	before := u.svc.Settings().FocusMin
	c.Focus(d.steppers[0].up)
	test.Type(d.steppers[0].up, " ")
	if u.svc.Settings().FocusMin != before+5 {
		t.Fatalf("focus %d after Space on its up arrow, was %d", u.svc.Settings().FocusMin, before)
	}
	tabs := d.flow.tabs
	c.Focus(tabs)
	tabs.TypedKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	if tabs.Selected != timerTabs[1] {
		t.Fatalf("Right: %q", tabs.Selected)
	}
	tabs.TypedKey(&fyne.KeyEvent{Name: fyne.KeyLeft})
	if tabs.Selected != timerTabs[0] {
		t.Fatalf("Left: %q", tabs.Selected)
	}
}

// Every control of the app's own, and every icon-only button, tells a
// screen reader its name.
func TestControlsHaveNames(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	named := 0
	for _, a := range deepFind[fyne.Accessible](u.w.Content()) {
		switch w := a.(type) {
		case *navButton, *musicButton, *chevButton, *soundButton, *segTabs, *colorSwatch, *tapArea,
			*listChip, *removeX, *hslBar, *namedButton, *hoverButton:
			if strings.TrimSpace(a.AccessibilityLabel()) == "" {
				t.Errorf("%T has no name", w)
			}
			named++
		}
	}
	if named < 20 {
		t.Fatalf("only %d of the app's controls found", named)
	}
	d := u.dash
	if d.steppers[0].up.AccessibilityLabel() != "Focus: more" {
		t.Fatalf("stepper %q", d.steppers[0].up.AccessibilityLabel())
	}
}

// Text in blocking's colour, late dates and the High chip are 4.5:1 or
// more where they are drawn, over a bright background too.
func TestEmberTextContrast(t *testing.T) {
	test.NewTempApp(t)
	glass, light := hex(0x1c1626), hex(0x27253b)
	over := func(c color.Color, a uint8, bg color.NRGBA) color.NRGBA {
		r, g, b, _ := c.RGBA()
		m := func(x uint32, y uint8) uint8 { return uint8((int(x>>8)*int(a) + int(y)*(255-int(a))) / 255) }
		return color.NRGBA{m(r, bg.R), m(g, bg.G), m(b, bg.B), 255}
	}
	errc := theme.Color(theme.ColorNameError)
	for name, bg := range map[string]color.NRGBA{"glass": glass, "glass over a bright picture": light,
		"blocking box": over(cBlocks(), 0x30, light), "High chip": over(errc, 0x30, light)} {
		if c := colors.Contrast(blockInk, bg); c < 4.5 {
			t.Errorf("on the %s: %.2f", name, c)
		}
	}
	u := newTestUI(t)
	if u.lists.statusHead.Color != color.Color(blockInk) {
		t.Fatal("the blocking headline isn't the ember for text")
	}
	chip := deepFind[*canvas.Text](priorityChip(3))
	if len(chip) != 1 || chip[0].Color != color.Color(blockInk) {
		t.Fatal("the High chip's text isn't the ember for text")
	}
	now := time.Now()
	row := u.tasks.taskRow(model.Task{ID: 990, Title: "Late", DueAt: now.AddDate(0, 0, -2)}, now)
	late := false
	for _, x := range deepFind[*canvas.Text](row) {
		if strings.Contains(x.Text, "due") && x.Color == color.Color(blockInk) {
			late = true
		}
	}
	if !late {
		t.Fatal("a late task's date isn't in the ember for text")
	}
}

// A Scale at which the window's content needs more room than it had says
// so; one that fits says nothing.
func TestScaleTooBigForTheRoom(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1280, 720))
	u.toast.noteMsg.SetText("")
	u.warnIfCramped(150, fyne.NewSize(1280, 720))
	if u.toast.noteMsg.Text != "" {
		t.Fatalf("fits, yet %q", u.toast.noteMsg.Text)
	}
	u.warnIfCramped(200, fyne.NewSize(960, 540))
	if !strings.Contains(u.toast.noteMsg.Text, "200%") {
		t.Fatalf("too small, yet %q", u.toast.noteMsg.Text)
	}
}

// The Calendar's now-line is in the accent, as today is: ember means
// blocking, distraction and tasks not done.
func TestCalendarNowInTheAccent(t *testing.T) {
	test.NewTempApp(t)
	now := time.Date(2026, 10, 15, 11, 30, 0, 0, time.Local)
	w := &app.CalWeek{Start: app.WeekStart(now), TaskTitles: map[int64]string{}}
	objs, _ := calGridDraw(w, nil, now)(fyne.NewSize(1000, 24*calHourH))
	for _, o := range objs {
		if l, ok := o.(*canvas.Line); ok && l.StrokeWidth == 3 {
			if l.StrokeColor != color.Color(accent()) {
				t.Fatalf("now-line %v", l.StrokeColor)
			}
			return
		}
	}
	t.Fatal("no now-line")
}
