// Package webblock blocks websites in every browser without an extension
// or admin rights. While a website block is active it points the user's
// system proxy setting at a proxy auto-config (PAC) script served on
// 127.0.0.1. The script sends only the listed sites to a small proxy in
// this process, which refuses blocked ones; every other site goes direct
// (or through the proxy the user already had).
//
// It fails open: if the app is not running, browsers can't fetch the
// script and connect directly, so the internet never breaks. A block
// shows the browser's "can't connect" page for HTTPS (a page can't be
// shown without intercepting encryption), and the app notifies why.
package webblock

import (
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
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrConflict means the system already uses another proxy script, which
// can't be combined with ours.
var ErrConflict = errors.New("another proxy auto-config script is set up on this computer, so website blocking can't be turned on")

// SystemProxy changes the operating system's proxy setting.
type SystemProxy interface {
	// Install points the system at pacURL. It returns the manual proxy the
	// user had ("host:port", or "" for none) so other sites keep using it,
	// or ErrConflict if a different proxy script is configured.
	Install(pacURL string) (upstream string, err error)
	// Current returns the configured proxy script URL ("" for none).
	Current() (string, error)
	// Uninstall removes our script if it is the configured one.
	Uninstall() error
}

// Hit reports a request for a listed site.
type Hit struct {
	Host    string // what the browser asked for, e.g. www.youtube.com
	Site    string // the rule it matched, e.g. youtube.com
	Blocked bool   // false for notify-only sites, which are let through
}

// Status describes the blocker for the UI.
type Status struct {
	Active bool  // the system points at our script
	Sites  int   // listed sites
	Err    error // why blocking couldn't be turned on
}

// Blocker owns the local proxy and the system setting.
type Blocker struct {
	sys   SystemProxy
	log   *slog.Logger
	onHit func(Hit)

	ln  net.Listener
	srv *http.Server

	mu        sync.Mutex
	sites     map[string]bool // domain → blocked (false = notify only)
	upstream  string
	url       string // the installed script URL, "" when not installed
	lastCheck time.Time
	err       error
	stopped   bool // after Stop, Update leaves the system setting alone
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
	return &Blocker{sys: sys, log: log, onHit: onHit, sites: map[string]bool{}}
}

// Start listens on a free local port and removes a script left behind by
// a crash.
func (b *Blocker) Start() error {
	if err := b.sys.Uninstall(); err != nil {
		b.log.Warn("webblock: cleanup", "err", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	b.ln = ln
	b.srv = &http.Server{Handler: http.HandlerFunc(b.serve), ReadHeaderTimeout: 10 * time.Second}
	go b.srv.Serve(ln)
	return nil
}

// Addr is the proxy's address, e.g. 127.0.0.1:53123.
func (b *Blocker) Addr() string { return b.ln.Addr().String() }

// Stop restores the system setting and stops the proxy.
func (b *Blocker) Stop() {
	b.mu.Lock()
	b.stopped = true
	if b.url != "" {
		if err := b.sys.Uninstall(); err != nil {
			b.log.Warn("webblock: uninstall", "err", err)
		}
		b.url = ""
	}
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
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sites = sites
	if b.stopped {
		return
	}
	if b.ln == nil {
		b.err = errors.New("website blocking could not start")
		return
	}
	if len(sites) == 0 {
		if b.url != "" {
			if err := b.sys.Uninstall(); err != nil {
				b.log.Warn("webblock: uninstall", "err", err)
			}
			b.log.Info("webblock: off")
		}
		b.url, b.err = "", nil
		return
	}
	want := fmt.Sprintf("http://%s/nogame.pac?v=%s", b.Addr(), version(sites))
	if want == b.url && time.Since(b.lastCheck) < 5*time.Second {
		return
	}
	b.lastCheck = time.Now()
	if want == b.url {
		if cur, err := b.sys.Current(); err == nil && cur == want {
			return // still in place
		}
		b.log.Info("webblock: proxy setting was changed; restoring it")
	}
	up, err := b.sys.Install(want)
	if err != nil {
		if b.err == nil || b.err.Error() != err.Error() {
			b.log.Warn("webblock: install", "err", err)
		}
		b.url, b.err = "", err
		return
	}
	b.url, b.upstream, b.err = want, up, nil
	b.log.Info("webblock: on", "sites", len(sites), "upstream", up)
}

// Status reports whether blocking is in place.
func (b *Blocker) Status() Status {
	b.mu.Lock()
	defer b.mu.Unlock()
	return Status{Active: b.url != "", Sites: len(b.sites), Err: b.err}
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
	other := "DIRECT"
	if b.upstream != "" {
		other = "PROXY " + b.upstream + "; DIRECT"
	}
	return fmt.Sprintf(`// No-Game website blocking. Only the sites below go through No-Game.
function FindProxyForURL(url, host) {
  var h = host.toLowerCase();
  var sites = [%s];
  for (var i = 0; i < sites.length; i++) {
    if (h == sites[i] || dnsDomainIs(h, "." + sites[i])) {
      return "PROXY %s";
    }
  }
  if (isPlainHostName(h) || h == "127.0.0.1" || h == "localhost") {
    return "DIRECT";
  }
  return %q;
}
`, strings.Join(keys, ", "), b.Addr(), other)
}

func (b *Blocker) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodConnect:
		b.connect(w, r)
	case r.URL.IsAbs():
		b.forward(w, r)
	case r.URL.Path == "/nogame.pac":
		w.Header().Set("Content-Type", "application/x-ns-proxy-autoconfig")
		w.Header().Set("Cache-Control", "no-store")
		io.WriteString(w, b.PAC())
	default:
		http.NotFound(w, r)
	}
}

// connect handles HTTPS: blocked sites are refused, others tunnelled.
func (b *Blocker) connect(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		host = h
	}
	if site, blocked, ok := b.match(host); ok {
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
	}
	target, err := net.DialTimeout("tcp", r.Host, 10*time.Second)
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
	go func() {
		if buf.Reader.Buffered() > 0 {
			io.CopyN(target, buf, int64(buf.Reader.Buffered()))
		}
		io.Copy(target, client)
		target.Close()
	}()
	io.Copy(client, target)
	client.Close()
}

// forward handles plain HTTP: blocked sites get a page saying why.
func (b *Blocker) forward(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Hostname()
	if site, blocked, ok := b.match(host); ok {
		b.onHit(Hit{Host: host, Site: site, Blocked: blocked})
		if blocked {
			// 200, not 403: browsers don't show the body of a proxy's error
			// response, and this page explains why the site won't open.
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			fmt.Fprintf(w, blockPage, html.EscapeString(site))
			return
		}
	}
	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.Header.Del("Proxy-Connection")
	resp, err := http.DefaultTransport.RoundTrip(out)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

const blockPage = `<!doctype html><html><head><meta charset="utf-8"><title>Blocked</title>
<style>body{font-family:system-ui,sans-serif;background:#1b1426;color:#f1ecf8;display:flex;align-items:center;justify-content:center;height:100vh;margin:0}
div{max-width:30em;padding:2em;border-radius:14px;background:#2a1f3a}h1{margin-top:0;font-size:1.4em}</style></head>
<body><div><h1>%s is blocked</h1><p>No-Game is blocking this site right now. It opens again when the block ends.</p></div></body></html>`
