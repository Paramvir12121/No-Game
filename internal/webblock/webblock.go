// Package webblock blocks websites in every browser without an extension
// or admin rights. While a website block is active it points the user's
// system proxy setting at a proxy auto-config (PAC) script served on
// 127.0.0.1. The script sends only the listed sites to a small proxy in
// this process, which refuses blocked ones; every other site goes direct
// (or through the proxy the user already had).
//
// It fails open: if the app is not running, browsers can't fetch the
// script and connect directly, so the internet never breaks. A browser
// that fetched the script before keeps it (Chrome does, for as long as it
// runs), so the listed sites fall back to DIRECT when the proxy doesn't
// answer: left in the setting by an app that didn't close cleanly (ended
// from Task Manager, Windows shutting down), the script never stops a
// site opening. While the proxy answers, a browser never falls back: it
// only does so when the proxy can't be reached. A block
// shows the browser's "can't connect" page for HTTPS (a page can't be
// shown in that tab without intercepting encryption), so the app opens
// the block page (PageURL) in a tab of its own and notifies why; plain
// HTTP gets the page in place.
package webblock

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrConflict means the system already uses another proxy script, which
// can't be combined with ours. It only stops website blocking when that
// script was there before No-Game ever set its own (see Reclaimer).
var ErrConflict = errors.New("another proxy auto-config script is set up on this computer, so website blocking can't be turned on")

// SystemProxy changes the operating system's proxy setting.
type SystemProxy interface {
	// Install points the system at pacURL. It returns the manual proxy the
	// user had (zero for none) so other sites keep using it, or
	// ErrConflict if a different proxy script is configured.
	Install(pacURL string) (Upstream, error)
	// Current returns the configured proxy script URL ("" for none).
	Current() (string, error)
	// Uninstall removes our script if it is the configured one.
	Uninstall() error
}

// Reclaimer is a SystemProxy that remembers, from one run to the next,
// that No-Game has put its script in the setting, and can put it back over
// another. Once No-Game's script has been there, another one in its place
// was most likely put there to turn website blocking off, not a company's
// script that was there first; setting any other script mustn't be a way
// round a block.
type Reclaimer interface {
	// InstalledBefore reports whether No-Game's script was ever put in the
	// setting (for this user, on this computer).
	InstalledBefore() bool
	// Reclaim points the system at pacURL whatever script is set now.
	Reclaim(pacURL string) (Upstream, error)
	// Restored returns the script No-Game put back in the setting when
	// blocking last ended (the one ours had replaced), while it may still
	// be the one set; "" if none.
	Restored() string
}

// Upstream is the manual proxy the user had before blocking, in the form
// Windows stores it. While blocking, the script keeps sending other sites
// through it, except those its bypass list names.
type Upstream struct {
	// Server is a proxy for every scheme ("host:port", "http://host:port")
	// or per scheme ("http=host:port;https=host:port;socks=host:port").
	Server string
	// Bypass lists hosts reached directly: "*.corp.example;10.*;<local>".
	Bypass string
}

// Hit reports a request for a listed site.
type Hit struct {
	Host    string // what the browser asked for, e.g. www.youtube.com
	Site    string // the rule it matched, e.g. youtube.com
	Blocked bool   // false for notify-only sites, which are let through
	// Shown: the block page was shown in the browser's own tab (plain
	// HTTP), so there is no need to open it in another.
	Shown bool
}

// Status describes the blocker for the UI.
type Status struct {
	Active bool  // the system points at our script
	Sites  int   // listed sites
	Err    error // why blocking couldn't be turned on
	// Tampered is when something else last changed the setting while
	// websites were blocked (or put its own script in place of ours while
	// the app wasn't running), and it was put back; zero if never.
	Tampered time.Time
}

// Blocker owns the local proxy and the system setting.
type Blocker struct {
	sys      SystemProxy
	log      *slog.Logger
	onHit    func(Hit)
	onTamper func(found string)

	ln  net.Listener
	adr atomic.Value // ln's address (a string) once Start has run
	srv *http.Server

	mu        sync.Mutex
	sites     map[string]bool // domain → blocked (false = notify only)
	upstream  Upstream
	url       string // the script URL in place, "" when not installed
	installed bool   // a script of ours may be in the setting, even after a failed update
	owned     bool   // our script has been in the setting during this run
	lastCheck time.Time
	err       error
	stopped   bool // after Stop, Update leaves the system setting alone
	tampered  time.Time
	told      time.Time // when onTamper was last called

	transport *http.Transport // forwards notify-only sites' plain HTTP

	page      func(site string) []byte // the block page; nil: the plain one
	pageFiles map[string][]byte        // what the page loads (fonts), by name
}

// SetPage sets the block page: render makes it for a blocked site, and
// files are what it loads, served at /page/<name>. Call it before Start.
func (b *Blocker) SetPage(render func(site string) []byte, files map[string][]byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.page, b.pageFiles = render, files
}

// PageURL is where the block page for site is served, for the browser on
// this computer ("" until the proxy is listening).
func (b *Blocker) PageURL(site string) string {
	addr := b.Addr()
	if addr == "" {
		return ""
	}
	return "http://" + addr + "/blocked?site=" + url.QueryEscape(site)
}

// blockedPage is the block page for site.
func (b *Blocker) blockedPage(site string) []byte {
	b.mu.Lock()
	render := b.page
	b.mu.Unlock()
	if render != nil {
		if p := render(site); len(p) > 0 {
			return p
		}
	}
	return []byte(fmt.Sprintf(blockPage, html.EscapeString(site)))
}

// New makes a Blocker; onHit is called (on a server goroutine) for every
// request to a listed site.
func New(sys SystemProxy, log *slog.Logger, onHit func(Hit)) *Blocker {
	if log == nil {
		log = slog.Default()
	}
	if onHit == nil {
		onHit = func(Hit) {}
	}
	b := &Blocker{sys: sys, log: log, onHit: onHit, onTamper: func(string) {}, sites: map[string]bool{}}
	b.transport = http.DefaultTransport.(*http.Transport).Clone()
	b.transport.Proxy = func(*http.Request) (*url.URL, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if addr := parseProxyServer(b.upstream.Server).httpProxy("http"); addr != "" {
			return &url.URL{Scheme: "http", Host: addr}, nil
		}
		return nil, nil
	}
	return b
}

// Start listens on a free local port and removes a script left behind by
// a crash. A script of the same path whose proxy answers is Voxel Study's,
// blocking while it is open (its standalone step 4f): left alone.
func (b *Blocker) Start() error {
	if cur, err := b.sys.Current(); err == nil && strings.Contains(cur, "/nogame.pac") && served(cur) {
		b.log.Info("webblock: Voxel Study's script is in the setting; left alone", "url", cur)
	} else if err := b.sys.Uninstall(); err != nil {
		b.log.Warn("webblock: cleanup", "err", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	b.ln = ln
	b.adr.Store(ln.Addr().String())
	b.srv = &http.Server{Handler: http.HandlerFunc(b.serve), ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout: 2 * time.Minute}
	go b.srv.Serve(ln)
	return nil
}

// served reports whether a script URL's proxy answers (a quick connect).
func served(script string) bool {
	u, err := url.Parse(script)
	if err != nil || u.Host == "" {
		return false
	}
	c, err := net.DialTimeout("tcp", u.Host, 300*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// OnTamper sets f to be called when something else changed the proxy
// setting while websites were blocked, or put its own script in place of
// ours while the app wasn't running, and ours was put back (see
// Status.Tampered). found is what the setting was then. Calls are at least
// a minute apart, however often it happens; f runs on Update's goroutine.
func (b *Blocker) OnTamper(f func(found string)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onTamper = f
}

// Addr is the proxy's address, e.g. 127.0.0.1:53123 ("" before Start).
func (b *Blocker) Addr() string {
	a, _ := b.adr.Load().(string)
	return a
}

// Stop restores the system setting and stops the proxy.
func (b *Blocker) Stop() {
	b.mu.Lock()
	b.stopped = true
	b.uninstall()
	b.mu.Unlock()
	if b.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		b.srv.Shutdown(ctx)
	}
}

// Update sets the listed sites (domain → blocked; false = notify only).
// With none the system setting is removed. It is cheap to call every
// second: the setting is rewritten only when the list changes, and checked
// every few seconds in case something else changed it.
func (b *Blocker) Update(sites map[string]bool) {
	if tell := b.update(sites); tell != nil {
		tell()
	}
}

// update is Update with b.mu held. It returns the call to onTamper to
// make, if any, once b.mu is released.
func (b *Blocker) update(sites map[string]bool) (tell func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sites = sites
	if b.stopped {
		return nil
	}
	if b.ln == nil {
		b.err = errors.New("website blocking could not start")
		return nil
	}
	if len(sites) == 0 {
		if b.installed {
			b.uninstall()
			b.log.Info("webblock: off")
		}
		b.url, b.err = "", nil
		return nil
	}
	want := fmt.Sprintf("http://%s/nogame.pac?v=%s", b.Addr(), version(sites))
	if want == b.url && time.Since(b.lastCheck) < 5*time.Second {
		return nil
	}
	b.lastCheck = time.Now()
	found, tampered := "", false
	if b.url != "" {
		cur, err := b.sys.Current()
		switch {
		case err != nil:
		case cur != b.url:
			found, tampered = cur, true // removed, or another script put in its place
		case want == b.url:
			return nil // still in place
		}
	}
	up, err := b.sys.Install(want)
	if errors.Is(err, ErrConflict) {
		if r, ok := b.sys.(Reclaimer); ok && (b.owned || r.InstalledBefore()) {
			if !tampered {
				// Put there while the app wasn't running, unless it is the
				// one No-Game itself put back when blocking last ended.
				found, _ = b.sys.Current()
				tampered = found == "" || found != r.Restored()
			}
			up, err = r.Reclaim(want)
		}
	}
	if err != nil {
		if b.err == nil || b.err.Error() != err.Error() {
			b.log.Warn("webblock: install", "err", err)
		}
		// b.installed stays as it was: the script an earlier Install put
		// in place may still be there, and must be removed at the end.
		b.url, b.err = "", err
		return nil
	}
	b.url, b.upstream, b.err, b.installed, b.owned = want, up, nil, true, true
	if !tampered {
		b.log.Info("webblock: on", "sites", len(sites), "upstream", up.Server, "bypass", up.Bypass)
		return nil
	}
	// A program that keeps setting its own script (a VPN client) is put
	// right every few seconds: said once a minute, in the log too.
	b.tampered = time.Now()
	if b.tampered.Sub(b.told) < time.Minute {
		return nil
	}
	b.told = b.tampered
	b.log.Warn("webblock: something else changed the proxy setting; restoring it", "found", found)
	f := b.onTamper
	return func() { f(found) }
}

// uninstall removes our script from the system setting (b.mu held).
// SystemProxy.Uninstall leaves anyone else's script alone.
func (b *Blocker) uninstall() {
	if !b.installed {
		return
	}
	if err := b.sys.Uninstall(); err != nil {
		b.log.Warn("webblock: uninstall", "err", err)
		return
	}
	b.url, b.installed = "", false
}

// Status reports whether blocking is in place.
func (b *Blocker) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Status{Active: b.url != "", Sites: len(b.sites), Err: b.err, Tampered: b.tampered}
}

// version is a short hash of the list, put in the script URL so browsers
// fetch the new script whenever the list changes.
func version(sites map[string]bool) string {
	keys := make([]string, 0, len(sites))
	for d, blocked := range sites {
		keys = append(keys, d+"="+strconv.FormatBool(blocked))
	}
	sort.Strings(keys)
	h := sha1.Sum([]byte(strings.Join(keys, ",")))
	return hex.EncodeToString(h[:6])
}

// match finds the listed site covering host (most specific first).
func (b *Blocker) match(host string) (site string, blocked, ok bool) {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	b.mu.Lock()
	defer b.mu.Unlock()
	for h := host; h != ""; {
		if bl, found := b.sites[h]; found {
			return h, bl, true
		}
		i := strings.IndexByte(h, '.')
		if i < 0 {
			break
		}
		h = h[i+1:]
	}
	return "", false, false
}

// PAC returns the proxy auto-config script for the current list.
func (b *Blocker) PAC() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	keys := make([]string, 0, len(b.sites))
	for d := range b.sites {
		keys = append(keys, strconv.Quote(d))
	}
	sort.Strings(keys)
	var bypass strings.Builder
	for _, p := range bypassPatterns(b.upstream.Bypass) {
		fmt.Fprintf(&bypass, "  if (shExpMatch(h, %q)) {\n    return \"DIRECT\";\n  }\n", p)
	}
	up := parseProxyServer(b.upstream.Server)
	other := fmt.Sprintf("  return %q;\n", up.directive(""))
	if https, http := up.directive("https"), up.directive("http"); https != http || http != up.directive("") {
		other = fmt.Sprintf("  if (url.substring(0, 6) == \"https:\") {\n    return %q;\n  }\n"+
			"  if (url.substring(0, 5) == \"http:\") {\n    return %q;\n  }\n", https, http) + other
	}
	// The host is compared without a trailing dot: "youtube.com." is
	// youtube.com to DNS and to the server, so it must be blocked too.
	return fmt.Sprintf(`// No-Game website blocking. Only the sites below go through No-Game.
function FindProxyForURL(url, host) {
  var h = host.toLowerCase();
  while (h.length > 1 && h.charAt(h.length - 1) == ".") {
    h = h.substring(0, h.length - 1);
  }
  var sites = [%s];
  for (var i = 0; i < sites.length; i++) {
    if (h == sites[i] || dnsDomainIs(h, "." + sites[i])) {
      return "PROXY %s; DIRECT";
    }
  }
  if (isPlainHostName(h) || h == "127.0.0.1" || h == "localhost") {
    return "DIRECT";
  }
%s%s}
`, strings.Join(keys, ", "), b.Addr(), bypass.String(), other)
}

// proxies is a manual proxy setting as PAC results by URL scheme.
type proxies struct {
	all    string            // proxy for every scheme ("" if per scheme)
	scheme map[string]string // scheme → "PROXY host:port", "SOCKS host:port", …
}

// parseProxyServer reads Windows' ProxyServer value: "host:port" for every
// scheme, or "http=host:port;https=host:port;socks=host:port". A value may
// name the proxy's own protocol ("http://", "https://", "socks5://"); a
// "socks=" entry is SOCKS4, and serves the schemes without their own entry.
func parseProxyServer(v string) proxies {
	v = strings.TrimSpace(v)
	if v == "" {
		return proxies{}
	}
	if !strings.Contains(v, "=") {
		return proxies{all: proxyDirective(v, "PROXY")}
	}
	p := proxies{scheme: map[string]string{}}
	for _, part := range strings.Split(v, ";") {
		k, val, ok := strings.Cut(part, "=")
		k = strings.ToLower(strings.TrimSpace(k))
		if !ok || k == "" {
			continue
		}
		def := "PROXY"
		if k == "socks" {
			def = "SOCKS"
		}
		if d := proxyDirective(val, def); d != "" {
			p.scheme[k] = d
		}
	}
	return p
}

// proxyDirective turns "host:port" or "scheme://host:port" into a PAC
// directive, "" if it names no proxy.
func proxyDirective(v, def string) string {
	v = strings.TrimSpace(v)
	kind := def
	if scheme, rest, ok := strings.Cut(v, "://"); ok {
		switch strings.ToLower(scheme) {
		case "http":
			kind = "PROXY"
		case "https":
			kind = "HTTPS"
		case "socks", "socks4":
			kind = "SOCKS"
		case "socks5":
			kind = "SOCKS5"
		default:
			return ""
		}
		v = rest
	}
	v = strings.TrimSuffix(v, "/")
	if v == "" || strings.ContainsAny(v, " \t\"\\/;") {
		return ""
	}
	return kind + " " + v
}

// directive is the PAC result for a URL scheme ("" for any other), with
// DIRECT as the fallback the browser uses if the proxy is down.
func (p proxies) directive(scheme string) string {
	d := p.all
	if d == "" && p.scheme != nil {
		if d = p.scheme[scheme]; d == "" {
			d = p.scheme["socks"]
		}
	}
	if d == "" {
		return "DIRECT"
	}
	return d + "; DIRECT"
}

// httpProxy is the host:port of the plain HTTP proxy used for scheme, ""
// if there is none (direct, or a proxy we can't speak to).
func (p proxies) httpProxy(scheme string) string {
	d, _, _ := strings.Cut(p.directive(scheme), ";")
	if addr, ok := strings.CutPrefix(d, "PROXY "); ok {
		return addr
	}
	return ""
}

// bypassPatterns turns Windows' ProxyOverride value into shExpMatch host
// patterns. "<local>" (hosts without a dot) is already sent direct by the
// script. Entries that aren't host patterns are skipped, so nothing
// unexpected gets into the script.
func bypassPatterns(v string) []string {
	var out []string
	for _, e := range strings.FieldsFunc(v, func(r rune) bool { return r == ';' || r == ',' || r == ' ' }) {
		e = strings.ToLower(e)
		if strings.HasPrefix(e, "<") {
			continue // <local>, <-loopback>
		}
		if _, rest, ok := strings.Cut(e, "://"); ok {
			e = rest
		}
		if h, port, ok := strings.Cut(e, ":"); ok && port != "" && strings.Trim(port, "0123456789*") == "" {
			e = h // the script sees the host only
		}
		if strings.HasPrefix(e, ".") {
			e = "*" + e
		}
		if e == "" || strings.Trim(e, "abcdefghijklmnopqrstuvwxyz0123456789.-_*?") != "" {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (b *Blocker) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodConnect:
		b.connect(w, r)
	case r.URL.IsAbs():
		b.forward(w, r)
	case r.URL.Path == "/nogame.pac":
		if !b.ownHost(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/x-ns-proxy-autoconfig")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, b.PAC())
	case r.URL.Path == "/blocked" && r.Method == http.MethodGet:
		if !b.ownHost(w, r) {
			return
		}
		site := r.URL.Query().Get("site")
		if site == "" || len(site) > 253 {
			http.NotFound(w, r)
			return
		}
		b.pageHeaders(w)
		w.Write(b.blockedPage(site))
	case strings.HasPrefix(r.URL.Path, "/page/") && r.Method == http.MethodGet:
		if !b.ownHost(w, r) {
			return
		}
		b.mu.Lock()
		f, ok := b.pageFiles[strings.TrimPrefix(r.URL.Path, "/page/")]
		b.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, ".ttf") {
			w.Header().Set("Content-Type", "font/ttf")
		}
		// Fonts load cross-origin from the page shown in a plain-HTTP
		// site's place; they're no secret.
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "max-age=86400")
		w.Write(f)
	default:
		http.NotFound(w, r)
	}
}

// ownHost lets through only requests for the address we serve on. A web
// page can make a browser fetch this server through a name it controls
// that resolves to 127.0.0.1 (DNS rebinding), and read the block list or
// the block page (the current task); its Host header then names that site.
func (b *Blocker) ownHost(w http.ResponseWriter, r *http.Request) bool {
	_, port, _ := net.SplitHostPort(b.Addr())
	if r.Host != b.Addr() && !strings.EqualFold(r.Host, "localhost:"+port) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return true
}

// pageHeaders are the block page's: HTML, never cached, not framed, and
// loading nothing but its own files (from this server, also when shown in
// a plain-HTTP site's place).
func (b *Blocker) pageHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; font-src 'self' http://"+b.Addr()+"; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src 'self' data:")
}

// notListed refuses a request for a site that isn't listed. The script
// sends only listed sites here; anything else comes from some other local
// program using us as an open relay (to any host, or to local services).
func notListed(w http.ResponseWriter, host string) {
	http.Error(w, "No-Game only handles the sites it blocks: "+host, http.StatusForbidden)
}

// connect handles HTTPS: blocked sites are refused, notify-only ones
// tunnelled.
func (b *Blocker) connect(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		host = h
	}
	site, blocked, ok := b.match(host)
	if !ok {
		notListed(w, host)
		return
	}
	b.onHit(Hit{Host: host, Site: site, Blocked: blocked})
	if blocked {
		// Accept the tunnel and close it: the secure connection fails.
		// A refusal (403) would make Chrome stop at a blank page when it
		// tries HTTPS first for an http:// link; a closed connection lets
		// it fall back to http://, where the block page is shown.
		if hj, ok := w.(http.Hijacker); ok {
			if c, _, err := hj.Hijack(); err == nil {
				io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
				c.Close()
				return
			}
		}
		http.Error(w, "Blocked by No-Game: "+site, http.StatusForbidden)
		return
	}
	target, err := b.dialTunnel(r.Host)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		target.Close()
		http.Error(w, "can't tunnel", http.StatusInternalServerError)
		return
	}
	client, buf, err := hj.Hijack()
	if err != nil {
		target.Close()
		return
	}
	io.WriteString(client, "HTTP/1.1 200 Connection established\r\n\r\n")
	// A tunnel nobody uses for a while is closed, so a client that never
	// hangs up doesn't hold two connections and a goroutine for ever.
	// Traffic either way keeps both ends open.
	touch := func() {
		d := time.Now().Add(tunnelIdle)
		client.SetDeadline(d)
		target.SetDeadline(d)
	}
	touch()
	go func() {
		if buf.Reader.Buffered() > 0 {
			io.CopyN(target, buf, int64(buf.Reader.Buffered()))
		}
		io.Copy(target, activeReader{client, touch})
		target.Close()
	}()
	io.Copy(client, activeReader{target, touch})
	client.Close()
}

// tunnelIdle is how long a tunnel may go without traffic.
const tunnelIdle = 5 * time.Minute

// activeReader calls touch whenever data arrives.
type activeReader struct {
	r     io.Reader
	touch func()
}

func (a activeReader) Read(p []byte) (int, error) {
	n, err := a.r.Read(p)
	if n > 0 {
		a.touch()
	}
	return n, err
}

// dialTunnel connects to hostport for a notify-only site: through the
// user's own HTTP proxy if they had one (the network may only allow
// that), else directly. If the proxy refuses (it may want a password only
// the browser has), the site is tried directly.
func (b *Blocker) dialTunnel(hostport string) (net.Conn, error) {
	b.mu.Lock()
	proxy := parseProxyServer(b.upstream.Server).httpProxy("https")
	b.mu.Unlock()
	if proxy != "" {
		c, err := connectVia(proxy, hostport)
		if err == nil {
			return c, nil
		}
		b.log.Debug("webblock: upstream proxy", "proxy", proxy, "err", err)
	}
	return net.DialTimeout("tcp", hostport, 10*time.Second)
}

// connectVia opens a tunnel to hostport through the HTTP proxy at proxy.
func connectVia(proxy, hostport string) (net.Conn, error) {
	c, err := net.DialTimeout("tcp", proxy, 10*time.Second)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", hostport, hostport)
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err == nil && resp.StatusCode != http.StatusOK {
		err = errors.New(resp.Status)
	}
	if err == nil && br.Buffered() > 0 {
		err = errors.New("proxy sent data before the tunnel opened")
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	c.SetDeadline(time.Time{})
	return c, nil
}

// forward handles plain HTTP: blocked sites get a page saying why,
// notify-only ones are fetched.
func (b *Blocker) forward(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Hostname()
	site, blocked, ok := b.match(host)
	if !ok {
		notListed(w, host)
		return
	}
	b.onHit(Hit{Host: host, Site: site, Blocked: blocked, Shown: blocked})
	if blocked {
		// 200, not 403: browsers don't show the body of a proxy's error
		// response, and this page explains why the site won't open.
		b.pageHeaders(w)
		w.Write(b.blockedPage(site))
		return
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	removeHopHeaders(out.Header)
	resp, err := b.transport.RoundTrip(out)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	removeHopHeaders(resp.Header)
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

// removeHopHeaders drops the headers that describe one connection, not the
// request (RFC 9110 7.6.1): they must not be passed on by a proxy.
func removeHopHeaders(h http.Header) {
	for _, v := range h.Values("Connection") {
		for _, name := range strings.Split(v, ",") {
			if name = strings.TrimSpace(name); name != "" {
				h.Del(name)
			}
		}
	}
	for _, name := range []string{"Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authenticate",
		"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade"} {
		h.Del(name)
	}
}

const blockPage = `<!doctype html><html><head><meta charset="utf-8"><title>Blocked</title>
<style>body{font-family:system-ui,sans-serif;background:#1b1426;color:#f1ecf8;display:flex;align-items:center;justify-content:center;height:100vh;margin:0}
div{max-width:30em;padding:2em;border-radius:14px;background:#2a1f3a}h1{margin-top:0;font-size:1.4em}</style></head>
<body><div><h1>%s is blocked</h1><p>No-Game is blocking this site right now. It opens again when the block ends.</p></div></body></html>`
