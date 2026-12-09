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
)

// Trying a blocked HTTPS site opens the block page, now and then, and the
// page says what is blocking it and what to get back to.
func TestBlockPageOpens(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var mu sync.Mutex
	var opened []string
	now := time.Date(2026, 10, 6, 10, 0, 0, 0, time.Local)
	s, err := New(Options{Store: st, Controller: platform.NewFake(), Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now },
		SystemProxy: &fakeSysProxy{},
		OpenURL:     func(u string) error { mu.Lock(); opened = append(opened, u); mu.Unlock(); return nil },
		PageFonts:   map[string][]byte{"IBMPlexSans-Regular.ttf": []byte("font")}})
	if err != nil {
		t.Fatal(err)
	}
	relax(t, s)
	if err := s.web.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.web.Stop()
	l, err := s.SaveBlockList(model.BlockList{Name: "Sites", Rules: []model.BlockRule{
		{Kind: model.RuleWebsite, Value: "youtube.com"}, {Kind: model.RuleWebsite, Value: "reddit.com"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.QuickAdd("Write the <report>")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddSubtask(task.ID, "Outline"); err != nil {
		t.Fatal(err)
	}
	s.FocusStartNow(task.ID)
	if err := s.StartManualFocus(l.ID, 30, model.ActionTerminate, false); err != nil {
		t.Fatal(err)
	}
	s.syncWeb(now)

	try := func(site string) {
		t.Helper()
		_, c := connectTo(t, s, site+":443")
		c.Close()
		time.Sleep(50 * time.Millisecond) // the hit is handled on the server's goroutine
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(opened) }
	step := func(d time.Duration) { mu.Lock(); now = now.Add(d); mu.Unlock() }

	try("www.youtube.com")
	if count() != 1 || opened[0] != s.web.PageURL("youtube.com") {
		t.Fatalf("opened %v", opened)
	}
	try("youtube.com")
	step(time.Minute)
	try("youtube.com")
	if count() != 1 {
		t.Fatalf("opened again within %v: %v", blockPageOpenEvery, opened)
	}
	try("reddit.com") // another site, but more than blockPageOpenGap on
	if count() != 2 {
		t.Fatalf("another site: %v", opened)
	}
	step(10 * time.Second)
	step(blockPageOpenEvery)
	try("youtube.com")
	if count() != 3 {
		t.Fatalf("not opened again after %v: %v", blockPageOpenEvery, opened)
	}

	// The page itself.
	resp, err := http.Get(opened[0])
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	page := string(body)
	for _, want := range []string{"youtube.com</span>is blocked", "Focus now is blocking it until", "FOCUS · 1 OF 4",
		"Write the &lt;report&gt;", ">0/1<", "/page/IBMPlexSans-Regular.ttf", "--accent:#7653bf"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if t.Failed() {
		t.Log(page)
	}

	// Off in Settings: no page.
	set := s.Settings()
	set.BlockPage = false
	if err := s.SaveSettings(set, ""); err != nil {
		t.Fatal(err)
	}
	step(time.Hour)
	try("youtube.com")
	if count() != 3 {
		t.Fatalf("opened with the setting off: %v", opened)
	}
}

// connectTo asks s's proxy for a tunnel to target, as a browser does.
func connectTo(t *testing.T, s *Service, target string) (*http.Response, net.Conn) {
	t.Helper()
	c, err := net.Dial("tcp", s.web.Addr())
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(c, "CONNECT "+target+" HTTP/1.1\r\nHost: "+target+"\r\n\r\n")
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	return resp, c
}
