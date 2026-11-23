package ui

import (
	"image/color"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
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

// A Scale at which the content needs more room than there is says so.
// Where the screen's room is known it is measured against that, and the
// largest Scale that fits is named; elsewhere against the window's room.
func TestScaleTooBigForTheRoom(t *testing.T) {
	u, fake := newVideoUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1280, 720))
	u.toast.noteMsg.SetText("")
	u.warnIfCramped(150, fyne.NewSize(1280, 720))
	if u.toast.noteMsg.Text != "" {
		t.Fatalf("fits, yet %q", u.toast.noteMsg.Text)
	}
	u.warnIfCramped(200, fyne.NewSize(960, 540))
	if !strings.Contains(u.toast.noteMsg.Text, "200%") || !strings.Contains(u.toast.noteMsg.Text, "bigger window") {
		t.Fatalf("too small, yet %q", u.toast.noteMsg.Text)
	}

	// A known screen: a laptop's 1920×1080 at Windows' 150 %, less the taskbar.
	fake.Screen = [2]int{1280, 680}
	u.toast.noteMsg.SetText("")
	u.warnIfCramped(150, fyne.NewSize(1280, 720))
	msg := u.toast.noteMsg.Text
	m := u.w.Content().MinSize()
	if fits, _ := fitsScreen(m, 150, 1, 1280, 680); fits != (msg == "") {
		t.Fatalf("fits %v, yet %q", fits, msg)
	}
	fake.Screen = [2]int{1000, 560}
	u.warnIfCramped(150, fyne.NewSize(1280, 720))
	if !strings.Contains(u.toast.noteMsg.Text, "bigger than your screen") || !strings.Contains(u.toast.noteMsg.Text, "largest Scale") {
		t.Fatalf("a small screen: %q", u.toast.noteMsg.Text)
	}
}

// fitsScreen: the content's pixels at a Scale are its size times Windows'
// scale times the Scale's factor; the title bar takes room too; the
// largest Scale that fits is a step of the Scale, no more than asked.
func TestFitsScreen(t *testing.T) {
	m := fyne.NewSize(1000, 600)
	// Windows at 150 % and the Scale at its standard: canvas scale 1.5.
	if fits, best := fitsScreen(m, 150, 1.5, 1920, 1040); !fits || best != 150 {
		t.Fatalf("1500×900 px on 1920×1040: %v, best %d", fits, best)
	}
	// The Scale at 200 %: canvas scale 2, 2000×1200 px.
	if fits, best := fitsScreen(m, 200, 2, 1920, 1040); fits || best != 150 {
		t.Fatalf("2000×1200 px on 1920×1040: %v, best %d", fits, best)
	}
	if _, best := fitsScreen(m, 150, 1.5, 300, 200); best != model.UIScaleMin {
		t.Fatalf("a tiny screen: best %d", best)
	}
}

// The focus ring, and Fyne's own focus colour, stand out by 3:1 from the
// lightest surface they are drawn on, with any accent.
func TestFocusColourStandsOut(t *testing.T) {
	defer setAccent(model.DefaultAccent)
	for _, code := range []string{model.DefaultAccent, "#1f6fd1", "#3a2a55", "#0e7c7b", "#c62828"} {
		setAccent(code)
		for name, bg := range map[string]color.NRGBA{"tile": hex(0x211e37), "glass over a bright picture": hex(0x27253b),
			"lightest": focusSurface, "field": hex(0x202023)} {
			if c := colors.Contrast(focusColor(), bg); c < 3 {
				t.Errorf("%s on the %s: %.2f", code, name, c)
			}
		}
		if (appTheme{}).Color(theme.ColorNameFocus, theme.VariantDark) != color.Color(focusColor()) {
			t.Error("Fyne's focus colour isn't the ring's")
		}
	}
}

// With one of Fyne's buttons or tick boxes holding the keyboard, Esc still
// closes the dialog, Enter presses the button, and other keys (F1, F11)
// reach the window, as when nothing had the keyboard.
func TestButtonsPassTheWindowsKeys(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	c := u.w.Canvas()
	showConfirm("Q", "Sure?", func(bool) {}, u.w)
	no := dialogButton(t, u, "No")
	c.Focus(no)
	no.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if len(c.Overlays().List()) != 0 {
		t.Fatal("Esc didn't close the dialog")
	}

	answer := ""
	showConfirm("Q", "Sure?", func(ok bool) { answer = map[bool]string{true: "yes", false: "no"}[ok] }, u.w)
	no = dialogButton(t, u, "No")
	c.Focus(no)
	no.TypedKey(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if answer != "no" {
		t.Fatalf("Enter on No: %q", answer)
	}

	var got []fyne.KeyName
	c.SetOnTypedKey(func(e *fyne.KeyEvent) { got = append(got, e.Name) })
	b := newButton("x", func() {})
	ch := newCheck("y", nil)
	u.w.SetContent(container.NewVBox(b, ch))
	c.Focus(b)
	b.TypedKey(&fyne.KeyEvent{Name: fyne.KeyF1})
	c.Focus(ch)
	ch.TypedKey(&fyne.KeyEvent{Name: fyne.KeyF11})
	test.Type(ch, " ")
	if len(got) != 2 || got[0] != fyne.KeyF1 || got[1] != fyne.KeyF11 || !ch.Checked {
		t.Fatalf("keys reaching the window %v, ticked %v", got, ch.Checked)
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

// Space on a control with nothing to press (the Pomodoro | Flow tabs)
// stays with it: it doesn't reach the window, which would start the timer.
func TestSpaceOnTabsLeavesTheTimer(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	c := u.w.Canvas()
	tabs := u.dash.flow.tabs
	c.Focus(tabs)
	var got []fyne.KeyName
	c.SetOnTypedKey(func(e *fyne.KeyEvent) { got = append(got, e.Name) })
	ran := false
	c.SetOnTypedRune(func(r rune) { ran = true })
	tabs.TypedKey(&fyne.KeyEvent{Name: fyne.KeySpace})
	tabs.TypedRune(' ')
	if len(got) != 0 || ran || u.svc.Focus().Active() {
		t.Fatalf("Space reached the window: keys %v, rune %v, timer running %v", got, ran, u.svc.Focus().Active())
	}
	tabs.TypedKey(&fyne.KeyEvent{Name: fyne.KeyF1})
	if len(got) != 1 {
		t.Fatal("other keys still reach the window")
	}
}

// A forgotten background's small copy doesn't stay in memory.
func TestForgottenThumbsAreDropped(t *testing.T) {
	u, _ := newVideoUI(t)
	b := u.settings.bgs
	for i := 0; i < 2; i++ {
		u.svc.SetBackground(testPhoto(t, 30+i))
	}
	b.refresh()
	gone := u.svc.Settings().RecentBackgrounds[1]
	b.mu.Lock()
	_, had := b.thumbs[gone]
	b.mu.Unlock()
	if !had {
		t.Fatal("no thumbnail made")
	}
	u.svc.ForgetRecentBackground(gone)
	b.refresh()
	b.mu.Lock()
	_, kept := b.thumbs[gone]
	n := len(b.thumbs)
	b.mu.Unlock()
	if kept || n != len(u.svc.Settings().RecentBackgrounds) {
		t.Fatalf("kept the forgotten one %v, %d thumbnails for %d recent", kept, n, len(u.svc.Settings().RecentBackgrounds))
	}
}
