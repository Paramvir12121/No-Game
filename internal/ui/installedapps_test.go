package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
	"nogame/internal/platform"
)

// Installed apps…: the apps found, searched; several ticked and added at
// once (to save with the list); one the list holds already shown ticked,
// and not added twice.
func TestPickInstalledApps(t *testing.T) {
	u := newTestUI(t)
	u.toast.after = func(time.Duration, func()) {}
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageLists)
	p := u.lists
	if !slices.ContainsFunc(p.rules, func(r model.BlockRule) bool { return r.Value == "steam.exe" }) {
		t.Fatal("setup: Games holds steam.exe")
	}
	pk := newAppPicker(p)
	pk.m.Show()
	if pk.status.Text != "Looking for installed apps…" || !pk.add.Disabled() {
		t.Fatalf("while looking: %q", pk.status.Text)
	}
	pk.fill([]platform.InstalledApp{
		{Name: "Discord", Exe: "discord.exe"}, {Name: "Google Chrome", Exe: "chrome.exe"},
		{Name: "Spotify", Exe: "spotify.exe"}, {Name: "Steam", Exe: "steam.exe"},
	}, nil)
	if pk.status.Text != "4 apps · 0 ticked" {
		t.Fatalf("found: %q", pk.status.Text)
	}
	pk.toggle("steam.exe")
	if len(pk.chosen) != 0 {
		t.Fatal("one in the list already can't be ticked again")
	}
	row := pk.newRow()
	pk.fillRow(3, row)
	if c := deepFind[*widget.Check](row)[0]; !c.Checked || !c.Disabled() {
		t.Fatal("Steam: ticked, as in the list")
	}
	pk.filter.SetText("SPOT")
	if len(pk.shown) != 1 || pk.shown[0].Exe != "spotify.exe" || pk.status.Text != "1 app · 0 ticked" {
		t.Fatalf("search: %v %q", pk.shown, pk.status.Text)
	}
	pk.list.Select(0) // a tap on the row ticks it
	pk.filter.SetText("")
	pk.fillRow(0, row)
	check := deepFind[*widget.Check](row)[0]
	check.SetChecked(true) // Discord's tick box
	if pk.add.Text != "Add 2 apps" || pk.add.Disabled() {
		t.Fatalf("button %q", pk.add.Text)
	}
	test.Tap(pk.add)
	var exes []string
	for _, r := range p.rules {
		exes = append(exes, r.Value)
	}
	if !slices.Contains(exes, "discord.exe") || !slices.Contains(exes, "spotify.exe") || slices.Contains(exes, "chrome.exe") ||
		!p.saveBtn.dirty || pk.m.pop.Visible() {
		t.Fatalf("added: %v (dirty %v)", exes, p.saveBtn.dirty)
	}
	if !strings.Contains(u.toast.noteMsg.Text, "Added 2 programs") {
		t.Fatalf("said: %q", u.toast.noteMsg.Text)
	}

	// Nothing found, or the Start Menu not read: said so.
	pk = newAppPicker(p)
	pk.fill(nil, nil)
	if !strings.Contains(pk.status.Text, "Running apps") {
		t.Fatalf("none: %q", pk.status.Text)
	}
	pk = newAppPicker(p)
	pk.fill(nil, errors.New("access denied"))
	if !strings.Contains(pk.status.Text, "access denied") {
		t.Fatalf("error: %q", pk.status.Text)
	}
}
