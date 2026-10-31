package ui

import "testing"

// The scene is Home's: on the other pages the ink veils it (their panels
// are solid), and a background video plays on Home only.
func TestSceneIsHomes(t *testing.T) {
	u := newTestUI(t)
	u.Show()
	u.bg.video = "scene.mp4" // as if one were chosen
	defer func() { u.bg.video = "" }()
	if u.bg.veil.Visible() || !u.video.wanted() {
		t.Fatalf("Home: veiled %v, video wanted %v", u.bg.veil.Visible(), u.video.wanted())
	}
	for _, p := range []int{pageTasks, pageNotes, pageSched, pageStats} {
		u.showPage(p)
		if !u.bg.veil.Visible() || u.video.wanted() {
			t.Fatalf("page %d: veiled %v, video wanted %v", p, u.bg.veil.Visible(), u.video.wanted())
		}
	}
	u.showPage(pageDash)
	if u.bg.veil.Visible() || !u.video.wanted() {
		t.Fatal("back on Home: the scene shows, the video plays")
	}
}
