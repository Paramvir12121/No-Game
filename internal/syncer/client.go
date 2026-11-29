package syncer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"nogame/internal/store"
)

// Client is the phone's side: it pairs with the desktop from its QR code,
// then syncs with it: the desktop's changes pulled, its own pushed.
type Client struct {
	st  *store.Store
	id  Identity
	log *slog.Logger
	now func() time.Time

	// OnApplied is told which tables the desktop's changes wrote.
	OnApplied func(tables []string)
	// Timeout bounds each request.
	Timeout time.Duration
}

// NewClient makes the phone's sync client for the store.
func NewClient(st *store.Store, log *slog.Logger) (*Client, error) {
	id, err := LoadIdentity(st)
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	return &Client{st: st, id: id, log: log, now: time.Now, Timeout: 20 * time.Second}, nil
}

// Errors the phone shows.
var (
	ErrNotPaired   = errors.New("not paired with a desktop")
	ErrUnreachable = errors.New("can't reach the desktop: is it on, and on the same Wi-Fi?")
	ErrBadInvite   = errors.New("this isn't a No-Game pairing code")
)

// ParseInvite reads a QR code's text.
func ParseInvite(text string) (Invite, error) {
	var inv Invite
	if err := json.Unmarshal([]byte(text), &inv); err != nil || inv.V != 1 || inv.ID == "" || inv.FP == "" || inv.Code == "" || len(inv.Addrs) == 0 {
		return Invite{}, ErrBadInvite
	}
	return inv, nil
}

// Pair pairs with the desktop that showed the invite: each address in
// turn, its certificate checked against the invite's, until one answers.
// The desktop asks its user first, so this waits for their answer.
func (c *Client) Pair(ctx context.Context, invite string) (store.Device, error) {
	inv, err := ParseInvite(invite)
	if err != nil {
		return store.Device{}, err
	}
	self, err := c.st.Self()
	if err != nil {
		return store.Device{}, err
	}
	body, _ := json.Marshal(pairRequest{Code: inv.Code, ID: self.ID, Name: self.Name, Kind: self.Kind})
	hc := c.httpClient(inv.FP, 0) // the desktop's user is asked: no timeout but ctx's
	var lastErr error = ErrUnreachable
	for _, addr := range inv.Addrs {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/pair", bytes.NewReader(body))
		resp, err := hc.Do(req)
		if err != nil {
			c.log.Info("sync: pairing", "addr", addr, "err", err)
			continue
		}
		var rep pairReply
		err = readReply(resp, &rep)
		if err != nil {
			lastErr = err
			if resp.StatusCode == http.StatusForbidden {
				return store.Device{}, err // the code or the user said no: no other address will say yes
			}
			continue
		}
		if rep.ID != inv.ID {
			return store.Device{}, errors.New("the desktop answered with another identity")
		}
		addrs := append([]string{addr}, slices.DeleteFunc(slices.Clone(inv.Addrs), func(a string) bool { return a == addr })...)
		_, err = c.st.DB().Exec(`INSERT INTO devices (id, name, kind, cert_sha256, addrs, paired_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, kind = excluded.kind, cert_sha256 = excluded.cert_sha256,
				addrs = excluded.addrs, paired_at = excluded.paired_at, pulled_seq = 0, pushed_seq = 0`,
			rep.ID, rep.Name, rep.Kind, inv.FP, strings.Join(addrs, ","), c.now().Unix())
		if err != nil {
			return store.Device{}, err
		}
		return store.Device{ID: rep.ID, Name: rep.Name, Kind: rep.Kind}, nil
	}
	return store.Device{}, lastErr
}

// Result is what a sync did.
type Result struct {
	Pulled, Pushed int      // records received, sent
	Tables         []string // tables the received ones wrote
	// UsagePushed, UsagePulled: app-use rows sent and received.
	UsagePushed, UsagePulled int
}

type peer struct {
	store.Device
	fp        string
	addrs     []string
	pulled    int64
	pushedSeq int64
}

func (c *Client) peer() (peer, error) {
	var p peer
	var addrs string
	err := c.st.DB().QueryRow(`SELECT id, name, kind, cert_sha256, addrs, pulled_seq, pushed_seq FROM devices
		WHERE self = 0 AND cert_sha256 <> '' ORDER BY paired_at DESC LIMIT 1`).
		Scan(&p.ID, &p.Name, &p.Kind, &p.fp, &addrs, &p.pulled, &p.pushedSeq)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotPaired
	}
	p.addrs = splitAddrs(addrs)
	return p, err
}

// Sync syncs with the paired desktop: its changes since the last sync
// pulled and applied (all of them first, then applied together, so rows
// come before the rows that refer to them), then this device's pushed.
func (c *Client) Sync(ctx context.Context) (Result, error) {
	p, err := c.peer()
	if err != nil {
		return Result{}, err
	}
	hc := c.httpClient(p.fp, c.Timeout)
	addr, err := c.reach(ctx, hc, p)
	if err != nil {
		return Result{}, err
	}
	base := "https://" + addr

	// Pull.
	var recs []Record
	cursor := p.pulled
	for {
		var page changesPage
		if err := c.get(ctx, hc, base+"/v1/changes?since="+strconv.FormatInt(cursor, 10), &page); err != nil {
			return Result{}, err
		}
		recs = append(recs, page.Records...)
		cursor = page.Next
		if !page.More {
			break
		}
	}
	res := Result{Pulled: len(recs)}
	if len(recs) > 0 {
		res.Tables, err = applyAll(c.st.DB(), recs, p.Kind != store.DeviceAndroid)
		if err != nil {
			return res, err
		}
	}
	if _, err := c.st.DB().Exec(`UPDATE devices SET pulled_seq = ? WHERE id = ?`, cursor, p.ID); err != nil {
		return res, err
	}

	// Push: this device's changes, not the desktop's own tables, nor the
	// changes just received from it.
	self, err := c.st.Self()
	if err != nil {
		return res, err
	}
	skip := func(t table) bool { return t.desktopOnly && self.Kind == store.DeviceAndroid }
	seq := p.pushedSeq
	for {
		out, next, more, err := recordsSince(c.st.DB(), seq, pageSize, skip, p.ID)
		if err != nil {
			return res, err
		}
		if len(out) > 0 {
			var rep pushReply
			if err := c.post(ctx, hc, base+"/v1/changes", changesPage{Records: out}, &rep); err != nil {
				return res, err
			}
			res.Pushed += len(out)
		}
		seq = next
		if _, err := c.st.DB().Exec(`UPDATE devices SET pushed_seq = ?, last_sync_at = ? WHERE id = ?`, seq, c.now().Unix(), p.ID); err != nil {
			return res, err
		}
		if !more {
			break
		}
	}
	res.UsagePushed, res.UsagePulled, err = c.syncUsage(ctx, hc, base, p)
	if err != nil {
		return res, err
	}
	if res.UsagePulled > 0 {
		res.Tables = append(res.Tables, "device_app_usage")
	}
	if len(res.Tables) > 0 && c.OnApplied != nil {
		c.OnApplied(res.Tables)
	}
	return res, nil
}

// reach finds an address the desktop answers on, the last that worked
// first, and remembers it first for next time.
func (c *Client) reach(ctx context.Context, hc *http.Client, p peer) (string, error) {
	for i, addr := range p.addrs {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+"/v1/changes?since="+strconv.FormatInt(1<<62, 10), nil)
		resp, err := hc.Do(req)
		if err != nil {
			continue
		}
		err = readReply(resp, &changesPage{})
		if err != nil {
			return "", err // it answered, but no: unpaired there, say
		}
		if i > 0 {
			addrs := append([]string{addr}, slices.Delete(slices.Clone(p.addrs), i, i+1)...)
			c.st.DB().Exec(`UPDATE devices SET addrs = ? WHERE id = ?`, strings.Join(addrs, ","), p.ID)
		}
		return addr, nil
	}
	return "", ErrUnreachable
}

func (c *Client) httpClient(fp string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{TLSClientConfig: clientTLS(c.id, fp), ForceAttemptHTTP2: true}}
}

func (c *Client) get(ctx context.Context, hc *http.Client, url string, into any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w (%v)", ErrUnreachable, err)
	}
	return readReply(resp, into)
}

func (c *Client) post(ctx context.Context, hc *http.Client, url string, body, into any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w (%v)", ErrUnreachable, err)
	}
	return readReply(resp, into)
}

// readReply decodes a 200's JSON into into, or makes an error of the
// server's message.
func readReply(resp *http.Response, into any) error {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("the desktop said: %s", strings.TrimSpace(string(msg)))
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	return dec.Decode(into)
}
