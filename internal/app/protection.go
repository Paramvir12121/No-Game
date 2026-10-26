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
//     loosening the protection itself does.

// Action is a kind of loosening, which an unlock is for.
type Action string

const (
	ActPause      Action = "pause"      // Pause blocking
	ActSkip       Action = "skip"       // skip a block today
	ActStopFocus  Action = "stop_focus" // stop or skip a focus phase, or Focus now
	ActChange     Action = "change"     // weaken a block, a list or focus blocking
	ActProtection Action = "protection" // loosen the protection settings
	ActQuit       Action = "quit"
	ActRestore    Action = "restore" // replace the data: a backup, an import
)

// actionWeight scales the characters to type: a bigger step, more.
var actionWeight = map[Action]float64{
	ActPause: 1, ActSkip: 1.5, ActStopFocus: 1, ActChange: 1.5, ActProtection: 2, ActQuit: 2, ActRestore: 2,
}

// ActionLabel says what an action does, for people.
func ActionLabel(a Action) string {
	switch a {
	case ActPause:
		return "Pause blocking"
	case ActSkip:
		return "Skip a block today"
	case ActStopFocus:
		return "Stop focusing"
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
	Today       int       // unlocks so far today (the set grows with them)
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

// frictionOn reports whether loosening needs an unlock at all.
func frictionOn(st model.Settings) bool {
	return st.ChallengeLen > 0 || st.RequireReason || passwordAsked(st) || st.UnlockWait() > 0
}

// FrictionOn reports whether loosening blocking needs an unlock.
func (s *Service) FrictionOn() bool { return frictionOn(s.Settings()) }

// NewChallenge starts an unlock for action a: its countdown, and a new set
// to type (replacing one shown before).
func (s *Service) NewChallenge(a Action) Challenge { return s.challenge(a, true) }

// NewSet makes a new set to type for the unlock of a under way (a wrong
// character was typed): its countdown goes on.
func (s *Service) NewSet(a Action) Challenge { return s.challenge(a, false) }

func (s *Service) challenge(a Action, restart bool) Challenge {
	st := s.Settings()
	n := s.unlocksToday()
	c := Challenge{Action: a, Password: passwordAsked(st), Reason: st.RequireReason, MinWords: st.ReasonMinWords, Today: n}
	if st.ChallengeLen > 0 {
		w := actionWeight[a]
		if w == 0 {
			w = 1
		}
		l := int(math.Round(float64(st.ChallengeLen) * w * (1 + 0.5*float64(n))))
		c.Text = randomSet(min(max(l, st.ChallengeLen), max(st.ChallengeMaxLen, st.ChallengeLen)))
	}
	u := &s.unlock
	u.mu.Lock()
	if restart || u.action != a || u.started.IsZero() {
		u.started = s.now()
	}
	u.text, u.action = c.Text, a
	if c.Wait = st.UnlockWait(); c.Wait > 0 {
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
	st := s.Settings()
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
	if w := st.UnlockWait(); w > 0 {
		if action != a || started.IsZero() { // no countdown for a yet
			return "", &WaitError{Until: s.NewChallenge(a).Ready}
		}
		if ready := started.Add(w); now.Before(ready) {
			return "", &WaitError{Until: ready}
		}
	}
	if st.ChallengeLen > 0 && (action != a || text == "" || strings.Join(strings.Fields(typed), "") != text) {
		s.NewSet(a)
		return "", ErrMistyped
	}
	if passwordAsked(st) && password != st.Password {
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
	if st.RequireReason && len(strings.Fields(reason)) < st.ReasonMinWords {
		return "", &ReasonError{MinWords: st.ReasonMinWords}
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
	if _, err := s.st.AddUnlock(model.Unlock{At: now, Action: string(a), Label: label, Reason: reason}); err != nil {
		s.log.Error("record unlock", "err", err)
	}
	s.emit(Event{Kind: EvUnlocks})
	return id, nil
}

// proof lets action a go ahead: with no friction set up, or with a token
// from Unlock for a that hasn't run out.
func (s *Service) proof(tok string, a Action) error {
	if !s.FrictionOn() {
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

// unlocksToday counts the unlocks since midnight.
func (s *Service) unlocksToday() int {
	us, err := s.st.UnlocksSince(stats.StartOfDay(s.now()))
	if err != nil {
		s.log.Error("unlocks", "err", err)
		return 0
	}
	return len(us)
}

// Unlocks returns the unlocks since from, newest first.
func (s *Service) Unlocks(from time.Time) ([]model.Unlock, error) { return s.st.UnlocksSince(from) }

// ---------------------------------------------------------------- the level

// ErrNeedPassword: Strict asks for the password, so it needs one set.
var ErrNeedPassword = errors.New("Strict asks for the password, so one has to be set")

// LevelLabel names a level, for people.
func LevelLabel(l string) string {
	switch l {
	case model.LevelNone:
		return "No restriction"
	case model.LevelWait:
		return "Wait"
	case model.LevelStrict:
		return "Strict"
	}
	return "Custom"
}

// levelRank orders the levels set by the slider: higher is harder.
var levelRank = map[string]int{model.LevelNone: 0, model.LevelWait: 1, model.LevelStrict: 2}

// protectionChange is a change that loosens the protection itself: it
// needs an unlock and waits StrictCoolOffMin (see SaveSettings). with are
// settings it brings with it, kept as they are until it is made: what its
// level sets.
type protectionChange struct {
	key, label string
	with       []string
}

// looserProtection says what in st loosens old's protection: a lower
// level as one change (what it sets and its countdown going with it), and
// each of its settings made looser on its own, the countdown included.
// Asking for the password is SaveSettings' (it has its own label).
// covered are the settings a new level brings: with it at once when it is
// higher, with its change when lower.
func looserProtection(old, st model.Settings) (out []protectionChange, covered map[string]bool) {
	covered = map[string]bool{}
	if l := st.ProtectionLevel; l != old.ProtectionLevel {
		with := append(model.LevelKeys(l), "wait_sec")
		for _, k := range with {
			covered[k] = true
		}
		if levelDown(old, st) {
			c := protectionChange{key: "protection_level", label: "Lower the restriction to " + LevelLabel(l), with: with}
			if _, ok := levelRank[old.ProtectionLevel]; !ok {
				c.label = "Set the restriction to " + LevelLabel(l)
			}
			out = append(out, c)
		}
	}
	words := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	knobs := []struct {
		key, label string
		looser     bool
	}{
		{"challenge_len", "Unlocking: " + words(st.ChallengeLen, "character", "characters") + " to type at first",
			st.ChallengeLen < old.ChallengeLen},
		{"challenge_max_len", "Unlocking: up to " + words(st.ChallengeMaxLen, "character", "characters") + " to type",
			st.ChallengeMaxLen < old.ChallengeMaxLen},
		{"require_reason", "Unlocking: don't ask why", old.RequireReason && !st.RequireReason},
		{"reason_min_words", "Unlocking: why in " + words(st.ReasonMinWords, "word", "words"),
			st.RequireReason && st.ReasonMinWords < old.ReasonMinWords},
		{"wait_sec", "Unlocking: " + countdownText(st.UnlockWait()), // a new level: levelDown's
			st.ProtectionLevel == old.ProtectionLevel && st.UnlockWait() < old.UnlockWait()},
		{"protect_lead_min", fmt.Sprintf("Protect blocks %d minutes before they start", st.ProtectLeadMin),
			st.ProtectLeadMin < old.ProtectLeadMin},
		{"cool_off_min", fmt.Sprintf("Weakening a protected block waits %d minutes", st.CoolOffMin), st.CoolOffMin < old.CoolOffMin},
		{"strict_cool_off_min", fmt.Sprintf("Strict blocks and the protection wait %d minutes", st.StrictCoolOffMin),
			st.StrictCoolOffMin < old.StrictCoolOffMin},
		{"limits_next_day", "Looser limits apply at once", old.LimitsNextDay && !st.LimitsNextDay},
		{"clock_guard", "Stop guarding against clock changes", old.ClockGuard && !st.ClockGuard},
	}
	for _, k := range knobs {
		if k.looser && !covered[k.key] {
			out = append(out, protectionChange{key: k.key, label: k.label})
		}
	}
	return out, covered
}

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
	}
	return false
}

// countdownText says how long an unlock counts down.
func countdownText(d time.Duration) string {
	switch {
	case d <= 0:
		return "no countdown"
	case d < time.Minute:
		return fmt.Sprintf("a countdown of %d s", int(d.Seconds()))
	case d%time.Minute == 0:
		return fmt.Sprintf("a countdown of %d min", int(d.Minutes()))
	}
	return fmt.Sprintf("a countdown of %d min %d s", int(d.Minutes()), int(d.Seconds())%60)
}

// ProtectionCost is what saving the protection st has would take now.
type ProtectionCost struct {
	Unlock bool      // an unlock first (of the protection there is now)
	Due    time.Time // it waits until then; zero: it is made at once
	Err    error     // it can't be made now (ErrStrict, ErrNeedPassword)
}

// CostOf says what saving st would take, as far as the protection goes
// (the level, its countdown and settings, asking for the password), so
// the UI can say so before it is asked for.
func (s *Service) CostOf(st model.Settings) ProtectionCost {
	old := s.Settings()
	if old.Password == "" && st.Password != "" {
		st.RequirePassword = true
	}
	st.Sanitize()
	if err := needPassword(old, st); err != nil {
		return ProtectionCost{Err: err}
	}
	prot, covered := looserProtection(old, st)
	if len(prot) == 0 && !(stopsAskingPassword(old, st) && !covered["require_password"]) {
		return ProtectionCost{}
	}
	if len(prot) > 0 && s.strictProtected() {
		return ProtectionCost{Err: ErrStrict}
	}
	c := ProtectionCost{Unlock: frictionOn(old)}
	if d := time.Duration(old.StrictCoolOffMin) * time.Minute; d > 0 {
		c.Due = s.now().Add(d)
	}
	return c
}

// needPassword refuses Strict with no password: going to it, or taking
// the password away at it.
func needPassword(old, st model.Settings) error {
	if st.ProtectionLevel == model.LevelStrict && st.Password == "" &&
		(old.ProtectionLevel != model.LevelStrict || old.Password != "") {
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
// unless cancelled first (Settings → Protection).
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
	return fmt.Sprintf("%s: takes effect %s. You can cancel it in Settings → Protection until then", s, dueText(e.Due, e.At))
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
			s.st.DeletePending(p.ID)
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
		if p.DueAt.After(now) {
			break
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
	"focus_block_list_id": true, "focus_action": true, "block_during_breaks": true,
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
