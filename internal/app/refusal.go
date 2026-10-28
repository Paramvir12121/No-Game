package app

import (
	"fmt"
	"time"

	"nogame/internal/model"
	"nogame/internal/policy"
)

// StrictError refuses something while a strict block is protected (on,
// paused or about to start). It names the block and says when it stops
// protecting, so the refusal can say when it becomes possible. Later, when
// set, asks for the change to be made then instead: it waits as other
// changes do (Settings → Blocking → Protection lists it), and needs an unlock now.
type StrictError struct {
	Block string    // the strict block in the way ("" if not known)
	Until time.Time // when the last strict block in the way stops protecting (zero: not known)
	Later func(token string) error
}

func (e *StrictError) Error() string {
	what := "a strict block is active"
	if e.Block != "" {
		what = "“" + e.Block + "” is a strict block"
	}
	if e.Until.IsZero() {
		return what + "; it can't be weakened or stopped until it ends"
	}
	return fmt.Sprintf("%s until %s: it can't be weakened or stopped until then", what, e.Until.Format("15:04"))
}

func (e *StrictError) Is(target error) bool { return target == ErrStrict }

// strictErr is the refusal for the protected blocks in the way (those
// match takes): the one protecting longest names it.
func (s *Service) strictErr(match func(policy.Source) bool) *StrictError {
	e := &StrictError{}
	for _, src := range s.protectedSources() {
		if match(src) && src.Until.After(e.Until) {
			e.Block, e.Until = src.Title, src.Until
		}
	}
	return e
}

// anyStrict is strictErr's match for every strict block.
func anyStrict(src policy.Source) bool { return src.Strict }

// scheduleSource is strictErr's match for schedule id.
func scheduleSource(id int64) func(policy.Source) bool {
	return func(src policy.Source) bool { return src.Kind == model.SourceSchedule && src.ID == id }
}

// offerLater lets err, if a strict block refused the change p, make it
// once the block stops protecting.
func (s *Service) offerLater(err error, p model.PendingChange) {
	if e, ok := err.(*StrictError); ok && !e.Until.IsZero() {
		s.laterFn(e, p)
	}
}

// laterFn sets e.Later: p is made when e's blocks stop protecting, with an
// unlock now (a change refused only because a strict block is on). Due
// then, it still waits while a strict block holds it (see heldByStrict).
func (s *Service) laterFn(e *StrictError, p model.PendingChange) {
	until := e.Until
	e.Later = func(token string) error {
		s.changeMu.Lock()
		defer s.changeMu.Unlock()
		if err := s.proof(token, ActChange); err != nil {
			return err
		}
		return s.later(p, max(until.Sub(s.now()), time.Minute))
	}
}
