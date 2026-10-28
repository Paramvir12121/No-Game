package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
)

// buildInstructions is Settings → Instructions.
func (u *UI) buildInstructions() fyne.CanvasObject {
	return container.NewVBox()
}
