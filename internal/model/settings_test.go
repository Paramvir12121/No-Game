package model

import "testing"

func TestSanitizeAccent(t *testing.T) {
	for in, want := range map[string]string{
		"": DefaultAccent, "purple": DefaultAccent, "#12345": DefaultAccent,
		"#ABC": "#aabbcc", "0e7c7b": "#0e7c7b",
	} {
		s := DefaultSettings()
		s.AccentColor = in
		s.Sanitize()
		if s.AccentColor != want {
			t.Errorf("%q: %q, want %q", in, s.AccentColor, want)
		}
	}
}
