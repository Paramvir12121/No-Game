package music

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func newTestQueue(ids ...int64) *Queue {
	q := NewQueue()
	r := rand.New(rand.NewPCG(1, 2))
	q.rnd = r.IntN
	q.SetLibrary(ids, nil)
	return q
}

// play collects the songs Next gives until the music stops (or n songs).
func play(q *Queue, n int) []int64 {
	var out []int64
	for id := q.Start(); id != 0 && len(out) < n; id = q.Next(true) {
		out = append(out, id)
	}
	return out
}

func TestInOrder(t *testing.T) {
	q := newTestQueue(1, 2, 3)
	if got := play(q, 10); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Fatalf("repeat off: %v", got)
	}
	if q.Current() != 0 || q.Start() != 1 {
		t.Fatal("after the last song the music stops, and Play starts from the top")
	}
	q.Repeat = RepeatAll
	if got := play(q, 7); !slices.Equal(got, []int64{1, 2, 3, 1, 2, 3, 1}) {
		t.Fatalf("repeat all: %v", got)
	}
	q.Repeat = RepeatOne
	q.Select(2)
	if q.Next(true) != 2 || q.Next(false) != 3 {
		t.Fatal("repeat one plays the song again, but Next moves on")
	}
	q.Repeat = RepeatOff
	if q.Next(false) != 1 {
		t.Fatal("Next on the last song goes round")
	}
	if q.Prev() != 1 {
		t.Fatal("Prev on the first song stays there with repeat off")
	}
	q.Repeat = RepeatAll
	if q.Prev() != 3 || q.Prev() != 2 {
		t.Fatal("Prev goes round with repeat all")
	}
	if RepeatOff.Next() != RepeatAll || RepeatAll.Next() != RepeatOne || RepeatOne.Next() != RepeatOff {
		t.Fatal("the repeat button's order")
	}
}

func TestShufflePlaysEachSongOnce(t *testing.T) {
	q := newTestQueue(1, 2, 3, 4, 5, 6, 7, 8)
	q.Select(3)
	q.SetShuffle(true)
	if q.Current() != 3 {
		t.Fatal("shuffling keeps the song playing")
	}
	seen := []int64{3}
	for i := 0; i < 7; i++ {
		seen = append(seen, q.Next(true))
	}
	sorted := slices.Clone(seen)
	slices.Sort(sorted)
	if !slices.Equal(sorted, []int64{1, 2, 3, 4, 5, 6, 7, 8}) {
		t.Fatalf("one round of shuffle: %v", seen)
	}
	if slices.Equal(seen, []int64{3, 1, 2, 4, 5, 6, 7, 8}) {
		t.Fatal("not shuffled")
	}
	// Round again with repeat all: a new order, not starting with the
	// song just heard.
	q.Repeat = RepeatAll
	last := q.Current()
	if q.Next(true) == last {
		t.Fatal("the same song twice in a row")
	}
	q.SetShuffle(false)
	cur := q.Current()
	if q.Next(false) != cur%8+1 {
		t.Fatal("back to the library order after the current song")
	}
}

func TestLibraryChanges(t *testing.T) {
	q := newTestQueue(1, 2, 3)
	q.SetShuffle(true)
	q.Start()
	cur := q.Current()
	q.SetLibrary([]int64{1, 2, 3, 4, 5}, nil)
	if q.Current() != cur || q.Len() != 5 {
		t.Fatal("added songs join the queue; the current one stays")
	}
	q.SetLibrary([]int64{10, 11}, nil) // everything replaced
	if q.Len() != 2 || q.Next(false) == cur {
		t.Fatalf("after replacing the library: %d songs", q.Len())
	}
	q.SetLibrary(nil, nil)
	if q.Next(true) != 0 || q.Start() != 0 {
		t.Fatal("an empty library plays nothing")
	}
}

func TestFavouritesOnly(t *testing.T) {
	q := newTestQueue(1, 2, 3, 4)
	q.SetFavouritesOnly(true)
	if q.Len() != 4 {
		t.Fatal("with no favourites, all songs play")
	}
	q.SetLibrary([]int64{1, 2, 3, 4}, map[int64]bool{2: true, 4: true, 3: false})
	if got := play(q, 10); !slices.Equal(got, []int64{2, 4}) {
		t.Fatalf("favourites: %v", got)
	}
	// A song picked from the list plays even if it isn't a favourite.
	q.Select(3)
	if q.Current() != 3 || q.Next(false) != 2 {
		t.Fatal("after a picked song, the queue goes on")
	}
	q.SetFavouritesOnly(false)
	if q.Len() != 4 {
		t.Fatal("all again")
	}
}
