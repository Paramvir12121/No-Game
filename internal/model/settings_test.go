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
		{LevelPassword, 0, false, true, 0, 0, true},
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

// Blocking's No restriction, before Password only took its place, is
// Password only with a password set, else Custom asking nothing, as it
// did. The timer's level is checked, and its countdown kept in range.
func TestLevelNoneMovesOn(t *testing.T) {
	s := DefaultSettings()
	s.ProtectionLevel, s.ChallengeLen, s.ProtectLeadMin, s.CoolOffMin, s.StrictCoolOffMin, s.LimitsNextDay = LevelNone, 0, 0, 0, 0, false
	s.Sanitize()
	if s.ProtectionLevel != LevelCustom || s.UnlockWait() != 0 || s.RequirePassword || s.ProtectLeadMin != 0 {
		t.Errorf("no password: %+v", s)
	}
	s = DefaultSettings()
	s.ProtectionLevel, s.Password = LevelNone, "1234"
	s.Sanitize()
	if s.ProtectionLevel != LevelPassword || !s.RequirePassword || s.UnlockWait() != 0 || s.ChallengeLen != 0 {
		t.Errorf("a password: %+v", s)
	}
	s = DefaultSettings()
	s.TimerLevel, s.TimerWaitSec = "custom", 1
	s.Sanitize()
	if s.TimerLevel != LevelNone || s.TimerWaitSec != 30 || s.TimerUnlockWait() != 0 {
		t.Errorf("timer %q, %d s", s.TimerLevel, s.TimerWaitSec)
	}
	s.TimerLevel, s.TimerWaitSec = LevelWait, 45
	if s.TimerUnlockWait() != 45*time.Second {
		t.Errorf("timer countdown %v", s.TimerUnlockWait())
	}
}

// Scale is 50–200 % in steps of 25; anything else (settings from before
// it, or out of range) is the standard 150 %.
func TestUIScaleRange(t *testing.T) {
	for in, want := range map[int]int{0: 150, 50: 50, 75: 75, 125: 125, 200: 200, 225: 150, 40: 150, 110: 150} {
		st := DefaultSettings()
		st.UIScale = in
		st.Sanitize()
		if st.UIScale != want {
			t.Errorf("%d: %d, want %d", in, st.UIScale, want)
		}
	}
}

// Corners is 0–200 % in steps of 25 (0: square); anything else is 100 %.
func TestCornersRange(t *testing.T) {
	for in, want := range map[int]int{0: 0, 25: 25, 100: 100, 200: 200, 225: 100, -25: 100, 110: 100} {
		st := DefaultSettings()
		st.Corners = in
		st.Sanitize()
		if st.Corners != want {
			t.Errorf("%d: %d, want %d", in, st.Corners, want)
		}
	}
}

// Settings from before half minutes keep their earn rate: the minutes
// become seconds, and the seconds go to the nearest half minute.
func TestFlowEarnFromMinutes(t *testing.T) {
	s := DefaultSettings()
	s.FlowEarnEveryMin, s.FlowEarnEverySec = 7, 0
	s.Sanitize()
	if s.FlowEarnEverySec != 420 {
		t.Fatalf("from minutes: %d", s.FlowEarnEverySec)
	}
	s.FlowEarnEverySec = 200
	s.Sanitize()
	if s.FlowEarnEverySec != 210 {
		t.Fatalf("to half minutes: %d", s.FlowEarnEverySec)
	}
	s.FlowEarnEverySec = 9000
	s.Sanitize()
	if s.FlowEarnEverySec != FlowEarnMaxSec {
		t.Fatalf("too long: %d", s.FlowEarnEverySec)
	}
}

// Settings from before IBM Plex Sans, saved with Inter ("inter"), take the
// app's font now; the other fonts stay as chosen.
func TestFontFromBeforePlex(t *testing.T) {
	for in, want := range map[string]string{"inter": FontPlex, "": FontPlex, FontAtkinson: FontAtkinson, FontSystem: FontSystem} {
		st := DefaultSettings()
		st.Font = in
		st.Sanitize()
		if st.Font != want {
			t.Errorf("%q: %q, want %q", in, st.Font, want)
		}
	}
}
