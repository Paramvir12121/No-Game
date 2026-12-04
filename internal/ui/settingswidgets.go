package ui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Settings › Appearance › Desktop widgets: which of Home's panels are on
// the desktop as widgets (deskwidget.go), how they live with other
// windows, and how they look. Each change is made at once, as on the rest
// of Appearance; the Widgets button in Home's dock and each widget's
// right-click menu change the same things, and this section follows them.

// widgetsTab is the section's controls, kept to show changes made elsewhere.
type widgetsTab struct {
	shown   map[string]*kbCheck
	mode    *widget.RadioGroup
	frost   *kbCheck
	opacity *keySlider
	opLbl   *widget.Label
	loading bool // showing the set's state: the controls' callbacks do nothing
}

func (p *settingsPage) buildWidgets() fyne.CanvasObject {
	u := p.u
	s := u.widgets
	t := &widgetsTab{shown: map[string]*kbCheck{}}
	p.widgets = t
	fi := widget.NewFormItem

	var show []*widget.FormItem
	for _, d := range s.all {
		d := d
		c := newCheck("Show on the desktop", func(on bool) {
			if t.loading {
				return
			}
			if on {
				d.show()
			} else {
				d.hide()
			}
		})
		t.shown[d.key] = c
		show = append(show, fi(d.name, c))
	}
	show = append(show, fi("", p.help("Each widget is the same panel as on Home, in its own small window on the desktop, "+
		"with no taskbar button. Drag one by its background to move it; drag the dots at its bottom right corner to "+
		"resize it. Right-click one for its own menu. Home's Widgets button, in the dock, shows and hides them too.")))

	var names []string
	for _, m := range widgetModes {
		names = append(names, m.name)
	}
	t.mode = widget.NewRadioGroup(names, func(name string) {
		if t.loading {
			return
		}
		for _, m := range widgetModes {
			if m.name == name {
				s.setModeAll(m.mode)
			}
		}
	})
	t.mode.Required = true
	modeHelp := p.help("Keep on top: the widgets float over every window. Behind windows: they sit on the desktop, " +
		"and any window covers them. Only when the desktop is clear: for now, as Behind windows. Whichever you choose, " +
		"Show desktop (the corner of the taskbar, or Win+D) brings them up over the desktop.")

	t.frost = newCheck("Frosted background (the wallpaper behind them, blurred)", func(on bool) {
		if t.loading {
			return
		}
		l := s.look
		l.Frost = on
		s.setLook(l)
	})
	t.opLbl = widget.NewLabel("")
	t.opacity = newKeySlider(widgetOpacityLeast, 100)
	t.opacity.Step = 5
	t.opacity.OnChanged = func(v float64) { t.opLbl.SetText(fmt.Sprintf("%d%%", int(v))) }
	t.opacity.OnChangeEnded = func(v float64) {
		if t.loading {
			return
		}
		l := s.look
		l.Opacity = int(v)
		s.setLook(l)
	}
	lookHelp := p.help("Frosted, a widget blurs the part of your wallpaper under it, as Home's panels blur its " +
		"background, so its text stays easy to read. Below 100% opacity, the whole widget lets the desktop show through.")

	arrange := newButtonWithIcon("Arrange widgets", theme.ViewRestoreIcon(), func() { s.setArranging(!s.arranging) })
	reset := newButtonWithIcon("Reset places", theme.ViewRefreshIcon(), s.resetPlaces)
	arrangeHelp := p.help("Arrange outlines every widget shown, to move and resize them; press it again when done. " +
		"Reset places puts each widget back at its first size, in the middle of the screen.")

	form := widget.NewForm(append(show,
		fi("When programs are open", t.mode),
		fi("", modeHelp),
		fi("", t.frost),
		fi("Opacity", container.NewBorder(nil, nil, nil, t.opLbl, t.opacity)),
		fi("", lookHelp),
		fi("Places", container.NewVBox(container.NewHBox(arrange, reset), arrangeHelp)),
	)...)
	s.onChange = p.showWidgets
	p.showWidgets()
	return settingsCard("Desktop widgets", form)
}

// showWidgets shows the widgets' state: which are shown, the mode, the look.
func (p *settingsPage) showWidgets() {
	t, s := p.widgets, p.u.widgets
	if t == nil {
		return
	}
	t.loading = true
	defer func() { t.loading = false }()
	for _, d := range s.all {
		if c := t.shown[d.key]; c != nil && c.Checked != d.shown {
			c.SetChecked(d.shown)
		}
	}
	if len(s.all) > 0 {
		m := s.all[0].mode()
		for _, x := range widgetModes {
			if x.mode == m && t.mode.Selected != x.name {
				t.mode.SetSelected(x.name)
			}
		}
	}
	if t.frost.Checked != s.look.Frost {
		t.frost.SetChecked(s.look.Frost)
	}
	if int(t.opacity.Value) != s.look.Opacity {
		t.opacity.SetValue(float64(s.look.Opacity))
	}
	t.opLbl.SetText(fmt.Sprintf("%d%%", s.look.Opacity))
}
