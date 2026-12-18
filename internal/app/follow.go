package app

import (
	"errors"
	"time"

	"nogame/internal/focus"
	"nogame/internal/model"
	"nogame/internal/store"
)

// Voxel Study leads the timer while it is open (Voxel Study's
// docs/standalone-plan.md, phase 2). No-Game then follows: its timer shows
// the shared row and changes nothing (focus.Timer.SetFollowing), and what is
// asked of it here (Start, Pause, Stop with its unlock, ...) is sent to
// Voxel Study as a timer request, the reverse of what Voxel Study does while
// No-Game leads. Blocking goes on here, by the timer as Voxel Study runs it.
//
// The two agree on it through two shared settings, so that an older copy of
// either app, which knows nothing of this, is never left with no app running
// the timer, or two:
//   - voxel_leads: Voxel Study (this run of it, by when it started) leads
//     whenever No-Game follows;
//   - nogame_follows: No-Game (this run) follows now. Voxel Study takes the
//     timer up only once this says so, after No-Game's last write.
//
// When Voxel Study closes (or stops beating), No-Game takes the timer up
// from the row as it does when it starts.

// Shared settings for the handshake, and what ending a phase needs here.
const (
	keyVoxelLeads    = "voxel_leads"
	keyNoGameFollows = "nogame_follows"
	keyTimerGuard    = "timer_guard"
)

// More timer requests, sent by whichever app follows.
const (
	ReqPauseAt          = "pause_at"             // arg: unix seconds, when input stopped
	ReqResumeCounting   = "resume_counting"      //
	ReqReleaseTask      = "release_task"         // arg: a task id, ticked off
	ReqStartFocusFlow   = "start_focus_flow"     // focus now in Flow; arg a task id
	ReqStartFocusPomo   = "start_focus_pomodoro" // focus now as a Pomodoro; arg a task id
	voxelOpenWithin     = 15 * time.Second
	requestAnswerWithin = 10 * time.Second
)

type leadsJSON struct {
	StartedAt int64 `json:"started_at"`
}

type followsJSON struct {
	StartedAt int64 `json:"started_at"`
	Following bool  `json:"following"`
}

// TimerGuard says, for Voxel Study, what ending the phase needs here: the
// reason each can't be done without an unlock, empty when it can.
type TimerGuard struct {
	Stop       string `json:"stop"`
	Skip       string `json:"skip"`
	DoneForNow string `json:"done_for_now"`
}

// voxelLeads reports whether Voxel Study is open and leads the timer.
func (s *Service) voxelLeads(now time.Time) bool {
	started, beat, ok, err := s.st.AppSeen(store.AppVoxel)
	if err != nil || !ok {
		return false
	}
	if d := now.Sub(time.Unix(beat, 0)); d > voxelOpenWithin || d < -voxelOpenWithin {
		return false
	}
	var l leadsJSON
	has, err := s.st.SharedSetting(keyVoxelLeads, &l)
	return err == nil && has && l.StartedAt == started
}

// Following reports whether Voxel Study runs the timer and No-Game follows.
func (s *Service) Following() bool { return s.timer.Following() }

// sayFollowing records whether this run of No-Game follows.
func (s *Service) sayFollowing(on bool) {
	if err := s.st.SetSharedSetting(keyNoGameFollows, followsJSON{StartedAt: s.startedAt.Unix(), Following: on}, store.AppNoGame, s.now()); err != nil {
		s.log.Warn("saying whether No-Game follows", "err", err)
	}
}

// startFollowing hands the timer to Voxel Study: once the writes made so far
// are in, nothing more is written, and Voxel Study is told it may take it up.
func (s *Service) startFollowing() {
	s.timer.SetFollowing(true)
	s.lastGuard = ""
	s.sayFollowing(true)
	s.log.Info("Voxel Study is open: it runs the timer, No-Game follows")
	s.followRow()
}

// stopFollowing takes the timer back (Voxel Study closed), as at a start.
func (s *Service) stopFollowing() {
	fs, lastBeat, has := s.timerToTakeUp()
	if has {
		s.timer.Restore(fs, lastBeat)
	} else {
		s.timer.SetFollowing(false)
	}
	s.sayFollowing(false)
	s.log.Info("Voxel Study closed: No-Game runs the timer")
}

// followRow shows the shared row as Voxel Study last wrote it, if it changed.
func (s *Service) followRow() {
	rev, _, err := s.st.SharedTimerRev()
	if err != nil || rev == s.timerRev.Load() {
		return
	}
	var fs focus.State
	if _, _, ok, err := s.st.SharedTimer(&fs); err != nil || !ok {
		return
	}
	s.timerRev.Store(rev)
	s.timer.Follow(fs)
}

// timerToTakeUp reads the shared timer as it was left, with its phase's last
// heartbeat, and closes the sessions left open that aren't its phase's. has
// is false when there is no timer saved.
func (s *Service) timerToTakeUp() (fs focus.State, lastBeat time.Time, has bool) {
	has = s.loadFocusState(&fs)
	open, err := s.st.OpenFocusSessions()
	if err != nil {
		s.log.Warn("open focus sessions", "err", err)
	}
	stillOpen := false
	for _, f := range open {
		if has && f.ID == fs.SessionID && fs.Active() {
			lastBeat, stillOpen = f.HeartbeatAt, true
			continue
		}
		s.closeOrphanSession(f)
	}
	if has && fs.Active() && fs.SessionID != 0 && !stillOpen {
		// The phase was finished but saving the state after it failed:
		// restoring it would finish it again (or run it again).
		fs = focus.State{Phase: model.PhaseIdle, Next: model.PhaseFocus, Cycle: fs.Cycle, TaskID: fs.TaskID}
	}
	return fs, lastBeat, has
}

// follow runs each second: follows Voxel Study while it leads, takes the
// timer back once it doesn't, and says what ending a phase needs here.
func (s *Service) follow(now time.Time) {
	leads := s.voxelLeads(now)
	switch {
	case leads && !s.timer.Following():
		s.startFollowing()
	case !leads && s.timer.Following():
		s.stopFollowing()
	case leads:
		s.followRow()
	}
	if s.timer.Following() {
		s.publishGuard()
	}
}

// publishGuard says what ending the phase as Voxel Study runs it needs
// here, so that Voxel Study asks for no less: it sends those to be done
// here, with the unlock.
func (s *Service) publishGuard() {
	why := func(err error) string {
		var nu *NeedUnlock
		if errors.As(err, &nu) {
			return "it needs an unlock in No-Game"
		}
		if err != nil {
			return err.Error()
		}
		return ""
	}
	stop := s.guardFocus("")
	if stop == nil && (s.flowBreakOfBlocking() || s.breakBeforeBlocking()) {
		stop = s.proof("", ActStopSession)
	}
	var done error
	if s.focusBlocking() {
		done = s.proof("", ActStopSession)
	}
	g := TimerGuard{Stop: why(stop), Skip: why(s.guardFocus("")), DoneForNow: why(done)}
	key := g.Stop + "\x00" + g.Skip + "\x00" + g.DoneForNow + "\x01"
	if key == s.lastGuard {
		return
	}
	if err := s.st.SetSharedSetting(keyTimerGuard, g, store.AppNoGame, s.now()); err != nil {
		s.log.Warn("publishing the timer guard", "err", err)
		return
	}
	s.lastGuard = key
}

// lead does fn to the timer when No-Game runs it; otherwise asks Voxel
// Study, which does, with the request kind and arg.
func (s *Service) lead(fn func(), kind string, arg int64) {
	if !s.timer.Following() {
		fn()
		return
	}
	s.askVoxel(kind, arg)
}

// askVoxel sends a timer request to Voxel Study, and says if it refused.
func (s *Service) askVoxel(kind string, arg int64) {
	id, err := s.st.SendTimerRequest(kind, arg, store.AppNoGame, s.now())
	if err != nil {
		s.log.Warn("timer request to Voxel Study", "kind", kind, "err", err)
		return
	}
	go func() {
		until := time.Now().Add(requestAnswerWithin)
		for time.Now().Before(until) {
			time.Sleep(250 * time.Millisecond)
			r, err := s.st.TimerRequest(id)
			if err != nil {
				return
			}
			if r.DoneAt.IsZero() || r.Result == "working" {
				continue
			}
			if r.Result != "ok" {
				s.notifier.Notify("Voxel Study didn't do that", r.Result)
			}
			return
		}
	}()
}
