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
	// TimerCommand runs a command from the device named by, with an
	// unlock's token ("" for none) for one the protection asks it for.
	TimerCommand(name string, arg int64, by, token string) error
	// AskUnlock says (JSON) what the command name needs unlocked before
	// it can run; again keeps a countdown under way.
	AskUnlock(name string, again bool) []byte
	// Unlock unlocks the command name for the device named by, returning
	// the token TimerCommand takes, or why not.
	Unlock(name, typed, password, reason, by string) (string, error)
}

// KeepAlive is how often a quiet stream says it's still there (tests
// shorten it).
var KeepAlive = 25 * time.Second

// What a stream is told changed.
const (
	feedTimer   = 1 << iota // the timer: its state is sent
	feedChanges             // records: the phone pulls them
)

// timerFeed tells each open stream what changed.
type timerFeed struct {
	mu   sync.Mutex
	subs map[*feedSub]bool
}

// feedSub is one stream's news: what changed since it last looked.
type feedSub struct {
	mu    sync.Mutex
	what  int
	ready chan struct{} // something is waiting
}

func (f *timerFeed) sub() *feedSub {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.subs == nil {
		f.subs = map[*feedSub]bool{}
	}
	sub := &feedSub{ready: make(chan struct{}, 1)}
	f.subs[sub] = true
	return sub
}

func (f *timerFeed) unsub(sub *feedSub) {
	f.mu.Lock()
	delete(f.subs, sub)
	f.mu.Unlock()
}

func (f *timerFeed) tell(what int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for sub := range f.subs {
		sub.mu.Lock()
		sub.what |= what
		sub.mu.Unlock()
		select {
		case sub.ready <- struct{}{}:
		default: // already waiting: it'll send the latest
		}
	}
}

// take is what changed since the last take.
func (sub *feedSub) take() int {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	w := sub.what
	sub.what = 0
	return w
}

// TimerChanged tells the phones watching that the timer changed.
func (s *Server) TimerChanged() { s.feed.tell(feedTimer) }

// DataChanged tells the phones watching that records changed here (a
// task, a note, a session): they sync at once.
func (s *Server) DataChanged() { s.feed.tell(feedChanges) }

type timerCommand struct {
	Name  string `json:"name"`
	Arg   int64  `json:"arg"`
	Token string `json:"token,omitempty"` // an unlock's, for a protected stop or skip
	// TaskUID is the task a command names (set_task, start), as every
	// device knows it: each numbers its tasks its own way, so Arg, the
	// sender's number, would name another task here. The desktop takes
	// its own number for it.
	TaskUID string `json:"task_uid,omitempty"`
}

// ErrUnknownTask: a command names a task the desktop doesn't have yet
// (made on the phone, not synced): sync, and send it again.
var ErrUnknownTask = errors.New("the desktop doesn't have this task yet")

// unlockRequest asks what a command needs unlocked (Again: a new set, the
// countdown going on), or unlocks it with the answers.
type unlockRequest struct {
	Name     string `json:"name"`
	Again    bool   `json:"again,omitempty"`
	Typed    string `json:"typed,omitempty"`
	Password string `json:"password,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

type unlockReply struct {
	Token string `json:"token"`
}

func (s *Server) timerNow(w http.ResponseWriter, _ *http.Request, _ store.Device) {
	if s.Timer == nil {
		http.Error(w, "no timer", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(s.Timer.TimerState())
}

// timerStream sends the timer's state now, each time it changes, and
// again every KeepAlive while nothing does (so the line stays open and the
// phone knows the link is alive), until the phone goes.
func (s *Server) timerStream(w http.ResponseWriter, r *http.Request, _ store.Device) {
	fl, ok := w.(http.Flusher)
	if s.Timer == nil || !ok {
		http.Error(w, "no timer", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	sub := s.feed.sub()
	defer s.feed.unsub(sub)
	send := func() bool {
		_, err := fmt.Fprintf(w, "data: %s\n\n", s.Timer.TimerState())
		fl.Flush()
		return err == nil
	}
	if !send() {
		return
	}
	tick := time.NewTicker(KeepAlive)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-sub.ready:
			what := sub.take()
			if what&feedTimer != 0 && !send() {
				return
			}
			if what&feedChanges != 0 {
				if _, err := io.WriteString(w, "event: changes\ndata: {}\n\n"); err != nil {
					return
				}
				fl.Flush()
			}
		case <-tick.C:
			// The state again, not a bare comment: the phone takes the
			// link as gone when it hears no state for a while, and a long
			// Flow focus changes nothing for many minutes. Its time left
			// is put right by the desktop's clock on the way.
			if !send() {
				return
			}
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
	if cmd.TaskUID != "" {
		var id int64
		if err := s.st.DB().QueryRow(`SELECT id FROM tasks WHERE uid = ?`, cmd.TaskUID).Scan(&id); err != nil {
			http.Error(w, ErrUnknownTask.Error(), http.StatusConflict)
			return
		}
		cmd.Arg = id
	}
	if err := s.Timer.TimerCommand(cmd.Name, cmd.Arg, peer.Name, cmd.Token); err != nil {
		// Refused (an unlock needed, say): the reason, for the phone to show.
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(s.Timer.TimerState())
}

// unlockAsk says what a command needs unlocked: the phone asks the same
// of its user (the desktop's protection, unlocked from the phone).
func (s *Server) unlockAsk(w http.ResponseWriter, r *http.Request, _ store.Device) {
	var req unlockRequest
	if s.Timer == nil {
		http.Error(w, "no timer", http.StatusNotFound)
		return
	}
	if err := decode(w, r, &req); err != nil || req.Name == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(s.Timer.AskUnlock(req.Name, req.Again))
}

// unlock checks the phone's answers and gives the token for the command;
// a wrong answer is refused with the reason.
func (s *Server) unlock(w http.ResponseWriter, r *http.Request, peer store.Device) {
	var req unlockRequest
	if s.Timer == nil {
		http.Error(w, "no timer", http.StatusNotFound)
		return
	}
	if err := decode(w, r, &req); err != nil || req.Name == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	tok, err := s.Timer.Unlock(req.Name, req.Typed, req.Password, req.Reason, peer.Name)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	writeJSON(w, unlockReply{Token: tok})
}

// ErrRefused is a timer command the desktop refused; its message says why.
var ErrRefused = errors.New("refused by the desktop")

// TimerCommand sends a timer command to the paired desktop, with an
// unlock's token ("" for none) and the uid of the task it names ("" for
// none: then arg is no task's), and returns its timer's state after it.
func (c *Client) TimerCommand(ctx context.Context, name string, arg int64, token, taskUID string) ([]byte, error) {
	return c.timerPost(ctx, "/v1/timer", timerCommand{Name: name, Arg: arg, Token: token, TaskUID: taskUID})
}

// AskUnlock asks the paired desktop what the command name needs unlocked
// (its JSON); again keeps a countdown under way.
func (c *Client) AskUnlock(ctx context.Context, name string, again bool) ([]byte, error) {
	return c.timerPost(ctx, "/v1/timer/unlock/ask", unlockRequest{Name: name, Again: again})
}

// Unlock unlocks the command name on the paired desktop with the answers
// asked for, and returns the token for TimerCommand; ErrRefused (with the
// reason) when an answer is wrong or the countdown isn't over.
func (c *Client) Unlock(ctx context.Context, name, typed, password, reason string) (string, error) {
	b, err := c.timerPost(ctx, "/v1/timer/unlock", unlockRequest{Name: name, Typed: typed, Password: password, Reason: reason})
	if err != nil {
		return "", err
	}
	var rep unlockReply
	if err := json.Unmarshal(b, &rep); err != nil || rep.Token == "" {
		return "", fmt.Errorf("the desktop's unlock reply: %s", strings.TrimSpace(string(b)))
	}
	return rep.Token, nil
}

// timerPost sends body (JSON) to the paired desktop's path and returns its
// reply; a refusal (409) is ErrRefused with the desktop's reason.
func (c *Client) timerPost(ctx context.Context, path string, payload any) ([]byte, error) {
	p, err := c.peer()
	if err != nil {
		return nil, err
	}
	hc := c.httpClient(p.fp, c.Timeout)
	defer hc.CloseIdleConnections()
	addr, err := c.reach(ctx, hc, p)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, netErr(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrForgotten
	}
	if resp.StatusCode == http.StatusConflict {
		return nil, fmt.Errorf("%w: %s", ErrRefused, strings.TrimSpace(string(body)))
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the desktop said: %s", strings.TrimSpace(string(body)))
	}
	return body, nil
}

// WatchTimer follows the paired desktop's timer: onState gets its state
// (JSON) now and at each change, and onChanges (if not nil) hears that
// its records changed, until ctx ends or the line drops (then it returns
// the error; the caller tries again later).
func (c *Client) WatchTimer(ctx context.Context, onState func([]byte), onChanges func()) error {
	p, err := c.peer()
	if err != nil {
		return err
	}
	hc := c.httpClient(p.fp, c.Timeout)
	defer hc.CloseIdleConnections()
	addr, err := c.reach(ctx, hc, p)
	if err != nil {
		return err
	}
	stream := c.httpClient(p.fp, 0) // open as long as it lasts
	defer stream.CloseIdleConnections()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+addr+"/v1/timer/stream", nil)
	resp, err := stream.Do(req)
	if err != nil {
		return netErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrForgotten
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("the desktop said: %s", strings.TrimSpace(string(msg)))
	}
	// The line is quiet at most KeepAlive: longer, and it's gone.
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
	event := "" // the event being read ("": the timer's state)
	quiet := time.NewTimer(3 * KeepAlive)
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
			quiet.Reset(3 * KeepAlive)
			if name, ok := strings.CutPrefix(line, "event: "); ok {
				event = name
				continue
			}
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				switch event {
				case "":
					onState([]byte(data))
				case "changes":
					if onChanges != nil {
						onChanges()
					}
				}
			}
			if line == "" {
				event = "" // the end of an event
			}
		}
	}
}
