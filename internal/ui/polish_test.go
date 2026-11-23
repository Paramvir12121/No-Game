package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/colors"
	"nogame/internal/model"
)

// On the Tasks page a task with no details is as tall as one with them,
// its title halfway down the row (level with the tick box), and the
// details start where the title does.
func TestTaskRowTitleLevelWithItsBox(t *testing.T) {
	u, _ := newChecklistUI(t)
	now := time.Now()
	bare := u.tasks.taskRow(model.Task{ID: 901, Title: "Bare"}, now)
	full := u.tasks.taskRow(model.Task{ID: 902, Title: "Full", EstimatePomos: 2}, now)
	if bare.MinSize().Height != full.MinSize().Height {
		t.Fatalf("rows %v and %v tall", bare.MinSize().Height, full.MinSize().Height)
	}
	for _, row := range []fyne.CanvasObject{bare, full} {
		row.Resize(fyne.NewSize(600, row.MinSize().Height))
	}
	title := findAll[*strikeText](bare)[0]
	mid := midOf(t, bare, title)
	if want := bare.Size().Height / 2; mid < want-2 || mid > want+2 {
		t.Fatalf("bare title's middle at %v, row's at %v", mid, want)
	}
	head := findAll[*strikeText](full)[0]
	metas := findAll[*canvas.Text](full) // the title's text is inside its widget
	if len(metas) != 1 || metas[0].Text != "~2 pomodoros" {
		t.Fatalf("details %v", metas)
	}
	if mx, hx := absX(t, full, metas[0]), absX(t, full, head); mx != hx {
		t.Fatalf("details start at %v, the title at %v", mx, hx)
	}
}

// A stat tile's two-part caption ("a · b") takes two lines; a one-part
// caption one, unless the tile keeps room for two.
func TestStatTileCaptionLines(t *testing.T) {
	newTestUI(t)
	one := newStatTile("Focus time")
	one.set("8m", "new this period")
	if one.sub.full != "new this period" || one.sub2.obj.Visible() {
		t.Fatalf("one line: %q, second shown %v", one.sub.full, one.sub2.obj.Visible())
	}
	one.set("2m", "over the 3 days since you started · best: Fri 30 Oct (6m)")
	if one.sub.full != "over the 3 days since you started" || one.sub2.full != "best: Fri 30 Oct (6m)" || !one.sub2.obj.Visible() {
		t.Fatalf("two lines: %q / %q", one.sub.full, one.sub2.full)
	}
	two := newStatTile("Daily average").twoLines()
	two.set("2m", "")
	if !two.sub2.obj.Visible() {
		t.Fatal("a two-line tile keeps its second line's room")
	}
}

// With no tasks, Home's list shows no "0/0" or empty progress bar.
func TestChecklistEmptyShowsNoProgress(t *testing.T) {
	u, d := newChecklistUI(t)
	if !d.doneRow.Visible() {
		t.Fatal("tasks on the list: progress shown")
	}
	all, _ := u.svc.Tasks()
	for _, task := range all {
		u.svc.DeleteTask(task.ID)
	}
	d.refreshChecklist()
	if d.doneRow.Visible() {
		t.Fatalf("no tasks, yet %q shows", d.doneLbl.Text)
	}
	if _, err := u.svc.QuickAdd("Delta"); err != nil {
		t.Fatal(err)
	}
	d.refreshChecklist()
	if !d.doneRow.Visible() || d.doneLbl.Text != "0/1" {
		t.Fatalf("a task again: shown %v, %q", d.doneRow.Visible(), d.doneLbl.Text)
	}
}

// midOf is o's middle, down from the top of root.
func midOf(t *testing.T, root, o fyne.CanvasObject) float32 {
	return absY(t, root, o) + o.Size().Height/2
}

func absY(t *testing.T, root, o fyne.CanvasObject) float32 { return absPos(t, root, o).Y }
func absX(t *testing.T, root, o fyne.CanvasObject) float32 { return absPos(t, root, o).X }

// absPos is o's place inside root, adding up the places of what holds it.
func absPos(t *testing.T, root, o fyne.CanvasObject) fyne.Position {
	t.Helper()
	var walk func(n fyne.CanvasObject, at fyne.Position) (fyne.Position, bool)
	walk = func(n fyne.CanvasObject, at fyne.Position) (fyne.Position, bool) {
		if n == o {
			return at, true
		}
		c, ok := n.(*fyne.Container)
		if !ok {
			return fyne.Position{}, false
		}
		for _, k := range c.Objects {
			if p, ok := walk(k, at.Add(k.Position())); ok {
				return p, true
			}
		}
		return fyne.Position{}, false
	}
	p, ok := walk(root, fyne.Position{})
	if !ok {
		t.Fatal("not inside")
	}
	return p
}

// Tick boxes are outlined at 3:1 against a field's fill, so an empty one
// shows on the dark glass.
func TestTickBoxesShow(t *testing.T) {
	th := appTheme{}
	border, fill := th.Color(theme.ColorNameInputBorder, theme.VariantDark), th.Color(theme.ColorNameInputBackground, theme.VariantDark)
	if c := colors.Contrast(border, fill); c < 3 {
		t.Fatalf("contrast %.2f", c)
	}
}

// Block lists: with nothing waiting, the waiting line's row leaves no gap;
// Settings' restriction cards are titled as the others are.
func TestStatusAndHeadingsTidy(t *testing.T) {
	u := newTestUI(t)
	u.lists.showStatus()
	if u.lists.statusWaitAt.Visible() {
		t.Fatal("an empty waiting row")
	}
	labels := deepFind[*widget.Label](u.settings.tabs.Items[tabTimers].Content)
	found := false
	for _, l := range labels {
		if l.Text == "Timer restriction" {
			found = true
			if l.SizeName != theme.SizeNameSubHeadingText {
				t.Fatal("the restriction's title is smaller than the other cards'")
			}
		}
	}
	if !found {
		t.Fatal("no Timer restriction title")
	}
}
