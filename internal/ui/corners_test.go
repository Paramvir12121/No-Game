package ui

import (
	"testing"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"

	"nogame/internal/model"
)

// Corners scales every rounded corner: shapes built already take a new
// roundness in place, new ones are built with it, and the theme's fields
// follow. 0 % is square.
func TestCornersSetting(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	built := canvas.NewRectangle(nil)
	rounded(built, glassRadius)
	if built.CornerRadius != glassRadius {
		t.Fatalf("as designed: %v", built.CornerRadius)
	}
	p := u.settings
	p.corners.OnChangeEnded(0)
	if u.svc.Settings().Corners != 0 {
		t.Fatal("not saved")
	}
	if built.CornerRadius != 0 || (appTheme{}).Size(theme.SizeNameInputRadius) != 0 || roundness(8) != 0 {
		t.Fatalf("at 0%%: %v, field %v", built.CornerRadius, (appTheme{}).Size(theme.SizeNameInputRadius))
	}
	p.corners.OnChangeEnded(200)
	if built.CornerRadius != 2*glassRadius || (appTheme{}).Size(theme.SizeNameInputRadius) != 2*inputRadius {
		t.Fatalf("at 200%%: %v", built.CornerRadius)
	}
	later := canvas.NewRectangle(nil)
	rounded(later, 6)
	if later.CornerRadius != 12 {
		t.Fatalf("built at 200%%: %v", later.CornerRadius)
	}
	p.corners.OnChangeEnded(model.CornersStd)
	if built.CornerRadius != glassRadius || later.CornerRadius != 6 {
		t.Fatalf("back to 100%%: %v %v", built.CornerRadius, later.CornerRadius)
	}
}
