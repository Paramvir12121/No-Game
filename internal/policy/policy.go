// Package policy merges every blocking source active at a moment into one
// Policy: which executables are blocked and with what action. It is a pure
// function of its inputs, so it is fully unit-testable.
package policy

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"nogame/internal/model"
	"nogame/internal/platform"
	"nogame/internal/schedule"
)

// Source is one reason blocking is on.
type Source struct {
	Kind   model.SourceKind
	ID     int64 // schedule ID; 0 for focus/manual
	Title  string
	Strict bool
	Until  time.Time
	ListID int64
	Action model.Action
}

// Key identifies a source for overrides.
func (s Source) Key() string { return fmt.Sprintf("%s:%d", s.Kind, s.ID) }

// Decision is the outcome for one matching process.
type Decision struct {
	Action model.Action
	Source Source // the source whose action won
}

type pattern struct {
	value    string
	decision Decision
}

// Policy is the merged blocking state at one moment.
type Policy struct {
	exact  map[string]Decision // lower-case exe name → decision
	paths  []pattern           // lower-case full paths
	globs  []pattern           // lower-case globs on name or path
	sites  map[string]Decision // normalised domain → decision (websites)
	Active []Source            // sources currently blocking (after overrides)
	// Overridden lists sources that would block but are suspended.
	Overridden []Source
	// Scheduled lists every active schedule, blocking or not (for time
	// recording and auto-start), regardless of overrides.
	Scheduled []Source
	// Next is the earliest time any input may change the result.
	Next time.Time
	// Fingerprint changes whenever the set of rules or actions changes.
	Fingerprint string
}

// Empty reports whether no program is blocked (websites are separate; see
// Sites).
func (p Policy) Empty() bool { return len(p.exact) == 0 && len(p.paths) == 0 && len(p.globs) == 0 }

// Sites returns the websites covered by active blocks and their decision.
func (p Policy) Sites() map[string]Decision {
	out := make(map[string]Decision, len(p.sites))
	for d, dec := range p.sites {
		out[d] = dec
	}
	return out
}

// SiteMatch returns the decision for a host name: a rule for example.com
// covers example.com and every subdomain (www.example.com, m.example.com).
func SiteMatch(sites map[string]Decision, host string) (string, Decision, bool) {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for h := host; h != ""; {
		if d, ok := sites[h]; ok {
			return h, d, true
		}
		i := strings.IndexByte(h, '.')
		if i < 0 {
			break
		}
		h = h[i+1:]
	}
	return "", Decision{}, false
}

// NeedsPath reports whether any rule needs the full image path.
func (p Policy) NeedsPath() bool {
	if len(p.paths) > 0 {
		return true
	}
	for _, g := range p.globs {
		if strings.ContainsAny(g.value, `/\`) {
			return true
		}
	}
	return false
}

// Strict reports whether any active source is strict.
func (p Policy) Strict() bool {
	for _, s := range p.Active {
		if s.Strict {
			return true
		}
	}
	return false
}

// Match returns the decision for a process. imagePath may be empty when
// unknown; path rules then cannot match, and system processes are only
// recognised by name (see platform.ProtectedProcess).
func (p Policy) Match(exe, imagePath string) (Decision, bool) {
	exe = strings.ToLower(exe)
	if platform.ProtectedProcess(exe, imagePath) {
		return Decision{}, false
	}
	best, found := Decision{}, false
	consider := func(d Decision) {
		if !found || d.Action.Strength() > best.Action.Strength() {
			best, found = d, true
		}
	}
	if d, ok := p.exact[exe]; ok {
		consider(d)
	}
	lp := strings.ToLower(strings.ReplaceAll(imagePath, `\`, "/"))
	if lp != "" {
		for _, r := range p.paths {
			if r.value == lp {
				consider(r.decision)
			}
		}
	}
	for _, g := range p.globs {
		target := exe
		if strings.ContainsAny(g.value, "/") {
			if lp == "" {
				continue
			}
			target = lp
		}
		if globMatch(g.value, target) {
			consider(g.decision)
		}
	}
	return best, found
}

// globMatch matches a lower-case pattern with forward slashes. A pattern
// ending in /* or /** names a folder and covers everything in it,
// subfolders included ("C:\Games\*" covers C:\Games\Witcher 3\bin\witcher3.exe);
// otherwise * and ? stop at a slash.
func globMatch(pat, target string) bool {
	dir, folder := strings.CutSuffix(pat, "/**")
	if !folder {
		dir, folder = strings.CutSuffix(pat, "/*")
	}
	if !folder || dir == "" {
		ok, _ := path.Match(pat, target)
		return ok
	}
	for i := 0; i < len(target); i++ {
		if target[i] == '/' {
			if ok, _ := path.Match(dir, target[:i]); ok {
				return true
			}
		}
	}
	return false
}

// commonPrograms are programs nobody means to block all at once: a pattern
// matching several of them is a catch-all typed by mistake ("*e",
// "[a-z]*", "C:\*").
var commonPrograms = []string{
	"c:/program files/google/chrome/application/chrome.exe",
	"c:/users/me/appdata/local/programs/microsoft vs code/code.exe",
	"c:/windows/explorer.exe",
	"c:/program files/microsoft office/root/office16/winword.exe",
	"c:/program files/microsoft office/root/office16/excel.exe",
	"c:/program files (x86)/microsoft/edge/application/msedge.exe",
	"c:/windows/system32/notepad.exe",
	"c:/program files/mozilla firefox/firefox.exe",
}

// catchAll reports whether a pattern (lower case, forward slashes) matches
// more than one of the common programs.
func catchAll(pat string) bool {
	n := 0
	for _, p := range commonPrograms {
		target := p
		if !strings.Contains(pat, "/") {
			target = path.Base(p)
		}
		if globMatch(pat, target) {
			n++
		}
	}
	return n > 1
}

// FocusInput describes the Pomodoro timer for the resolver.
type FocusInput struct {
	Phase             model.Phase
	Running           bool // false while paused or idle
	Active            bool // a phase is in progress, running or paused
	EndsAt            time.Time
	ListID            int64
	Action            model.Action
	BlockDuringBreaks bool
}

// ManualInput is a "focus now for N minutes" block.
type ManualInput struct {
	ListID int64
	Action model.Action
	Until  time.Time
	Strict bool
}

// Input is everything the resolver needs.
type Input struct {
	Now       time.Time
	Schedules []model.Schedule
	Lists     map[int64]model.BlockList
	Focus     FocusInput
	Manual    *ManualInput
	Overrides []model.Override
}

// Resolve merges the inputs. The strongest action wins per app:
// terminate > minimize > notify.
func Resolve(in Input) Policy {
	p := Policy{exact: map[string]Decision{}, sites: map[string]Decision{}}
	var sources []Source
	setNext := func(t time.Time) {
		if !t.IsZero() && t.After(in.Now) && (p.Next.IsZero() || t.Before(p.Next)) {
			p.Next = t
		}
	}

	for _, sc := range in.Schedules {
		if n, ok := schedule.NextChange(sc, in.Now); ok {
			setNext(n)
		}
		w, ok := schedule.ActiveWindow(sc, in.Now)
		if !ok {
			continue
		}
		src := Source{Kind: model.SourceSchedule, ID: sc.ID, Title: sc.Title, Strict: sc.Strict, Until: w.End,
			ListID: sc.BlockListID, Action: sc.Action}
		p.Scheduled = append(p.Scheduled, src)
		if sc.BlockListID != 0 {
			sources = append(sources, src)
		}
	}

	f := in.Focus
	// A paused phase keeps blocking: pausing the timer stops its clock, not
	// the blocking (that is "Pause blocking", with its password and budget).
	if (f.Running || f.Active) && f.ListID != 0 && (f.Phase == model.PhaseFocus || (f.Phase.IsBreak() && f.BlockDuringBreaks)) {
		title := "Focus session"
		if !f.Running {
			title = "Focus session (paused)"
		}
		sources = append(sources, Source{Kind: model.SourceFocus, Title: title, Until: f.EndsAt, ListID: f.ListID, Action: f.Action})
	}
	if f.Running {
		setNext(f.EndsAt)
	}

	if m := in.Manual; m != nil && m.Until.After(in.Now) && m.ListID != 0 {
		sources = append(sources, Source{Kind: model.SourceManual, Title: "Focus now", Strict: m.Strict, Until: m.Until, ListID: m.ListID, Action: m.Action})
		setNext(m.Until)
	}

	overridden := map[string]time.Time{}
	for _, o := range in.Overrides {
		if o.Until.After(in.Now) {
			k := Source{Kind: o.Source, ID: o.SourceID}.Key()
			if o.Until.After(overridden[k]) {
				overridden[k] = o.Until
			}
		}
	}

	var fp []string
	for _, src := range sources {
		// Strict sources cannot be overridden, even by a row written earlier.
		if until, ok := overridden[src.Key()]; ok && !src.Strict {
			p.Overridden = append(p.Overridden, src)
			setNext(until)
			continue
		}
		list, ok := in.Lists[src.ListID]
		if !ok {
			continue
		}
		if !src.Action.Valid() {
			src.Action = model.ActionTerminate
		}
		p.Active = append(p.Active, src)
		d := Decision{Action: src.Action, Source: src}
		for _, r := range list.Rules {
			v := strings.ToLower(strings.TrimSpace(r.Value))
			if v == "" {
				continue
			}
			switch r.Kind {
			case model.RuleWebsite:
				dom, err := NormalizeDomain(v)
				if err != nil {
					continue
				}
				v = dom
				if cur, ok := p.sites[dom]; !ok || d.Action.Strength() > cur.Action.Strength() {
					p.sites[dom] = d
				}
			case model.RuleExePath:
				v = strings.ReplaceAll(v, `\`, "/")
				p.paths = append(p.paths, pattern{v, d})
			case model.RuleGlob:
				v = strings.ReplaceAll(v, `\`, "/")
				p.globs = append(p.globs, pattern{v, d})
			default:
				if platform.IsProtected(v) {
					continue
				}
				if cur, ok := p.exact[v]; !ok || d.Action.Strength() > cur.Action.Strength() {
					p.exact[v] = d
				}
			}
			fp = append(fp, string(r.Kind)+"|"+v+"|"+string(d.Action))
		}
	}
	sort.Strings(fp)
	p.Fingerprint = strings.Join(fp, ";")
	return p
}

// ValidateRule rejects rules that could hurt the system.
func ValidateRule(r model.BlockRule) error {
	v := strings.TrimSpace(r.Value)
	if v == "" {
		return fmt.Errorf("empty rule")
	}
	switch r.Kind {
	case model.RuleExeName, "":
		if strings.ContainsAny(v, `/\*?`) {
			return fmt.Errorf("an exe name cannot contain a path or wildcard; use a path or glob rule")
		}
		if platform.IsProtected(v) {
			return fmt.Errorf("%s is a system process and cannot be blocked", v)
		}
	case model.RuleExePath:
		if platform.IsProtectedPath(v) {
			return fmt.Errorf("%s is a system program and cannot be blocked", v)
		}
	case model.RuleWebsite:
		if _, err := NormalizeDomain(v); err != nil {
			return err
		}
	case model.RuleGlob:
		g := strings.ToLower(strings.ReplaceAll(v, `\`, "/")) // as Resolve stores it
		if _, err := path.Match(g, ""); err != nil {
			return fmt.Errorf("invalid pattern: %v", err)
		}
		if strings.Trim(v, "*?.") == "" || strings.EqualFold(strings.Trim(v, "*"), ".exe") || catchAll(g) {
			return fmt.Errorf("pattern %q would match many programs (like chrome.exe and winword.exe); make it narrower", v)
		}
	default:
		return fmt.Errorf("unknown rule kind %q", r.Kind)
	}
	return nil
}

// NormalizeDomain turns what someone types or pastes ("https://www.YouTube.com/watch?v=…",
// "*.reddit.com", "twitch.tv:443") into the site name a rule stores
// ("youtube.com"). Rules cover subdomains, so "www." is dropped.
func NormalizeDomain(s string) (string, error) {
	d := strings.ToLower(strings.TrimSpace(s))
	if i := strings.Index(d, "://"); i >= 0 {
		d = d[i+3:]
	}
	if i := strings.IndexAny(d, "/?#"); i >= 0 {
		d = d[:i]
	}
	if i := strings.LastIndexByte(d, '@'); i >= 0 {
		d = d[i+1:]
	}
	if i := strings.LastIndexByte(d, ':'); i >= 0 {
		d = d[:i]
	}
	d = strings.TrimSuffix(d, ".")
	d = strings.TrimPrefix(d, "*.")
	d = strings.TrimPrefix(d, "www.")
	bad := fmt.Errorf("%q isn't a website; type a site name like youtube.com", strings.TrimSpace(s))
	labels := strings.Split(d, ".")
	if len(labels) < 2 {
		return "", bad
	}
	for _, l := range labels {
		if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return "", bad
		}
		for _, c := range l {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", bad
			}
		}
	}
	tld := labels[len(labels)-1]
	if tld[0] >= '0' && tld[0] <= '9' { // an IP address
		return "", fmt.Errorf("block a site by its name (like youtube.com), not an IP address")
	}
	return d, nil
}
