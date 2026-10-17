package model

// Theme choices for the UI.
const (
	ThemeSystem = "system"
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Settings are the user preferences. They are stored as one JSON document,
// so fields added later fall back to the defaults below.
type Settings struct {
	// Pomodoro
	FocusMin          int    `json:"focus_min"`
	ShortBreakMin     int    `json:"short_break_min"`
	LongBreakMin      int    `json:"long_break_min"`
	LongBreakEvery    int    `json:"long_break_every"`
	AutoStartBreaks   bool   `json:"auto_start_breaks"`
	AutoStartFocus    bool   `json:"auto_start_focus"`
	FocusBlockListID  int64  `json:"focus_block_list_id"` // 0 = no blocking during focus
	FocusAction       Action `json:"focus_action"`
	BlockDuringBreaks bool   `json:"block_during_breaks"`
	Sound             bool   `json:"sound"`
	// MusicWithTimer lets the timer play and pause the music player, as
	// MusicWhen says.
	MusicWithTimer bool   `json:"music_with_timer"`
	MusicWhen      string `json:"music_when"`

	// Goals
	DailyGoalMin int `json:"daily_goal_min"`
	StreakMinMin int `json:"streak_min_min"` // minutes of focus that count a day toward the streak

	// Protection. The password is kept in plain text on purpose: the app is
	// local only and the password is friction, not security.
	Password            string `json:"password"`
	RequirePassword     bool   `json:"require_password"`
	AllowOverrides      bool   `json:"allow_overrides"`
	MaxOverrideMin      int    `json:"max_override_min"`
	DailyOverrideBudget int    `json:"daily_override_budget"` // 0 = unlimited

	// System
	Autostart     bool `json:"autostart"`
	Watchdog      bool `json:"watchdog"`
	TrackActivity bool `json:"track_activity"`
	IdleMin       int  `json:"idle_min"`
	// Websites: the site in the foreground browser window is recorded too
	// (the site only). Private and incognito windows are skipped, and
	// NeverSites are never recorded.
	TrackSites   bool     `json:"track_sites"`
	SkipPrivate  bool     `json:"skip_private"`
	CountPrivate bool     `json:"count_private"` // private windows still count as browser time
	NeverSites   []string `json:"never_sites"`
	Theme        string   `json:"theme"`
	PollSeconds  int      `json:"poll_seconds"`
	CheckUpdates bool     `json:"check_updates"`

	// Appearance
	BackgroundImage string `json:"background_image"` // file in the data dir; "" = built-in gradient
	BackgroundDim   int    `json:"background_dim"`   // 0–80 % darkening so text stays readable
	GlassBlur       bool   `json:"glass_blur"`       // frosted-glass panels
	Clock12h        bool   `json:"clock_12h"`        // dashboard clock shows 3:04 PM instead of 15:04
	ClockSize       int    `json:"clock_size"`       // dashboard clock scale in %: 75, 100 or 130
}

// When the timer plays music (MusicWhen).
const (
	MusicWhenFocus       = "focus"        // while a focus session runs
	MusicWhenFocusBreaks = "focus_breaks" // while the timer runs, breaks included
	MusicWhenAlways      = "always"       // the timer starts it; it plays on when the timer stops
)

// Dashboard clock sizes (percent of the default).
const (
	ClockSmall  = 75
	ClockMedium = 100
	ClockLarge  = 130
)

// DefaultSettings returns the settings used on first run.
func DefaultSettings() Settings {
	return Settings{
		FocusMin:            25,
		ShortBreakMin:       5,
		LongBreakMin:        15,
		LongBreakEvery:      4,
		AutoStartBreaks:     true,
		AutoStartFocus:      false,
		FocusAction:         ActionTerminate,
		Sound:               true,
		MusicWhen:           MusicWhenFocus,
		DailyGoalMin:        120,
		StreakMinMin:        25,
		AllowOverrides:      true,
		MaxOverrideMin:      30,
		DailyOverrideBudget: 3,
		Autostart:           true,
		Watchdog:            true,
		TrackActivity:       true,
		IdleMin:             2,
		TrackSites:          true,
		SkipPrivate:         true,
		CountPrivate:        true,
		Theme:               ThemeSystem,
		BackgroundDim:       25,
		GlassBlur:           true,
		ClockSize:           ClockMedium,
		PollSeconds:         1,
		CheckUpdates:        true,
	}
}

// Sanitize clamps values into usable ranges.
func (s *Settings) Sanitize() {
	d := DefaultSettings()
	clamp := func(v *int, lo, hi, def int) {
		if *v < lo || *v > hi {
			*v = def
		}
	}
	clamp(&s.FocusMin, 1, 240, d.FocusMin)
	clamp(&s.ShortBreakMin, 1, 60, d.ShortBreakMin)
	clamp(&s.LongBreakMin, 1, 120, d.LongBreakMin)
	clamp(&s.LongBreakEvery, 1, 12, d.LongBreakEvery)
	clamp(&s.DailyGoalMin, 0, 24*60, d.DailyGoalMin)
	clamp(&s.StreakMinMin, 1, 24*60, d.StreakMinMin)
	clamp(&s.MaxOverrideMin, 1, 24*60, d.MaxOverrideMin)
	clamp(&s.DailyOverrideBudget, 0, 100, d.DailyOverrideBudget)
	clamp(&s.IdleMin, 1, 60, d.IdleMin)
	clamp(&s.PollSeconds, 1, 10, d.PollSeconds)
	clamp(&s.BackgroundDim, 0, 80, d.BackgroundDim)
	if s.ClockSize != ClockSmall && s.ClockSize != ClockLarge {
		s.ClockSize = ClockMedium
	}
	if !s.FocusAction.Valid() {
		s.FocusAction = d.FocusAction
	}
	switch s.MusicWhen {
	case MusicWhenFocus, MusicWhenFocusBreaks, MusicWhenAlways:
	default:
		s.MusicWhen = MusicWhenFocus
	}
	switch s.Theme {
	case ThemeSystem, ThemeLight, ThemeDark:
	default:
		s.Theme = ThemeSystem
	}
}
