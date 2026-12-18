package webblock

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// The shared website cases (testdata/web_cases.json) pin what the website
// blocker works out from the list and the user's own proxy setting: the
// version put in the script's URL, the script itself, how a manual proxy
// and its bypass list are read, and which listed site covers a host.
// Voxel Study runs a copy (pinned by the .sum) against its port
// (src-tauri/src/webblock, its docs/standalone-plan.md step 4e). Change them
// in both repositories together. With UPDATE_WEB_CASES=1 the results are
// written from what this blocker does, to be checked by eye.

type webCases struct {
	Versions []versionCase `json:"versions"`
	PACs     []pacCase     `json:"pacs"`
	Proxies  []proxyCase   `json:"proxies"`
	Bypasses []bypassCase  `json:"bypasses"`
	Matches  []matchCase   `json:"matches"`
}

type versionCase struct {
	Sites   map[string]bool `json:"sites"`
	Version string          `json:"version"`
}

type pacCase struct {
	Name   string          `json:"name"`
	Addr   string          `json:"addr"`
	Sites  map[string]bool `json:"sites"`
	Server string          `json:"server"`
	Bypass string          `json:"bypass"`
	PAC    string          `json:"pac"`
}

type proxyCase struct {
	Server string `json:"server"`
	// The PAC results for https, http and any other scheme, and the plain
	// HTTP proxy used for https and http ("" for none).
	HTTPS      string `json:"https"`
	HTTP       string `json:"http"`
	Other      string `json:"other"`
	HTTPSProxy string `json:"https_proxy"`
	HTTPProxy  string `json:"http_proxy"`
}

type bypassCase struct {
	Bypass   string   `json:"bypass"`
	Patterns []string `json:"patterns"`
}

type matchCase struct {
	Sites   map[string]bool `json:"sites"`
	Host    string          `json:"host"`
	Site    string          `json:"site"`
	Blocked bool            `json:"blocked"`
	OK      bool            `json:"ok"`
}

func buildWebCases() webCases {
	var c webCases
	for _, s := range []map[string]bool{
		{},
		{"youtube.com": true},
		{"youtube.com": false},
		{"youtube.com": true, "reddit.com": false},
		{"reddit.com": false, "youtube.com": true},
		{"a.com": true, "b.com": true, "c.org": false, "news.ycombinator.com": true},
	} {
		c.Versions = append(c.Versions, versionCase{Sites: s, Version: version(s)})
	}
	for _, p := range []pacCase{
		{Name: "no sites", Addr: "127.0.0.1:53123", Sites: map[string]bool{}},
		{Name: "sites, direct", Addr: "127.0.0.1:53123", Sites: map[string]bool{"youtube.com": true, "reddit.com": false}},
		{Name: "one proxy for all", Addr: "127.0.0.1:1", Sites: map[string]bool{"x.com": true}, Server: "proxy.corp:8080"},
		{Name: "per scheme with bypass", Addr: "127.0.0.1:40000", Sites: map[string]bool{"youtube.com": true},
			Server: "http=web.corp:3128;https=https://secure.corp:443;socks=socks.corp:1080",
			Bypass: "*.intranet.corp;10.*;<local>;http://wiki.corp:8080;.lab.corp;bad\"entry"},
		{Name: "same proxy per scheme", Addr: "127.0.0.1:2", Sites: map[string]bool{"a.com": true},
			Server: "http=p:1;https=p:1;socks=p:1"},
		{Name: "socks only", Addr: "127.0.0.1:3", Sites: map[string]bool{"a.com": false}, Server: "socks=s:1080", Bypass: "<-loopback>,host.lan 192.168.*"},
		{Name: "a control character in the proxy", Addr: "127.0.0.1:4", Sites: map[string]bool{"a.com": true}, Server: "p\x01:1"},
	} {
		b := New(nil, nil, nil)
		b.adr.Store(p.Addr)
		b.sites = p.Sites
		b.upstream = Upstream{Server: p.Server, Bypass: p.Bypass}
		p.PAC = b.PAC()
		c.PACs = append(c.PACs, p)
	}
	for _, v := range []string{"", "  ", "proxy:8080", "http://proxy:8080", "http://proxy:8080/", "https://p:443",
		"socks5://s:1", "gopher://g:70", "http=a:1;https=b:2", "socks=s:1080", "http=a:1;socks=s:1080",
		"https=socks5://s:1", "http=a:1;https=gopher://", "HTTP=a:1; HTTPS = b:2 ;;=c:3;ftp", "http=a b:1;https=c\"d:2",
		"http=a:1;https=socks4://s:2", "p;q"} {
		p := parseProxyServer(v)
		c.Proxies = append(c.Proxies, proxyCase{Server: v, HTTPS: p.directive("https"), HTTP: p.directive("http"),
			Other: p.directive(""), HTTPSProxy: p.httpProxy("https"), HTTPProxy: p.httpProxy("http")})
	}
	for _, v := range []string{"", "<local>", "*.intranet.corp;10.*;<local>;http://wiki.corp:8080;.lab.corp;bad\"entry",
		"A.Example.COM, b.example.com  c.example.com", "host:8*;host2:;host3:x;https://h4:443", "under_score.lan;q?.lan;x/y", ";;,"} {
		c.Bypasses = append(c.Bypasses, bypassCase{Bypass: v, Patterns: bypassPatterns(v)})
	}
	sites := map[string]bool{"youtube.com": true, "reddit.com": false, "news.ycombinator.com": true, "ycombinator.com": false}
	for _, h := range []string{"youtube.com", "www.youtube.com", "YouTube.COM.", "m.youtube.com.", "notyoutube.com",
		"reddit.com", "old.reddit.com", "ycombinator.com", "news.ycombinator.com", "a.news.ycombinator.com", "com", "", "."} {
		b := New(nil, nil, nil)
		b.sites = sites
		site, blocked, ok := b.match(h)
		c.Matches = append(c.Matches, matchCase{Sites: sites, Host: h, Site: site, Blocked: blocked, OK: ok})
	}
	return c
}

func TestSharedWebCases(t *testing.T) {
	got := buildWebCases()
	if os.Getenv("UPDATE_WEB_CASES") == "1" {
		b, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		b = append(b, '\n')
		if err := os.WriteFile("testdata/web_cases.json", b, 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if err := os.WriteFile("testdata/web_cases.json.sum", []byte(hex.EncodeToString(sum[:])+"  web_cases.json\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile("testdata/web_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	sumLine, err := os.ReadFile("testdata/web_cases.json.sum")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(strings.ReplaceAll(string(raw), "\r\n", "\n"))) // as written: Git on Windows may check it out with CRLF
	if want, _, _ := strings.Cut(string(sumLine), " "); hex.EncodeToString(sum[:]) != want {
		t.Fatal("web_cases.json changed without its .sum: run with UPDATE_WEB_CASES=1, check it, and copy both to Voxel Study")
	}
	var want webCases
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		gi, _ := json.MarshalIndent(got, "", "  ")
		t.Fatalf("the blocker no longer does what the shared cases say; with UPDATE_WEB_CASES=1 it writes:\n%s", fmt.Sprint(string(gi)))
	}
}
