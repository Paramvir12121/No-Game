package ui

import (
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
	"nogame/internal/platform"
)

// appPicker is the dialog that adds installed programs to the list being
// edited: the Start Menu's apps by name, searched, several ticked at once.
// Those the list holds already are ticked and can't be unticked here.
type appPicker struct {
	p      *listsPage
	m      *modal
	all    []platform.InstalledApp
	shown  []platform.InstalledApp
	chosen map[string]bool // by exe
	have   map[string]bool // in the list already
	list   *widget.List
	filter *keyEntry
	status *widget.Label
	add    *widget.Button
	loaded bool // the apps are read
}

// pickInstalled opens the installed apps to choose from; they are read in
// the background (the Start Menu can hold hundreds of shortcuts).
func (p *listsPage) pickInstalled() {
	pk := newAppPicker(p)
	pk.m.Show()
	go func() {
		apps, err := p.u.svc.InstalledApps()
		fyne.Do(func() { pk.fill(apps, err) })
	}()
}

func newAppPicker(p *listsPage) *appPicker {
	pk := &appPicker{p: p, chosen: map[string]bool{}, have: map[string]bool{}}
	for _, r := range p.rules {
		if r.Kind == model.RuleExeName {
			pk.have[strings.ToLower(r.Value)] = true
		}
	}
	pk.filter = newEntry()
	pk.filter.SetPlaceHolder("Search apps")
	pk.filter.OnChanged = func(string) { pk.applyFilter() }
	pk.status = widget.NewLabel("Looking for installed apps…")
	pk.status.Importance = widget.LowImportance
	pk.list = widget.NewList(func() int { return len(pk.shown) }, pk.newRow, pk.fillRow)
	pk.list.OnSelected = func(i widget.ListItemID) {
		pk.list.UnselectAll()
		if i < len(pk.shown) {
			pk.toggle(pk.shown[i].Exe)
		}
	}
	body := container.NewBorder(pk.filter, pk.status, nil, nil, pk.list)
	pk.m = newModal("Installed apps", "Add", "Cancel", body, nil, p.u.w)
	pk.add = pk.m.buttons.Objects[len(pk.m.buttons.Objects)-1].(*widget.Button)
	pk.m.check = pk.addChosen
	pk.m.Resize(fyne.NewSize(460, 560))
	pk.showCount()
	return pk
}

// fill shows the apps found.
func (pk *appPicker) fill(apps []platform.InstalledApp, err error) {
	if err != nil {
		pk.loaded = true
		pk.status.SetText("The installed apps couldn't be read: " + err.Error())
		return
	}
	pk.all, pk.loaded = apps, true
	pk.applyFilter()
}

func (pk *appPicker) applyFilter() {
	q := strings.ToLower(strings.TrimSpace(pk.filter.Text))
	pk.shown = pk.shown[:0:0]
	for _, a := range pk.all {
		if q == "" || strings.Contains(strings.ToLower(a.Name), q) || strings.Contains(a.Exe, q) {
			pk.shown = append(pk.shown, a)
		}
	}
	pk.list.Refresh()
	pk.showCount()
}

func (pk *appPicker) newRow() fyne.CanvasObject {
	check := widget.NewCheck("", nil)
	name := widget.NewLabel("")
	name.Truncation = fyne.TextTruncateEllipsis
	exe := widget.NewLabel("")
	exe.Importance = widget.LowImportance
	return container.NewBorder(nil, nil, check, exe, name)
}

func (pk *appPicker) fillRow(i widget.ListItemID, o fyne.CanvasObject) {
	if i >= len(pk.shown) {
		return
	}
	a := pk.shown[i]
	row := o.(*fyne.Container)
	name, check, exe := row.Objects[0].(*widget.Label), row.Objects[1].(*widget.Check), row.Objects[2].(*widget.Label)
	name.SetText(a.Name)
	check.OnChanged = nil
	check.SetChecked(pk.have[a.Exe] || pk.chosen[a.Exe])
	if pk.have[a.Exe] {
		check.Disable()
		exe.SetText(a.Exe + " · in the list")
	} else {
		check.Enable()
		exe.SetText(a.Exe)
		check.OnChanged = func(on bool) {
			if on != pk.chosen[a.Exe] {
				pk.toggle(a.Exe)
			}
		}
	}
}

// toggle ticks or unticks the app exe (not one the list holds already).
func (pk *appPicker) toggle(exe string) {
	if pk.have[exe] {
		return
	}
	if pk.chosen[exe] {
		delete(pk.chosen, exe)
	} else {
		pk.chosen[exe] = true
	}
	pk.list.Refresh()
	pk.showCount()
}

// showCount says how many apps there are and are ticked, on the status
// line and the Add button.
func (pk *appPicker) showCount() {
	n := len(pk.chosen)
	switch {
	case !pk.loaded:
		// still looking
	case len(pk.all) == 0:
		pk.status.SetText("No installed apps found. Use Running apps… or Browse for a program… instead.")
	case len(pk.shown) == 0:
		pk.status.SetText("No app matches.")
	default:
		pk.status.SetText(fmt.Sprintf("%d %s · %d ticked", len(pk.shown), map[bool]string{true: "app", false: "apps"}[len(pk.shown) == 1], n))
	}
	pk.add.SetText("Add")
	if n > 0 {
		pk.add.SetText(fmt.Sprintf("Add %d %s", n, map[bool]string{true: "app", false: "apps"}[n == 1]))
	}
	enable(pk.add, n > 0)
}

// addChosen adds the ticked apps to the list being edited, in the order
// shown; the list still has to be saved.
func (pk *appPicker) addChosen() error {
	n := 0
	for _, a := range pk.all {
		if !pk.chosen[a.Exe] {
			continue
		}
		if err := pk.p.addRule(model.BlockRule{Kind: model.RuleExeName, Value: a.Exe}); err != nil {
			return err
		}
		n++
	}
	if n > 0 {
		pk.p.u.toast.note(fmt.Sprintf("Added %d %s to the list: save it to keep them.", n, map[bool]string{true: "program", false: "programs"}[n == 1]))
	}
	return nil
}
