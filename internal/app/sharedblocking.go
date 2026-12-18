package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"nogame/internal/model"
	"nogame/internal/policy"
	"nogame/internal/schedule"
	"nogame/internal/stats"
	"nogame/internal/store"
)

// Blocking, shared with Voxel Study (docs/shared-database.md there). No-Game
// publishes what it blocks in shared_settings as "blocking", worked out by its
// own code, while Voxel Study is open; Voxel Study shows it, and changes the
// block lists only by requests (block_* kinds in task_requests) that No-Game
// carries out with its own rules: taking rules off a protected list waits or
// needs an unlock, just as in No-Game, and an unlock is made only in No-Game.

// blockingEvery is how often the published blocking is worked out again (it is
// written only when it changed); suggestions, which read the usage history,
// are worked out less often.
const (
	blockingEvery    = 2 * time.Second
	suggestionsEvery = time.Minute
)

// PublishedBlocking is what Voxel Study reads.
type PublishedBlocking struct {
	At int64 `json:"at"` // when it was worked out (left out of the comparison)
	// FocusListID is the list focus sessions block (0: none); FocusAction what is done to its apps.
	FocusListID       int64                `json:"focus_list_id"`
	FocusAction       string               `json:"focus_action"`
	BlockDuringBreaks bool                 `json:"block_during_breaks"`
	Lists             []PublishedBlockList `json:"lists"`
	// Active are the blocks on now (after pauses); Paused those that would be but are paused.
	Active []PublishedSource `json:"active"`
	Paused []PublishedSource `json:"paused"`
	// Today is each schedule's blocks today, in order.
	Today []PublishedWindow `json:"today"`
	// Blocked today: how many times, by what, and the latest few (for "just blocked").
	BlockedToday int             `json:"blocked_today"`
	BlockedBy    []PublishedItem `json:"blocked_by"`
	Recent       []PublishedHit  `json:"recent"`
	// Friction: an unlock is asked before loosening; Level is the protection level's name.
	Friction bool   `json:"friction"`
	Level    string `json:"level"`
	// Suggestions for a list: the apps and websites most used lately.
	Apps  []PublishedApp `json:"apps"`
	Sites []string       `json:"sites"`
}

// PublishedBlockList is a list, its rules and what changing it would take now.
type PublishedBlockList struct {
	ID     int64           `json:"id"`
	Name   string          `json:"name"`
	Color  string          `json:"color"`
	Rules  []PublishedRule `json:"rules"`
	Timer  bool            `json:"timer"`  // focus sessions block it
	On     []string        `json:"on"`     // blocks using it that are on now
	Paused []string        `json:"paused"` // ones that would be, but are paused
	Soon   []string        `json:"soon"`   // its schedules about to start
	// Taking rules off: refused now (a strict block holds it), or waits WaitSec, after an unlock if Unlock.
	Refused bool `json:"refused"`
	WaitSec int  `json:"wait_sec"`
	Unlock  bool `json:"unlock"`
}

// PublishedRule is one rule of a list.
type PublishedRule struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// PublishedSource is one reason blocking is on.
type PublishedSource struct {
	Kind   string `json:"kind"` // schedule, focus, manual
	Title  string `json:"title"`
	ListID int64  `json:"list_id"`
	Strict bool   `json:"strict"`
	Until  int64  `json:"until"` // unix seconds; 0 for none
}

// PublishedWindow is one block of a schedule today.
type PublishedWindow struct {
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Color  string `json:"color"`
	ListID int64  `json:"list_id"`
	Strict bool   `json:"strict"`
	Start  int64  `json:"start"`
	End    int64  `json:"end"`
}

// PublishedHit is one thing blocked.
type PublishedHit struct {
	At     int64  `json:"at"`
	Name   string `json:"name"` // the app's name (or its file name), or the website
	Site   bool   `json:"site"`
	Source string `json:"source"` // schedule, focus, manual
}

// PublishedApp is an app to suggest: its file name and the name it shows.
type PublishedApp struct {
	Exe  string `json:"exe"`
	Name string `json:"name"`
}

// publishBlocking works out what is blocked and publishes it if it changed.
func (s *Service) publishBlocking(now time.Time) error {
	out := s.blockingSnapshot(now)
	cmp := out
	cmp.At = 0
	b, err := json.Marshal(cmp)
	if err != nil {
		return err
	}
	if string(b) == s.lastBlocking {
		return nil
	}
	if err := s.st.SetSharedSetting("blocking", out, store.AppNoGame, now); err != nil {
		return err
	}
	s.lastBlocking = string(b)
	return nil
}

// blockingSnapshot is the blocking as it is now.
func (s *Service) blockingSnapshot(now time.Time) PublishedBlocking {
	st := s.Settings()
	out := PublishedBlocking{At: now.Unix(), FocusListID: st.FocusBlockListID, FocusAction: string(st.FocusAction),
		BlockDuringBreaks: st.BlockDuringBreaks, Friction: s.FrictionOn(), Level: st.ProtectionLevel}
	src := func(in []policy.Source) []PublishedSource {
		list := make([]PublishedSource, 0, len(in))
		for _, x := range in {
			p := PublishedSource{Kind: string(x.Kind), Title: x.Title, ListID: x.ListID, Strict: x.Strict}
			if !x.Until.IsZero() {
				p.Until = x.Until.Unix()
			}
			list = append(list, p)
		}
		return list
	}
	pol := s.Policy()
	out.Active, out.Paused = src(pol.Active), src(pol.Overridden)
	titles := func(in []policy.Source) []string {
		list := []string{}
		for _, x := range in {
			list = append(list, x.Title)
		}
		return list
	}
	for _, l := range s.BlockLists() {
		ls := s.ListStatus(l.ID)
		pl := PublishedBlockList{ID: l.ID, Name: l.Name, Color: l.Color, Rules: []PublishedRule{}, Timer: ls.Timer,
			On: titles(ls.On), Paused: titles(ls.Paused), Soon: []string{}, Refused: ls.Refused, WaitSec: int(ls.Wait / time.Second), Unlock: ls.Unlock}
		for _, r := range l.Rules {
			kind := r.Kind
			if kind == "" {
				kind = model.RuleExeName
			}
			pl.Rules = append(pl.Rules, PublishedRule{Kind: string(kind), Value: r.Value})
		}
		for _, sb := range ls.Soon {
			pl.Soon = append(pl.Soon, sb.Title)
		}
		out.Lists = append(out.Lists, pl)
	}
	if out.Lists == nil {
		out.Lists = []PublishedBlockList{}
	}
	day := stats.StartOfDay(now)
	out.Today = []PublishedWindow{}
	for _, sc := range s.Schedules() {
		for _, w := range schedule.Windows(sc, day, stats.AddDays(day, 1)) {
			out.Today = append(out.Today, PublishedWindow{ID: sc.ID, Title: sc.Title, Color: sc.Color, ListID: sc.BlockListID,
				Strict: sc.Strict, Start: w.Start.Unix(), End: w.End.Unix()})
		}
	}
	sort.SliceStable(out.Today, func(i, j int) bool { return out.Today[i].Start < out.Today[j].Start })
	names := s.appNames()
	out.BlockedBy, out.Recent = []PublishedItem{}, []PublishedHit{}
	if evs, err := s.st.BlockEventsBetween(day, now.Add(time.Second)); err == nil {
		count := map[string]int{}
		for _, ev := range evs {
			if !ev.OK {
				continue
			}
			out.BlockedToday++
			name, site := ev.Exe, !strings.HasSuffix(strings.ToLower(ev.Exe), ".exe")
			if n := names[strings.ToLower(ev.Exe)]; n != "" {
				name = n
			}
			count[name]++
			// The latest few, from the last ten minutes.
			if now.Sub(ev.At) <= 10*time.Minute {
				out.Recent = append(out.Recent, PublishedHit{At: ev.At.Unix(), Name: name, Site: site, Source: string(ev.Source)})
			}
		}
		for name, n := range count {
			out.BlockedBy = append(out.BlockedBy, PublishedItem{Name: name, Value: n})
		}
		sort.Slice(out.BlockedBy, func(i, j int) bool {
			if out.BlockedBy[i].Value != out.BlockedBy[j].Value {
				return out.BlockedBy[i].Value > out.BlockedBy[j].Value
			}
			return out.BlockedBy[i].Name < out.BlockedBy[j].Name
		})
		if len(out.BlockedBy) > 8 {
			out.BlockedBy = out.BlockedBy[:8]
		}
		sort.Slice(out.Recent, func(i, j int) bool { return out.Recent[i].At > out.Recent[j].At })
		if len(out.Recent) > 10 {
			out.Recent = out.Recent[:10]
		}
	}
	if now.Sub(s.suggestedAt) >= suggestionsEvery || s.suggested == nil {
		s.suggestedAt = now
		s.suggested = &blockSuggestions{Apps: []PublishedApp{}, Sites: []string{}}
		if exes, err := s.MostUsedApps(14); err == nil {
			for i, exe := range exes {
				if i == 24 {
					break
				}
				s.suggested.Apps = append(s.suggested.Apps, PublishedApp{Exe: exe, Name: names[strings.ToLower(exe)]})
			}
		}
		if usage, err := s.st.SiteUsageBetween(stats.AddDays(day, -13).Format(stats.DayLayout), day.Format(stats.DayLayout)); err == nil {
			secs := map[string]int{}
			for _, u := range usage {
				if u.Site != "" {
					secs[u.Site] += u.Seconds
				}
			}
			for site := range secs {
				s.suggested.Sites = append(s.suggested.Sites, site)
			}
			sort.Slice(s.suggested.Sites, func(i, j int) bool {
				a, b := s.suggested.Sites[i], s.suggested.Sites[j]
				if secs[a] != secs[b] {
					return secs[a] > secs[b]
				}
				return a < b
			})
			if len(s.suggested.Sites) > 24 {
				s.suggested.Sites = s.suggested.Sites[:24]
			}
		}
	}
	out.Apps, out.Sites = s.suggested.Apps, s.suggested.Sites
	return out
}

// blockSuggestions are the apps and websites to suggest, worked out now and then.
type blockSuggestions struct {
	Apps  []PublishedApp
	Sites []string
}

// appNames maps an app's file name (lower case) to the name it shows, where it has one.
func (s *Service) appNames() map[string]string {
	names := map[string]string{}
	if apps, err := s.st.Apps(); err == nil {
		for _, a := range apps {
			if a.DisplayName != "" {
				names[strings.ToLower(a.ExeName)] = a.DisplayName
			}
		}
	}
	return names
}

// Block requests Voxel Study may send, in task_requests (their task_id is the list's id).
const (
	BlockReqListAdd    = "block_list_add"    // payload name; a new, empty list
	BlockReqListRename = "block_list_rename" // payload id, name
	BlockReqListDelete = "block_list_delete" // payload id
	BlockReqRuleAdd    = "block_rule_add"    // payload id, kind, value
	BlockReqRuleRemove = "block_rule_remove" // payload id, kind, value
	BlockReqFocusList  = "block_focus_list"  // payload id (0: no blocking during focus)
)

// BlockPayload is a block request's payload.
type BlockPayload struct {
	ID    int64  `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Value string `json:"value,omitempty"`
}

// isBlockRequest reports whether a task request is one of the block requests.
func isBlockRequest(kind string) bool { return strings.HasPrefix(kind, "block_") }

// carryOutBlock does one block request as if it were done in No-Game with no
// unlock: what needs one is refused, saying so; what waits is queued, saying when.
func (s *Service) carryOutBlock(r store.TaskRequest) (int64, error) {
	var p BlockPayload
	if err := json.Unmarshal([]byte(r.Payload), &p); err != nil {
		return 0, fmt.Errorf("a request No-Game can't read")
	}
	list := func() (model.BlockList, error) {
		l, ok := s.BlockList(p.ID)
		if !ok {
			return l, fmt.Errorf("that list isn't there any more")
		}
		l.Rules = append([]model.BlockRule(nil), l.Rules...)
		return l, nil
	}
	var err error
	id := p.ID
	switch r.Kind {
	case BlockReqListAdd:
		var l model.BlockList
		l, err = s.SaveBlockList(model.BlockList{Name: p.Name}, "")
		id = l.ID
	case BlockReqListRename:
		var l model.BlockList
		if l, err = list(); err == nil {
			l.Name = p.Name
			_, err = s.SaveBlockList(l, "")
		}
	case BlockReqListDelete:
		err = s.DeleteBlockList(p.ID, "")
	case BlockReqRuleAdd, BlockReqRuleRemove:
		var l model.BlockList
		if l, err = list(); err != nil {
			break
		}
		rule := model.BlockRule{Kind: model.RuleKind(p.Kind), Value: p.Value}
		if rule.Kind == model.RuleWebsite {
			if d, derr := policy.NormalizeDomain(p.Value); derr == nil {
				rule.Value = d
			}
		}
		rule = policy.NormalizeRule(rule)
		key := ruleKey(rule)
		if r.Kind == BlockReqRuleAdd {
			if err = policy.ValidateRule(rule); err != nil {
				break
			}
			l.Rules = append(l.Rules, rule)
		} else {
			kept := l.Rules[:0]
			for _, x := range l.Rules {
				if ruleKey(policy.NormalizeRule(x)) != key {
					kept = append(kept, x)
				}
			}
			if len(kept) == len(l.Rules) {
				return id, nil // not there: nothing to take off
			}
			l.Rules = kept
		}
		_, err = s.SaveBlockList(l, "")
	case BlockReqFocusList:
		if p.ID != 0 {
			if _, ok := s.BlockList(p.ID); !ok {
				return id, fmt.Errorf("that list isn't there any more")
			}
		}
		st := s.Settings()
		st.FocusBlockListID = p.ID
		err = s.SaveSettings(st, "")
	default:
		return 0, fmt.Errorf("unknown request %q", r.Kind)
	}
	return id, blockRefusal(err)
}

// blockRefusal words an error for Voxel Study, which can't unlock: an unlock
// is made in No-Game.
func blockRefusal(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrUnlock) {
		return fmt.Errorf("needs an unlock: unlock it in No-Game")
	}
	var q *Queued
	if errors.As(err, &q) {
		return fmt.Errorf("waits: %s", strings.Replace(err.Error(), "Settings → Blocking → Protection", "No-Game (Settings → Blocking → Protection)", 1))
	}
	return err
}
