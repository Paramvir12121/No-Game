package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v1.2.0", "1.1.9", true},
		{"v1.2.0", "v1.2.0", false},
		{"1.10.0", "1.9.0", true},
		{"v1.0.0", "dev", true},
		{"nightly", "1.0.0", false},
		{"v2.0.0-rc1", "1.9.9", true},
		// A release beats a pre-release of the same version.
		{"v1.2.0", "1.2.0-beta.1", true},
		{"v1.2.0-beta.1", "1.2.0", false},
		{"v1.2.0-beta.2", "1.2.0-beta.1", true},
		{"v1.2.0-beta.10", "1.2.0-beta.9", true},
		{"v1.2.0-rc.1", "1.2.0-beta.3", true},
		{"v1.2.0-beta", "1.2.0-beta.1", false},
		{"v1.2.0+build.5", "1.2.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q,%q) = %v", c.a, c.b, got)
		}
	}
}

func TestCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name":"v1.3.0","html_url":"https://example.com/r"}`))
	}))
	defer srv.Close()
	r, err := Check(context.Background(), srv.URL, "1.2.0")
	if err != nil || !r.Newer || r.Version != "v1.3.0" {
		t.Fatalf("%+v %v", r, err)
	}
}

// The check identifies itself, reads a bounded body and only links to
// GitHub.
func TestCheckLimitsAndLink(t *testing.T) {
	var agent string
	body := `{"tag_name":"v1.3.0","html_url":"https://evil.example/r"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent = r.Header.Get("User-Agent")
		w.Write([]byte(body))
	}))
	defer srv.Close()
	r, err := Check(context.Background(), srv.URL, "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(agent, "No-Game") {
		t.Errorf("User-Agent %q", agent)
	}
	if r.URL != releasesPage {
		t.Errorf("link to %q, want the releases page", r.URL)
	}
	body = `{"tag_name":"v1.3.0","html_url":"https://github.com/Paramvir12121/No-Game/releases/tag/v1.3.0"}`
	if r, _ := Check(context.Background(), srv.URL, "1.2.0"); r.URL != "https://github.com/Paramvir12121/No-Game/releases/tag/v1.3.0" {
		t.Errorf("GitHub link replaced: %q", r.URL)
	}
	// An endless body is cut off rather than read for ever.
	body = `{"tag_name":"v1.3.0","html_url":"` + strings.Repeat("a", 2<<20) + `"}`
	if _, err := Check(context.Background(), srv.URL, "1.2.0"); err == nil {
		t.Error("a response over the limit should fail")
	}
}

// Only a build marked for the Microsoft Store leaves updates to it.
func TestByStore(t *testing.T) {
	defer func(c string) { Channel = c }(Channel)
	for c, want := range map[string]bool{"": false, "store": true, "github": false} {
		if Channel = c; ByStore() != want {
			t.Fatalf("channel %q: by the Store %v", c, ByStore())
		}
	}
}
