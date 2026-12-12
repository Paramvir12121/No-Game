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
	"net"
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
	// ErrDesktopChanged: the desktop answered with another certificate
	// than the one paired with (No-Game reinstalled there, or its data
	// restored from before the pairing). Trying again won't help.
	ErrDesktopChanged = errors.New("the desktop isn't the one this phone was paired with any more (No-Game was reinstalled there, or its data restored): pair the phone again")
	// ErrForgotten: the desktop answered, but doesn't know this phone.
	ErrForgotten = errors.New("the desktop doesn't know this phone any more (unpaired there, or its data restored): pair the phone again")
)

// netErr is a request that got no answer: the desktop not there
// (ErrUnreachable, worth trying again), or there with another
// certificate (ErrDesktopChanged, which only pairing again mends).
func netErr(err error) error {
	if errors.Is(err, errWrongCert) {
		return ErrDesktopChanged
	}
	return fmt.Errorf("%w (%v)", ErrUnreachable, err)
}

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
	defer hc.CloseIdleConnections()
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
//
// A sync that fails is recorded (ReadStatus), until one works.
func (c *Client) Sync(ctx context.Context) (Result, error) {
	res, err := c.sync(ctx)
	switch {
	case err == nil:
		clearError(c.st)
	case worthNoting(err):
		noteError(c.st, c.now(), err.Error())
	}
	return res, err
}

func (c *Client) sync(ctx context.Context) (Result, error) {
	p, err := c.peer()
	if err != nil {
		return Result{}, err
	}
	hc := c.httpClient(p.fp, c.Timeout)
	defer hc.CloseIdleConnections() // a client per sync: its connections go with it
	addr, err := c.reach(ctx, hc, p)
	if err != nil {
		return Result{}, err
	}
	base := "https://" + addr

	// Pull.
	var recs []Record
	cursor := p.pulled
	first := true
	for {
		var page changesPage
		if err := c.get(ctx, hc, base+"/v1/changes?since="+strconv.FormatInt(cursor, 10), &page); err != nil {
			return Result{}, err
		}
		if first {
			first = false
			if why := c.wentBack(p, page, cursor); why != "" {
				// From the start, both ways: what it had of the phone's
				// since its backup went with the restore. Changes taken
				// twice are no harm (the later wins).
				c.log.Warn("sync: "+why+": syncing everything again", "desktop", p.Name)
				if _, err := c.st.DB().Exec(`UPDATE devices SET pulled_seq = 0, pushed_seq = 0 WHERE id = ?`, p.ID); err != nil {
					return Result{}, err
				}
				cursor, p.pushedSeq = 0, 0
				continue
			}
		}
		recs = append(recs, page.Records...)
		cursor = page.Next
		if !page.More {
			break
		}
	}
	res := Result{Pulled: len(recs)}
	// What was written is shown, even if a later step fails.
	defer func() {
		if len(res.Tables) > 0 && c.OnApplied != nil {
			c.OnApplied(res.Tables)
		}
	}()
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
	changed, err := c.syncCategories(ctx, hc, base)
	if err != nil {
		return res, err
	}
	if changed {
		res.Tables = append(res.Tables, tableCategories)
	}
	return res, nil
}

// wentBack says why the desktop's change log went back since the phone
// last read it (a restore from a backup), or "": its name changed, or it
// ends before where the phone had read to. The name seen is kept.
func (c *Client) wentBack(p peer, page changesPage, cursor int64) string {
	why := ""
	if page.Epoch != "" {
		key := kvEpochOf + p.ID
		was, ok, err := c.st.GetKV(key)
		if err == nil && was != page.Epoch {
			if ok {
				why = "the desktop's data was restored"
			}
			if err := c.st.SetKV(key, page.Epoch); err != nil {
				c.log.Warn("sync: keeping the desktop's change log's name", "err", err)
			}
		}
	}
	if why == "" && page.Last != nil && *page.Last < cursor {
		why = "the desktop's change log ends before where this phone had read to"
	}
	return why
}

// reach finds the address the desktop answers at: all it is known at are
// tried at once (an old one that no longer answers can't hold up the
// others), the first to answer wins. If none answers, the same hosts are
// tried on each of the ports the desktop may serve on (Ports): it moves
// to another when its own is taken at start-up, and the phone, finding
// it there, needn't be paired again. The desktop's reply says where it is
// now: those become the addresses known, the one that answered first.
func (c *Client) reach(ctx context.Context, hc *http.Client, p peer) (string, error) {
	if len(p.addrs) == 0 {
		return "", ErrUnreachable
	}
	addr, err := c.probe(ctx, hc, p, p.addrs)
	if err == nil || !errors.Is(err, ErrUnreachable) {
		return addr, err
	}
	if more := otherPorts(p.addrs); len(more) > 0 {
		if addr, err2 := c.probe(ctx, hc, p, more); err2 == nil {
			c.log.Info("sync: the desktop answered on another port", "addr", addr)
			return addr, nil
		}
	}
	return "", err
}

// otherPorts is each host of addrs on each of Ports, but for the
// addresses already in addrs.
func otherPorts(addrs []string) []string {
	var out []string
	for _, a := range addrs {
		host, _, err := net.SplitHostPort(a)
		if err != nil {
			continue
		}
		for _, port := range Ports {
			hp := net.JoinHostPort(host, strconv.Itoa(port))
			if !slices.Contains(addrs, hp) && !slices.Contains(out, hp) {
				out = append(out, hp)
			}
		}
	}
	return out
}

// probe asks each of addrs at once whether the desktop is there; the
// first to answer wins, and is kept, with where the desktop says it is.
func (c *Client) probe(ctx context.Context, hc *http.Client, p peer, addrs []string) (string, error) {
	type answer struct {
		addr string
		now  []string // where the desktop says it is
		err  error
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	answers := make(chan answer, len(addrs))
	for _, addr := range addrs {
		go func() {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+"/v1/changes?since="+strconv.FormatInt(1<<62, 10), nil)
			resp, err := hc.Do(req)
			if err != nil {
				e := netErr(err)
				if errors.Is(e, ErrUnreachable) {
					e = ErrUnreachable
				}
				answers <- answer{addr: addr, err: e}
				return
			}
			now := splitAddrs(resp.Header.Get(addrsHeader))
			answers <- answer{addr: addr, now: now, err: readReply(resp, &changesPage{})}
		}()
	}
	err := ErrUnreachable
	for range addrs {
		a := <-answers
		if a.err == nil {
			c.keepAddrs(p, append([]string{a.addr}, a.now...))
			return a.addr, nil
		}
		if !errors.Is(a.err, ErrUnreachable) {
			err = a.err // it answered, but no: unpaired there, say
		}
	}
	return "", err
}

// maxAddrs bounds the addresses kept for the desktop.
const maxAddrs = 8

// addrsHeader carries, on the desktop's replies, where it can be reached.
const addrsHeader = "Nogame-Addrs"

// keepAddrs keeps addrs (the best first) as where the desktop is, if they
// differ from what's kept: without repeats, nor addresses that can't be
// dialled without the interface they're on (IPv6 link-local), at most
// maxAddrs.
func (c *Client) keepAddrs(p peer, addrs []string) {
	var out []string
	for _, a := range addrs {
		if !slices.Contains(out, a) && usableAddr(a) {
			out = append(out, a)
		}
	}
	if len(out) > maxAddrs {
		out = out[:maxAddrs]
	}
	if slices.Equal(out, p.addrs) || len(out) == 0 {
		return
	}
	c.st.DB().Exec(`UPDATE devices SET addrs = ? WHERE id = ?`, strings.Join(out, ","), p.ID)
}

// usableAddr: a host:port with an IP that can be dialled as it is.
func usableAddr(hp string) bool {
	host, _, err := net.SplitHostPort(hp)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified()
}

func (c *Client) httpClient(fp string, timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{
		TLSClientConfig:   clientTLS(c.id, fp),
		ForceAttemptHTTP2: true,
		// A desktop that isn't there is given up on soon: the Wi-Fi gone,
		// or an old address.
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 15 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
	}}
}

func (c *Client) get(ctx context.Context, hc *http.Client, url string, into any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	resp, err := hc.Do(req)
	if err != nil {
		return netErr(err)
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
		return netErr(err)
	}
	return readReply(resp, into)
}

// replyError is a reply other than 200: its status and the server's message.
type replyError struct {
	status int
	msg    string
}

func (e *replyError) Error() string { return "the desktop said: " + e.msg }

// notFound reports whether err is a 404: a desktop too old to know the request.
func notFound(err error) bool {
	var r *replyError
	return errors.As(err, &r) && r.status == http.StatusNotFound
}

// readReply decodes a 200's JSON into into, or makes an error of the
// server's message.
func readReply(resp *http.Response, into any) error {
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrForgotten
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return &replyError{status: resp.StatusCode, msg: strings.TrimSpace(string(msg))}
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	return dec.Decode(into)
}
