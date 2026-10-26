package model

import (
	"testing"
	"time"
)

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

// Each level sets what it does (Wait leaves the password to its tick);
// Custom leaves the settings as they are, and settings set as a level
// does fit it.
func TestLevels(t *testing.T) {
	base := DefaultSettings()
	base.Password, base.RequirePassword = "1234", true
	base.ChallengeLen, base.RequireReason, base.ProtectLeadMin = 12, true, 5
	for _, c := range []struct {
		level        string
		chars        int
		reason, pw   bool
		lead         int
		wait         time.Duration
		fitsStrictly bool
	}{
		{LevelNone, 0, false, false, 0, 0, true},
		{LevelWait, 0, false, true, 60, 30 * time.Second, true},
		{LevelStrict, StrictChallengeLen, false, true, 60, 0, true},
		{LevelCustom, 12, true, true, 5, 30 * time.Second, false},
	} {
		s := base
		s.ProtectionLevel = c.level
		s.Sanitize()
		if s.ChallengeLen != c.chars || s.RequireReason != c.reason || s.RequirePassword != c.pw || s.ProtectLeadMin != c.lead || s.UnlockWait() != c.wait {
			t.Errorf("%s: %+v", c.level, s)
		}
		if c.fitsStrictly && !s.Fits(c.level) {
			t.Errorf("%s doesn't fit itself", c.level)
		}
	}
	s := base
	s.ProtectionLevel, s.WaitSec = LevelWait, 2
	s.Sanitize()
	if s.WaitSec != 30 {
		t.Errorf("a 2 s countdown at Wait: %d", s.WaitSec)
	}
	s.ProtectionLevel, s.WaitSec = LevelCustom, 0
	s.Sanitize()
	if s.UnlockWait() != 0 {
		t.Error("Custom with no countdown")
	}
	s.ProtectionLevel = "hard"
	s.Sanitize()
	if s.ProtectionLevel != LevelCustom {
		t.Errorf("an unknown level: %q", s.ProtectionLevel)
	}
}
