package webblock

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeProxy struct {
	mu       sync.Mutex
	url      string
	upstream Upstream
	conflict bool
	fail     error // Install fails with it, leaving the setting as it was
	installs int
	before   bool // our script was in the setting in an earlier run
	reclaims int
	// restores makes Uninstall put back the script Reclaim replaced, as
	// winProxy does, and remember it for Restored.
	restores bool
	replaced string
	restored string
}

func (f *fakeProxy) Install(u string) (Upstream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conflict || f.url != "" && !strings.Contains(f.url, "/nogame.pac") {
		return Upstream{}, ErrConflict
	}
	return f.set(u)
}

func (f *fakeProxy) set(u string) (Upstream, error) {
	if f.fail != nil {
		return Upstream{}, f.fail
	}
	switch {
	case !f.restores:
	case f.url == "":
		f.replaced = ""
	case !strings.Contains(f.url, "/nogame.pac") && f.replaced == "":
		f.replaced = f.url
	}
	f.restored = "" // ours is there now
	f.url = u
	f.installs++
	f.before = true
	return f.upstream, nil
}

func (f *fakeProxy) Reclaim(u string) (Upstream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reclaims++
	return f.set(u)
}

func (f *fakeProxy) InstalledBefore() bool    { f.mu.Lock(); defer f.mu.Unlock(); return f.before }
func (f *fakeProxy) Current() (string, error) { f.mu.Lock(); defer f.mu.Unlock(); return f.url, nil }
func (f *fakeProxy) Restored() string         { f.mu.Lock(); defer f.mu.Unlock(); return f.restored }
func (f *fakeProxy) Uninstall() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.Contains(f.url, "/nogame.pac") {
		f.replaced = ""
		if f.url != f.restored {
			f.restored = ""
		}
		return nil
	}
	f.url = ""
	if f.restores {
		f.url, f.restored, f.replaced = f.replaced, f.replaced, ""
	}
	return nil
}

// setURL changes the setting as something else would.
func (f *fakeProxy) setURL(u string) { f.mu.Lock(); defer f.mu.Unlock(); f.url = u }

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
	for _, want := range []string{`"youtube.com"`, `"reddit.com"`, `return "PROXY ` + b.Addr() + `; DIRECT"`, `return "DIRECT"`, "dnsDomainIs"} {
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

	// Notify-only sites are tunnelled through.
	b.Update(map[string]bool{"youtube.com": true, "reddit.com": false, "127.0.0.1": false})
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
	b.Update(map[string]bool{"youtube.com": true, "reddit.com": false})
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
	fp.upstream = Upstream{Server: "proxy.corp:8080"}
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

// Another script that was there before No-Game ever set its own (a
// company's) is left alone, and website blocking stays off.
func TestConflictWithScriptThatWasThereFirst(t *testing.T) {
	b, fp, _ := start(t)
	tells := 0
	b.OnTamper(func(string) { tells++ })
	fp.setURL("http://proxy.corp.example/proxy.pac")
	b.Update(map[string]bool{"x.com": true})
	if st := b.Status(); st.Active || st.Err != ErrConflict || !st.Tampered.IsZero() {
		t.Fatalf("status %+v", st)
	}
	if u, _ := fp.Current(); u != "http://proxy.corp.example/proxy.pac" || fp.reclaims != 0 || tells != 0 {
		t.Fatalf("the company's script was replaced: %q, %d reclaims, %d told", u, fp.reclaims, tells)
	}
}

// Once our script has been in the setting, another put in its place (or
// the setting emptied) while blocking is undone and reported.
func TestTamperingIsUndone(t *testing.T) {
	b, fp, _ := start(t)
	var told []string
	b.OnTamper(func(found string) { told = append(told, found) })
	b.Update(map[string]bool{"x.com": true})
	ours, _ := fp.Current()
	if !b.Status().Active || !b.Status().Tampered.IsZero() || len(told) != 0 {
		t.Fatalf("installing isn't tampering: %+v, %q", b.Status(), told)
	}
	for _, other := range []string{"http://127.0.0.1:9/off.pac", ""} {
		fp.setURL(other)
		b.lastCheck = b.lastCheck.Add(-time7s())
		b.Update(map[string]bool{"x.com": true})
		if u, _ := fp.Current(); u != ours {
			t.Fatalf("setting %q: not put back (%q)", other, u)
		}
		if st := b.Status(); !st.Active || st.Err != nil || st.Tampered.IsZero() {
			t.Fatalf("setting %q: status %+v", other, st)
		}
	}
	// Told once: at most once a minute.
	if len(told) != 1 || told[0] != "http://127.0.0.1:9/off.pac" {
		t.Fatalf("told %q", told)
	}
	b.told = b.told.Add(-time.Minute)
	fp.setURL("http://127.0.0.1:9/off.pac")
	b.Update(map[string]bool{"x.com": true, "y.com": true}) // the list changed too
	if u, _ := fp.Current(); !strings.Contains(u, "/nogame.pac") || len(told) != 2 {
		t.Fatalf("with a new list: %q, told %q", u, told)
	}
}

// A script put in place of ours while the app wasn't running is replaced
// at the next start.
func TestScriptReplacedWhileNotRunning(t *testing.T) {
	fp := &fakeProxy{url: "http://127.0.0.1:9/off.pac", before: true}
	b := New(fp, nil, nil)
	var told []string
	b.OnTamper(func(found string) { told = append(told, found) })
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Stop)
	b.Update(map[string]bool{"x.com": true})
	if u, _ := fp.Current(); !strings.Contains(u, "/nogame.pac") || fp.reclaims != 1 {
		t.Fatalf("setting %q, %d reclaims", u, fp.reclaims)
	}
	if st := b.Status(); !st.Active || st.Tampered.IsZero() || len(told) != 1 || told[0] != "http://127.0.0.1:9/off.pac" {
		t.Fatalf("status %+v, told %q", st, told)
	}
	b.Stop()
	if u, _ := fp.Current(); u != "" {
		t.Fatalf("Stop leaves %q", u)
	}
}

// The script ours was put over goes back when blocking ends. Finding it
// at the next start isn't tampering: No-Game put it back itself. Another
// script then, or that one put in place of ours during a block, is.
func TestScriptPutBackIsNotTampering(t *testing.T) {
	const vpn = "http://127.0.0.1:9/vpn.pac"
	fp := &fakeProxy{url: vpn, before: true, restores: true}
	// run starts the app, blocks a site (calling during, if given, while
	// it blocks) and quits. It returns what the app said was changed.
	run := func(during func(b *Blocker)) (told []string, tampered bool) {
		t.Helper()
		b := New(fp, nil, nil)
		b.OnTamper(func(found string) { told = append(told, found) })
		if err := b.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(b.Stop)
		b.Update(map[string]bool{"x.com": true})
		if u, _ := fp.Current(); !strings.Contains(u, "/nogame.pac") {
			t.Fatalf("not blocking: setting %q", u)
		}
		if during != nil {
			during(b)
		}
		tampered = !b.Status().Tampered.IsZero()
		b.Stop()
		if u, _ := fp.Current(); u != vpn && u != "http://127.0.0.1:9/other.pac" {
			t.Fatalf("Stop leaves %q", u)
		}
		return told, tampered
	}
	// Put over ours since it was there: reported, as before.
	if told, tampered := run(nil); len(told) != 1 || told[0] != vpn || !tampered {
		t.Fatalf("first run: told %q", told)
	}
	for i := 2; i <= 3; i++ {
		if told, tampered := run(nil); len(told) != 0 || tampered {
			t.Fatalf("run %d: the script No-Game put back is reported: told %q", i, told)
		}
	}
	// Put in place of ours while blocking: reported, whichever it is.
	told, tampered := run(func(b *Blocker) {
		fp.setURL(vpn)
		b.lastCheck = b.lastCheck.Add(-time7s())
		b.Update(map[string]bool{"x.com": true})
	})
	if len(told) != 1 || told[0] != vpn || !tampered {
		t.Fatalf("changed while blocking: told %q", told)
	}
	// Another script set while the app wasn't running: reported.
	fp.setURL("http://127.0.0.1:9/other.pac")
	if told, tampered := run(nil); len(told) != 1 || told[0] != "http://127.0.0.1:9/other.pac" || !tampered {
		t.Fatalf("another script: told %q", told)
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

// pacResults evaluates the blocker's script in node for each URL and
// returns "url -> result" lines. It skips the test without node.
func pacResults(t *testing.T, b *Blocker, urls ...string) map[string]string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node isn't installed")
	}
	// The PAC helpers browsers provide (the ones the script uses).
	js := `function dnsDomainIs(h, d) { return h.length >= d.length && h.substring(h.length - d.length) == d; }
function isPlainHostName(h) { return h.indexOf(".") < 0; }
function shExpMatch(s, p) {
  var re = new RegExp("^" + p.replace(/[.+^${}()|[\]\\]/g, "\\$&").replace(/\*/g, ".*").replace(/\?/g, ".") + "$");
  return re.test(s);
}
` + b.PAC() + `
const urls = JSON.parse(process.argv[2]);
for (const u of urls) {
  const host = new URL(u).hostname;
  console.log(u + " -> " + FindProxyForURL(u, host.replace(/^\[|\]$/g, "")));
}
`
	f := filepath.Join(t.TempDir(), "pac.js")
	if err := os.WriteFile(f, []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	arg, _ := json.Marshal(urls)
	out, err := exec.Command(node, f, string(arg)).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s\n%s", err, out, b.PAC())
	}
	got := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		u, r, _ := strings.Cut(line, " -> ")
		got[u] = r
	}
	return got
}

// A host with a trailing dot ("youtube.com.") is the same site to DNS and
// must be sent to the blocker too.
func TestPACBlocksTrailingDot(t *testing.T) {
	b, _, _ := start(t)
	b.Update(map[string]bool{"youtube.com": true})
	ours := "PROXY " + b.Addr() + "; DIRECT"
	for u, r := range pacResults(t, b, "https://youtube.com/", "https://youtube.com./", "https://www.youtube.com./x",
		"https://YOUTUBE.COM./", "https://example.com/", "https://example.com./") {
		want := ours
		if strings.Contains(u, "example") {
			want = "DIRECT"
		}
		if r != want {
			t.Errorf("%s -> %s, want %s", u, r, want)
		}
	}
	if _, blocked, ok := b.match("youtube.com."); !ok || !blocked {
		t.Error("the proxy blocks it as well")
	}
}

// With a manual proxy, other sites keep using it per scheme, and its
// bypass list (intranet sites, <local>) still goes direct.
func TestPACKeepsManualProxyAndBypassList(t *testing.T) {
	b, fp, _ := start(t)
	fp.upstream = Upstream{Server: "http=web.corp:3128;https=https://secure.corp:443;socks=socks.corp:1080",
		Bypass: "*.intranet.corp;10.*;<local>;http://wiki.corp:8080;.lab.corp;bad\"entry"}
	b.Update(map[string]bool{"youtube.com": true})
	want := map[string]string{
		"https://youtube.com/":        "PROXY " + b.Addr() + "; DIRECT",
		"http://example.com/":         "PROXY web.corp:3128; DIRECT",
		"https://example.com/":        "HTTPS secure.corp:443; DIRECT",
		"ftp://example.com/":          "SOCKS socks.corp:1080; DIRECT",
		"https://jira.intranet.corp/": "DIRECT",
		"http://10.1.2.3/":            "DIRECT",
		"http://wiki.corp/":           "DIRECT",
		"http://build.lab.corp/":      "DIRECT",
		"http://printer/":             "DIRECT",
	}
	urls := make([]string, 0, len(want))
	for u := range want {
		urls = append(urls, u)
	}
	got := pacResults(t, b, urls...)
	for u, w := range want {
		if got[u] != w {
			t.Errorf("%s -> %s, want %s", u, got[u], w)
		}
	}
	if strings.Contains(b.PAC(), "bad") {
		t.Errorf("an entry that isn't a host pattern got into the script:\n%s", b.PAC())
	}
}

func TestParseProxyServer(t *testing.T) {
	for v, want := range map[string][3]string{ // https, http, other
		"":                         {"DIRECT", "DIRECT", "DIRECT"},
		"proxy:8080":               {"PROXY proxy:8080; DIRECT", "PROXY proxy:8080; DIRECT", "PROXY proxy:8080; DIRECT"},
		"http://proxy:8080":        {"PROXY proxy:8080; DIRECT", "PROXY proxy:8080; DIRECT", "PROXY proxy:8080; DIRECT"},
		"http=a:1;https=b:2":       {"PROXY b:2; DIRECT", "PROXY a:1; DIRECT", "DIRECT"},
		"socks=s:1080":             {"SOCKS s:1080; DIRECT", "SOCKS s:1080; DIRECT", "SOCKS s:1080; DIRECT"},
		"http=a:1;socks=s:1080":    {"SOCKS s:1080; DIRECT", "PROXY a:1; DIRECT", "SOCKS s:1080; DIRECT"},
		"https=socks5://s:1":       {"SOCKS5 s:1; DIRECT", "DIRECT", "DIRECT"},
		"http=a:1;https=gopher://": {"DIRECT", "PROXY a:1; DIRECT", "DIRECT"},
	} {
		p := parseProxyServer(v)
		if got := [3]string{p.directive("https"), p.directive("http"), p.directive("")}; got != want {
			t.Errorf("%q: %q, want %q", v, got, want)
		}
	}
	if p := parseProxyServer("http=a:1;https=b:2"); p.httpProxy("https") != "b:2" || p.httpProxy("http") != "a:1" {
		t.Error("httpProxy")
	}
	if parseProxyServer("socks=s:1").httpProxy("https") != "" {
		t.Error("a SOCKS proxy isn't an HTTP proxy")
	}
}

// The script is only served to the address we gave Windows: a web page
// reaching us through DNS rebinding sends its own name as Host.
func TestPACOnlyForOwnAddress(t *testing.T) {
	b, _, _ := start(t)
	b.Update(map[string]bool{"secret-site.com": true})
	_, port, _ := net.SplitHostPort(b.Addr())
	for host, ok := range map[string]bool{b.Addr(): true, "localhost:" + port: true, "attacker.example:" + port: false} {
		c, err := net.Dial("tcp", b.Addr())
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(c, "GET /nogame.pac HTTP/1.1\r\nHost: "+host+"\r\n\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		c.Close()
		if got := strings.Contains(string(body), "secret-site.com"); got != ok {
			t.Errorf("Host %s: served %v (%s)", host, got, resp.Status)
		}
	}
}

// The proxy only handles listed sites: it is no relay for other programs.
func TestRefusesUnlistedSites(t *testing.T) {
	b, _, hits := start(t)
	b.Update(map[string]bool{"youtube.com": true})
	echo, _ := net.Listen("tcp", "127.0.0.1:0")
	defer echo.Close()
	accepted := make(chan struct{}, 1)
	go func() {
		if c, err := echo.Accept(); err == nil {
			accepted <- struct{}{}
			c.Close()
		}
	}()
	r, c := connect(t, b, echo.Addr().String())
	c.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("CONNECT to an unlisted host: %s", r.Status)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "local service") }))
	defer srv.Close()
	proxyURL, _ := url.Parse("http://" + b.Addr())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || strings.Contains(string(body), "local service") {
		t.Fatalf("GET of an unlisted site: %s %s", resp.Status, body)
	}
	select {
	case <-accepted:
		t.Fatal("the proxy connected to an unlisted host")
	case <-time.After(100 * time.Millisecond):
	}
	if len(*hits) != 0 {
		t.Fatalf("hits %+v", *hits)
	}
}

// Notify-only sites go through the user's own proxy, as the script sends
// every other site; hop-by-hop headers aren't passed on.
func TestNotifyOnlyUsesUpstreamProxy(t *testing.T) {
	b, fp, _ := start(t)
	up, _ := net.Listen("tcp", "127.0.0.1:0")
	defer up.Close()
	asked := make(chan string, 1)
	go func() {
		for {
			c, err := up.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				req, err := http.ReadRequest(bufio.NewReader(c))
				if err != nil {
					return
				}
				asked <- req.Method + " " + req.Host
				io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
				io.Copy(c, c)
			}()
		}
	}()
	fp.upstream = Upstream{Server: up.Addr().String()}
	b.Update(map[string]bool{"reddit.com": false})
	r, c := connect(t, b, "www.reddit.com:443")
	defer c.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("CONNECT: %s", r.Status)
	}
	select {
	case got := <-asked:
		if got != "CONNECT www.reddit.com:443" {
			t.Fatalf("upstream asked %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the tunnel didn't go through the upstream proxy")
	}
	io.WriteString(c, "ping")
	buf := make([]byte, 4)
	io.ReadFull(c, buf)
	if string(buf) != "ping" {
		t.Fatalf("tunnel echoed %q", buf)
	}

	// Plain HTTP, without an upstream proxy, to a local notify-only site.
	fp.upstream = Upstream{}
	b.Update(map[string]bool{"reddit.com": false, "127.0.0.1": false})
	b.lastCheck = time.Time{}
	b.Update(map[string]bool{"reddit.com": false, "127.0.0.1": false})
	var seen http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
		w.Header().Set("Connection", "X-Hop")
		w.Header().Set("X-Hop", "1")
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	proxyURL, _ := url.Parse("http://" + b.Addr())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Connection", "X-Secret")
	req.Header.Set("X-Secret", "1")
	req.Header.Set("Proxy-Authorization", "Basic eDp5")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || seen.Get("X-Secret") != "" || seen.Get("Proxy-Authorization") != "" {
		t.Fatalf("%s; the site saw %v", resp.Status, seen)
	}
	if resp.Header.Get("X-Hop") != "" {
		t.Fatalf("a hop-by-hop response header was passed on: %v", resp.Header)
	}
}

// A failed update after a successful one still removes our script at the
// end: the setting may still point at the earlier one.
func TestFailedUpdateStillUninstalls(t *testing.T) {
	b, fp, _ := start(t)
	b.Update(map[string]bool{"x.com": true})
	if fp.url == "" {
		t.Fatal("blocking installs the setting")
	}
	fp.fail = errors.New("registry error")
	b.Update(map[string]bool{"x.com": true, "y.com": true})
	if st := b.Status(); st.Active || st.Err == nil {
		t.Fatalf("status %+v", st)
	}
	b.Update(nil)
	if fp.url != "" {
		t.Fatal("the earlier script is left in the setting after the block ends")
	}
	fp.fail = nil
	b.Update(map[string]bool{"x.com": true})
	fp.fail = errors.New("registry error")
	b.Update(map[string]bool{"y.com": true})
	b.Stop()
	if fp.url != "" {
		t.Fatal("the earlier script is left in the setting after quitting")
	}
}

// The block page the app opens for a blocked HTTPS site, its fonts, and
// the page shown in a plain-HTTP site's place.
func TestBlockPage(t *testing.T) {
	fp := &fakeProxy{}
	var mu sync.Mutex
	var hits []Hit
	b := New(fp, nil, func(h Hit) { mu.Lock(); hits = append(hits, h); mu.Unlock() })
	if b.PageURL("x.com") != "" {
		t.Fatal("no page URL before the proxy listens")
	}
	b.SetPage(func(site string) []byte { return []byte("<p>page for " + site + "</p>") }, map[string][]byte{"F.ttf": []byte("font")})
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	defer b.Stop()
	b.Update(map[string]bool{"youtube.com": true})

	get := func(path, host string) (*http.Response, string) {
		t.Helper()
		c, err := net.Dial("tcp", b.Addr())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		io.WriteString(c, "GET "+path+" HTTP/1.1\r\nHost: "+host+"\r\n\r\n")
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		return resp, string(body)
	}
	u := b.PageURL("you tube.com")
	if want := "http://" + b.Addr() + "/blocked?site=you+tube.com"; u != want {
		t.Fatalf("page URL %q, want %q", u, want)
	}
	resp, body := get(strings.TrimPrefix(u, "http://"+b.Addr()), b.Addr())
	if resp.StatusCode != http.StatusOK || body != "<p>page for you tube.com</p>" {
		t.Fatalf("page: %s %q", resp.Status, body)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("headers %v", resp.Header)
	}
	if resp, _ := get("/blocked?site=youtube.com", "attacker.example"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("page through another name: %s", resp.Status)
	}
	if resp, _ := get("/blocked", b.Addr()); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("page with no site: %s", resp.Status)
	}
	resp, body = get("/page/F.ttf", b.Addr())
	if resp.StatusCode != http.StatusOK || body != "font" || resp.Header.Get("Content-Type") != "font/ttf" {
		t.Fatalf("font: %s %q %v", resp.Status, body, resp.Header)
	}
	if resp, _ := get("/page/G.ttf", b.Addr()); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown file: %s", resp.Status)
	}

	// Plain HTTP: the page in place, and the hit says so.
	proxyURL, _ := url.Parse("http://" + b.Addr())
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	r, err := client.Get("http://www.youtube.com/")
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(page) != "<p>page for youtube.com</p>" {
		t.Fatalf("in place: %q", page)
	}
	// HTTPS: no page in place.
	_, c := connect(t, b, "youtube.com:443")
	c.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := len(hits)
		mu.Unlock()
		if n == 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(hits) != 2 || !hits[0].Shown || hits[1].Shown {
		t.Fatalf("hits %+v", hits)
	}
}

// A script of ours whose proxy answers (Voxel Study's, blocking while it is
// open) is left in the setting at start; Update with nothing to block and
// Stop leave it too, as No-Game never put it there.
func TestStartLeavesALiveScript(t *testing.T) {
	voxel, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer voxel.Close()
	theirs := "http://" + voxel.Addr().String() + "/nogame.pac?v=abc"
	fp := &fakeProxy{url: theirs}
	b := New(fp, nil, nil)
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	b.Update(nil)
	b.Stop()
	if u, _ := fp.Current(); u != theirs {
		t.Fatalf("the live script was removed: %q", u)
	}
}
