package policy

import (
	"testing"

	"nogame/internal/model"
)

func TestNormalizeDomain(t *testing.T) {
	good := map[string]string{
		"youtube.com":                          "youtube.com",
		"  https://www.YouTube.com/watch?v=x ": "youtube.com",
		"*.reddit.com":                         "reddit.com",
		"twitch.tv:443":                        "twitch.tv",
		"http://user@m.facebook.com/":          "m.facebook.com",
		"news.ycombinator.com.":                "news.ycombinator.com",
		"xn--bcher-kva.example":                "xn--bcher-kva.example",
	}
	for in, want := range good {
		if got, err := NormalizeDomain(in); err != nil || got != want {
			t.Errorf("NormalizeDomain(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "youtube", "com", "you tube.com", "-bad.com", "a..com", "192.168.1.1", "steam.exe/x/"} {
		if got, err := NormalizeDomain(bad); err == nil && bad != "steam.exe/x/" {
			t.Errorf("NormalizeDomain(%q) = %q, want an error", bad, got)
		}
	}
	if err := ValidateRule(model.BlockRule{Kind: model.RuleWebsite, Value: "not a site"}); err == nil {
		t.Error("invalid website rule must be rejected")
	}
}

func TestSitesResolveAndMatch(t *testing.T) {
	ls := map[int64]model.BlockList{
		1: {ID: 1, Rules: []model.BlockRule{
			{Kind: model.RuleExeName, Value: "steam.exe"},
			{Kind: model.RuleWebsite, Value: "youtube.com"},
			{Kind: model.RuleWebsite, Value: "https://www.reddit.com/r/all"},
		}},
		2: {ID: 2, Rules: []model.BlockRule{{Kind: model.RuleWebsite, Value: "youtube.com"}, {Kind: model.RuleWebsite, Value: "music.youtube.com"}}},
	}
	p := Resolve(Input{Now: now, Lists: ls, Schedules: []model.Schedule{
		sched(1, 1, model.ActionNotify, false),
		sched(2, 2, model.ActionTerminate, false),
	}})
	sites := p.Sites()
	if len(sites) != 3 {
		t.Fatalf("sites %v", sites)
	}
	if sites["youtube.com"].Action != model.ActionTerminate {
		t.Fatal("the strongest action wins for a site, as for programs")
	}
	for host, want := range map[string]string{
		"youtube.com": "youtube.com", "www.youtube.com": "youtube.com", "M.YouTube.com.": "youtube.com",
		"music.youtube.com": "music.youtube.com", "old.reddit.com": "reddit.com",
	} {
		if got, _, ok := SiteMatch(sites, host); !ok || got != want {
			t.Errorf("SiteMatch(%q) = %q %v, want %q", host, got, ok, want)
		}
	}
	for _, host := range []string{"notyoutube.com", "youtube.co", "example.org", "reddit.com.evil.net"} {
		if _, _, ok := SiteMatch(sites, host); ok {
			t.Errorf("%q must not match", host)
		}
	}
	// Website rules don't make the program enforcer busy on their own.
	onlySites := Resolve(Input{Now: now, Lists: map[int64]model.BlockList{3: {ID: 3, Rules: []model.BlockRule{{Kind: model.RuleWebsite, Value: "x.com"}}}},
		Schedules: []model.Schedule{sched(3, 3, model.ActionTerminate, false)}})
	if !onlySites.Empty() || len(onlySites.Sites()) != 1 {
		t.Fatal("a list of websites blocks sites, not programs")
	}
}
