package mobile

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"nogame/internal/app"
	"nogame/internal/syncer"
)

// The link to the desktop's timer (docs/android/DESIGN.md, section 6.4):
// while it's open, the timer is the desktop's: the phone shows it
// (streamed, so a session started on the desktop starts here at once)
// and sends its commands there. Without it (the desktop off, another
// Wi-Fi), the phone runs its own timer. A session the phone runs itself
// carries on here even once linked.

// staleAfter: a link that heard nothing for longer (the desktop says it's
// there every 25 s) is taken as gone.
var staleAfter = 80 * time.Second

type link struct {
	mu     sync.Mutex
	view   app.TimerView // the desktop's timer, as last heard
	got    time.Time     // when (by this phone's clock)
	open   bool          // a stream is open
	cancel context.CancelFunc
	// wait is the pause before trying again, growing to maxWait.
	wait time.Duration
	// poke cuts a pause short (Reconnect); attempt ends the current try.
	poke    chan struct{}
	attempt context.CancelFunc
}

const (
	minWait = 5 * time.Second
	maxWait = time.Minute
)

// StartLink keeps a link to the paired desktop's timer open, trying again
// when it drops, until StopLink. Starting it again does nothing.
func (c *Core) StartLink() {
	c.link.mu.Lock()
	defer c.link.mu.Unlock()
	if c.link.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.link.cancel = cancel
	if c.link.poke == nil {
		c.link.poke = make(chan struct{}, 1)
	}
	go c.keepLinked(ctx)
	go c.syncWhileLinked(ctx)
}

// StopLink closes the link: the phone runs its own timer.
func (c *Core) StopLink() {
	c.link.mu.Lock()
	cancel := c.link.cancel
	c.link.cancel, c.link.open = nil, false
	c.link.mu.Unlock()
	if cancel != nil {
		cancel()
		c.notify("timer")
	}
}

// Reconnect tries the desktop again at once, from scratch: the phone has
// just joined a network (back on the Wi-Fi, another one), where a link
// still open may be dead and a pause before the next try is wasted. It
// also syncs.
func (c *Core) Reconnect() {
	c.link.mu.Lock()
	c.link.wait = 0
	attempt, poke := c.link.attempt, c.link.poke
	c.link.mu.Unlock()
	if attempt != nil {
		attempt() // a try still open on the old network ends now
	}
	if poke != nil {
		select {
		case poke <- struct{}{}:
		default:
		}
	}
	c.syncSoon(afterDesktop)
}

// Linked reports whether the timer shown is the desktop's.
func (c *Core) Linked() bool { return c.linked(time.Now()) }

func (c *Core) keepLinked(ctx context.Context) {
	for ctx.Err() == nil {
		began := time.Now()
		try, stop := context.WithCancel(ctx)
		c.link.mu.Lock()
		c.link.attempt = stop
		c.link.mu.Unlock()
		err := c.svc.WatchDesktopTimer(try, func(v app.TimerView) {
			c.heard(v, time.Now())
			c.link.mu.Lock()
			was := c.link.open
			c.link.open, c.link.wait = true, 0
			c.link.mu.Unlock()
			if !was {
				c.syncSoon(afterDesktop) // just linked: catch up
			}
		}, func() { c.syncSoon(afterDesktop) })
		c.link.mu.Lock()
		was := c.link.open
		c.link.open = false
		wait := c.link.wait
		if time.Since(began) > time.Minute || wait == 0 {
			wait = minWait
		} else {
			wait = min(2*wait, maxWait)
		}
		c.link.wait = wait
		c.link.mu.Unlock()
		if was {
			c.notify("timer") // back to this phone's timer
		}
		stop()
		if err != nil && ctx.Err() == nil {
			c.log("the link to the desktop's timer", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-c.link.poke:
		}
	}
}

// heard keeps the desktop's timer as heard at now, and tells the screens.
func (c *Core) heard(v app.TimerView, now time.Time) {
	c.link.mu.Lock()
	c.link.view, c.link.got = v, now
	c.link.mu.Unlock()
	c.notify("timer")
}

// linked: the timer shown is the desktop's: the link is open and fresh,
// and the phone isn't running a session of its own.
func (c *Core) linked(now time.Time) bool {
	c.link.mu.Lock()
	ok := c.link.open && now.Sub(c.link.got) < staleAfter
	c.link.mu.Unlock()
	return ok && !c.svc.Focus().Active()
}

// timer is the timer to show at now: the desktop's while linked (its
// time left moved on by the time since it was heard, by this phone's own
// clock, so the two clocks needn't agree), else this phone's.
func (c *Core) timer(now time.Time) app.TimerView {
	if !c.linked(now) {
		return c.svc.TimerView(now)
	}
	c.link.mu.Lock()
	v, got := c.link.view, c.link.got
	c.link.mu.Unlock()
	if d := now.Sub(got).Milliseconds(); v.Running && d > 0 {
		v.RemainingMs = max(0, v.RemainingMs-d)
		v.ElapsedMs += d
	}
	v.Remote = true
	// The desktop's task, as this phone numbers it (its number isn't
	// this phone's); not here yet (to come with the next sync): none.
	if v.TaskID != 0 {
		v.TaskID = 0
		if id, ok := c.svc.TaskByUID(v.TaskUID); ok {
			v.TaskID = id
		}
	}
	if v.StartedBy == c.name {
		v.StartedBy = "" // this phone started it: it's not another's
	}
	v.Now = now.UnixMilli()
	return v
}

// remoteCommand runs a timer command on the desktop, and shows its timer
// after it at once.
func (c *Core) remoteCommand(name string, arg int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	v, err := c.svc.DesktopTimerCommand(ctx, name, arg, "")
	if err != nil && strings.Contains(err.Error(), syncer.ErrUnknownTask.Error()) {
		// A task made here the desktop doesn't have yet: sync, then again.
		c.SyncNow()
		v, err = c.svc.DesktopTimerCommand(ctx, name, arg, "")
	}
	if err != nil {
		return err
	}
	c.heard(v, time.Now())
	return nil
}

// AskUnlockJSON says (an app.UnlockAsk in JSON) what the command cmd
// (stop, skip) needs unlocked before it can run: the desktop's protection
// while linked, this phone's own (its copy of the desktop's settings)
// otherwise. again keeps a countdown under way: after a mistyped set, a
// new set with the same countdown.
func (c *Core) AskUnlockJSON(cmd string, again bool) (string, error) {
	if c.linked(time.Now()) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		a, err := c.svc.DesktopAskUnlock(ctx, cmd, again)
		if err != nil {
			return "", err
		}
		return mustJSON(a), nil
	}
	return mustJSON(c.svc.AskUnlock(cmd, again)), nil
}

// CommandUnlocked unlocks the command cmd (stop, skip) with the answers
// AskUnlockJSON asked for and runs it. A refusal's message starts with
// what was wrong, for the phone to say in its own words: "mistyped:" (a
// new set is ready: ask again), "wait:", "password:", "reason:",
// "locked:"; then the core's own words.
func (c *Core) CommandUnlocked(cmd, typed, password, reason string) error {
	if c.linked(time.Now()) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		tok, err := c.svc.DesktopUnlock(ctx, cmd, typed, password, reason)
		if err != nil {
			return unlockErr(err)
		}
		v, err := c.svc.DesktopTimerCommand(ctx, cmd, 0, tok)
		if err != nil {
			return err
		}
		c.heard(v, time.Now())
		return nil
	}
	tok, err := c.svc.UnlockCommand(cmd, typed, password, reason, "")
	if err != nil {
		return unlockErr(err)
	}
	return c.svc.TimerCommandUnlocked(cmd, 0, "", tok)
}

// unlockErr marks an unlock's refusal with what was wrong (the desktop's
// arrives as words: matched on them).
func unlockErr(err error) error {
	msg := err.Error()
	code := ""
	switch {
	case errors.Is(err, app.ErrMistyped) || strings.Contains(msg, "don't match"):
		code = "mistyped"
	case errors.Is(err, app.ErrTooSoon) || strings.Contains(msg, "countdown"):
		code = "wait"
	case errors.Is(err, app.ErrLocked) || strings.Contains(msg, "too many wrong passwords"):
		code = "locked"
	case errors.Is(err, app.ErrPassword) || strings.Contains(msg, "password"):
		code = "password"
	case strings.Contains(msg, "say why"):
		code = "reason"
	default:
		return err
	}
	return fmt.Errorf("%s: %s", code, msg)
}
