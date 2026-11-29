package syncer

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"nogame/internal/store"
)

// The one timer across both devices (docs/android/DESIGN.md, section 6.4):
// while the phone is linked to the desktop, the desktop's timer is the
// timer. It streams its state to the phone (Server-Sent Events) and takes
// the phone's commands; protection is the desktop's, so a command that
// needs its unlock is refused with the reason.

// TimerHost is the desktop's timer, as the server serves it.
type TimerHost interface {
	// TimerState is the timer's state now, in JSON.
	TimerState() []byte
	// TimerCommand runs a command from the device named by.
	TimerCommand(name string, arg int64, by string) error
}

// keepAlive is how often a quiet stream says it's still there.
const keepAlive = 25 * time.Second

// timerFeed tells each open stream the timer changed.
type timerFeed struct {
	mu   sync.Mutex
	subs map[chan struct{}]bool
}

func (f *timerFeed) sub() chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subs == nil {
		f.subs = map[chan struct{}]bool{}
	}
	ch := make(chan struct{}, 1)
	f.subs[ch] = true
	return ch
}

func (f *timerFeed) unsub(ch chan struct{}) {
	f.mu.Lock()
	delete(f.subs, ch)
	f.mu.Unlock()
}

// TimerChanged tells the phones watching that the timer changed.
func (s *Server) TimerChanged() {
	s.feed.mu.Lock()
	defer s.feed.mu.Unlock()
	for ch := range s.feed.subs {
		select {
		case ch <- struct{}{}:
		default: // a change already waiting to be sent: it'll send the latest
		}
	}
}

type timerCommand struct {
	Name string `json:"name"`
	Arg  int64  `json:"arg"`
}

func (s *Server) timerNow(w http.ResponseWriter, _ *http.Request, _ store.Device) {
	if s.Timer == nil {
		http.Error(w, "no timer", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(s.Timer.TimerState())
}

// timerStream sends the timer's state now, then each time it changes,
// until the phone goes; a comment every keepAlive keeps the line open.
func (s *Server) timerStream(w http.ResponseWriter, r *http.Request, _ store.Device) {
	fl, ok := w.(http.Flusher)
	if s.Timer == nil || !ok {
		http.Error(w, "no timer", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	ch := s.feed.sub()
	defer s.feed.unsub(ch)
	send := func() bool {
		_, err := fmt.Fprintf(w, "data: %s\n\n", s.Timer.TimerState())
		fl.Flush()
		return err == nil
	}
	if !send() {
		return
	}
	tick := time.NewTicker(keepAlive)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			if !send() {
				return
			}
		case <-tick.C:
			if _, err := io.WriteString(w, ": still here\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

func (s *Server) timerCmd(w http.ResponseWriter, r *http.Request, peer store.Device) {
	if s.Timer == nil {
		http.Error(w, "no timer", http.StatusNotFound)
		return
	}
	var cmd timerCommand
	if err := decode(w, r, &cmd); err != nil || cmd.Name == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := s.Timer.TimerCommand(cmd.Name, cmd.Arg, peer.Name); err != nil {
		// Refused (an unlock needed, say): the reason, for the phone to show.
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(s.Timer.TimerState())
}

// ErrRefused is a timer command the desktop refused; its message says why.
var ErrRefused = errors.New("refused by the desktop")

// TimerCommand sends a timer command to the paired desktop and returns
// its timer's state after it.
func (c *Client) TimerCommand(ctx context.Context, name string, arg int64) ([]byte, error) {
	p, err := c.peer()
	if err != nil {
		return nil, err
	}
	hc := c.httpClient(p.fp, c.Timeout)
	addr, err := c.reach(ctx, hc, p)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(timerCommand{Name: name, Arg: arg})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+"/v1/timer", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w (%v)", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusConflict {
		return nil, fmt.Errorf("%w: %s", ErrRefused, strings.TrimSpace(string(body)))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the desktop said: %s", strings.TrimSpace(string(body)))
	}
	return body, nil
}

// WatchTimer follows the paired desktop's timer: onState gets its state
// (JSON) now and at each change, until ctx ends or the line drops (then
// it returns the error; the caller tries again later).
func (c *Client) WatchTimer(ctx context.Context, onState func([]byte)) error {
	p, err := c.peer()
	if err != nil {
		return err
	}
	hc := c.httpClient(p.fp, c.Timeout)
	addr, err := c.reach(ctx, hc, p)
	if err != nil {
		return err
	}
	stream := c.httpClient(p.fp, 0) // open as long as it lasts
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+"/v1/timer/stream", nil)
	resp, err := stream.Do(req)
	if err != nil {
		return fmt.Errorf("%w (%v)", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("the desktop said: %s", strings.TrimSpace(string(msg)))
	}
	// The line is quiet at most keepAlive: longer, and it's gone.
	lines := make(chan string)
	errc := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-ctx.Done():
				return
			}
		}
		errc <- sc.Err()
	}()
	quiet := time.NewTimer(3 * keepAlive)
	defer quiet.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-errc:
			if err == nil {
				err = io.EOF
			}
			return err
		case <-quiet.C:
			return errors.New("the desktop went quiet")
		case line := <-lines:
			quiet.Reset(3 * keepAlive)
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				onState([]byte(data))
			}
		}
	}
}
