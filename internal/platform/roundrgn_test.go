package platform

import "testing"

// The rounded region follows the circle: square in the middle, symmetric
// top to bottom and side to side, and each corner row at the circle.
func TestRoundRows(t *testing.T) {
	rows := roundRows(100, 40, 10)
	in := func(x, y int) bool {
		for _, r := range rows {
			if x >= r.X0 && x < r.X1 && y >= r.Y0 && y < r.Y1 {
				return true
			}
		}
		return false
	}
	for y := 0; y < 40; y++ {
		for x := 0; x < 100; x++ {
			if in(x, y) != in(99-x, y) || in(x, y) != in(x, 39-y) {
				t.Fatalf("not symmetric at %d,%d", x, y)
			}
		}
	}
	if in(0, 0) || in(1, 1) || in(2, 2) || !in(3, 3) || !in(0, 10) || !in(10, 0) || !in(50, 20) {
		t.Fatal("corner shape wrong")
	}
	// The middle rows are one rectangle.
	n := 0
	for _, r := range rows {
		if r.X0 == 0 {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d full-width rects, want 1 (merged): %v", n, rows)
	}
	if roundRows(0, 5, 3) != nil || len(roundRows(10, 10, 0)) != 1 {
		t.Fatal("edge cases")
	}
}
