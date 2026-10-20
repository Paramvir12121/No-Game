package app

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/store"
	"nogame/internal/webblock"
)

type fakeSysProxy struct {
	mu  sync.Mutex
	url string
}

func (f *fakeSysProxy) Install(u string) (webblock.Upstream, error) {
	f.mu.Lock()
	f.url = u
	f.mu.Unlock()
	return webblock.Upstream{}, nil
}
func (f *fakeSysProxy) Current() (string, error) { f.mu.Lock(); defer f.mu.Unlock(); return f.url, nil }
func (f *fakeSysProxy) Uninstall() error         { f.mu.Lock(); f.url = ""; f.mu.Unlock(); return nil }
func (f *fakeSysProxy) get() string              { u, _ := f.Current(); return u }

func TestWebsiteBlocking(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sys := &fakeSysProxy{}
	n := &notes{}
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.Local)
	s, err := New(Options{Store: st, Controller: platform.NewFake(), Notifier: n, Now: func() time.Time { return now }, SystemProxy: sys})
	if err != nil {
		t.Fatal(err)
	}
	relax(t, s)
	if err := s.web.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.web.Stop()

	l, err := s.SaveBlockList(model.BlockList{Name: "Sites", Rules: []model.BlockRule{
		{Kind: model.RuleWebsite, Value: "youtube.com"}, {Kind: model.RuleExeName, Value: "steam.exe"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	s.syncWeb(now)
	if sys.get() != "" {
		t.Fatal("nothing is blocked yet: the proxy setting stays untouched")
	}
	if err := s.StartManualFocus(l.ID, 30, model.ActionTerminate, false); err != nil {
		t.Fatal(err)
	}
	s.syncWeb(now)
	if !strings.Contains(sys.get(), "/nogame.pac") || !s.WebStatus().Active {
		t.Fatalf("blocking a list with websites turns the proxy setting on (%q)", sys.get())
	}

	// A browser asking for the site through the proxy is refused, recorded
	// and notified once.
	for range 3 {
		c, err := net.Dial("tcp", s.web.Addr())
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(c, "CONNECT www.youtube.com:443 HTTP/1.1\r\nHost: www.youtube.com:443\r\n\r\n")
		br := bufio.NewReader(c)
		resp, err := http.ReadResponse(br, nil)
		if err != nil {
			t.Fatal(err)
		}
		c.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, rerr := br.ReadByte()
		c.Close()
		if resp.StatusCode != http.StatusOK || rerr != io.EOF {
			t.Fatalf("a blocked site's tunnel must close at once: %s, %v", resp.Status, rerr)
		}
	}
	today, _ := s.Today()
	if today.Blocks != 1 {
		t.Fatalf("blocks today = %d, want one per site per minute", today.Blocks)
	}
	n.mu.Lock()
	got := strings.Join(n.got, "\n")
	n.mu.Unlock()
	if strings.Count(got, "Website blocked: youtube.com is blocked (Focus now)") != 1 {
		t.Fatalf("notifications:\n%s", got)
	}

	// Ending the block removes the setting.
	if err := s.StopManualFocus(""); err != nil {
		t.Fatal(err)
	}
	s.syncWeb(now)
	if sys.get() != "" || s.WebStatus().Active {
		t.Fatal("the proxy setting is removed when the block ends")
	}
}
