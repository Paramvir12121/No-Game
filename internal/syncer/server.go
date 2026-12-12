package syncer

import (
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"nogame/internal/store"
)

// DefaultPort is the port the desktop listens on for its phone.
const DefaultPort = 47613

// Ports are the ports the desktop may serve on: DefaultPort, or, when that
// is taken as it starts (Windows sets ranges of ports aside for Hyper-V,
// WSL and Docker at each start, and another program may hold it), the
// first of the others that is free. They are far apart, so one range set
// aside doesn't take them all. A phone that can't reach the desktop where
// it was tries its hosts on each.
var Ports = []int{DefaultPort, 37613, 27613, 17613}

// Server is the desktop's side: it pairs a phone (a one-time code, and
// the user's yes), then serves its change log to the paired phone and
// applies the phone's changes. Only a paired device's certificate is let
// past pairing.
type Server struct {
	st  *store.Store
	id  Identity
	log *slog.Logger
	now func() time.Time

	// Confirm asks the user whether to pair with the device named (the
	// desktop's "Pair with Pixel 8?"). It may block until answered.
	Confirm func(name, kind string) bool
	// OnApplied is told which tables the phone's changes wrote, to show
	// them again.
	OnApplied func(tables []string)
	// Timer is the desktop's timer, served to the phone (timer.go); nil:
	// none served.
	Timer TimerHost
	feed  timerFeed
	// Addrs are where the phone can reach this desktop now (host:port),
	// sent with each reply so the phone keeps up with a new address.
	Addrs func() []string

	mu      sync.Mutex
	code    string
	expires time.Time
	http    *http.Server
	// failed: a failure is recorded (NoteError), to clear once the phone
	// is served again.
	failed atomic.Bool
	// fullAt is when it last said every connection was in use (unix s).
	fullAt atomic.Int64
}

// NewServer makes the desktop's sync server for the store.
func NewServer(st *store.Store, log *slog.Logger) (*Server, error) {
	id, err := LoadIdentity(st)
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	s := &Server{st: st, id: id, log: log, now: time.Now}
	if _, ok, _ := st.GetKV(kvLastError); ok {
		s.failed.Store(true)
	}
	return s, nil
}

// NoteError records a failure serving the phone, shown beside its last
// sync until the phone is served again.
func (s *Server) NoteError(msg string) {
	noteError(s.st, s.now(), msg)
	s.failed.Store(true)
}

// Fingerprint is the server's certificate's SHA-256.
func (s *Server) Fingerprint() string { return s.id.Fingerprint }

// TLSConfig asks every client for its certificate (pairing pins it,
// sync checks it), any certificate: they're self-signed.
func (s *Server) TLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{s.id.Cert},
		ClientAuth:   tls.RequireAnyClientCert,
	}
}

// Serve serves on l (a plain TCP listener; TLS is added here) until
// Close.
func (s *Server) Serve(l net.Listener) error {
	hs := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	s.mu.Lock()
	s.http = hs
	s.mu.Unlock()
	err := hs.Serve(tls.NewListener(guard(l, maxConns, s.full), s.TLSConfig()))
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// maxConns is how many connections the server keeps open at once: a
// phone needs two or three (a sync, the timer stream); more waits.
const maxConns = 16

// guard keeps the server to the local network: it drops, before TLS, a
// connection from an address that isn't loopback, private or link-local
// (the computer on a network with a public address, or a port opened in
// the router), and it holds at most limit connections open at once, so
// another device on the Wi-Fi can't tie the server up. A connection that
// finds them all in use waits slotWait for one, then is closed, and full
// is told: it doesn't wait on, with nothing said, while sync looks broken.
func guard(l net.Listener, limit int, full func()) net.Listener {
	return &guardedListener{Listener: l, slots: make(chan struct{}, limit), full: full}
}

// slotWait is how long a connection waits for one of those open to close.
var slotWait = 10 * time.Second

type guardedListener struct {
	net.Listener
	slots chan struct{}
	full  func()
}

func (g *guardedListener) Accept() (net.Conn, error) {
	for {
		c, err := g.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if !localPeer(c.RemoteAddr()) {
			c.Close()
			continue
		}
		select {
		case g.slots <- struct{}{}:
			return &slotConn{Conn: c, free: func() { <-g.slots }}, nil
		default:
		}
		t := time.NewTimer(slotWait)
		select {
		case g.slots <- struct{}{}:
			t.Stop()
			return &slotConn{Conn: c, free: func() { <-g.slots }}, nil
		case <-t.C:
			c.Close()
			if g.full != nil {
				g.full()
			}
		}
	}
}

// slotConn gives its slot back when closed (once).
type slotConn struct {
	net.Conn
	once sync.Once
	free func()
}

func (c *slotConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.free)
	return err
}

// localPeer: the address is on this computer or its local network: a
// loopback, private or link-local address, or one on a subnet of this
// computer's own (a phone with a global IPv6 address on the same Wi-Fi).
func localPeer(a net.Addr) bool {
	ta, ok := a.(*net.TCPAddr)
	if !ok {
		return false
	}
	return localIP(ta.IP, onLinkNets())
}

func localIP(ip net.IP, nets []*net.IPNet) bool {
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return true
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// onLinkNets are the subnets of this computer's interfaces that are up.
func onLinkNets() []*net.IPNet {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []*net.IPNet
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok {
				out = append(out, n)
			}
		}
	}
	return out
}

// Close stops serving.
func (s *Server) Close() error {
	s.mu.Lock()
	hs := s.http
	s.mu.Unlock()
	if hs == nil {
		return nil
	}
	return hs.Close()
}

// StartPairing makes a one-time code, valid for PairingFor, and the
// invite for the QR code, offering addrs. A new code replaces the last.
func (s *Server) StartPairing(addrs []string) (Invite, error) {
	self, err := s.st.Self()
	if err != nil {
		return Invite{}, err
	}
	code, err := newCode()
	if err != nil {
		return Invite{}, err
	}
	s.mu.Lock()
	s.code, s.expires = code, s.now().Add(PairingFor)
	s.mu.Unlock()
	return Invite{V: 1, ID: self.ID, Name: self.Name, Addrs: addrs, FP: s.id.Fingerprint, Code: code}, nil
}

// StopPairing withdraws the code (the pairing dialog closed).
func (s *Server) StopPairing() {
	s.mu.Lock()
	s.code = ""
	s.mu.Unlock()
}

// newCode is 10 characters of an alphabet without look-alikes: about 50
// bits, far past guessing in 5 minutes.
func newCode() (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b), nil
}

// Handler is the server's routes (tests serve it on their own listener).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/pair", s.pair)
	mux.HandleFunc("GET /v1/changes", s.paired(s.pull))
	mux.HandleFunc("POST /v1/changes", s.paired(s.push))
	mux.HandleFunc("GET /v1/usage", s.paired(s.usageOut))
	mux.HandleFunc("POST /v1/usage", s.paired(s.usageIn))
	mux.HandleFunc("POST /v1/categories", s.paired(s.categoriesIn))
	mux.HandleFunc("GET /v1/timer", s.paired(s.timerNow))
	mux.HandleFunc("GET /v1/timer/stream", s.paired(s.timerStream))
	mux.HandleFunc("POST /v1/timer", s.paired(s.timerCmd))
	mux.HandleFunc("POST /v1/timer/unlock/ask", s.paired(s.unlockAsk))
	mux.HandleFunc("POST /v1/timer/unlock", s.paired(s.unlock))
	return mux
}

func clientFP(r *http.Request) string {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return ""
	}
	return Fingerprint(r.TLS.PeerCertificates[0].Raw)
}

func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	fp := clientFP(r)
	var req pairRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || fp == "" || req.ID == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	ok := s.code != "" && s.now().Before(s.expires) && subtle.ConstantTimeCompare([]byte(req.Code), []byte(s.code)) == 1
	s.code = "" // one try: a wrong guess uses it up too, so it can't be guessed at
	s.mu.Unlock()
	if !ok {
		s.log.Warn("sync: a pairing with a wrong or expired code", "from", r.RemoteAddr)
		http.Error(w, "this pairing code is wrong or has expired", http.StatusForbidden)
		return
	}
	if s.Confirm == nil || !s.Confirm(req.Name, req.Kind) {
		http.Error(w, "pairing declined on the desktop", http.StatusForbidden)
		return
	}
	now := s.now().Unix()
	_, err := s.st.DB().Exec(`INSERT INTO devices (id, name, kind, cert_sha256, paired_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, kind = excluded.kind, cert_sha256 = excluded.cert_sha256,
			paired_at = excluded.paired_at, pulled_seq = 0, pushed_seq = 0`,
		req.ID, req.Name, req.Kind, fp, now)
	if err != nil {
		s.log.Error("sync: saving a paired device", "err", err)
		http.Error(w, "couldn't save the pairing", http.StatusInternalServerError)
		return
	}
	self, _ := s.st.Self()
	s.log.Info("sync: paired", "device", req.Name, "kind", req.Kind)
	writeJSON(w, pairReply{ID: self.ID, Name: self.Name, Kind: self.Kind})
}

// fail answers a request the desktop couldn't do, saying why: the phone
// shows it ("the desktop said: saving the phone's changes: ..."), so a
// problem can be told apart from another. The phone is paired, so it may
// know.
func (s *Server) fail(w http.ResponseWriter, what string, err error) {
	s.log.Error("sync: "+what, "err", err)
	s.NoteError(what + ": " + err.Error())
	http.Error(w, what+": "+err.Error(), http.StatusInternalServerError)
}

type peerHandler func(w http.ResponseWriter, r *http.Request, peer store.Device)

// paired lets through only a paired device's certificate.
func (s *Server) paired(h peerHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Addrs != nil {
			w.Header().Set(addrsHeader, strings.Join(s.Addrs(), ","))
		}
		peer, ok, err := peerOf(s.st.DB(), clientFP(r))
		if err != nil {
			s.fail(w, "finding the paired device", err)
			return
		}
		if !ok {
			http.Error(w, "not paired with this desktop", http.StatusUnauthorized)
			return
		}
		h(w, r, peer)
	}
}

// pull sends the change log after since; the peer's own changes, which
// it has, aren't sent back.
func (s *Server) pull(w http.ResponseWriter, r *http.Request, peer store.Device) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	recs, next, more, err := recordsSince(s.st.DB(), since, pageSize, nil, peer.ID)
	if err != nil {
		s.fail(w, "reading its changes", err)
		return
	}
	if recs == nil {
		recs = []Record{}
	}
	ep, err := epoch(s.st)
	if err != nil {
		s.fail(w, "reading its change log's name", err)
		return
	}
	last, err := lastSeq(s.st.DB())
	if err != nil {
		s.fail(w, "reading its change log's end", err)
		return
	}
	s.touch(peer)
	writeJSON(w, changesPage{Records: recs, Next: next, More: more, Epoch: ep, Last: &last})
}

func (s *Server) push(w http.ResponseWriter, r *http.Request, peer store.Device) {
	var page changesPage
	if err := decode(w, r, &page); err != nil || len(page.Records) > pageSize {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	for i := range page.Records {
		page.Records[i].By = peerStamp(page.Records[i].By, peer.ID)
	}
	touched, err := applyAll(s.st.DB(), page.Records, peer.Kind != store.DeviceAndroid)
	if err != nil {
		s.fail(w, "saving the phone's changes", err)
		return
	}
	s.touch(peer)
	if len(touched) > 0 && s.OnApplied != nil {
		s.OnApplied(touched)
	}
	writeJSON(w, pushReply{Applied: len(page.Records)})
}

// peerStamp is the device a pushed change is stamped with: the pusher's
// own changes as its, others' as sent (a change it received and passes
// on keeps its maker).
func peerStamp(by, peer string) string {
	if by == "" {
		return peer
	}
	return by
}

func (s *Server) touch(peer store.Device) {
	_, err := s.st.DB().Exec(`UPDATE devices SET last_sync_at = ? WHERE id = ?`, s.now().Unix(), peer.ID)
	if err != nil {
		s.log.Warn("sync: noting the last sync", "err", err)
	}
	if s.failed.Swap(false) {
		clearError(s.st)
	}
}

// full is told a connection was closed because every one the server
// holds was in use; it says so at most once a minute.
func (s *Server) full() {
	now := s.now().Unix()
	if last := s.fullAt.Load(); now-last < 60 || !s.fullAt.CompareAndSwap(last, now) {
		return
	}
	msg := fmt.Sprintf("every connection the desktop holds (%d) was in use, and one from the phone was turned away", maxConns)
	s.log.Warn("sync: " + msg)
	s.NoteError(msg)
}

// decode reads a request's JSON (numbers kept exact), up to 64 MB.
func decode(w http.ResponseWriter, r *http.Request, into any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20))
	dec.UseNumber()
	return dec.Decode(into)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("sync: writing a reply", "err", fmt.Sprint(err))
	}
}
