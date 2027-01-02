package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"nogame/internal/focus"
	"nogame/internal/store"
	"nogame/internal/syncer"
)

// Sync with the other device (docs/android/DESIGN.md, section 6): the
// desktop serves (syncer.Server), the phone connects (syncer.Client).
// Either way, what a sync wrote is shown again (Synced).

// syncState is the service's part in syncing.
type syncState struct {
	mu     sync.Mutex
	server *syncer.Server
	ln     net.Listener
	port   int
	client *syncer.Client
	mdns   *syncer.Announcer // the desktop announced on the network while it serves
	// stopWatch ends the watch on this computer's addresses.
	stopWatch chan struct{}
	// gen counts the server's starts and stops: a server that stopped
	// with gen unchanged stopped by itself, and is started again.
	gen   int
	retry time.Duration // the last pause before starting it again
	// handed: Voxel Study serves the phone now (syncHandOver).
	handed bool
}

// syncRetry is the first pause before the server, stopped by itself, is
// started again; it doubles up to a minute while it keeps stopping.
var syncRetry = time.Second

// addrsEvery is how often the desktop looks whether its addresses
// changed (another Wi-Fi, a new lease), to announce the new ones.
var addrsEvery = 30 * time.Second

// SyncPort is the port the desktop serves its phone on.
var SyncPort = syncer.DefaultPort

// SyncAddrs are the addresses the pairing code offers the phone, for a
// port: the computer's on its local networks. Tests replace it.
var SyncAddrs = syncer.LocalAddrs

// Synced shows what a sync wrote: the settings and lists read again
// (and the timer's settings applied), the screens told.
func (s *Service) Synced(tables []string) {
	has := func(names ...string) bool {
		for _, n := range names {
			if slices.Contains(tables, n) {
				return true
			}
		}
		return false
	}
	if has("settings", "schedules", "schedule_exceptions") {
		s.logged("reading what a sync changed", s.reload())
	}
	if has("settings") {
		s.timer.SetConfig(focus.ConfigFrom(s.Settings()))
		s.emit(Event{Kind: EvSettings})
	}
	if has("schedules", "schedule_exceptions") {
		s.emit(Event{Kind: EvSchedules})
	}
	if has("tasks", "subtasks", "projects", "task_log") {
		s.emit(Event{Kind: EvTasks})
	}
	if has("notes") {
		s.emit(Event{Kind: EvNotes})
	}
	if has("focus_sessions", "time_entries", "break_returns", "device_app_usage", "phone_app_categories") {
		s.emit(Event{Kind: EvTime})
	}
}

// --- The desktop: serving the phone.

// startSyncServer serves the paired phones, if there are any (or always,
// when pairing). It does nothing on the phone, or if already serving.
func (s *Service) startSyncServer(always bool) error {
	if s.companion {
		return nil
	}
	s.sync.mu.Lock()
	defer s.sync.mu.Unlock()
	if s.sync.ln != nil {
		return nil
	}
	if s.sync.handed { // Voxel Study serves it
		if always {
			return errVoxelSyncs
		}
		return nil
	}
	if !always {
		peers, err := s.st.PairedDevices()
		if err != nil || len(peers) == 0 {
			return err
		}
	}
	if s.sync.server == nil {
		srv, err := syncer.NewServer(s.st, s.log)
		if always && errors.Is(err, syncer.ErrSealedElsewhere) {
			// A database from another computer: pairing anew is the way out.
			if _, err = syncer.RenewIdentity(s.st); err == nil {
				srv, err = syncer.NewServer(s.st, s.log)
			}
		}
		if err != nil {
			return err
		}
		srv.OnApplied = s.Synced
		srv.Timer = timerHost{s}
		s.sync.server = srv
	}
	ln, err := s.listenSync()
	if err != nil {
		return err
	}
	s.sync.ln, s.sync.port = ln, ln.Addr().(*net.TCPAddr).Port
	srv := s.sync.server
	port := s.sync.port
	// The address finder is taken once, here: the goroutines below don't
	// read the variable again (a test swaps it, and back).
	addrsOf := SyncAddrs
	srv.Addrs = func() []string { return addrsOf(port) }
	s.sync.gen++
	go s.serveSync(srv, ln, s.sync.gen)
	// Announced on the network, so the phone finds a new address. Sync
	// works without it (the addresses the phone knows), so a failure is
	// only logged.
	if self, err := s.st.Self(); err == nil {
		a, err := syncer.Announce(self.ID, self.Name, s.sync.port)
		s.logged("announcing the sync server on the network", err)
		s.sync.mdns = a
		stop := make(chan struct{})
		s.sync.stopWatch = stop
		go s.watchAddrs(self, port, addrsOf, stop)
	}
	return nil
}

// watchAddrs announces the desktop again when its addresses change, so a
// phone looking for it finds where it is now, not where it was.
func (s *Service) watchAddrs(self store.Device, port int, addrsOf func(int) []string, stop chan struct{}) {
	last := strings.Join(addrsOf(port), ",")
	t := time.NewTicker(addrsEvery)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		now := strings.Join(addrsOf(port), ",")
		if now == last {
			continue
		}
		last = now
		s.sync.mu.Lock()
		if s.sync.stopWatch == stop { // still serving
			if s.sync.mdns != nil {
				s.sync.mdns.Close()
			}
			a, err := syncer.Announce(self.ID, self.Name, port)
			s.logged("announcing the sync server on the network again", err)
			s.sync.mdns = a
		}
		s.sync.mu.Unlock()
	}
}

// kvSyncPort is the port the desktop last served its phone on.
const kvSyncPort = "sync.port"

// listenSync listens for the phone on the port it knows the desktop by:
// the one served on last time, else SyncPort, else the first free of
// syncer.Ports (Windows may have set the port aside since, or another
// program taken it), else any. The paired phone tries the known hosts on
// each of syncer.Ports when its addresses don't answer, and finds any
// other by the desktop's announcement on the network; the port taken is
// kept, to be the same after a restart.
func (s *Service) listenSync() (net.Listener, error) {
	var tries []int
	if SyncPort == 0 {
		tries = []int{0} // a test's: any free port
	} else {
		if v, ok, _ := s.st.GetKV(kvSyncPort); ok {
			if p, err := strconv.Atoi(v); err == nil && p > 0 && p < 65536 {
				tries = append(tries, p)
			}
		}
		tries = append(tries, SyncPort)
		tries = append(tries, syncer.Ports...)
		tries = append(tries, 0)
	}
	var first error
	for i, port := range tries {
		if slices.Contains(tries[:i], port) {
			continue
		}
		ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
		if err != nil {
			s.log.Warn("the sync port is taken: trying another", "port", port, "err", err)
			if first == nil {
				first = err
			}
			continue
		}
		got := ln.Addr().(*net.TCPAddr).Port
		if SyncPort != 0 {
			if v, _, _ := s.st.GetKV(kvSyncPort); v != strconv.Itoa(got) {
				s.logged("remembering the sync port", s.st.SetKV(kvSyncPort, strconv.Itoa(got)))
			}
		}
		return ln, nil
	}
	return nil, fmt.Errorf("listening for the phone on port %d: %w", SyncPort, first)
}

// serveSync serves the phone on ln until the server is stopped. Should it
// stop by itself (Windows can fail the listening socket, after a sleep or
// a network change), it is started again: else the desktop stayed silent
// until the phone was unpaired, which stopped the server, and paired
// again, which started it.
func (s *Service) serveSync(srv *syncer.Server, ln net.Listener, gen int) {
	began := time.Now()
	err := srv.Serve(ln)
	s.sync.mu.Lock()
	if s.sync.gen != gen { // stopped on purpose
		s.sync.mu.Unlock()
		return
	}
	s.log.Warn("the sync server stopped by itself: starting it again", "err", err)
	ln.Close()
	s.stopSyncLocked()
	if time.Since(began) > time.Minute { // it served a while: start soon
		s.sync.retry = 0
	}
	s.sync.retry = min(max(2*s.sync.retry, syncRetry), time.Minute)
	wait, gen := s.sync.retry, s.sync.gen
	s.sync.mu.Unlock()
	time.Sleep(wait)
	s.sync.mu.Lock()
	again := s.sync.gen == gen // not started or stopped meanwhile
	s.sync.mu.Unlock()
	if again {
		s.logged("starting the sync server again", s.startSyncServer(false))
	}
}

func (s *Service) stopSyncServer() {
	s.sync.mu.Lock()
	defer s.sync.mu.Unlock()
	s.sync.retry = 0
	s.stopSyncLocked()
}

// stopSyncLocked stops serving the phone; s.sync.mu is held.
func (s *Service) stopSyncLocked() {
	s.sync.gen++
	if s.sync.server != nil {
		s.logged("stopping the sync server", s.sync.server.Close())
	}
	if s.sync.stopWatch != nil {
		close(s.sync.stopWatch)
		s.sync.stopWatch = nil
	}
	if s.sync.mdns != nil {
		s.logged("stopping the network announcement", s.sync.mdns.Close())
		s.sync.mdns = nil
	}
	if s.sync.ln != nil {
		// Closed with the server already, unless stopped so soon that it
		// wasn't serving yet: it would serve on that port for good.
		s.sync.ln.Close()
		s.sync.ln = nil
	}
}

// PairPhone starts pairing a phone: the server listening (the first time,
// Windows asks whether No-Game may use the network) and a one-time code.
// It returns the QR code's text. confirm asks the user, when the phone
// answers, whether to pair with it; it may block until they answer.
func (s *Service) PairPhone(confirm func(name, kind string) bool) (string, error) {
	if err := s.startSyncServer(true); err != nil {
		return "", err
	}
	s.sync.mu.Lock()
	srv, port := s.sync.server, s.sync.port
	s.sync.mu.Unlock()
	srv.Confirm = func(name, kind string) bool {
		ok := confirm(name, kind)
		if ok {
			s.emit(Event{Kind: EvSettings}) // the list of paired devices changed
		}
		return ok
	}
	inv, err := srv.StartPairing(SyncAddrs(port))
	if err != nil {
		return "", err
	}
	if len(inv.Addrs) == 0 {
		return "", fmt.Errorf("this computer isn't on a local network the phone could reach")
	}
	b, _ := json.Marshal(inv)
	return string(b), nil
}

// StopPairing withdraws the pairing code (the dialog closed). The server
// stays up while a phone is paired.
func (s *Service) StopPairing() {
	s.sync.mu.Lock()
	srv := s.sync.server
	s.sync.mu.Unlock()
	if srv != nil {
		srv.StopPairing()
	}
	if peers, _ := s.st.PairedDevices(); len(peers) == 0 {
		s.stopSyncServer()
	}
}

// PairedDevices are the devices paired with this one.
func (s *Service) PairedDevices() ([]store.Peer, error) { return s.st.PairedDevices() }

// Unpair forgets a paired device; with none left, the desktop stops
// serving.
func (s *Service) Unpair(id string) error {
	if err := s.st.Unpair(id); err != nil {
		return err
	}
	if peers, _ := s.st.PairedDevices(); len(peers) == 0 {
		s.stopSyncServer()
	}
	s.emit(Event{Kind: EvSettings})
	return nil
}

// --- The phone: connecting to the desktop.

func (s *Service) syncClient() (*syncer.Client, error) {
	s.sync.mu.Lock()
	defer s.sync.mu.Unlock()
	if s.sync.client == nil {
		c, err := syncer.NewClient(s.st, s.log)
		if err != nil {
			return nil, err
		}
		c.OnApplied = s.Synced
		s.sync.client = c
	}
	return s.sync.client, nil
}

// PairWithDesktop pairs the phone with the desktop whose QR code says
// invite; the desktop's user is asked first, so it waits for them.
func (s *Service) PairWithDesktop(ctx context.Context, invite string) (store.Device, error) {
	c, err := s.syncClient()
	if err != nil {
		return store.Device{}, err
	}
	d, err := c.Pair(ctx, invite)
	if err == nil {
		s.emit(Event{Kind: EvSettings})
	}
	return d, err
}

// SyncNow syncs with the paired desktop.
func (s *Service) SyncNow(ctx context.Context) (syncer.Result, error) {
	c, err := s.syncClient()
	if err != nil {
		return syncer.Result{}, err
	}
	return c.Sync(ctx)
}

// FoundDesktop records where a desktop answered on the network (mDNS):
// the paired one's address is tried first from now on.
func (s *Service) FoundDesktop(deviceID, addr string) (bool, error) {
	c, err := s.syncClient()
	if err != nil {
		return false, err
	}
	return c.Found(deviceID, addr)
}

// timerHost serves the desktop's timer to the phone.
type timerHost struct{ s *Service }

func (h timerHost) TimerState() []byte {
	b, _ := json.Marshal(h.s.TimerView(h.s.now()))
	return b
}

func (h timerHost) TimerCommand(name string, arg int64, by, token string) error {
	return h.s.TimerCommandUnlocked(name, arg, by, token)
}

func (h timerHost) AskUnlock(name string, again bool) []byte {
	b, _ := json.Marshal(h.s.AskUnlock(name, again))
	return b
}

func (h timerHost) Unlock(name, typed, password, reason, by string) (string, error) {
	return h.s.UnlockCommand(name, typed, password, reason, by)
}

// timerChanged tells the phones watching the desktop's timer.
func (s *Service) timerChanged() {
	s.sync.mu.Lock()
	srv := s.sync.server
	s.sync.mu.Unlock()
	if srv != nil {
		srv.TimerChanged()
	}
}

// dataChanged tells a linked phone that records changed here, so it
// syncs at once.
func (s *Service) dataChanged() {
	s.sync.mu.Lock()
	srv := s.sync.server
	s.sync.mu.Unlock()
	if srv != nil {
		srv.DataChanged()
	}
}

// WatchDesktopTimer follows the paired desktop's timer (the phone):
// onState gets its TimerView now and at each change, and onChanges hears
// that the desktop's records changed, until ctx ends or the line drops.
func (s *Service) WatchDesktopTimer(ctx context.Context, onState func(TimerView), onChanges func()) error {
	c, err := s.syncClient()
	if err != nil {
		return err
	}
	return c.WatchTimer(ctx, func(b []byte) {
		var v TimerView
		if json.Unmarshal(b, &v) == nil {
			onState(v)
		}
	}, onChanges)
}

// DesktopTimerCommand runs a timer command on the paired desktop (the
// phone, while linked); it returns the desktop's timer after it.
func (s *Service) DesktopTimerCommand(ctx context.Context, name string, arg int64, token string) (TimerView, error) {
	c, err := s.syncClient()
	if err != nil {
		return TimerView{}, err
	}
	// A task is named by its uid: the desktop numbers its tasks its own way.
	uid := ""
	if arg != 0 && (name == CmdSetTask || name == CmdStart) {
		if uid = s.TaskUID(arg); uid == "" {
			return TimerView{}, fmt.Errorf("task %d has no uid to send", arg)
		}
		arg = 0
	}
	b, err := c.TimerCommand(ctx, name, arg, token, uid)
	if err != nil {
		return TimerView{}, err
	}
	var v TimerView
	err = json.Unmarshal(b, &v)
	return v, err
}

// DesktopAskUnlock asks the paired desktop what the command name needs
// unlocked (the phone, while linked).
func (s *Service) DesktopAskUnlock(ctx context.Context, name string, again bool) (UnlockAsk, error) {
	c, err := s.syncClient()
	if err != nil {
		return UnlockAsk{}, err
	}
	b, err := c.AskUnlock(ctx, name, again)
	if err != nil {
		return UnlockAsk{}, err
	}
	var a UnlockAsk
	err = json.Unmarshal(b, &a)
	return a, err
}

// DesktopUnlock unlocks the command name on the paired desktop with the
// answers it asked for, and returns the token for DesktopTimerCommand.
func (s *Service) DesktopUnlock(ctx context.Context, name, typed, password, reason string) (string, error) {
	c, err := s.syncClient()
	if err != nil {
		return "", err
	}
	return c.Unlock(ctx, name, typed, password, reason)
}
