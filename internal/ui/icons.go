package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// Line icons for the Pomodoro cycle. They are themed resources, so Fyne
// recolors them to the current foreground color.
func svgIcon(name, body string) fyne.Resource {
	return theme.NewThemedResource(fyne.NewStaticResource(name,
		[]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">`+body+`</svg>`)))
}

// All shapes are filled (no strokes): Fyne recolors fills only. Rings are
// drawn as two arcs wound in opposite directions, which leaves a hole.
var (
	// iconTomato is a focus session: a round tomato with a gloss mark,
	// a five-leaf calyx and a stem.
	iconTomato = svgIcon("tomato.svg",
		`<path fill="#000000" d="M12 8.2C14.6 6.9 20.8 7.4 20.8 13.6C20.8 18.2 16.8 21 12 21C7.2 21 3.2 18.2 3.2 13.6C3.2 7.4 9.4 6.9 12 8.2zM12 9.6C9.9 8.6 5 9 5 13.8C5 17.3 8.1 19.3 12 19.3C15.9 19.3 19 17.3 19 13.8C19 9 14.1 8.6 12 9.6z"/>`+
			`<path fill="#000000" d="M7.7 5.3L12 6.5 16.3 5.3 13.68 7.78 19.1 9.9 13.04 9.19 12 12.2 10.96 9.19 4.9 9.9 10.32 7.78z"/>`+
			`<path fill="#000000" d="M11.3 7.2c0-1.6.4-2.9 1.4-3.9l1.1 1c-.7.7-1 1.6-1 2.9z"/>`+
			`<path fill="#000000" d="M6.9 15.6c-.4-1.7.1-3.3 1.3-4.3l.8 1c-.9.7-1.3 1.9-1 3.1z"/>`)
	// iconBreak is a short break (a clock).
	iconBreak = svgIcon("break.svg",
		`<path fill="#000000" d="M3.5 12a8.5 8.5 0 1 0 17 0a8.5 8.5 0 1 0-17 0zM5.5 12a6.5 6.5 0 1 1 13 0a6.5 6.5 0 1 1-13 0z"/>`+
			`<path fill="#000000" d="M11 7.5h2v4l3 1.8-1 1.7-4-2.4z"/>`)
	// iconStar is the long break at the end of the cycle.
	iconStar = svgIcon("star.svg",
		`<path fill="#000000" d="M12 2.8l2.7 5.6 6.1.9-4.4 4.3 1 6.1L12 16.8l-5.4 2.9 1-6.1-4.4-4.3 6.1-.9z"/>`)
	iconChevUp   = svgIcon("chev-up.svg", `<path fill="#000000" d="M12 8.4l6.6 6.6-1.7 1.7L12 11.8l-4.9 4.9-1.7-1.7z"/>`)
	iconChevDown = svgIcon("chev-down.svg", `<path fill="#000000" d="M12 15.6L5.4 9l1.7-1.7 4.9 4.9 4.9-4.9L18.6 9z"/>`)
	// iconSoundsDock is a sound wave (the ambient sounds panel).
	iconSoundsDock = svgIcon("sounds.svg", `<rect fill="#000000" x="3" y="10" width="2.2" height="4" rx="1.1"/>`+
		`<rect fill="#000000" x="6.9" y="6.5" width="2.2" height="11" rx="1.1"/>`+
		`<rect fill="#000000" x="10.9" y="3" width="2.2" height="18" rx="1.1"/>`+
		`<rect fill="#000000" x="14.9" y="7.5" width="2.2" height="9" rx="1.1"/>`+
		`<rect fill="#000000" x="18.8" y="9.5" width="2.2" height="5" rx="1.1"/>`)
	// iconTasksDock is a check in a circle (the checklist panel).
	iconTasksDock = svgIcon("tasks.svg", `<path fill="#000000" d="M2.8 12a9.2 9.2 0 1 0 18.4 0a9.2 9.2 0 1 0-18.4 0zM4.8 12a7.2 7.2 0 1 1 14.4 0a7.2 7.2 0 1 1-14.4 0z"/><path fill="#000000" d="M10.6 15.8l-4-4 1.5-1.5 2.5 2.5 5.3-5.3 1.5 1.5z"/>`)
	// iconGlobe marks websites in block lists.
	iconGlobe = svgIcon("globe.svg", `<path fill="#000000" d="M3 12a9 9 0 1 0 18 0a9 9 0 1 0-18 0zM5 12a7 7 0 1 1 14 0a7 7 0 1 1-14 0z"/>`+
		`<path fill="#000000" d="M8.2 12a3.8 9 0 1 0 7.6 0a3.8 9 0 1 0-7.6 0zM10 12a2 7 0 1 1 4 0a2 7 0 1 1-4 0z"/>`+
		`<path fill="#000000" d="M3.5 11h17v2h-17z"/>`)
	// iconTarget marks the current task (the one the timer records for).
	iconTarget = svgIcon("target.svg", `<path fill="#000000" d="M3 12a9 9 0 1 0 18 0a9 9 0 1 0-18 0zM5 12a7 7 0 1 1 14 0a7 7 0 1 1-14 0z"/>`+
		`<path fill="#000000" d="M8.5 12a3.5 3.5 0 1 0 7 0a3.5 3.5 0 1 0-7 0z"/>`)
	// iconLock / iconUnlock are the dashboard's layout lock.
	iconLock = svgIcon("lock.svg", `<path fill="#000000" d="M7 10V7.5a5 5 0 0 1 10 0V10h-2V7.5a3 3 0 0 0-6 0V10z"/>`+
		`<path fill="#000000" fill-rule="evenodd" d="M5 10h14v11H5zM11 13.5h2v4h-2z"/>`)
	iconUnlock = svgIcon("unlock.svg", `<path fill="#000000" d="M7 10V7.5a5 5 0 0 1 9.7-1.7l-1.9.7A3 3 0 0 0 9 7.5V10z"/>`+
		`<path fill="#000000" fill-rule="evenodd" d="M5 10h14v11H5zM11 13.5h2v4h-2z"/>`)
	// iconPin is a push pin: a note kept at the top of the list.
	iconPin = svgIcon("pin.svg", `<path fill="#000000" d="M16 9V4h1a1 1 0 0 0 0-2H7a1 1 0 0 0 0 2h1v5a3 3 0 0 1-3 3v2h6v7l1 1 1-1v-7h6v-2a3 3 0 0 1-3-3z"/>`)
)
