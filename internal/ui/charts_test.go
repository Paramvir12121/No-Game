package ui

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
)

// A title with no room for its first letters must not be drawn whole: it
// would spill over the neighbouring blocks.
func TestEllipsizeNeverOverflows(t *testing.T) {
	for _, c := range []struct {
		s    string
		max  int
		want string
	}{
		{"Study French", 20, "Study French"},
		{"Study French", 6, "Study…"},
		{"Study French", 3, "St…"},
		{"Study French", 1, "…"},
		{"Study French", 0, ""},
		{"Study French", -4, ""},
		{"Hi", 2, "Hi"},
	} {
		if got := ellipsize(c.s, c.max); got != c.want {
			t.Errorf("ellipsize(%q, %d) = %q, want %q", c.s, c.max, got, c.want)
		}
	}
}

// A stacked segment thinner than the gap between segments is left out
// rather than drawn with a negative height.
func TestStackedBarsHaveNoNegativeHeight(t *testing.T) {
	spec := barSpec{stacks: [][]float64{{100, 0.1, 0.2}}, colors: []color.Color{cFocus(), cFocus(), cFocus()}, fmtY: hoursAxis}
	objs, _ := spec.draw(fyne.NewSize(300, 200))
	for _, o := range objs {
		if r, ok := o.(*canvas.Rectangle); ok && r.Size().Height < 0 {
			t.Errorf("segment drawn %v high", r.Size().Height)
		}
	}
}
