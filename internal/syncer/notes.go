package syncer

import (
	"context"
	"net/http"

	"nogame/internal/store"
)

// Notes written on Voxel Study's phone app (store/phonenotes.go): sent
// ahead of the rest, with the words each was written over, and answered
// with how it is kept. The notes table itself stays the desktop's: its
// rows aren't taken from a phone. No-Game's own phone app only reads them.

type notesPage struct {
	Notes []store.PhoneNote `json:"notes"`
}

type notesReply struct {
	Kept []keptNote `json:"kept"` // one for each note sent, in order
}

type keptNote struct {
	UID string `json:"uid"` // what it is kept under ("": there was nothing in it)
	// Note is that note as it is on the desktop now.
	Note *Record `json:"note,omitempty"`
}

// maxNotes is how many notes one request carries at most.
const maxNotes = 50

func (s *Server) notesIn(w http.ResponseWriter, r *http.Request, peer store.Device) {
	var page notesPage
	if err := decode(w, r, &page); err != nil || len(page.Notes) > maxNotes {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	rep := notesReply{Kept: []keptNote{}}
	notes, _ := tableNamed("notes")
	for _, n := range page.Notes {
		uid, err := s.st.TakePhoneNote(n, s.now())
		k := keptNote{UID: uid}
		if err == nil && uid != "" {
			var rec Record
			rec, err = export(s.st.DB(), notes, uid)
			k.Note = &rec
		}
		if err != nil {
			s.fail(w, "saving the phone's notes", err)
			return
		}
		rep.Kept = append(rep.Kept, k)
	}
	if len(page.Notes) > 0 && s.OnApplied != nil {
		s.OnApplied([]string{"notes"})
	}
	writeJSON(w, rep)
}

// sendNotes sends the notes written here that the desktop hasn't yet, and
// keeps them as they are there. A desktop too old for them is no error:
// they wait here. sent: some went.
func (c *Client) sendNotes(ctx context.Context, hc *http.Client, base string) (sent bool, err error) {
	if ok, err := c.st.HasPhoneNotes(); err != nil || !ok {
		return false, err
	}
	all, err := c.st.PhoneNotes()
	if err != nil {
		return false, err
	}
	for len(all) > 0 {
		some := all[:min(len(all), maxNotes)]
		all = all[len(some):]
		for _, n := range some {
			if err := c.st.SendingPhoneNote(n); err != nil {
				return sent, err
			}
		}
		var rep notesReply
		if err := c.post(ctx, hc, base+"/v1/notes", notesPage{Notes: some}, &rep); err != nil {
			if notFound(err) {
				return sent, nil
			}
			return sent, err
		}
		for i, k := range rep.Kept[:min(len(rep.Kept), len(some))] {
			// The desktop's first, so the note is never missing here.
			if k.Note != nil {
				if _, err := applyAll(c.st.DB(), []Record{*k.Note}, true); err != nil {
					return sent, err
				}
			}
			if err := c.st.PhoneNoteTaken(some[i], k.UID != "" && k.UID != some[i].UID); err != nil {
				return sent, err
			}
			sent = true
		}
	}
	return sent, nil
}
