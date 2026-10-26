package model

import (
	"slices"

	"nogame/internal/colors"
)

// DefaultAccent is the UI's own colour, a soft violet (AccentColor).
const DefaultAccent = "#7653bf"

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
	FocusTakesTopTask bool   `json:"focus_takes_top_task"` // focus started with no task works on the top one of Home's list
	NextTaskOnDone    bool   `json:"next_task_on_done"`    // ticking off the timer's task moves it on to the next one
	FocusBlockListID  int64  `json:"focus_block_list_id"`  // 0 = no blocking during focus
	FocusAction       Action `json:"focus_action"`
	BlockDuringBreaks bool   `json:"block_during_breaks"`
	Sound             bool   `json:"sound"`
	// Volumes in percent: of everything, then of the timer's chimes, the
	// music and the ambient sounds within it.
	VolumeMaster int `json:"volume_master"`
	VolumeChimes int `json:"volume_chimes"`
	VolumeMusic  int `json:"volume_music"`
	VolumeSounds int `json:"volume_sounds"`
	// MusicWithTimer lets the timer play and pause the music player, as
	// MusicWhen says.
	MusicWithTimer bool   `json:"music_with_timer"`
	MusicWhen      string `json:"music_when"`
	// VideoWithTimer lets the timer play and pause a background video, as
	// VideoWhen says.
	VideoWithTimer bool   `json:"video_with_timer"`
	VideoWhen      string `json:"video_when"`
	// TimerMode is the timer on Home: Pomodoro, or Flow (focus counts up
	// and earns break time). ScheduleTimer is the one schedule blocks start.
	TimerMode     string `json:"timer_mode"`
	ScheduleTimer string `json:"schedule_timer"`

	// Flow
	FlowMaxFocusMin  int `json:"flow_max_focus_min"`  // a focus session ends here
	FlowMaxBreakMin  int `json:"flow_max_break_min"`  // the most short break time that can be saved up
	FlowEarnEveryMin int `json:"flow_earn_every_min"` // 1 min of break per this much focus
	FlowMinFocusMin  int `json:"flow_min_focus_min"`  // focus in a session before a break can be taken
	FlowLongBreakMin int `json:"flow_long_break_min"`
	FlowLongAfterMin int `json:"flow_long_after_min"` // focus that unlocks the long break
	FlowKeepHours    int `json:"flow_keep_hours"`     // break time not taken is lost after this
	FlowAwayMin      int `json:"flow_away_min"`       // pause a session when away this long; 0 = never
	// FlowChangeWaitSec is how long a change to Flow's timer counts down
	// before it can be made (0: at once). It is the only check on it.
	FlowChangeWaitSec int `json:"flow_change_wait_sec"`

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

	// How hard loosening is. For now these are changed freely in Settings,
	// to try them out.
	ProtectLeadMin   int  `json:"protect_lead_min"`    // a block is protected this long before it starts
	CoolOffMin       int  `json:"cool_off_min"`        // weakening a protected block waits this long
	StrictCoolOffMin int  `json:"strict_cool_off_min"` // weakening a strict block, or the protection itself, waits this long
	LimitsNextDay    bool `json:"limits_next_day"`     // looser limits (pauses, breaks) apply from the next day
	ChallengeLen     int  `json:"challenge_len"`       // characters typed to unlock; 0 = none
	ChallengeMaxLen  int  `json:"challenge_max_len"`   // the most, however often unlocked
	RequireReason    bool `json:"require_reason"`      // unlocking asks why
	ReasonMinWords   int  `json:"reason_min_words"`
	ClockGuard       bool `json:"clock_guard"` // changing Windows' clock doesn't end blocks or give pauses back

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
	PollSeconds  int      `json:"poll_seconds"`
	CheckUpdates bool     `json:"check_updates"`

	// Appearance
	// The colour of buttons, highlights and selection, which also tints
	// the panels and the built-in background: #rrggbb.
	AccentColor     string `json:"accent_color"`
	BackgroundImage string `json:"background_image"` // file in the data dir; "" = built-in gradient

	// The accent colour changes to match the background each time the
	// background changes (as Match background does).
	AccentFollowsBackground bool `json:"accent_follows_background"`

	// Images used before, newest first (the current one included), to
	// pick again in Settings: up to MaxRecentBackgrounds.
	RecentBackgrounds []string `json:"recent_backgrounds"`
	BackgroundVideo   string   `json:"background_video"` // file in the data dir; "" = none
	BackgroundShow    string   `json:"background_show"`  // BackgroundShowImage or BackgroundShowVideo
	VideoOnBattery    bool     `json:"video_on_battery"` // a background video plays on battery too
	VideoQuality      string   `json:"video_quality"`    // VideoQualitySaver, VideoQualityBalanced or VideoQualityHigh
	VideoHardware     bool     `json:"video_hardware"`   // a background video is decoded on the graphics card where it can be
	BackgroundDim     int      `json:"background_dim"`   // 0–80 % darkening so text stays readable
	GlassBlur         bool     `json:"glass_blur"`       // frosted-glass panels
	Clock12h          bool     `json:"clock_12h"`        // dashboard clock shows 3:04 PM instead of 15:04
	ClockSize         int      `json:"clock_size"`       // dashboard clock scale in %: 75, 100 or 130
}

// The timers (TimerMode, ScheduleTimer).
const (
	TimerPomodoro = "pomodoro"
	TimerFlow     = "flow"
)

// When the timer plays music (MusicWhen).
const (
	MusicWhenFocus       = "focus"        // while a focus session runs
	MusicWhenFocusBreaks = "focus_breaks" // while the timer runs, breaks included
	MusicWhenAlways      = "always"       // the timer starts it; it plays on when the timer stops
)

// How much a background video may take (VideoQuality): the size and rate
// of the frames shown.
const (
	VideoQualitySaver    = "saver"    // 960×540, 24 frames a second
	VideoQualityBalanced = "balanced" // 1280×720, 30 frames a second
	VideoQualityHigh     = "high"     // 1920×1080, 60 frames a second
)

// When the timer plays a background video (VideoWhen).
const (
	VideoWhenNotFocus    = "not_focus"    // still during focus sessions; moving on breaks and when idle
	VideoWhenFocus       = "focus"        // only while a focus session runs
	VideoWhenFocusBreaks = "focus_breaks" // while the timer runs, breaks included
)

// What the background shows (BackgroundShow).
const (
	BackgroundShowImage = "image" // the image, or the built-in gradient
	BackgroundShowVideo = "video"
)

// MaxRecentBackgrounds is how many images used before are kept to pick
// again.
const MaxRecentBackgrounds = 16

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
		VolumeMaster:        50,
		VolumeChimes:        100,
		VolumeMusic:         100,
		VolumeSounds:        100,
		MusicWhen:           MusicWhenFocus,
		VideoWithTimer:      true,
		VideoWhen:           VideoWhenNotFocus,
		BackgroundShow:      BackgroundShowImage,
		TimerMode:           TimerPomodoro,
		ScheduleTimer:       TimerPomodoro,
		FlowMaxFocusMin:     120,
		FlowMaxBreakMin:     20,
		FlowEarnEveryMin:    5,
		FlowMinFocusMin:     10,
		FlowLongBreakMin:    15,
		FlowLongAfterMin:    90,
		FlowKeepHours:       12,
		FlowAwayMin:         15,
		FlowChangeWaitSec:   10,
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
		AccentColor:         DefaultAccent,
		ProtectLeadMin:      60,
		CoolOffMin:          15,
		StrictCoolOffMin:    24 * 60,
		LimitsNextDay:       true,
		ChallengeLen:        30,
		ChallengeMaxLen:     100,
		RequireReason:       true,
		ReasonMinWords:      3,
		ClockGuard:          true,
		BackgroundDim:       25,
		GlassBlur:           true,
		ClockSize:           ClockMedium,
		PollSeconds:         1,
		CheckUpdates:        true,

		AccentFollowsBackground: true,
		VideoQuality:            VideoQualityBalanced,
		VideoHardware:           true,
		FocusTakesTopTask:       true,
		NextTaskOnDone:          true,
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
	clamp(&s.VolumeMaster, 0, 100, d.VolumeMaster)
	clamp(&s.VolumeChimes, 0, 100, d.VolumeChimes)
	clamp(&s.VolumeMusic, 0, 100, d.VolumeMusic)
	clamp(&s.VolumeSounds, 0, 100, d.VolumeSounds)
	clamp(&s.ShortBreakMin, 1, 60, d.ShortBreakMin)
	clamp(&s.LongBreakMin, 1, 120, d.LongBreakMin)
	clamp(&s.LongBreakEvery, 1, 12, d.LongBreakEvery)
	clamp(&s.FlowMaxFocusMin, 5, 480, d.FlowMaxFocusMin)
	clamp(&s.FlowMaxBreakMin, 1, 120, d.FlowMaxBreakMin)
	clamp(&s.FlowEarnEveryMin, 1, 60, d.FlowEarnEveryMin)
	clamp(&s.FlowMinFocusMin, 0, 120, d.FlowMinFocusMin)
	clamp(&s.FlowLongBreakMin, 1, 120, d.FlowLongBreakMin)
	clamp(&s.FlowLongAfterMin, 5, 24*60, d.FlowLongAfterMin)
	clamp(&s.FlowKeepHours, 1, 48, d.FlowKeepHours)
	clamp(&s.FlowAwayMin, 0, 120, d.FlowAwayMin)
	clamp(&s.FlowChangeWaitSec, 0, FlowChangeWaitMax, d.FlowChangeWaitSec)
	if s.TimerMode != TimerFlow {
		s.TimerMode = TimerPomodoro
	}
	if s.ScheduleTimer != TimerFlow {
		s.ScheduleTimer = TimerPomodoro
	}
	clamp(&s.DailyGoalMin, 0, 24*60, d.DailyGoalMin)
	clamp(&s.StreakMinMin, 1, 24*60, d.StreakMinMin)
	clamp(&s.MaxOverrideMin, 1, 24*60, d.MaxOverrideMin)
	clamp(&s.DailyOverrideBudget, 0, 100, d.DailyOverrideBudget)
	clamp(&s.IdleMin, 1, 60, d.IdleMin)
	clamp(&s.PollSeconds, 1, 10, d.PollSeconds)
	clamp(&s.BackgroundDim, 0, 80, d.BackgroundDim)
	clamp(&s.ProtectLeadMin, 0, 24*60, d.ProtectLeadMin)
	clamp(&s.CoolOffMin, 0, 24*60, d.CoolOffMin)
	clamp(&s.StrictCoolOffMin, 0, 7*24*60, d.StrictCoolOffMin)
	clamp(&s.ChallengeLen, 0, 200, d.ChallengeLen)
	clamp(&s.ChallengeMaxLen, 0, 300, d.ChallengeMaxLen) // below ChallengeLen, that is the length
	clamp(&s.ReasonMinWords, 1, 20, d.ReasonMinWords)
	if s.ClockSize != ClockSmall && s.ClockSize != ClockLarge {
		s.ClockSize = ClockMedium
	}
	if !s.FocusAction.Valid() {
		s.FocusAction = d.FocusAction
	}
	switch s.VideoWhen {
	case VideoWhenNotFocus, VideoWhenFocus, VideoWhenFocusBreaks:
	default:
		s.VideoWhen = VideoWhenNotFocus
	}
	switch s.VideoQuality {
	case VideoQualitySaver, VideoQualityBalanced, VideoQualityHigh:
	default:
		s.VideoQuality = VideoQualityBalanced
	}
	if s.BackgroundShow != BackgroundShowVideo || s.BackgroundVideo == "" {
		s.BackgroundShow = BackgroundShowImage
	}
	var recent []string
	for _, p := range s.RecentBackgrounds {
		if p != "" && !slices.Contains(recent, p) && len(recent) < MaxRecentBackgrounds {
			recent = append(recent, p)
		}
	}
	s.RecentBackgrounds = recent
	switch s.MusicWhen {
	case MusicWhenFocus, MusicWhenFocusBreaks, MusicWhenAlways:
	default:
		s.MusicWhen = MusicWhenFocus
	}
	if c, ok := colors.Normalize(s.AccentColor); ok {
		s.AccentColor = c
	} else {
		s.AccentColor = DefaultAccent
	}
}

// FlowChangeWaitMax is the longest wait before a Flow change: 2 minutes.
const FlowChangeWaitMax = 120

// FlowChanged reports whether a and b set Flow's timer differently.
func FlowChanged(a, b Settings) bool {
	return a.FlowMaxFocusMin != b.FlowMaxFocusMin || a.FlowMaxBreakMin != b.FlowMaxBreakMin ||
		a.FlowEarnEveryMin != b.FlowEarnEveryMin || a.FlowMinFocusMin != b.FlowMinFocusMin ||
		a.FlowLongBreakMin != b.FlowLongBreakMin || a.FlowLongAfterMin != b.FlowLongAfterMin ||
		a.FlowKeepHours != b.FlowKeepHours || a.FlowAwayMin != b.FlowAwayMin
}
