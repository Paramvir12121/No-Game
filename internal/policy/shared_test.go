package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // the cases name real time zones

	"nogame/internal/model"
	"nogame/internal/platform"
)

// The shared policy cases (testdata/policy_cases.json) are what blocking
// must decide, whichever app blocks. Voxel Study runs a copy of the same
// file against its own port (src-tauri/src/block), so the two block alike.
// Its sha256 is pinned in policy_cases.json.sum here and there: change the
// cases in both repositories together.

type sharedRule struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type sharedSource struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Action string `json:"action"`
	Strict bool   `json:"strict"`
	Until  string `json:"until"`
}

type sharedMatch struct {
	Exe      string `json:"exe"`
	Path     string `json:"path,omitempty"`
	Original string `json:"original,omitempty"`
	Action   string `json:"action,omitempty"`
	Source   string `json:"source,omitempty"`
}

type sharedSiteMatch struct {
	Host string `json:"host"`
	Site string `json:"site,omitempty"`
}

type sharedExpect struct {
	Active      []sharedSource    `json:"active"`
	Overridden  []sharedSource    `json:"overridden"`
	Scheduled   []string          `json:"scheduled"`
	Next        string            `json:"next"`
	Matches     []sharedMatch     `json:"matches"`
	Sites       map[string]string `json:"sites"`
	SiteMatches []sharedSiteMatch `json:"site_matches,omitempty"`
}

type sharedCase struct {
	Name  string `json:"name"`
	Zone  string `json:"zone"`
	Now   string `json:"now"`
	Lists []struct {
		ID    int64        `json:"id"`
		Rules []sharedRule `json:"rules"`
	} `json:"lists"`
	Schedules []struct {
		ID          int64    `json:"id"`
		Title       string   `json:"title"`
		DaysMask    uint8    `json:"days_mask"`
		StartMin    int      `json:"start_min"`
		EndMin      int      `json:"end_min"`
		BlockListID int64    `json:"block_list_id"`
		Action      string   `json:"action"`
		Strict      bool     `json:"strict"`
		Enabled     bool     `json:"enabled"`
		ValidFrom   string   `json:"valid_from"`
		ValidUntil  string   `json:"valid_until"`
		Exceptions  []string `json:"exceptions"`
	} `json:"schedules"`
	Focus *struct {
		Phase             string `json:"phase"`
		Running           bool   `json:"running"`
		Active            bool   `json:"active"`
		EndsAt            string `json:"ends_at"`
		ListID            int64  `json:"list_id"`
		Action            string `json:"action"`
		BlockDuringBreaks bool   `json:"block_during_breaks"`
		Between           bool   `json:"between"`
		WaitUntil         string `json:"wait_until"`
	} `json:"focus"`
	Manual *struct {
		ListID int64  `json:"list_id"`
		Action string `json:"action"`
		Until  string `json:"until"`
		Strict bool   `json:"strict"`
	} `json:"manual"`
	Overrides []struct {
		Source    string `json:"source"`
		SourceID  int64  `json:"source_id"`
		CreatedAt string `json:"created_at"`
		Until     string `json:"until"`
	} `json:"overrides"`
	Expect sharedExpect `json:"expect"`
}

type sharedCases struct {
	Cases   []sharedCase `json:"cases"`
	Domains []struct {
		In  string `json:"in"`
		Out string `json:"out"`
		Err bool   `json:"err"`
	} `json:"domains"`
	Rules []struct {
		Kind  string `json:"kind"`
		Value string `json:"value"`
		OK    bool   `json:"ok"`
	} `json:"rules"`
	Normalize []struct {
		Kind    string `json:"kind"`
		Value   string `json:"value"`
		OutKind string `json:"out_kind"`
		Out     string `json:"out"`
	} `json:"normalize"`
}

func sharedTime(t *testing.T, s string) time.Time {
	t.Helper()
	if s == "" {
		return time.Time{}
	}
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("time %q: %v", s, err)
	}
	return v
}

func sharedStamp(v time.Time) string {
	if v.IsZero() {
		return ""
	}
	return v.UTC().Format(time.RFC3339)
}

func sharedSources(ss []Source) []sharedSource {
	out := []sharedSource{}
	for _, s := range ss {
		out = append(out, sharedSource{Key: s.Key(), Title: s.Title, Action: string(s.Action), Strict: s.Strict, Until: sharedStamp(s.Until)})
	}
	return out
}

func loadSharedCases(t *testing.T) sharedCases {
	t.Helper()
	data, err := os.ReadFile("testdata/policy_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile("testdata/policy_cases.json.sum")
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256([]byte(strings.ReplaceAll(string(data), "\r\n", "\n"))) // as written: Git on Windows may check it out with CRLF
	if got := hex.EncodeToString(h[:]); got != strings.TrimSpace(string(sum)) {
		t.Fatalf("policy_cases.json changed (sha256 %s): update policy_cases.json.sum, and Voxel Study's copy of both", got)
	}
	var cs sharedCases
	if err := json.Unmarshal(data, &cs); err != nil {
		t.Fatal(err)
	}
	return cs
}

func TestSharedPolicyCases(t *testing.T) {
	platform.SetWindowsFolder(`C:\Windows`)
	cs := loadSharedCases(t)
	for _, c := range cs.Cases {
		t.Run(c.Name, func(t *testing.T) {
			zone, err := time.LoadLocation(c.Zone)
			if err != nil {
				t.Fatal(err)
			}
			in := Input{Now: sharedTime(t, c.Now).In(zone), Lists: map[int64]model.BlockList{}}
			for _, l := range c.Lists {
				bl := model.BlockList{ID: l.ID}
				for _, r := range l.Rules {
					bl.Rules = append(bl.Rules, model.BlockRule{ListID: l.ID, Kind: model.RuleKind(r.Kind), Value: r.Value})
				}
				in.Lists[l.ID] = bl
			}
			for _, s := range c.Schedules {
				in.Schedules = append(in.Schedules, model.Schedule{ID: s.ID, Title: s.Title, DaysMask: s.DaysMask,
					StartMin: s.StartMin, EndMin: s.EndMin, BlockListID: s.BlockListID, Action: model.Action(s.Action),
					Strict: s.Strict, Enabled: s.Enabled, ValidFrom: s.ValidFrom, ValidUntil: s.ValidUntil, Exceptions: s.Exceptions})
			}
			if f := c.Focus; f != nil {
				in.Focus = FocusInput{Phase: model.Phase(f.Phase), Running: f.Running, Active: f.Active, EndsAt: sharedTime(t, f.EndsAt),
					ListID: f.ListID, Action: model.Action(f.Action), BlockDuringBreaks: f.BlockDuringBreaks,
					Between: f.Between, WaitUntil: sharedTime(t, f.WaitUntil)}
			}
			if m := c.Manual; m != nil {
				in.Manual = &ManualInput{ListID: m.ListID, Action: model.Action(m.Action), Until: sharedTime(t, m.Until), Strict: m.Strict}
			}
			for _, o := range c.Overrides {
				in.Overrides = append(in.Overrides, model.Override{Source: model.SourceKind(o.Source), SourceID: o.SourceID,
					CreatedAt: sharedTime(t, o.CreatedAt), Until: sharedTime(t, o.Until)})
			}
			p := Resolve(in)
			got := sharedExpect{Active: sharedSources(p.Active), Overridden: sharedSources(p.Overridden),
				Scheduled: []string{}, Next: sharedStamp(p.Next), Matches: []sharedMatch{}, Sites: map[string]string{}}
			for _, s := range p.Scheduled {
				got.Scheduled = append(got.Scheduled, s.Key())
			}
			sort.Strings(got.Scheduled)
			for _, m := range c.Expect.Matches {
				g := sharedMatch{Exe: m.Exe, Path: m.Path, Original: m.Original}
				if d, ok := p.MatchProc(platform.Proc{Exe: m.Exe, Original: m.Original}, m.Path); ok {
					g.Action, g.Source = string(d.Action), d.Source.Key()
				}
				got.Matches = append(got.Matches, g)
			}
			sites := p.Sites()
			for site, d := range sites {
				got.Sites[site] = string(d.Action)
			}
			for _, m := range c.Expect.SiteMatches {
				g := sharedSiteMatch{Host: m.Host}
				if site, _, ok := SiteMatch(sites, m.Host); ok {
					g.Site = site
				}
				got.SiteMatches = append(got.SiteMatches, g)
			}
			want := c.Expect
			if want.Scheduled == nil {
				want.Scheduled = []string{}
			}
			if !reflect.DeepEqual(got, want) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(want)
				t.Errorf("\n got %s\nwant %s", g, w)
			}
		})
	}
	for _, d := range cs.Domains {
		out, err := NormalizeDomain(d.In)
		if (err != nil) != d.Err || (err == nil && out != d.Out) {
			t.Errorf("NormalizeDomain(%q) = %q, %v; want %q, err %v", d.In, out, err, d.Out, d.Err)
		}
	}
	for _, r := range cs.Rules {
		err := ValidateRule(model.BlockRule{Kind: model.RuleKind(r.Kind), Value: r.Value})
		if (err == nil) != r.OK {
			t.Errorf("ValidateRule(%q, %q) = %v; want ok %v", r.Kind, r.Value, err, r.OK)
		}
	}
	for _, n := range cs.Normalize {
		got := NormalizeRule(model.BlockRule{Kind: model.RuleKind(n.Kind), Value: n.Value})
		if string(got.Kind) != n.OutKind || got.Value != n.Out {
			t.Errorf("NormalizeRule(%q, %q) = %q, %q; want %q, %q", n.Kind, n.Value, got.Kind, got.Value, n.OutKind, n.Out)
		}
	}
}
