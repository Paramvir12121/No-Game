// Package music decides what the music player plays next: the order of
// the library, shuffle, repeat and favourites. It is pure: no files, no
// audio.
package music

import "math/rand/v2"

// Repeat is what happens at the end of a song or of the list.
type Repeat int

const (
	RepeatOff Repeat = iota // stop after the last song
	RepeatAll               // start the list over
	RepeatOne               // play the song again
)

// Next returns the repeat mode the repeat button moves to.
func (r Repeat) Next() Repeat { return (r + 1) % 3 }

// Queue is the order songs play in. Shuffle plays every song once in a
// random order before any plays again; favourites only plays the starred
// songs (all of them while none is starred).
type Queue struct {
	lib     []int64 // the library, in its order
	fav     map[int64]bool
	shuffle bool
	favOnly bool
	Repeat  Repeat

	order []int64 // what plays, in play order
	cur   int64   // the song playing or paused, 0 for none
	rnd   func(n int) int
}

// NewQueue returns an empty queue.
func NewQueue() *Queue { return &Queue{fav: map[int64]bool{}, rnd: rand.IntN} }

// SetLibrary sets the songs (in library order) and which are favourites.
// The song playing stays, even if it was removed (it plays to its end),
// and a shuffled order keeps the songs it had.
func (q *Queue) SetLibrary(ids []int64, fav map[int64]bool) {
	q.lib = append([]int64(nil), ids...)
	q.fav = map[int64]bool{}
	for id, on := range fav {
		if on {
			q.fav[id] = true
		}
	}
	q.rebuild(false)
}

// Shuffle and FavouritesOnly report the modes.
func (q *Queue) Shuffle() bool        { return q.shuffle }
func (q *Queue) FavouritesOnly() bool { return q.favOnly }

// SetShuffle turns shuffle on (a new random order after the current song)
// or off (the library order).
func (q *Queue) SetShuffle(on bool) {
	if q.shuffle != on {
		q.shuffle = on
		q.rebuild(true)
	}
}

// SetFavouritesOnly plays only the starred songs, or all.
func (q *Queue) SetFavouritesOnly(on bool) {
	if q.favOnly != on {
		q.favOnly = on
		q.rebuild(false)
	}
}

// Len is the number of songs that play.
func (q *Queue) Len() int { return len(q.order) }

// Current is the song playing or paused (0 for none).
func (q *Queue) Current() int64 { return q.cur }

// Select makes id the current song (picked from the list). It plays even
// if it isn't a favourite; the next song comes from the queue.
func (q *Queue) Select(id int64) { q.cur = id }

// Start returns the song to play when Play is pressed with none current:
// the first of the queue.
func (q *Queue) Start() int64 {
	if q.cur == 0 && len(q.order) > 0 {
		q.cur = q.order[0]
	}
	return q.cur
}

// Next moves to the next song and returns it. ended is true when the
// current song played to its end (rather than Next being pressed): with
// repeat one it plays again, and at the end of the list with repeat off
// the music stops (0 returned; Start begins again from the top). Pressing
// Next on the last song goes round to the first.
func (q *Queue) Next(ended bool) int64 {
	if len(q.order) == 0 {
		if !ended || q.Repeat != RepeatOne {
			q.cur = 0
		}
		return q.cur
	}
	if ended && q.Repeat == RepeatOne && q.cur != 0 {
		return q.cur
	}
	i := q.index(q.cur)
	if i+1 < len(q.order) {
		q.cur = q.order[i+1]
		return q.cur
	}
	// The end of the list.
	if ended && q.Repeat == RepeatOff {
		q.cur = 0
		if q.shuffle {
			q.reshuffle(0)
		}
		return 0
	}
	if q.shuffle {
		q.reshuffle(q.cur) // a new order, not starting with the song just heard
	}
	q.cur = q.order[0]
	return q.cur
}

// Prev moves to the song before and returns it: the last from the first
// with repeat all, otherwise the first stays.
func (q *Queue) Prev() int64 {
	if len(q.order) == 0 {
		return q.cur
	}
	i := q.index(q.cur)
	switch {
	case i > 0:
		q.cur = q.order[i-1]
	case i < 0:
		q.cur = q.order[0]
	case q.Repeat == RepeatAll:
		q.cur = q.order[len(q.order)-1]
	}
	return q.cur
}

// index is where id is in the play order, -1 if it isn't.
func (q *Queue) index(id int64) int {
	for i, x := range q.order {
		if x == id {
			return i
		}
	}
	return -1
}

// eligible are the songs that play, in library order.
func (q *Queue) eligible() []int64 {
	if q.favOnly && len(q.fav) > 0 {
		var out []int64
		for _, id := range q.lib {
			if q.fav[id] {
				out = append(out, id)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return append([]int64(nil), q.lib...)
}

// rebuild recomputes the play order. fresh makes a new shuffle; otherwise
// a shuffled order keeps its songs where they are, and new ones go in at
// random places after the current song.
func (q *Queue) rebuild(fresh bool) {
	el := q.eligible()
	if !q.shuffle {
		q.order = el
		return
	}
	if fresh || q.order == nil {
		q.order = el
		q.reshuffle(0)
		// The current song first, so the rest of the new order follows it.
		if i := q.index(q.cur); i > 0 {
			q.order[0], q.order[i] = q.order[i], q.order[0]
		}
		return
	}
	in := map[int64]bool{}
	for _, id := range el {
		in[id] = true
	}
	var kept []int64
	had := map[int64]bool{}
	for _, id := range q.order {
		if in[id] {
			kept = append(kept, id)
			had[id] = true
		}
	}
	after := -1 // where the current song is in kept, if it is
	for i, id := range kept {
		if id == q.cur {
			after = i
		}
	}
	for _, id := range el {
		if !had[id] {
			pos := after + 1 + q.rnd(len(kept)-after)
			kept = append(kept[:pos], append([]int64{id}, kept[pos:]...)...)
		}
	}
	q.order = kept
}

// reshuffle puts the order in a random order (Fisher-Yates), not starting
// with avoid when there is a choice.
func (q *Queue) reshuffle(avoid int64) {
	for i := len(q.order) - 1; i > 0; i-- {
		j := q.rnd(i + 1)
		q.order[i], q.order[j] = q.order[j], q.order[i]
	}
	if len(q.order) > 1 && q.order[0] == avoid {
		j := 1 + q.rnd(len(q.order)-1)
		q.order[0], q.order[j] = q.order[j], q.order[0]
	}
}
