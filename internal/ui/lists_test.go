package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/assets"
	"nogame/internal/app"
	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
)

// A rule that can't block anything says why under it in the editor, and its
// list is marked in the side list; it is still saved. A full path with *
// is added as a pattern.
func TestRuleWarningsInTheListEditor(t *testing.T) {
	// A Windows folder holding notepad.exe, as on any Windows PC.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "System32"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "System32", "notepad.exe"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SystemRoot", root)
	u := newTestUI(t)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageLists)
	p := u.lists
	warnings := func() []string {
		var out []string
		for _, l := range deepFind[*widget.Label](p.progBox) {
			if l.Importance == widget.WarningImportance {
				out = append(out, l.Text)
			}
		}
		return out
	}
	marked := func() int {
		n := 0
		for _, ic := range deepFind[*widget.Icon](p.sideList) {
			if ic.Visible() && ic.Resource != nil && ic.Resource.Name() == theme.WarningIcon().Name() {
				n++
			}
		}
		return n
	}
	if w := warnings(); len(w) != 0 || marked() != 0 {
		t.Fatalf("the seeded list has nothing to warn about: %q, %d marked", w, marked())
	}
	if err := p.addRule(model.BlockRule{Kind: model.RuleExeName, Value: "notepad.exe"}); err != nil {
		t.Fatal(err)
	}
	if w := warnings(); len(w) != 1 || !strings.Contains(w[0], "notepad.exe is a Windows program") {
		t.Fatalf("warnings %q", w)
	}
	if err := p.addRule(model.BlockRule{Kind: model.RuleExePath, Value: `"C:\Games\*"`}); err != nil {
		t.Fatal(err)
	}
	if r := p.rules[len(p.rules)-1]; r.Kind != model.RuleGlob || r.Value != `C:\Games\*` {
		t.Fatalf("added %+v, not a pattern", r)
	}
	if w := warnings(); len(w) != 1 {
		t.Fatalf("the pattern works; warnings %q", w)
	}
	p.save()
	if dialogShown(u) != nil || p.dirty {
		t.Fatal("saved without asking anything")
	}
	p.refresh()
	if l, _ := u.svc.BlockList(p.selected); !strings.Contains(strings.ToLower(ruleValues(l)), "notepad.exe") {
		t.Fatalf("the rule is saved anyway: %+v", l.Rules)
	}
	if marked() != 1 {
		t.Fatalf("the list is marked in the side list: %d", marked())
	}
}

func ruleValues(l model.BlockList) string {
	var out []string
	for _, r := range l.Rules {
		out = append(out, r.Value)
	}
	return strings.Join(out, ",")
}

// The Block page shows a list's contents first and what it is doing now:
// its card says it is blocking, the editor says until when and what taking
// items off would take, and both follow as the block ends. Rows name known
// apps, with a ✕ while the pointer is on them.
func TestBlockPageShowsWhatAListIsDoing(t *testing.T) {
	a := test.NewTempApp(t)
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Date(2026, 10, 6, 10, 15, 0, 0, time.Local)
	relaxProtection(t, st)
	svc, err := app.New(app.Options{Store: st, Controller: platform.NewFake(), DataDir: t.TempDir(), Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	testLook(t, svc)
	set := svc.Settings()
	set.Password, set.RequirePassword, set.CoolOffMin = "1234", true, 15
	if err := svc.SaveSettings(set, ""); err != nil {
		t.Fatal(err)
	}
	var games model.BlockList
	for _, l := range svc.BlockLists() {
		if l.Name == "Games" {
			games = l
		}
	}
	if _, err := svc.SaveSchedule(model.Schedule{Title: "Study", DaysMask: model.AllDays, StartMin: 10 * 60, EndMin: 11 * 60,
		BlockListID: games.ID, Enabled: true}, ""); err != nil {
		t.Fatal(err)
	}
	u := New(a, svc, assets.Icon, "test", nil)
	u.Show()
	u.w.Resize(fyne.NewSize(1100, 760))
	u.showPage(pageLists)
	p := u.lists

	if p.statusHead.Text != "Blocking until 11:00" || !p.statusHeadAt.Visible() || p.statusNow.Text != "Study until 11:00." ||
		!strings.Contains(p.statusChange.Text, "needs an unlock, then waits 15 min") {
		t.Fatalf("status %q / %q", p.statusNow.Text, p.statusChange.Text)
	}
	card := func() *listCard {
		for _, c := range deepFind[*listCard](p.sideList) {
			if c.name.text == "Games" {
				return c
			}
		}
		t.Fatal("no card for Games")
		return nil
	}
	c := card()
	programs, _ := ruleCounts(games.Rules)
	if !c.state.obj.Visible() || c.state.txt.Text != "Blocking now" || c.holds.text != fmt.Sprintf("%d programs", programs) ||
		!strings.HasPrefix(c.where.text, "Used by Study") {
		t.Fatalf("card: %q, %q, %q (%v)", c.state.txt.Text, c.holds.text, c.where.text, c.state.obj.Visible())
	}
	if p.progAdd.Items[0].Open || !p.siteAdd.Items[0].Open {
		t.Fatal("the ways to add are folded away for programs (it has some), open for websites (none)")
	}
	// Opened by hand, they stay open as the list is saved and loaded again.
	p.progAdd.Open(0)
	test.Tap(p.quick["youtube.com"])
	p.save()
	u.onEvent(app.Event{Kind: app.EvLists}) // as saving tells the UI
	if !p.progAdd.Items[0].Open || !p.siteAdd.Items[0].Open || p.saveBtn.dirty {
		t.Fatal("saving the list folded the ways to add away")
	}

	// Rows name the apps the quick-add buttons know, over their files.
	var steam *ruleRow
	for _, r := range deepFind[*ruleRow](p.progBox) {
		texts := deepFind[*lineText](r)
		if len(texts) == 2 && texts[0].text == "Steam" && texts[1].text == "steam.exe" {
			steam = r
		}
	}
	if steam == nil {
		t.Fatal("no row for Steam over steam.exe")
	}
	if steam.x.shown() {
		t.Fatal("the ✕ shows only while the pointer is on the row")
	}
	steam.MouseIn(nil)
	steam.MouseOut()
	steam.x.MouseIn(nil) // onto the ✕: it stays
	if !steam.x.shown() {
		t.Fatal("the ✕ stays while the pointer is on it")
	}
	steam.x.MouseOut()

	// The block ends: the card and the editor follow. Focus sessions block
	// Games, so taking items off it still takes the unlock.
	now = now.Add(time.Hour)
	u.onEvent(app.Event{Kind: app.EvPolicy})
	if p.statusNow.Text != "Not blocking now." || p.statusHeadAt.Visible() ||
		p.statusChange.Text != "Focus sessions block this list: saving adds items at once; taking items off needs an unlock." || card().state.obj.Visible() {
		t.Fatalf("after the block: %q / %q", p.statusNow.Text, p.statusChange.Text)
	}
	// Time passing alone, with no event, shows too: the next day's block.
	now = now.Add(23*time.Hour - 10*time.Minute)
	u.everyMinute()
	if p.statusNow.Text != "Study until 11:00." || !card().state.obj.Visible() {
		t.Fatalf("the next day: %q", p.statusNow.Text)
	}
}
