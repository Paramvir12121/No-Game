package webblock

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeProxy struct {
	mu       sync.Mutex
	url      string
	upstream string
	conflict bool
	installs int
}

func (f *fakeProxy) Install(u string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conflict {
		return "", ErrConflict
	}
	f.url = u
	f.installs++
	return f.upstream, nil
}
func (f *fakeProxy) Current() (string, error) { f.mu.Lock(); defer f.mu.Unlock(); return f.url, nil }
func (f *fakeProxy) Uninstall() error         { f.mu.Lock(); defer f.mu.Unlock(); f.url = ""; return nil }

func start(t *testing.T) (*Blocker, *fakeProxy, *[]Hit) {
	t.Helper()
	fp := &fakeProxy{url: "http://127.0.0.1:1/nogame.pac?v=stale"} // left by a crash
	var mu sync.Mutex
	hits := &[]Hit{}
	b := New(fp, nil, func(h Hit) { mu.Lock(); *hits = append(*hits, h); mu.Unlock() })
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Stop)
	if fp.url != "" {
		t.Fatal("a script left behind by a crash is removed at start")
	}
	return b, fp, hits
}

// viaProxy sends a CONNECT for target through the blocker's proxy.
func connect(t *testing.T, b *Blocker, target string) (*http.Response, net.Conn) {
	t.Helper()
	c, err := net.Dial("tcp", b.Addr())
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

func TestBlocksListedSites(t *testing.T) {
	b, fp, hits := start(t)
	b.Update(map[string]bool{"youtube.com": true, "reddit.com": false})
	if st := b.Status(); !st.Active || st.Sites != 2 {
		t.Fatalf("status %+v", st)
	}
	if !strings.HasPrefix(fp.url, "http://"+b.Addr()+"/nogame.pac?v=") {
		t.Fatalf("system points at %q", fp.url)
	}

	// The script sends listed sites to the proxy and everything else direct.
	resp, err := http.Get(fp.url)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	pac := string(body)
	for _, want := range []string{`"youtube.com"`, `"reddit.com"`, "PROXY " + b.Addr(), `return "DIRECT"`, "dnsDomainIs"} {
		if !strings.Contains(pac, want) {
			t.Errorf("PAC lacks %s:\n%s", want, pac)
		}
	}

	// HTTPS to a blocked site (or a subdomain) gets a tunnel that closes
	// at once, so the secure connection fails.
	r, c := connect(t, b, "www.youtube.com:443")
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := c.Read(make([]byte, 1))
	c.Close()
	if r.StatusCode != http.StatusOK || n != 0 || err != io.EOF {
		t.Fatalf("CONNECT www.youtube.com: %s, read %d %v", r.Status, n, err)
	}
	// Plain HTTP gets a page saying why.
	proxyURL, _ := url.Parse("http://" + b.Addr())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	resp, err = client.Get("http://m.youtube.com/watch")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(page), "youtube.com is blocked") {
		t.Fatalf("HTTP block page: %s %s", resp.Status, page)
	}
	if len(*hits) != 2 || (*hits)[0].Site != "youtube.com" || (*hits)[0].Host != "www.youtube.com" || !(*hits)[0].Blocked {
		t.Fatalf("hits %+v", *hits)
	}

	// Notify-only sites, and anything else, are tunnelled through.
	echo, _ := net.Listen("tcp", "127.0.0.1:0")
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()
	r, c = connect(t, b, echo.Addr().String())
	if r.StatusCode != http.StatusOK {
		t.Fatalf("tunnel: %s", r.Status)
	}
	io.WriteString(c, "ping")
	buf := make([]byte, 4)
	io.ReadFull(c, buf)
	c.Close()
	if string(buf) != "ping" {
		t.Fatalf("tunnel echoed %q", buf)
	}

	// The same list doesn't rewrite the setting; a new one does (new URL).
	n = fp.installs
	b.Update(map[string]bool{"youtube.com": true, "reddit.com": false})
	if fp.installs != n {
		t.Fatal("unchanged list must not rewrite the system setting")
	}
	old := fp.url
	b.Update(map[string]bool{"youtube.com": true})
	if fp.url == old {
		t.Fatal("a new list gets a new script URL so browsers reload it")
	}
	// No sites: the setting is removed.
	b.Update(nil)
	if fp.url != "" || b.Status().Active {
		t.Fatal("with nothing to block the system setting is removed")
	}
}

func TestRestoresSettingAndKeepsUpstream(t *testing.T) {
	b, fp, _ := start(t)
	fp.upstream = "proxy.corp:8080"
	b.Update(map[string]bool{"x.com": true})
	if !strings.Contains(b.PAC(), `"PROXY proxy.corp:8080; DIRECT"`) {
		t.Fatalf("other sites keep using the existing proxy:\n%s", b.PAC())
	}
	// Something removed our setting: it is put back on a later check.
	fp.Uninstall()
	b.lastCheck = b.lastCheck.Add(-time7s())
	b.Update(map[string]bool{"x.com": true})
	if fp.url == "" {
		t.Fatal("a removed setting is restored while blocking")
	}
}

func TestConflictIsReported(t *testing.T) {
	b, fp, _ := start(t)
	fp.conflict = true
	b.Update(map[string]bool{"x.com": true})
	if st := b.Status(); st.Active || st.Err != ErrConflict {
		t.Fatalf("status %+v", st)
	}
}

func time7s() time.Duration { return 7 * time.Second }

// After Stop (quitting), a late Update from a goroutine still finishing
// doesn't put the system setting back.
func TestNoUpdateAfterStop(t *testing.T) {
	b, fp, _ := start(t)
	b.Update(map[string]bool{"x.com": true})
	if fp.url == "" {
		t.Fatal("blocking installs the setting")
	}
	b.Stop()
	if fp.url != "" {
		t.Fatal("Stop restores the setting")
	}
	b.Update(map[string]bool{"x.com": true})
	if fp.url != "" {
		t.Fatal("an Update after Stop must not install the setting again")
	}
}
