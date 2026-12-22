package syncer

import (
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"
	"time"

	"nogame/internal/store"
)

// pageSize is how many changes one request carries at most.
const pageSize = 500

// pushSize is how many the phone sends at once: fewer, to leave room for
// the rows those belong to (withParents).
const pushSize = 200

// Invite is what the desktop's QR code holds, for the phone to pair:
// where to reach the desktop, the certificate to pin, and a one-time code.
type Invite struct {
	V     int      `json:"v"`
	ID    string   `json:"id"`    // the desktop's device id
	Name  string   `json:"name"`  // its name
	Addrs []string `json:"addrs"` // host:port, the ones to try in turn
	FP    string   `json:"fp"`    // its certificate's SHA-256
	Code  string   `json:"code"`  // one-time, valid for PairingFor
}

// PairingFor is how long a pairing code works.
const PairingFor = 5 * time.Minute

type pairRequest struct {
	Code string `json:"code"`
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type pairReply struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type changesPage struct {
	Records []Record `json:"records"`
	Next    int64    `json:"next"` // the cursor to read from next
	More    bool     `json:"more"`
}

type pushReply struct {
	Applied int `json:"applied"`
}

// recordsSince reads this device's change log after seq, at most limit
// entries, as records. skip leaves tables out (the phone doesn't send
// the desktop's own tables back), and changes made by device skipBy (the
// other device's, received from it: no echo). next is the cursor after
// the entries read (records left out included).
func recordsSince(db *sql.DB, seq int64, limit int, skip func(table) bool, skipBy string) (recs []Record, next int64, more bool, err error) {
	cs, err := storeChanges(db, seq, limit+1)
	if err != nil {
		return nil, seq, false, err
	}
	if len(cs) > limit {
		cs, more = cs[:limit], true
	}
	next = seq
	for _, c := range cs {
		next = c.Seq
		t, ok := tableNamed(c.Tbl)
		if !ok || (skip != nil && skip(t)) {
			continue
		}
		if c.Op == "delete" {
			recs = append(recs, Record{Seq: c.Seq, Tbl: c.Tbl, UID: c.UID, Op: "delete", At: c.At})
			continue
		}
		r, err := export(db, t, c.UID)
		if errors.Is(err, errGone) {
			continue
		}
		if err != nil {
			return nil, seq, false, err
		}
		if skipBy != "" && r.By == skipBy {
			continue
		}
		r.Seq = c.Seq
		recs = append(recs, r)
	}
	if more {
		if recs, err = withParents(db, recs, next); err != nil {
			return nil, seq, false, err
		}
	}
	return recs, next, more, nil
}

// withParents adds the rows a page's rows belong to whose own change comes
// on a later page (a task edited again after its sub-task was made): the
// other side takes each page by itself, and would leave the sub-task out,
// or keep a session without its task. They are sent again in their turn,
// which changes nothing.
func withParents(db *sql.DB, recs []Record, next int64) ([]Record, error) {
	have := map[string]bool{}
	for _, r := range recs {
		have[r.UID] = true
	}
	for i := 0; i < len(recs); i++ { // (those added have parents of their own)
		t, _ := tableNamed(recs[i].Tbl)
		for c, rf := range t.refs {
			uid, _ := recs[i].Row[c].(string)
			if uid == "" || rf.to == "" || have[uid] || len(recs) >= pageSize {
				continue
			}
			var seq int64
			err := db.QueryRow(`SELECT seq FROM sync_changes WHERE tbl = ? AND uid = ? AND op = 'upsert' AND seq > ?`, rf.to, uid, next).Scan(&seq)
			if errors.Is(err, sql.ErrNoRows) {
				continue // sent before
			}
			if err != nil {
				return nil, err
			}
			pt, _ := tableNamed(rf.to)
			p, err := export(db, pt, uid)
			if errors.Is(err, errGone) {
				continue
			}
			if err != nil {
				return nil, err
			}
			p.Seq = seq
			have[uid] = true
			recs = append(recs, p)
		}
	}
	return recs, nil
}

func storeChanges(db *sql.DB, seq int64, limit int) ([]store.Change, error) {
	rows, err := db.Query(`SELECT seq, tbl, uid, op, at FROM sync_changes WHERE seq > ? ORDER BY seq LIMIT ?`, seq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []store.Change
	for rows.Next() {
		var c store.Change
		if err := rows.Scan(&c.Seq, &c.Tbl, &c.UID, &c.Op, &c.At); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// applyAll applies records received from a device, in one transaction:
// rows referred to before the rows referring to them, and within a table
// in the order they changed. It reports the tables written.
func applyAll(db *sql.DB, recs []Record, fromDesktop bool) ([]string, error) {
	recs = slices.Clone(recs)
	slices.SortStableFunc(recs, func(a, b Record) int {
		if d := rank(a.Tbl) - rank(b.Tbl); d != 0 {
			return d
		}
		switch {
		case a.Seq < b.Seq:
			return -1
		case a.Seq > b.Seq:
			return 1
		}
		return 0
	})
	// A change whose error ended the whole transaction (SQLite does that
	// for some errors, and then has no savepoint to go back to) is left
	// out and the batch written again without it.
	skip := map[int]bool{}
	for len(skip) <= len(recs) {
		touched, bad, err := applyOnce(db, recs, skip, fromDesktop)
		if bad < 0 {
			return touched, err
		}
		skip[bad] = true
	}
	return nil, errors.New("applying changes: every change ended the transaction")
}

// applyOnce is one try at applyAll, without the changes in skip. If a
// change that can never be written here ended the transaction, nothing is
// written and bad is its index; otherwise bad is -1.
func applyOnce(db *sql.DB, recs []Record, skip map[int]bool, fromDesktop bool) (touched []string, bad int, err error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, -1, err
	}
	defer tx.Rollback()
	for i, r := range recs {
		if skip[i] {
			continue
		}
		// Each change on its own: one that can never be written here (it
		// breaks a rule of this database) is left out, logged, rather than
		// holding up every sync after it; one that failed for now (the
		// database busy) fails the lot, to be tried again.
		if _, err := tx.Exec(`SAVEPOINT rec`); err != nil {
			return nil, -1, err
		}
		res, err := apply(tx, r, fromDesktop)
		if err != nil {
			if transient(err) {
				return nil, -1, fmt.Errorf("applying a change to %s: %w", r.Tbl, err)
			}
			if _, rerr := tx.Exec(`ROLLBACK TO rec`); rerr != nil {
				// The error ended the transaction, savepoint and all.
				slog.Warn("sync: a change that can't be written here ended the batch; trying again without it",
					"table", r.Tbl, "uid", r.UID, "err", err, "rollback", rerr)
				return nil, i, nil
			}
			slog.Warn("sync: a change that can't be written here, left out", "table", r.Tbl, "uid", r.UID, "err", err)
		}
		if _, err := tx.Exec(`RELEASE rec`); err != nil {
			return nil, -1, err
		}
		if err == nil && res == applied && !slices.Contains(touched, r.Tbl) {
			touched = append(touched, r.Tbl)
		}
	}
	return touched, -1, tx.Commit()
}

// transient: an error that may not happen next time (the database busy
// or locked, the disk), as against one about the change itself.
func transient(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, s := range []string{"locked", "busy", "disk i/o", "interrupted", "out of memory", "no space", "full", "readonly"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// peerOf is the paired device with a certificate.
func peerOf(db *sql.DB, fp string) (store.Device, bool, error) {
	d := store.Device{}
	err := db.QueryRow(`SELECT id, name, kind FROM devices WHERE self = 0 AND cert_sha256 = ? AND cert_sha256 <> ''`, fp).
		Scan(&d.ID, &d.Name, &d.Kind)
	if errors.Is(err, sql.ErrNoRows) {
		return d, false, nil
	}
	return d, err == nil, err
}

// pinned is a TLS check that the other side's certificate is the one
// paired with (fp), whoever signed it: nobody does, they're self-signed.
func pinned(fp string) func([][]byte, [][]*x509.Certificate) error {
	return func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) == 0 || Fingerprint(raw[0]) != fp {
			return errors.New("not the paired device's certificate")
		}
		return nil
	}
}

func clientTLS(id Identity, fp string) *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{id.Cert},
		// The usual checks (a known authority, the host name) don't apply
		// to a self-signed certificate: VerifyPeerCertificate pins it.
		InsecureSkipVerify:    true, //nolint:gosec // pinned below
		VerifyPeerCertificate: pinned(fp),
	}
}

// LocalAddrs are this computer's addresses on its local networks, with
// port: what the QR code offers the phone. Loopback and link-local
// addresses are left out; IPv4 first.
func LocalAddrs(port int) []string {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var v4, v6 []string
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			n, ok := a.(*net.IPNet)
			if !ok || !n.IP.IsPrivate() {
				continue
			}
			hp := net.JoinHostPort(n.IP.String(), fmt.Sprint(port))
			if n.IP.To4() != nil {
				v4 = append(v4, hp)
			} else {
				v6 = append(v6, hp)
			}
		}
	}
	return append(v4, v6...)
}

func splitAddrs(s string) []string {
	var out []string
	for a := range strings.SplitSeq(s, ",") {
		if a = strings.TrimSpace(a); a != "" {
			out = append(out, a)
		}
	}
	return out
}
