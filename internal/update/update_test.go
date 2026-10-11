package update

import (
	"context"
	"net/http"
	"net/http/httptest"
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
