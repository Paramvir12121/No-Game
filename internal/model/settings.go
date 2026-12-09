package model

import (
	"slices"
	"strings"
	"time"

	"nogame/internal/colors"
)

// DefaultAccent is the UI's own colour, a soft violet (AccentColor).
const DefaultAccent = "#7653bf"

// Settings are the user preferences. They are stored as one JSON document,
// so fields added later fall back to the defaults below.
type Settings struct {
	// Pomodoro
	FocusMin          int  `json:"focus_min"`
	ShortBreakMin     int  `json:"short_break_min"`
	LongBreakMin      int  `json:"long_break_min"`
	LongBreakEvery    int  `json:"long_break_every"`
	AutoStartBreaks   bool `json:"auto_start_breaks"`
	AutoStartFocus    bool `json:"auto_start_focus"`
	FocusTakesTopTask bool `json:"focus_takes_top_task"` // focus started with no task works on the top one of Home's list
	NextTaskOnDone    bool `json:"next_task_on_done"`    // ticking off the timer's task moves it on to the next one
	// SubtasksCompleteTask: ticking a task's last open sub-task ticks the
	// task off too.
	SubtasksCompleteTask bool   `json:"subtasks_complete_task"`
	FocusBlockListID     int64  `json:"focus_block_list_id"` // 0 = no blocking during focus
	FocusAction          Action `json:"focus_action"`
	BlockDuringBreaks    bool   `json:"block_during_breaks"`
	// BlockBetweenSessions: after a break (not the long one, which ends a
	// set), focus blocking carries on until the next focus session starts
	// or the user chooses Done for now.
	BlockBetweenSessions bool `json:"block_between_sessions"`
	// BlockPage: when a blocked website is tried, a page saying why opens
	// in the browser (a blocked HTTPS site can't show one in its own tab).
	BlockPage bool `json:"block_page"`

	// The timer's notifications: the name they call the user by ("" for
	// none) and their tone (ToneCalm, ToneEncouraging or ToneMinimal).
	UserName   string `json:"user_name"`
	NotifyTone string `json:"notify_tone"`

	// Fonts: the app's text (FontPlex, FontAtkinson or FontSystem), and
	// the Notes' text ("" for the app's, FontAtkinson, FontSerif or
	// FontMono) at NotesTextSize points.
	Font          string `json:"font"`
	NotesFont     string `json:"notes_font"`
	NotesTextSize int    `json:"notes_text_size"`
	Sound         bool   `json:"sound"`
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
	FlowEarnEveryMin int `json:"flow_earn_every_min"` // before half minutes: FlowEarnEverySec's minutes
	// FlowEarnEverySec: 1 min of break per this much focus, in seconds,
	// in half minutes (3½ min: 210). Settings from before it have none:
	// Sanitize takes FlowEarnEveryMin's.
	FlowEarnEverySec int `json:"flow_earn_every_sec"`
	FlowMinFocusMin  int `json:"flow_min_focus_min"` // focus in a session before a break can be taken
	FlowLongBreakMin int `json:"flow_long_break_min"`
	FlowLongAfterMin int `json:"flow_long_after_min"` // focus that unlocks the long break
	FlowKeepHours    int `json:"flow_keep_hours"`     // break time not taken is lost after this
	FlowAwayMin      int `json:"flow_away_min"`       // pause a session when away this long; 0 = never
	// TimerLevel is how hard stopping or skipping a focus session, or
	// loosening the timer's settings (Flow's included), is: LevelNone,
	// LevelWait (a countdown of TimerWaitSec) or LevelStrict (characters
	// to type, TimerChallengeLen at first, at most TimerChallengeMaxLen).
	// It never asks for the password: that is blocking's.
	TimerLevel   string `json:"timer_level"`
	TimerWaitSec int    `json:"timer_wait_sec"`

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

	// ProtectionLevel is how hard loosening blocking is: a preset of the
	// settings below (and of RequirePassword), or LevelCustom for them as
	// set. LevelPassword, LevelWait or LevelStrict (never LevelNone).
	ProtectionLevel string `json:"protection_level"`
	// WaitSec counts down before an unlock can be confirmed: at LevelWait
	// (WaitSecMin–WaitSecMax), and at LevelCustom (0 = none).
	WaitSec int `json:"wait_sec"`

	// How hard loosening is, in detail (the levels set them).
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
	// Videos used before, newest first (the current one included), to
	// pick again in Settings: up to MaxRecentVideos.
	RecentVideos   []string `json:"recent_videos"`
	BackgroundShow string   `json:"background_show"`  // BackgroundShowImage or BackgroundShowVideo
	VideoOnBattery bool     `json:"video_on_battery"` // a background video plays on battery too
	VideoQuality   string   `json:"video_quality"`    // VideoQualitySaver, VideoQualityBalanced or VideoQualityHigh
	VideoHardware  bool     `json:"video_hardware"`   // a background video is decoded on the graphics card where it can be
	BackgroundDim  int      `json:"background_dim"`   // 0–80 % darkening so text stays readable
	GlassBlur      bool     `json:"glass_blur"`       // frosted-glass panels
	Clock12h       bool     `json:"clock_12h"`        // dashboard clock shows 3:04 PM instead of 15:04
	ClockSize      int      `json:"clock_size"`       // dashboard clock scale in %: 75, 100 or 130
	// UIScale is how big everything is, in % (Settings → Appearance), as
	// Windows' Scale: UIScaleMin to UIScaleMax in UIScaleStep steps.
	// UIScaleStd is No-Game's standard size.
	UIScale int `json:"ui_scale"`
	// Corners is how round the corners of panels, buttons and fields are,
	// in % of their designed roundness (Settings → Appearance): 0 square,
	// 100 as designed, up to CornersMax, in CornersStep steps.
	Corners int `json:"corners"`
}

// How hard loosening is (ProtectionLevel for blocking, TimerLevel for the
// timer).
const (
	LevelNone     = "none"     // No restriction (the timer's): loosening needs nothing
	LevelPassword = "password" // Password only (blocking's): the password, and nothing waits
	LevelWait     = "wait"     // a countdown before loosening, and (blocking) the password if asked
	LevelStrict   = "strict"   // characters to type and (blocking) the password
	LevelCustom   = "custom"   // blocking's settings as set one by one
)

// The characters the timer's Strict asks to type: this many at first,
// growing with each of its unlocks that day up to the most.
const (
	TimerChallengeLen    = 20
	TimerChallengeMaxLen = 50
)

// The characters LevelStrict asks to type: this many at first, growing
// with each unlock that day up to the most.
const (
	StrictChallengeLen    = 30
	StrictChallengeMaxLen = 100
)

// The countdown at LevelWait: 5 s to 5 min.
const (
	WaitSecMin = 5
	WaitSecMax = 300
)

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

// MaxRecentVideos is how many videos used before are kept to pick again
// (videos are big: fewer than images).
const MaxRecentVideos = 8

// Dashboard clock sizes (percent of the default).
const (
	ClockSmall  = 75
	ClockMedium = 100
	ClockLarge  = 130
)

// The tones of the timer's notifications (Settings: NotifyTone).
const (
	ToneCalm        = "calm"
	ToneEncouraging = "encouraging"
	ToneMinimal     = "minimal"
)

// Tones are the tones, in the order they are offered.
var Tones = []string{ToneCalm, ToneEncouraging, ToneMinimal}

// Fonts (Settings: Font, NotesFont).
const (
	FontPlex     = "plex"     // IBM Plex Sans, the app's own (before it, Inter: "inter", read as this)
	FontAtkinson = "atkinson" // Atkinson Hyperlegible: letters told apart easily
	FontSystem   = "system"   // Windows' own, Segoe UI
	FontSerif    = "serif"    // PT Serif, for Notes
	FontMono     = "mono"     // IBM Plex Mono, for Notes
)

// AppFonts and NotesFonts are the fonts offered, in order ("" for Notes:
// the app's).
var (
	AppFonts   = []string{FontPlex, FontAtkinson, FontSystem}
	NotesFonts = []string{"", FontAtkinson, FontSerif, FontMono}
)

// NotesTextSizes are the Notes' text sizes offered, in points; NotesTextStd
// is the app's own text size.
var NotesTextSizes = []int{12, 14, 16, 18}

const NotesTextStd = 12

// UserNameMax is the longest name the notifications use, in characters.
const UserNameMax = 40

// The Flow earn rate's range (FlowEarnEverySec): 1 min of break per 1 to
// 60 min of focus, in half minutes.
const (
	FlowEarnMinSec  = 60
	FlowEarnMaxSec  = 3600
	FlowEarnStepSec = 30
)

// The Scale setting's range, in %. The standard size is what Windows at
// 150 % shows: on such a screen the percentages are Windows' own.
const (
	UIScaleMin  = 50
	UIScaleMax  = 200
	UIScaleStep = 25
	UIScaleStd  = 150
)

// The Corners setting's range, in %.
const (
	CornersMax  = 200
	CornersStep = 25
	CornersStd  = 100
)

// DefaultSettings returns the settings used on first run.
func DefaultSettings() Settings {
	return Settings{
		FocusMin:             25,
		ShortBreakMin:        5,
		LongBreakMin:         15,
		LongBreakEvery:       4,
		AutoStartBreaks:      true,
		AutoStartFocus:       false,
		BlockBetweenSessions: true,
		BlockPage:            true,
		NotifyTone:           ToneCalm,
		Font:                 FontPlex,
		NotesTextSize:        NotesTextStd,
		FocusAction:          ActionTerminate,
		Sound:                true,
		VolumeMaster:         50,
		VolumeChimes:         100,
		VolumeMusic:          100,
		VolumeSounds:         100,
		MusicWhen:            MusicWhenFocus,
		VideoWithTimer:       true,
		VideoWhen:            VideoWhenNotFocus,
		BackgroundShow:       BackgroundShowImage,
		TimerMode:            TimerPomodoro,
		ScheduleTimer:        TimerPomodoro,
		FlowMaxFocusMin:      120,
		FlowMaxBreakMin:      20,
		FlowEarnEveryMin:     5,
		FlowEarnEverySec:     5 * 60,
		FlowMinFocusMin:      10,
		FlowLongBreakMin:     15,
		FlowLongAfterMin:     90,
		FlowKeepHours:        12,
		FlowAwayMin:          15,
		DailyGoalMin:         120,
		StreakMinMin:         25,
		AllowOverrides:       true,
		MaxOverrideMin:       30,
		DailyOverrideBudget:  3,
		Autostart:            true,
		Watchdog:             true,
		TrackActivity:        true,
		IdleMin:              2,
		TrackSites:           true,
		SkipPrivate:          true,
		CountPrivate:         true,
		AccentColor:          DefaultAccent,
		ProtectLeadMin:       60,
		CoolOffMin:           15,
		StrictCoolOffMin:     24 * 60,
		LimitsNextDay:        true,
		ChallengeLen:         0, // Wait asks for none (Strict sets StrictChallengeLen)
		ChallengeMaxLen:      100,
		RequireReason:        false,
		ReasonMinWords:       3,
		ClockGuard:           true,
		ProtectionLevel:      LevelWait,
		WaitSec:              30,
		TimerLevel:           LevelNone,
		TimerWaitSec:         30,
		BackgroundDim:        25,
		GlassBlur:            true,
		ClockSize:            ClockMedium,
		UIScale:              UIScaleStd,
		Corners:              CornersStd,
		PollSeconds:          1,
		CheckUpdates:         true,

		AccentFollowsBackground: true,
		VideoQuality:            VideoQualityBalanced,
		VideoHardware:           true,
		FocusTakesTopTask:       true,
		NextTaskOnDone:          true,
		SubtasksCompleteTask:    true,
	}
}

// Sanitize clamps values into usable ranges.
func (s *Settings) Sanitize() {
	s.UserName = strings.Join(strings.Fields(s.UserName), " ")
	if r := []rune(s.UserName); len(r) > UserNameMax {
		s.UserName = string(r[:UserNameMax])
	}
	if !slices.Contains(Tones, s.NotifyTone) {
		s.NotifyTone = ToneCalm
	}
	if !slices.Contains(AppFonts, s.Font) {
		s.Font = FontPlex
	}
	if !slices.Contains(NotesFonts, s.NotesFont) {
		s.NotesFont = ""
	}
	if !slices.Contains(NotesTextSizes, s.NotesTextSize) {
		s.NotesTextSize = NotesTextStd
	}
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
	if s.FlowEarnEverySec <= 0 { // settings from before half minutes
		s.FlowEarnEverySec = s.FlowEarnEveryMin * 60
	}
	s.FlowEarnEverySec = min(max((s.FlowEarnEverySec+15)/30*30, FlowEarnMinSec), FlowEarnMaxSec)
	clamp(&s.FlowMinFocusMin, 0, 120, d.FlowMinFocusMin)
	clamp(&s.FlowLongBreakMin, 1, 120, d.FlowLongBreakMin)
	clamp(&s.FlowLongAfterMin, 5, 24*60, d.FlowLongAfterMin)
	clamp(&s.FlowKeepHours, 1, 48, d.FlowKeepHours)
	clamp(&s.FlowAwayMin, 0, 120, d.FlowAwayMin)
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
	clamp(&s.ChallengeLen, 0, 200, StrictChallengeLen)   // out of range: not none
	clamp(&s.ChallengeMaxLen, 0, 300, d.ChallengeMaxLen) // below ChallengeLen, that is the length
	clamp(&s.ReasonMinWords, 1, 20, d.ReasonMinWords)
	s.sanitizeLevel()
	if s.ClockSize != ClockSmall && s.ClockSize != ClockLarge {
		s.ClockSize = ClockMedium
	}
	if s.UIScale < UIScaleMin || s.UIScale > UIScaleMax || (s.UIScale-UIScaleMin)%UIScaleStep != 0 {
		s.UIScale = UIScaleStd // also settings from before there was a Scale
	}
	if s.Corners < 0 || s.Corners > CornersMax || s.Corners%CornersStep != 0 {
		s.Corners = CornersStd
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
	// The video set is always the newest of the recent ones (one set before
	// recent videos were kept becomes the first).
	videos := []string{}
	if s.BackgroundVideo != "" {
		videos = append(videos, s.BackgroundVideo)
	}
	for _, p := range s.RecentVideos {
		if p != "" && !slices.Contains(videos, p) && len(videos) < MaxRecentVideos {
			videos = append(videos, p)
		}
	}
	s.RecentVideos = videos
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

// sanitizeLevel finds the level of settings stored before there were
// levels (the one they fit, else Custom with no countdown, so nothing
// changes), keeps the countdowns in range, and sets what the level does.
// Blocking's No restriction, before Password only took its place, is
// Password only with a password set, else Custom asking nothing as before.
func (s *Settings) sanitizeLevel() {
	switch s.ProtectionLevel {
	case LevelPassword, LevelWait, LevelStrict, LevelCustom:
	case LevelNone:
		s.ProtectionLevel, s.WaitSec = LevelCustom, 0
		if s.Password != "" {
			s.ProtectionLevel, s.WaitSec = LevelPassword, DefaultSettings().WaitSec
		}
	case "":
		s.ProtectionLevel = LevelCustom
		for _, l := range []string{LevelPassword, LevelStrict} {
			if s.Fits(l) {
				s.ProtectionLevel = l
			}
		}
		if s.ProtectionLevel == LevelCustom {
			s.WaitSec = 0
		}
	default:
		s.ProtectionLevel = LevelCustom
	}
	switch s.TimerLevel {
	case LevelNone, LevelWait, LevelStrict:
	default:
		s.TimerLevel = LevelNone
	}
	if s.TimerWaitSec < WaitSecMin || s.TimerWaitSec > WaitSecMax {
		s.TimerWaitSec = DefaultSettings().TimerWaitSec
	}
	if s.ProtectionLevel == LevelCustom {
		if s.WaitSec < 0 || s.WaitSec > WaitSecMax {
			s.WaitSec = 0
		}
	} else if s.WaitSec < WaitSecMin || s.WaitSec > WaitSecMax {
		s.WaitSec = DefaultSettings().WaitSec
	}
	s.applyLevel(s.ProtectionLevel)
}

// applyLevel sets what level l does (nothing for Custom). Wait leaves
// asking for the password as it is: a choice of its own.
func (s *Settings) applyLevel(l string) {
	waits := func(on bool) {
		s.ProtectLeadMin, s.CoolOffMin, s.StrictCoolOffMin, s.LimitsNextDay = 0, 0, 0, false
		if on {
			d := DefaultSettings()
			s.ProtectLeadMin, s.CoolOffMin, s.StrictCoolOffMin, s.LimitsNextDay = d.ProtectLeadMin, d.CoolOffMin, d.StrictCoolOffMin, true
		}
	}
	switch l {
	case LevelPassword:
		s.ChallengeLen, s.RequireReason, s.RequirePassword = 0, false, true
		waits(false)
	case LevelWait:
		s.ChallengeLen, s.RequireReason = 0, false
		waits(true)
	case LevelStrict:
		s.ChallengeLen, s.ChallengeMaxLen, s.RequireReason, s.RequirePassword = StrictChallengeLen, StrictChallengeMaxLen, false, true
		waits(true)
	}
}

// LevelKeys are the settings level l sets (as their JSON keys).
func LevelKeys(l string) []string {
	waits := []string{"protect_lead_min", "cool_off_min", "strict_cool_off_min", "limits_next_day"}
	switch l {
	case LevelPassword:
		return append([]string{"challenge_len", "require_reason", "require_password"}, waits...)
	case LevelWait:
		return append([]string{"challenge_len", "require_reason"}, waits...)
	case LevelStrict:
		return append([]string{"challenge_len", "challenge_max_len", "require_reason", "require_password"}, waits...)
	}
	return nil
}

// Fits reports whether s is set as blocking's level l would set it
// (Password only and Strict need a password too; any settings fit
// Custom).
func (s Settings) Fits(l string) bool {
	t := s
	t.applyLevel(l)
	same := t.ChallengeLen == s.ChallengeLen && t.ChallengeMaxLen == s.ChallengeMaxLen &&
		t.RequireReason == s.RequireReason && t.ProtectLeadMin == s.ProtectLeadMin && t.CoolOffMin == s.CoolOffMin &&
		t.StrictCoolOffMin == s.StrictCoolOffMin && t.LimitsNextDay == s.LimitsNextDay
	switch l {
	case LevelPassword, LevelStrict:
		return same && s.RequirePassword && s.Password != ""
	}
	return same
}

// TimerUnlockWait is how long the timer's unlock counts down before it
// can be confirmed.
func (s Settings) TimerUnlockWait() time.Duration {
	if s.TimerLevel == LevelWait {
		return time.Duration(s.TimerWaitSec) * time.Second
	}
	return 0
}

// UnlockWait is how long blocking's unlock counts down before it can be
// confirmed.
func (s Settings) UnlockWait() time.Duration {
	if s.ProtectionLevel == LevelWait || s.ProtectionLevel == LevelCustom {
		return time.Duration(s.WaitSec) * time.Second
	}
	return 0
}
