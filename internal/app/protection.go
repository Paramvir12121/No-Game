package app

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/schedule"
	"nogame/internal/stats"
)

// Loosening blocking takes effort, so that it is a decision rather than an
// impulse. How much is set by a level (Settings.ProtectionLevel: none,
// Wait, Strict, or Custom for the settings one by one):
//
//   - An unlock: a countdown (Settings.WaitSec, at Wait), typing a random
//     set of characters shown (no pasting), the password if one is asked
//     for, and why. The set is longer for bigger steps and grows with each
//     unlock that day; wrong passwords lock it for a while. The countdown
//     runs on the service's clock: the unlock is refused until it is over.
//   - A protected window: a block is protected while it is on, paused, or
//     about to start (Settings.ProtectLeadMin). Weakening a protected
//     block, or the list it blocks, waits Settings.CoolOffMin: a pending
//     change, which can be cancelled until then. A strict block can't be
//     weakened while protected, and outside it waits StrictCoolOffMin, as
//     changing the password does. The level itself changes at once, with
//     an unlock of the level there is to lower it.

// Action is a kind of loosening, which an unlock is for.
type Action string

const (
	ActPause      Action = "pause"      // Pause blocking
	ActSkip       Action = "skip"       // skip a block today
	ActStopFocus  Action = "stop_focus" // stop Focus now (or, recorded before, a focus phase)
	ActChange     Action = "change"     // weaken a block, a list or focus blocking
	ActProtection Action = "protection" // loosen the protection settings
	ActQuit       Action = "quit"
	ActRestore    Action = "restore" // replace the data: a backup, an import
	// The timer's (see TimerAction).
	ActStopSession Action = "stop_session" // stop or skip a Pomodoro or Flow focus session
	ActLoosenTimer Action = "loosen_timer" // loosen the timer's settings, or its restriction
)

// actionWeight scales the characters to type: a bigger step, more.
var actionWeight = map[Action]float64{
	ActPause: 1, ActSkip: 1.5, ActStopFocus: 1, ActChange: 1.5, ActProtection: 2, ActQuit: 2, ActRestore: 2,
	ActStopSession: 1, ActLoosenTimer: 1.5,
}

// TimerAction reports whether a is the timer's, which its restriction
// (Settings.TimerLevel) asks for; the others are blocking's.
func TimerAction(a Action) bool { return a == ActStopSession || a == ActLoosenTimer }

// ActionLabel says what an action does, for people.
func ActionLabel(a Action) string {
	switch a {
	case ActPause:
		return "Pause blocking"
	case ActSkip:
		return "Skip a block today"
	case ActStopFocus:
		return "Stop Focus now"
	case ActStopSession:
		return "Stop a focus session"
	case ActLoosenTimer:
		return "Loosen the timer"
	case ActChange:
		return "Weaken blocking"
	case ActProtection:
		return "Loosen the protection"
	case ActQuit:
		return "Quit No-Game"
	case ActRestore:
		return "Replace your data"
	}
	return string(a)
}

// ErrUnlock: the action needs an unlock first (a *NeedUnlock says which).
var ErrUnlock = errors.New("this needs unlocking first")

// NeedUnlock is returned for an action that needs an unlock: get one with
// NewChallenge and Unlock, then do it again with the token.
type NeedUnlock struct{ Action Action }

func (e *NeedUnlock) Error() string        { return ActionLabel(e.Action) + " needs unlocking first" }
func (e *NeedUnlock) Is(target error) bool { return target == ErrUnlock }

// Unlock errors.
var (
	ErrMistyped = errors.New("the characters typed don't match: here is a new set")
	ErrLocked   = errors.New("too many wrong passwords")
)

// LockedError says until when unlocking is locked after wrong passwords.
type LockedError struct{ Until time.Time }

func (e *LockedError) Error() string {
	return fmt.Sprintf("too many wrong passwords: try again at %s", e.Until.Format("15:04:05"))
}
func (e *LockedError) Is(target error) bool { return target == ErrLocked }

// ErrTooSoon: an unlock was asked for before its countdown was over (a
// *WaitError says until when).
var ErrTooSoon = errors.New("the countdown isn't over yet")

// WaitError says when an unlock's countdown is over.
type WaitError struct{ Until time.Time }

func (e *WaitError) Error() string {
	return fmt.Sprintf("wait until the countdown is over (%s)", e.Until.Format("15:04:05"))
}
func (e *WaitError) Is(target error) bool { return target == ErrTooSoon }

// ReasonError asks for a longer reason.
type ReasonError struct{ MinWords int }

func (e *ReasonError) Error() string {
	return fmt.Sprintf("say why in at least %d words", e.MinWords)
}

// Challenge is what an unlock asks for.
type Challenge struct {
	Action      Action
	Text        string // to type exactly (spaces aside); "" when not asked
	Password    bool   // the password is asked for
	Reason      bool   // a reason is asked for
	MinWords    int
	LockedUntil time.Time // wrong passwords: no unlocking until then
	Today       int       // unlocks so far today of this restriction (the set grows with them)
	Timer       bool      // the timer's restriction asks it (else blocking's)
	Level       string    // the restriction's level
	// Wait is the countdown before the unlock can be confirmed, over at
	// Ready (the service's clock); 0 when there is none.
	Wait  time.Duration
	Ready time.Time
}

// challengeChars are what a set is made of: no look-alikes (0 O o, 1 l I).
const challengeChars = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789!@#$%&*?+="

// unlockTTL is how long an unlock lasts, for repeats of the same action
// (saving the changes of a form, a restore checked then staged).
const unlockTTL = 2 * time.Minute

// Wrong passwords lock unlocking: from the third, for 30 s, 2 min, then
// 10 min each; forgotten after an hour without one.
var lockSteps = []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute}

const lockFreeFails = 2

type unlockState struct {
	mu       sync.Mutex
	text     string // the set shown
	action   Action
	started  time.Time // the countdown for action began (zero: none yet)
	tokens   map[string]token
	fails    int
	lastFail time.Time
	locked   time.Time
}

type token struct {
	action Action
	until  time.Time
}

// passwordAsked reports whether unlocking asks for the password.
func passwordAsked(st model.Settings) bool { return st.RequirePassword && st.Password != "" }

// restriction is what an unlock asks for: blocking's (ProtectionLevel and
// its settings) or the timer's (TimerLevel: a countdown, or characters
// to type, never the password).
type restriction struct {
	timer           bool
	level           string
	wait            time.Duration
	chars, maxChars int // characters to type at first, and at most; 0: none
	password        bool
	reason          bool
	words           int
}

func blockingRestriction(st model.Settings) restriction {
	return restriction{level: st.ProtectionLevel, wait: st.UnlockWait(), chars: st.ChallengeLen, maxChars: st.ChallengeMaxLen,
		password: passwordAsked(st), reason: st.RequireReason, words: st.ReasonMinWords}
}

func timerRestriction(st model.Settings) restriction {
	r := restriction{timer: true, level: st.TimerLevel, wait: st.TimerUnlockWait()}
	if st.TimerLevel == model.LevelStrict {
		r.chars, r.maxChars = model.TimerChallengeLen, model.TimerChallengeMaxLen
	}
	return r
}

// on reports whether the restriction asks anything.
func (r restriction) on() bool { return r.chars > 0 || r.reason || r.password || r.wait > 0 }

// stronger reports whether r asks more than o: characters to type over a
// countdown over the password alone; then the longer countdown, the more
// characters, the password too.
func (r restriction) stronger(o restriction) bool {
	class := func(x restriction) int {
		switch {
		case x.chars > 0:
			return 3
		case x.wait > 0:
			return 2
		case x.password || x.reason:
			return 1
		}
		return 0
	}
	if a, b := class(r), class(o); a != b {
		return a > b
	}
	if r.wait != o.wait {
		return r.wait > o.wait
	}
	if r.chars != o.chars {
		return r.chars > o.chars
	}
	return r.password && !o.password
}

// restrictionFor is the restriction an unlock for a asks: the timer's for
// its actions, blocking's for the others. Stopping or skipping a focus
// session that blocks asks blocking's when that is the stronger (or the
// timer's restriction would be a way round blocking); a break that blocks
// asks blocking's.
func (s *Service) restrictionFor(a Action) restriction {
	st := s.Settings()
	b := blockingRestriction(st)
	if !TimerAction(a) {
		return b
	}
	t := timerRestriction(st)
	if a == ActStopSession && (s.focusBlocking() || s.flowBreakOfBlocking() || s.breakBeforeBlocking()) && (!s.inFocus() || !t.stronger(b)) {
		return b
	}
	return t
}

// frictionOn reports whether loosening blocking needs an unlock at all.
func frictionOn(st model.Settings) bool { return blockingRestriction(st).on() }

// FrictionOn reports whether loosening blocking needs an unlock.
func (s *Service) FrictionOn() bool { return frictionOn(s.Settings()) }

// NewChallenge starts an unlock for action a: its countdown, and a new set
// to type (replacing one shown before).
func (s *Service) NewChallenge(a Action) Challenge { return s.challenge(a, true) }

// NewSet makes a new set to type for the unlock of a under way (a wrong
// character was typed): its countdown goes on.
func (s *Service) NewSet(a Action) Challenge { return s.challenge(a, false) }

func (s *Service) challenge(a Action, restart bool) Challenge {
	r := s.restrictionFor(a)
	n := s.unlocksToday(r.timer)
	c := Challenge{Action: a, Password: r.password, Reason: r.reason, MinWords: r.words, Today: n, Timer: r.timer, Level: r.level}
	if r.chars > 0 {
		w := actionWeight[a]
		if w == 0 {
			w = 1
		}
		l := int(math.Round(float64(r.chars) * w * (1 + 0.5*float64(n))))
		c.Text = randomSet(min(max(l, r.chars), max(r.maxChars, r.chars)))
	}
	u := &s.unlock
	u.mu.Lock()
	if restart || u.action != a || u.started.IsZero() {
		u.started = s.now()
	}
	u.text, u.action = c.Text, a
	if c.Wait = r.wait; c.Wait > 0 {
		c.Ready = u.started.Add(c.Wait)
	}
	c.LockedUntil = u.locked
	u.mu.Unlock()
	return c
}

func randomSet(n int) string {
	b := make([]byte, n)
	top := big.NewInt(int64(len(challengeChars)))
	for i := range b {
		v, err := rand.Int(rand.Reader, top)
		if err != nil {
			panic(err) // crypto/rand doesn't fail on supported systems
		}
		b[i] = challengeChars[v.Int64()]
	}
	return string(b)
}

// Unlock checks that the countdown of the challenge last made for a is
// over, what was typed for it (a new set is made when it doesn't match),
// the password and the reason, and returns a token that lets a be done
// for a couple of minutes. The unlock is recorded, labelled label, with
// the reason.
func (s *Service) Unlock(a Action, label, typed, password, reason string) (string, error) {
	st, r := s.Settings(), s.restrictionFor(a)
	now := s.now()
	u := &s.unlock
	u.mu.Lock()
	if now.Before(u.locked) {
		until := u.locked
		u.mu.Unlock()
		return "", &LockedError{Until: until}
	}
	text, action, started := u.text, u.action, u.started
	u.mu.Unlock()
	if w := r.wait; w > 0 {
		if action != a || started.IsZero() { // no countdown for a yet
			return "", &WaitError{Until: s.NewChallenge(a).Ready}
		}
		if ready := started.Add(w); now.Before(ready) {
			return "", &WaitError{Until: ready}
		}
	}
	if r.chars > 0 && (action != a || text == "" || strings.Join(strings.Fields(typed), "") != text) {
		s.NewSet(a)
		return "", ErrMistyped
	}
	if r.password && password != st.Password {
		u.mu.Lock()
		if now.Sub(u.lastFail) > time.Hour {
			u.fails = 0
		}
		u.fails++
		u.lastFail = now
		if k := u.fails - lockFreeFails - 1; k >= 0 {
			u.locked = now.Add(lockSteps[min(k, len(lockSteps)-1)])
			until := u.locked
			u.mu.Unlock()
			return "", &LockedError{Until: until}
		}
		u.mu.Unlock()
		return "", ErrPassword
	}
	reason = strings.TrimSpace(reason)
	if r.reason && len(strings.Fields(reason)) < r.words {
		return "", &ReasonError{MinWords: r.words}
	}
	tok := make([]byte, 16)
	rand.Read(tok)
	id := hex.EncodeToString(tok)
	u.mu.Lock()
	u.fails, u.text, u.started = 0, "", time.Time{}
	if u.tokens == nil {
		u.tokens = map[string]token{}
	}
	for k, t := range u.tokens {
		if !t.until.After(now) {
			delete(u.tokens, k)
		}
	}
	u.tokens[id] = token{action: a, until: now.Add(unlockTTL)}
	u.mu.Unlock()
	if label == "" {
		label = ActionLabel(a)
	}
	rec := a
	if a == ActStopSession && !r.timer {
		rec = ActStopFocus // blocking's restriction was asked: one of its unlocks
	}
	if _, err := s.st.AddUnlock(model.Unlock{At: now, Action: string(rec), Label: label, Reason: reason}); err != nil {
		s.log.Error("record unlock", "err", err)
	}
	s.emit(Event{Kind: EvUnlocks})
	return id, nil
}

// proof lets action a go ahead: with its restriction asking nothing, or
// with a token from Unlock for a that hasn't run out.
func (s *Service) proof(tok string, a Action) error {
	if !s.restrictionFor(a).on() {
		return nil
	}
	if tok != "" {
		u := &s.unlock
		u.mu.Lock()
		t, ok := u.tokens[tok]
		u.mu.Unlock()
		if ok && t.action == a && t.until.After(s.now()) {
			return nil
		}
	}
	return &NeedUnlock{Action: a}
}

// unlocksToday counts the unlocks since midnight, the timer's or
// blocking's (by the restriction asked): one doesn't make the other's set
// longer.
func (s *Service) unlocksToday(timer bool) int {
	us, err := s.st.UnlocksSince(stats.StartOfDay(s.now()))
	if err != nil {
		s.log.Error("unlocks", "err", err)
		return 0
	}
	n := 0
	for _, u := range us {
		if TimerAction(Action(u.Action)) == timer {
			n++
		}
	}
	return n
}

// Unlocks returns the unlocks since from, newest first.
func (s *Service) Unlocks(from time.Time) ([]model.Unlock, error) { return s.st.UnlocksSince(from) }

// ---------------------------------------------------------------- the level

// ErrNeedPassword: Password only and Strict ask for the password, so they
// need one set.
var ErrNeedPassword = errors.New("this restriction asks for the password, so one has to be set")

// LevelLabel names a level, for people.
func LevelLabel(l string) string {
	switch l {
	case model.LevelNone:
		return "No restriction"
	case model.LevelPassword:
		return "Password only"
	case model.LevelWait:
		return "Wait"
	case model.LevelStrict:
		return "Strict"
	}
	return "Custom"
}

// levelRank orders blocking's levels set by the slider: higher is harder.
var levelRank = map[string]int{model.LevelPassword: 0, model.LevelWait: 1, model.LevelStrict: 2}

// timerRank orders the timer's levels.
var timerRank = map[string]int{model.LevelNone: 0, model.LevelWait: 1, model.LevelStrict: 2}

// timerLoosened reports whether st loosens the timer old has: a lower
// level or a shorter countdown; or the timer itself looser: shorter focus
// or longer breaks (Pomodoro's and Flow's), the long break sooner, Flow's
// break time earned faster, sooner or kept longer, or away time counted
// longer as focus.
func timerLoosened(old, st model.Settings) bool {
	if timerRank[st.TimerLevel] < timerRank[old.TimerLevel] ||
		st.TimerLevel == old.TimerLevel && st.TimerUnlockWait() < old.TimerUnlockWait() {
		return true
	}
	away := func(m int) int { // never paused counts all away time as focus
		if m == 0 {
			return math.MaxInt
		}
		return m
	}
	return st.FocusMin < old.FocusMin || st.ShortBreakMin > old.ShortBreakMin || st.LongBreakMin > old.LongBreakMin ||
		st.LongBreakEvery < old.LongBreakEvery ||
		st.FlowMaxFocusMin < old.FlowMaxFocusMin || st.FlowMaxBreakMin > old.FlowMaxBreakMin ||
		st.FlowEarnEverySec < old.FlowEarnEverySec || st.FlowMinFocusMin < old.FlowMinFocusMin ||
		st.FlowLongBreakMin > old.FlowLongBreakMin || st.FlowLongAfterMin < old.FlowLongAfterMin ||
		st.FlowKeepHours > old.FlowKeepHours || away(st.FlowAwayMin) > away(old.FlowAwayMin)
}

// restrictionLoosened reports whether st loosens the restriction old has:
// a lower level, or one of its settings made looser (the countdown, asking
// for the password, the characters, the reason, the protected window and
// waits, next-day limits, the clock guard). A new level brings what it
// sets: one going up is no loosening for what it sets lower (Strict's 100
// characters at most, after more at Custom).
func restrictionLoosened(old, st model.Settings) bool {
	covered := map[string]bool{}
	if st.ProtectionLevel != old.ProtectionLevel {
		if levelDown(old, st) {
			return true
		}
		for _, k := range model.LevelKeys(st.ProtectionLevel) {
			covered[k] = true
		}
	} else if st.UnlockWait() < old.UnlockWait() {
		return true
	}
	if stopsAskingPassword(old, st) && !covered["require_password"] {
		return true
	}
	for _, k := range restrictionKnobs {
		if !covered[k] && keyLooser(k, old, st) {
			return true
		}
	}
	return false
}

// restrictionKnobs are the restriction's settings one by one (Advanced),
// asking for the password aside.
var restrictionKnobs = []string{"challenge_len", "challenge_max_len", "require_reason", "reason_min_words",
	"protect_lead_min", "cool_off_min", "strict_cool_off_min", "limits_next_day", "clock_guard"}

// restrictionSettings are the restriction's settings: they change at once
// (a change of them waiting from before is made at the next check).
var restrictionSettings = func() map[string]bool {
	m := map[string]bool{"protection_level": true, "wait_sec": true, "require_password": true}
	for _, k := range restrictionKnobs {
		m[k] = true
	}
	return m
}()

// levelDown reports whether st's level is lower than old's: down the
// slider, or (to or from Custom) setting something looser, the countdown
// included (Strict has none: the characters and the password are more).
func levelDown(old, st model.Settings) bool {
	ro, okOld := levelRank[old.ProtectionLevel]
	rn, okNew := levelRank[st.ProtectionLevel]
	if okOld && okNew {
		return rn < ro
	}
	if st.ProtectionLevel != model.LevelStrict && st.UnlockWait() < old.UnlockWait() {
		return true
	}
	for _, k := range model.LevelKeys(st.ProtectionLevel) {
		if keyLooser(k, old, st) {
			return true
		}
	}
	return false
}

// keyLooser reports whether st sets the level setting k looser than old.
func keyLooser(k string, old, st model.Settings) bool {
	switch k {
	case "challenge_len":
		return st.ChallengeLen < old.ChallengeLen
	case "challenge_max_len":
		return st.ChallengeMaxLen < old.ChallengeMaxLen
	case "require_reason":
		return old.RequireReason && !st.RequireReason
	case "require_password":
		return passwordAsked(old) && !passwordAsked(st)
	case "protect_lead_min":
		return st.ProtectLeadMin < old.ProtectLeadMin
	case "cool_off_min":
		return st.CoolOffMin < old.CoolOffMin
	case "strict_cool_off_min":
		return st.StrictCoolOffMin < old.StrictCoolOffMin
	case "limits_next_day":
		return old.LimitsNextDay && !st.LimitsNextDay
	case "reason_min_words":
		return st.RequireReason && st.ReasonMinWords < old.ReasonMinWords
	case "clock_guard":
		return old.ClockGuard && !st.ClockGuard
	}
	return false
}

// ProtectionCost is what saving the restrictions st has (blocking's, the
// timer's) would take now: it is made at once, after the unlock if one is
// needed.
type ProtectionCost struct {
	Looser bool  // it loosens the restriction (and the unlock is asked for, if any)
	Unlock bool  // an unlock first (of the restriction there is now)
	Err    error // it can't be made now (ErrStrict, ErrNeedPassword)
}

// CostOf says what saving st would take, as far as the restrictions go
// (a level, its countdown and settings, asking for the password, the
// timer's settings), so the UI can say so before it is asked for.
func (s *Service) CostOf(st model.Settings) ProtectionCost {
	old := s.Settings()
	if old.Password == "" && st.Password != "" {
		st.RequirePassword = true
	}
	st.Sanitize()
	if err := needPassword(old, st); err != nil {
		return ProtectionCost{Err: err}
	}
	blocking, timer := restrictionLoosened(old, st), timerLoosened(old, st)
	if !blocking && !timer {
		return ProtectionCost{}
	}
	if blocking && s.strictProtected() {
		return ProtectionCost{Looser: true, Err: ErrStrict}
	}
	return ProtectionCost{Looser: true, Unlock: unlockFor(old, blocking, timer).on()}
}

// unlockFor is the restriction a save loosening blocking's or the timer's
// restriction (or both: the stronger) asks, with old in force.
func unlockFor(old model.Settings, blocking, timer bool) restriction {
	b, t := blockingRestriction(old), timerRestriction(old)
	if timer && (!blocking || t.stronger(b)) {
		return t
	}
	return b
}

// needsPassword reports whether blocking's level l asks for the password.
func needsPassword(l string) bool { return l == model.LevelPassword || l == model.LevelStrict }

// needPassword refuses Password only or Strict with no password: going to
// one, or taking the password away at one.
func needPassword(old, st model.Settings) error {
	if needsPassword(st.ProtectionLevel) && st.Password == "" &&
		(!needsPassword(old.ProtectionLevel) || old.Password != "") {
		return ErrNeedPassword
	}
	return nil
}

// stopsAskingPassword reports whether st no longer asks for the password
// old asks for (it is still set).
func stopsAskingPassword(old, st model.Settings) bool {
	return old.RequirePassword && !st.RequirePassword && st.Password != ""
}

// ---------------------------------------------------------------- the protected window

// protectedSources are the blocks that count as protected now: on, paused,
// skipped today ("Skip today", until the block would have ended: a skip
// isn't a way round the waits), or starting within ProtectLeadMin.
func (s *Service) protectedSources() []policy.Source {
	now := s.now()
	pol := s.Policy()
	out := append(append([]policy.Source(nil), pol.Active...), pol.Overridden...)
	lead := max(time.Duration(s.Settings().ProtectLeadMin)*time.Minute, 0)
	seen := map[int64]bool{}
	for _, src := range out {
		if src.Kind == model.SourceSchedule {
			seen[src.ID] = true
		}
	}
	for _, sc := range s.Schedules() {
		if seen[sc.ID] {
			continue
		}
		for _, w := range schedule.Windows(schedule.Unskipped(sc), now, now.Add(lead)) {
			if w.End.After(now) {
				out = append(out, policy.Source{Kind: model.SourceSchedule, ID: sc.ID, Title: sc.Title,
					Strict: sc.Strict, Until: w.End, ListID: sc.BlockListID, Action: sc.Action})
				break
			}
		}
	}
	return out
}

// scheduleProtection says whether schedule id is protected now, and strict.
func (s *Service) scheduleProtection(id int64) (protected, strict bool) {
	for _, src := range s.protectedSources() {
		if src.Kind == model.SourceSchedule && src.ID == id {
			protected, strict = true, strict || src.Strict
		}
	}
	return protected, strict
}

// listProtection says whether list id is blocked by a protected block now,
// and by a strict one.
func (s *Service) listProtection(id int64) (protected, strict bool) {
	for _, src := range s.protectedSources() {
		if src.ListID == id {
			protected, strict = true, strict || src.Strict
		}
	}
	return protected, strict
}

// strictProtected reports whether any protected block is strict.
func (s *Service) strictProtected() bool {
	for _, src := range s.protectedSources() {
		if src.Strict {
			return true
		}
	}
	return false
}

// listOfStrictSchedule reports whether a strict schedule blocks list id.
func (s *Service) listOfStrictSchedule(id int64) bool {
	for _, sc := range s.Schedules() {
		if sc.Strict && sc.Enabled && sc.BlockListID == id {
			return true
		}
	}
	return false
}

// coolOff is how long weakening something waits: protected, CoolOffMin;
// strict (outside its protected window), StrictCoolOffMin.
func (s *Service) coolOff(strict bool) time.Duration {
	st := s.Settings()
	if strict {
		return time.Duration(st.StrictCoolOffMin) * time.Minute
	}
	return time.Duration(st.CoolOffMin) * time.Minute
}

// ---------------------------------------------------------------- pending changes

// ErrQueued: a change waits before it takes effect (a *Queued says when).
var ErrQueued = errors.New("the change waits before it takes effect")

// Queued is returned for a change that waits: it takes effect at Due
// unless cancelled first (Settings → Blocking → Protection).
type Queued struct {
	Label string
	Due   time.Time
	More  int       // other changes made with it, waiting too
	At    time.Time // when it was asked for (the service's clock)
}

func (e *Queued) Error() string {
	s := e.Label
	if e.More > 0 {
		s += fmt.Sprintf(" (and %d more)", e.More)
	}
	return fmt.Sprintf("%s: takes effect %s. You can cancel it in Settings → Blocking → Protection until then", s, dueText(e.Due, e.At))
}
func (e *Queued) Is(target error) bool { return target == ErrQueued }

// dueText says when, for people: at 15:04, or on Mon 15:04 if not the
// day of now.
func dueText(t, now time.Time) string {
	if stats.StartOfDay(t).Equal(stats.StartOfDay(now)) {
		return "at " + t.Format("15:04")
	}
	return "on " + t.Format("Mon 2 Jan, 15:04")
}

// later makes p wait d before it takes effect, replacing a change waiting
// for the same thing; with no wait it takes effect now.
func (s *Service) later(p model.PendingChange, d time.Duration) error {
	s.dropPending(p.Kind, p.Target, p.Key)
	if d <= 0 {
		return s.applyPending(p)
	}
	now := s.now()
	p.CreatedAt, p.DueAt = now, now.Add(d)
	if _, err := s.st.AddPending(p); err != nil {
		return err
	}
	s.reloadPending()
	return &Queued{Label: p.Label, Due: p.DueAt, At: now}
}

// dropPending cancels what waits for the same thing as a change of kind k
// to target or key: a newer change replaces it.
func (s *Service) dropPending(k model.PendingKind, target int64, key string) {
	same := func(p model.PendingChange) bool {
		switch k {
		case model.PendingSetting:
			return p.Kind == k && p.Key == key
		case model.PendingScheduleSave, model.PendingScheduleDelete:
			return (p.Kind == model.PendingScheduleSave || p.Kind == model.PendingScheduleDelete) && p.Target == target
		default:
			return (p.Kind == model.PendingListSave || p.Kind == model.PendingListDelete) && p.Target == target
		}
	}
	changed := false
	for _, p := range s.PendingChanges() {
		if same(p) {
			_, err := s.st.DeletePending(p.ID)
			s.logged("dropping a change made again", err)
			changed = true
		}
	}
	if changed {
		s.reloadPending()
	}
}

// PendingChanges returns the changes waiting, soonest first.
func (s *Service) PendingChanges() []model.PendingChange {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]model.PendingChange(nil), s.pending...)
}

// CancelPending cancels a change waiting (keeping things as they are needs
// no unlock).
func (s *Service) CancelPending(id int64) error {
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	gone, err := s.st.DeletePending(id)
	s.reloadPending()
	if err != nil {
		return err
	}
	if !gone {
		return ErrAlreadyMade
	}
	return nil
}

// ErrAlreadyMade: a change cancelled as it came due was made first.
var ErrAlreadyMade = errors.New("it was already made: its wait was over")

func (s *Service) reloadPending() {
	ps, err := s.st.PendingChanges()
	if err != nil {
		s.log.Error("pending changes", "err", err)
		return
	}
	s.mu.Lock()
	s.pending = ps
	s.mu.Unlock()
	s.emit(Event{Kind: EvPending})
}

// applyDue applies the changes whose wait is over. One for a strict block
// that is protected waits on until the block is over.
func (s *Service) applyDue(now time.Time) {
	for _, p := range s.PendingChanges() {
		if p.DueAt.After(now) && !(p.Kind == model.PendingSetting && restrictionSettings[p.Key]) {
			continue // the restriction's changes don't wait: one from before is made now
		}
		if s.heldByStrict(p) {
			continue
		}
		if err := s.applyDueChange(p); errors.Is(err, errCancelled) {
			s.reloadPending()
			continue
		} else if err != nil {
			s.log.Error("apply pending change", "change", p.Label, "err", err)
			s.notifier.Notify("A change couldn't be made", p.Label+": "+err.Error())
		} else {
			s.notifier.Notify("Change made", p.Label)
		}
		s.reloadPending()
	}
}

var errCancelled = errors.New("cancelled")

// applyDueChange takes p off the list and makes it, as one step against an
// edit of the same thing or a cancel: one cancelled or replaced meanwhile
// is gone from the list (errCancelled).
func (s *Service) applyDueChange(p model.PendingChange) error {
	if p.Kind == model.PendingSetting {
		s.setMu.Lock()
		defer s.setMu.Unlock()
	} else {
		s.changeMu.Lock()
		defer s.changeMu.Unlock()
	}
	gone, err := s.st.DeletePending(p.ID)
	if err != nil {
		return err
	}
	if !gone {
		return errCancelled
	}
	return s.applyPending(p)
}

// heldByStrict reports whether p weakens a strict block that is protected
// now: it waits until the block is over.
func (s *Service) heldByStrict(p model.PendingChange) bool {
	switch p.Kind {
	case model.PendingScheduleSave, model.PendingScheduleDelete:
		_, strict := s.scheduleProtection(p.Target)
		return strict
	case model.PendingListSave, model.PendingListDelete:
		_, strict := s.listProtection(p.Target)
		return strict
	case model.PendingSetting:
		return heldSettings[p.Key] && s.strictProtected()
	}
	return false
}

// heldSettings can't be loosened while a strict block is protected, so a
// change to them asked for before waits on until it's over.
var heldSettings = map[string]bool{
	"autostart": true, "watchdog": true, "poll_seconds": true,
	"focus_block_list_id": true, "focus_action": true, "block_during_breaks": true, "block_between_sessions": true,
	"protection_level": true, "wait_sec": true, "challenge_len": true, "challenge_max_len": true,
	"require_reason": true, "reason_min_words": true, "protect_lead_min": true, "cool_off_min": true,
	"strict_cool_off_min": true, "limits_next_day": true, "clock_guard": true,
}

// applyPending makes a change, with no more checks: they were made when it
// was asked for.
func (s *Service) applyPending(p model.PendingChange) error {
	switch p.Kind {
	case model.PendingScheduleSave:
		var sc model.Schedule
		if err := json.Unmarshal([]byte(p.Payload), &sc); err != nil {
			return err
		}
		old, ok := s.schedule(sc.ID)
		if !ok {
			return fmt.Errorf("the block was deleted meanwhile")
		}
		// A "Skip today" since the change was asked for stays.
		for d, at := range old.SkippedAt {
			if !at.Before(p.CreatedAt) && !slices.Contains(sc.Exceptions, d) {
				sc.Exceptions = append(sc.Exceptions, d)
				if sc.SkippedAt == nil {
					sc.SkippedAt = map[string]time.Time{}
				}
				sc.SkippedAt[d] = at
			}
		}
		_, err := s.writeSchedule(old, sc)
		return err
	case model.PendingScheduleDelete:
		return s.removeSchedule(p.Target)
	case model.PendingListSave:
		var l model.BlockList
		if err := json.Unmarshal([]byte(p.Payload), &l); err != nil {
			return err
		}
		if _, ok := s.BlockList(l.ID); !ok {
			return fmt.Errorf("the list was deleted meanwhile")
		}
		if _, err := s.st.SaveBlockList(l); err != nil {
			return err
		}
		s.afterChange(EvLists)
		return nil
	case model.PendingListDelete:
		return s.removeList(p.Target)
	case model.PendingSetting: // setMu held (applyDueChange, or SaveSettings)
		st, err := withSetting(s.Settings(), p.Key, json.RawMessage(p.Payload))
		if err != nil {
			return err
		}
		return s.applySettings(st)
	}
	return fmt.Errorf("unknown change %q", p.Kind)
}

// jsonPayload is v as JSON, for a pending change.
func jsonPayload(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // model types always marshal
	}
	return string(b)
}

// settingsMap is st as its JSON keys and values.
func settingsMap(st model.Settings) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	b, _ := json.Marshal(st)
	json.Unmarshal(b, &m)
	return m
}

// withSetting is st with the setting key set to v (JSON).
func withSetting(st model.Settings, key string, v json.RawMessage) (model.Settings, error) {
	m := settingsMap(st)
	if _, ok := m[key]; !ok {
		return st, fmt.Errorf("unknown setting %q", key)
	}
	m[key] = v
	b, _ := json.Marshal(m)
	var out model.Settings
	if err := json.Unmarshal(b, &out); err != nil {
		return st, err
	}
	out.Sanitize()
	return out, nil
}

// tomorrow is the start of the day after now's.
func tomorrow(now time.Time) time.Time { return stats.AddDays(stats.StartOfDay(now), 1) }
