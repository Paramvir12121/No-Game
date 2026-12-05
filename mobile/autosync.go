package mobile

import (
	"context"
	"sync"
	"time"
)

// Syncing by itself (docs/android/DESIGN.md, section 6): a few seconds
// after something changes on the phone, at once when the linked desktop
// says its records changed, and each minute while linked. Each is quiet:
// a desktop that can't be reached is tried again next time. Sync now and
// these take turns (autoSync.run), never two at once.

const (
	afterChange    = 3 * time.Second // a burst of changes is synced once
	afterDesktop   = time.Second
	whileLinked    = time.Minute
	autoSyncFor    = 30 * time.Second
	retryFirst     = 30 * time.Second
	retryMost      = 5 * time.Minute
	syncedListener = "synced" // what the listener hears after a sync that brought something
)

type autoSync struct {
	run     sync.Mutex // one sync at a time, automatic or asked for
	mu      sync.Mutex
	timer   *time.Timer
	syncing bool          // a sync runs
	again   bool          // something changed while it ran: sync once more after
	due     bool          // a sync is set to start
	retry   time.Duration // after a failed sync, the wait before the next try
	stopped bool
}

// syncSoon syncs after d, unless one is already due sooner.
func (c *Core) syncSoon(d time.Duration) {
	c.auto.mu.Lock()
	defer c.auto.mu.Unlock()
	if c.auto.stopped {
		return
	}
	if c.auto.syncing {
		// Maybe the changes the sync brought, maybe a new one: one more
		// sync after settles it (it brings nothing, and nothing follows).
		c.auto.again = true
		return
	}
	if c.auto.timer != nil {
		c.auto.timer.Stop()
	}
	c.auto.due = true
	c.auto.timer = time.AfterFunc(d, c.autoSyncNow)
}

func (c *Core) autoSyncNow() {
	c.auto.mu.Lock()
	c.auto.due = false
	c.auto.mu.Unlock()
	if _, ok, err := c.desktop(); err != nil || !ok {
		return
	}
	brought, err := c.syncOnce(autoSyncFor)
	c.auto.mu.Lock()
	if err != nil {
		// The desktop off, the Wi-Fi gone: tried again later, less often
		// the longer it lasts, so what changed here still gets there.
		c.auto.retry = min(max(2*c.auto.retry, retryFirst), retryMost)
	} else {
		c.auto.retry = 0
	}
	wait := c.auto.retry
	c.auto.mu.Unlock()
	if err != nil {
		c.log("syncing by itself", err)
		c.syncSoon(wait)
		return
	}
	if brought {
		c.notify(syncedListener)
	}
}

// syncOnce syncs, one at a time; brought: changes came or went.
func (c *Core) syncOnce(limit time.Duration) (brought bool, err error) {
	c.auto.run.Lock()
	defer c.auto.run.Unlock()
	c.auto.mu.Lock()
	c.auto.syncing = true
	c.auto.mu.Unlock()
	defer func() {
		c.auto.mu.Lock()
		c.auto.syncing = false
		again := c.auto.again
		c.auto.again = false
		c.auto.mu.Unlock()
		if again {
			c.syncSoon(afterChange)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	res, err := c.svc.SyncNow(ctx)
	if err != nil {
		return false, err
	}
	return res.Pulled+res.Pushed+res.UsagePulled+res.UsagePushed > 0 || len(res.Tables) > 0, nil
}

// syncWhileLinked syncs each minute while the link is open, until ctx ends.
func (c *Core) syncWhileLinked(ctx context.Context) {
	t := time.NewTicker(whileLinked)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.link.mu.Lock()
			open := c.link.open
			c.link.mu.Unlock()
			if open {
				c.syncSoon(0)
			}
		}
	}
}

func (c *Core) stopAutoSync() {
	c.auto.mu.Lock()
	c.auto.stopped = true
	if c.auto.timer != nil {
		c.auto.timer.Stop()
	}
	c.auto.mu.Unlock()
}
