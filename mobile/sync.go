package mobile

import (
	"context"
	"net"
	"strconv"
	"time"
)

// Pairing and syncing with the desktop (docs/android/DESIGN.md, section
// 6). Each call blocks: Kotlin makes it off the UI thread.

// PairFor bounds pairing: the desktop's user is asked, and may take a
// while to answer.
const PairFor = 3 * time.Minute

// SyncFor bounds one sync.
const SyncFor = time.Minute

// Desktop is the paired desktop, as DesktopJSON gives it.
type Desktop struct {
	Paired     bool   `json:"paired"`
	ID         string `json:"id,omitempty"`
	Name       string `json:"name,omitempty"`
	LastSyncAt int64  `json:"last_sync_at,omitempty"` // unix ms, 0: not yet
	// The last sync that failed (none since one worked): why, and when
	// (unix ms).
	LastError string `json:"last_error,omitempty"`
	ErrorAt   int64  `json:"error_at,omitempty"`
	// Rejected counts the desktop's changes that couldn't be saved here
	// this past week.
	Rejected int `json:"rejected,omitempty"`
}

// Pair pairs with the desktop whose pairing code (its QR code's text,
// or the code copied from it) is invite. It waits for the desktop's user
// to say yes, then syncs once. It returns the desktop's name.
func (c *Core) Pair(invite string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), PairFor)
	defer cancel()
	d, err := c.svc.PairWithDesktop(ctx, invite)
	if err != nil {
		return "", err
	}
	sctx, scancel := context.WithTimeout(context.Background(), SyncFor)
	defer scancel()
	_, err = c.svc.SyncNow(sctx)
	return d.Name, err
}

// SyncResult is what SyncNow did.
type SyncResult struct {
	Pulled int `json:"pulled"` // changes received
	Pushed int `json:"pushed"` // changes sent
}

// SyncNow syncs with the paired desktop, as a SyncResult in JSON.
func (c *Core) SyncNow() (string, error) {
	c.auto.run.Lock() // not while an automatic sync runs
	defer c.auto.run.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), SyncFor)
	defer cancel()
	res, err := c.svc.SyncNow(ctx)
	if err != nil {
		return "", err
	}
	return mustJSON(SyncResult{Pulled: res.Pulled + res.UsagePulled, Pushed: res.Pushed + res.UsagePushed}), nil
}

// DesktopJSON is the paired desktop, as a Desktop in JSON (paired false
// when there is none).
func (c *Core) DesktopJSON() (string, error) {
	d, ok, err := c.desktop()
	if err != nil || !ok {
		return mustJSON(Desktop{}), err
	}
	out := Desktop{Paired: true, ID: d.ID, Name: d.Name, LastSyncAt: ms(d.LastSyncAt)}
	if st, err := c.svc.SyncStatus(); err == nil {
		out.LastError, out.Rejected = st.LastError, st.RecentRejects(time.Now())
		if st.LastError != "" {
			out.ErrorAt = ms(st.ErrorAt)
		}
	}
	return mustJSON(out), nil
}

func (c *Core) desktop() (d deskPeer, ok bool, err error) {
	peers, err := c.svc.PairedDevices()
	if err != nil || len(peers) == 0 {
		return d, false, err
	}
	return deskPeer{ID: peers[0].ID, Name: peers[0].Name, LastSyncAt: peers[0].LastSyncAt}, true, nil
}

type deskPeer struct {
	ID, Name   string
	LastSyncAt time.Time
}

// Unpair forgets the paired desktop here. (The desktop still lists the
// phone until it's unpaired there too; it can't sync either way.)
func (c *Core) Unpair() error {
	d, ok, err := c.desktop()
	if err != nil || !ok {
		return err
	}
	return c.svc.Unpair(d.ID)
}

// FoundDesktop records a desktop found on the network (Android's
// NsdManager, service "_nogame._tcp", named by its device id): if it is
// the paired one, its address is tried first from now on.
func (c *Core) FoundDesktop(deviceID, host string, port int64) (bool, error) {
	return c.svc.FoundDesktop(deviceID, net.JoinHostPort(host, strconv.FormatInt(port, 10)))
}
