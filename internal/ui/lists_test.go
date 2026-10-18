package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"nogame/internal/model"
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
	if u.w.Canvas().Overlays().Top() != nil || p.dirty {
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
