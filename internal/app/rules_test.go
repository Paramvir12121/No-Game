package app

import (
	"testing"

	"nogame/internal/model"
)

// A full path with * or ? (which matches nothing) is saved as a pattern,
// without the quotes "Copy as path" adds. One saved that way before counts
// as the same rule, so saving its list isn't taken for removing it.
func TestFullPathWithWildcardIsSavedAsAPattern(t *testing.T) {
	e := newEnv(t)
	protect(t, e)
	l, err := e.st.SaveBlockList(model.BlockList{Name: "Old", Rules: []model.BlockRule{{Kind: model.RuleExePath, Value: `C:\Games\*`}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.s.reload(); err != nil {
		t.Fatal(err)
	}
	if err := e.s.StartManualFocus(l.ID, 60, model.ActionTerminate, false); err != nil {
		t.Fatal(err)
	}
	l, _ = e.s.BlockList(l.ID)
	l.Rules = append(l.Rules, model.BlockRule{Kind: model.RuleExePath, Value: `"D:\Games\game?.exe"`})
	got, err := e.s.SaveBlockList(l, "")
	if err != nil {
		t.Fatalf("no rule removed, so no password: %v", err)
	}
	if len(got.Rules) != 2 || got.Rules[0].Kind != model.RuleGlob || got.Rules[1].Kind != model.RuleGlob || got.Rules[1].Value != `D:\Games\game?.exe` {
		t.Fatalf("rules %+v", got.Rules)
	}
	if d, ok := e.s.Policy().Match("witcher.exe", `C:\Games\Witcher\witcher.exe`); !ok || d.Source.Kind != model.SourceManual {
		t.Fatal("the pattern blocks the folder")
	}
}
