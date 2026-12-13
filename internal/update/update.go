// Package update checks GitHub Releases for a newer version. It only
// reports; installing is left to the user (download the new installer).
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Channel is where this build is installed from, set at build time:
// -ldflags "-X nogame/internal/update.Channel=store" for the Microsoft
// Store, which updates the app itself. Empty: a download (GitHub), which
// checks for new versions here.
var Channel string

// ByStore reports whether the Microsoft Store updates this build: then
// No-Game neither checks for updates nor offers to.
func ByStore() bool { return Channel == "store" }

// ReleasesURL is the GitHub API endpoint for the latest release.
const ReleasesURL = "https://api.github.com/repos/Paramvir12121/No-Game/releases/latest"

// releasesPage is shown when the release's own link isn't on GitHub.
const releasesPage = "https://github.com/Paramvir12121/No-Game/releases/latest"

// maxBody bounds what is read from the API: a release is a few kilobytes,
// its notes included.
const maxBody = 1 << 20

// Release is the latest published release.
type Release struct {
	Version string
	URL     string
	Newer   bool
}

// Check fetches the latest release and compares it with current ("1.2.3"
// or "v1.2.3"; "dev" is never considered up to date).
func Check(ctx context.Context, url, current string) (Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "No-Game update check") // GitHub's API rejects requests without one
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Release{}, fmt.Errorf("no releases published yet")
	}
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("GitHub returned %s", resp.Status)
	}
	var body struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&body); err != nil {
		return Release{}, err
	}
	// The link is opened in the browser: only follow it to GitHub.
	link := body.HTMLURL
	if !strings.HasPrefix(link, "https://github.com/") {
		link = releasesPage
	}
	return Release{Version: body.TagName, URL: link, Newer: Newer(body.TagName, current)}, nil
}

// Newer reports whether version a is greater than b (semantic, numeric
// parts). A release is newer than a pre-release of the same version
// (1.2.0 > 1.2.0-beta.1); build metadata (+...) is ignored.
func Newer(a, b string) bool {
	pa, prea, oka := parse(a)
	pb, preb, okb := parse(b)
	if !oka {
		return false
	}
	if !okb {
		return true // dev builds: anything published is newer
	}
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return comparePre(prea, preb) > 0
}

// comparePre orders pre-release suffixes as semantic versioning does: none
// is highest, then dot-separated parts compare numerically when both are
// numbers, as text otherwise, numbers below text, and more parts win a tie.
func comparePre(a, b string) int {
	switch {
	case a == b:
		return 0
	case a == "":
		return 1
	case b == "":
		return -1
	}
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		na, erra := strconv.Atoi(pa[i])
		nb, errb := strconv.Atoi(pb[i])
		switch {
		case erra == nil && errb == nil:
			if na != nb {
				return cmpInt(na, nb)
			}
		case erra == nil:
			return -1
		case errb == nil:
			return 1
		default:
			if c := strings.Compare(pa[i], pb[i]); c != 0 {
				return c
			}
		}
	}
	return cmpInt(len(pa), len(pb))
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// parse splits "v1.2.3-beta.1+build" into its numbers and pre-release.
func parse(v string) ([3]int, string, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	pre := ""
	if i := strings.IndexByte(v, '-'); i >= 0 {
		v, pre = v[:i], v[i+1:]
	}
	parts := strings.Split(v, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return out, "", false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, "", false
		}
		out[i] = n
	}
	return out, pre, true
}
