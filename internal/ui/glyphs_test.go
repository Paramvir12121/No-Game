package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/image/font/sfnt"

	"fyne.io/fyne/v2"
)

// uiRunes are the characters beyond ASCII in the app's text (the string
// literals of this package, tests aside).
func uiRunes(t *testing.T) []rune {
	t.Helper()
	files, _ := filepath.Glob("*.go")
	seen := map[rune]bool{}
	fs := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, err := strconv.Unquote(lit.Value); err == nil {
					for _, r := range s {
						if r > 0x7f {
							seen[r] = true
						}
					}
				}
			}
			return true
		})
	}
	var out []rune
	for r := range seen {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Every character the app's text uses is in each app font No-Game ships,
// in every style: a missing one is drawn from Fyne's fallbacks, and with
// its symbol font the space after it showed as "�" ("45 →� 30").
func TestAppFontsHaveEveryCharacterTheTextUses(t *testing.T) {
	runes := uiRunes(t)
	if len(runes) == 0 {
		t.Fatal("no characters found")
	}
	for name, set := range map[string]fontSet{"IBM Plex Sans": sansFonts, "Atkinson Hyperlegible": atkinsonFonts} {
		for style, res := range map[string]fyne.Resource{"regular": set.regular, "bold": set.bold, "italic": set.italic, "bold italic": set.boldItalic} {
			f, err := sfnt.Parse(res.Content())
			if err != nil {
				t.Fatal(err)
			}
			var buf sfnt.Buffer
			var missing []string
			for _, r := range runes {
				if i, err := f.GlyphIndex(&buf, r); err != nil || i == 0 {
					missing = append(missing, string(r)+" U+"+strings.ToUpper(strconv.FormatInt(int64(r), 16)))
				}
			}
			if len(missing) > 0 {
				t.Errorf("%s %s lacks %s", name, style, strings.Join(missing, ", "))
			}
		}
	}
}
