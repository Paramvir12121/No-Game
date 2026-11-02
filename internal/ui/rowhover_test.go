package ui

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
)

var ev = &desktop.MouseEvent{}

// tasksRowParts is a Tasks page row's background (its first object),
// the surface that picks it up, and its buttons.
func tasksRowParts(t *testing.T, row fyne.CanvasObject) (*canvas.Rectangle, *litSurface, []*hoverButton) {
	t.Helper()
	box, ok := row.(*fyne.Container)
	if !ok || len(box.Objects) == 0 {
		t.Fatalf("row %T", row)
	}
	bg, ok := box.Objects[0].(*canvas.Rectangle)
	surf := findAll[*litSurface](row)
	if !ok || len(surf) != 1 {
		t.Fatal("a row is its background, the surface and its content")
	}
	return bg, surf[0], findAll[*hoverButton](row)
}

func lit(bg *canvas.Rectangle) bool { return bg.StrokeWidth > 0 && bg.StrokeColor == accent() }

// On the Tasks page a row lights up while the pointer is over it, as when
// it is held, and stays lit while the pointer is over its buttons or tick
// box. Holding it fills it more; while one row is held the others stay
// unlit as the pointer passes over them.
func TestTasksRowLightsOnHover(t *testing.T) {
	u, _ := newChecklistUI(t)
	u.showPage(pageTasks)
	rows := u.tasks.sort.rows.Objects
	if len(rows) < 2 {
		t.Fatalf("%d rows", len(rows))
	}
	bg, surf, buttons := tasksRowParts(t, rows[0])
	if lit(bg) || len(buttons) == 0 {
		t.Fatal("unlit before the pointer comes, with its buttons")
	}
	surf.MouseIn(ev)
	if !lit(bg) || bg.FillColor != accentA(0x40) {
		t.Fatalf("pointer over the row: fill %v, stroke %v", bg.FillColor, bg.StrokeWidth)
	}
	// Onto a button: the background loses the pointer, the button gets it.
	surf.MouseOut()
	buttons[0].MouseIn(ev)
	if !lit(bg) {
		t.Fatal("over its button the row stays lit")
	}
	buttons[0].MouseOut()
	check := findAll[*hoverCheck](rows[0])[0]
	check.MouseIn(ev)
	if !lit(bg) {
		t.Fatal("over its tick box the row stays lit")
	}
	check.MouseOut()
	if lit(bg) || bg.FillColor != color.Transparent {
		t.Fatal("pointer gone: unlit")
	}

	// Held: filled more, outlined the same.
	surf.MouseIn(ev)
	surf.Dragged(&fyne.DragEvent{Dragged: fyne.Delta{DY: 1}})
	if !lit(bg) || bg.FillColor != accentA(0x66) {
		t.Fatalf("held: fill %v", bg.FillColor)
	}
	other, otherSurf, _ := tasksRowParts(t, u.tasks.sort.rows.Objects[1])
	surf.MouseOut()
	otherSurf.MouseIn(ev)
	if lit(other) {
		t.Fatal("another row lit while one is held")
	}
	if !lit(bg) {
		t.Fatal("the held row stays outlined")
	}
	otherSurf.MouseOut()
	surf.MouseIn(ev)
	surf.DragEnd()
	if !lit(bg) || bg.FillColor != accentA(0x40) {
		t.Fatalf("put down under the pointer: lit as hovered, fill %v", bg.FillColor)
	}
	// After the drag a row the pointer was over lights when it moves.
	surf.MouseOut()
	otherSurf.MouseIn(ev)
	surf.l.drag = &sortDrag{s: &surf.sortSurface}
	otherSurf.MouseMoved(ev)
	if lit(other) {
		t.Fatal("lit during another's drag")
	}
	surf.l.drag = nil
	otherSurf.MouseMoved(ev)
	if !lit(other) {
		t.Fatal("pointer moves over it after the drag: lit")
	}
}

// Inside a Tasks page row there is room above the title, below the
// details and left of the grip, so the outline of a held or lit row
// doesn't touch them.
func TestTasksRowRoomInsideTheOutline(t *testing.T) {
	u, _ := newChecklistUI(t)
	u.showPage(pageTasks)
	u.tasks.view.SetSelected(viewTodos)
	if _, err := u.svc.QuickAdd("Essay tomorrow ~2"); err != nil {
		t.Fatal(err)
	}
	u.tasks.refresh()
	var row fyne.CanvasObject
	for _, r := range u.tasks.sort.rows.Objects {
		if c := findAll[*canvas.Text](r); len(c) == 1 && c[0].Text != "" {
			row = r
		}
	}
	if row == nil {
		t.Fatal("no row with details")
	}
	row.Resize(fyne.NewSize(600, row.MinSize().Height))
	details := findAll[*canvas.Text](row)[0]
	title := findAll[*strikeText](row)[0]
	below := row.Size().Height - (absY(t, row, details) + details.Size().Height)
	above := absY(t, row, title)
	if below < rowPadBottom || above < rowPadTop {
		t.Fatalf("room above the title %v, below the details %v", above, below)
	}
	if left := absX(t, row, findAll[*rowGrip](row)[0]); left < rowPadLeft {
		t.Fatalf("room left of the grip %v", left)
	}
}
