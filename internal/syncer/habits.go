package syncer

import (
	"context"
	"net/http"

	"nogame/internal/store"
)

// Voxel Study's habits and goals, for its phone app (store/phonehabits.go):
// the phone sends what was done on it that the computer's Voxel Study
// hasn't done yet, and gets Voxel Study's habits and goals back. No-Game
// only passes them on. No-Game's own phone app asks for none of it.

type habitsPage struct {
	Done []store.PhoneHabit `json:"done,omitempty"`
	Doc  string             `json:"doc,omitempty"`
}

// tableHabits is the name Result.Tables gives a change to them.
const tableHabits = "habits"

func (s *Server) habitsIn(w http.ResponseWriter, r *http.Request, peer store.Device) {
	var page habitsPage
	if err := decode(w, r, &page); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	doc, err := s.st.TakePhoneHabits(peer.ID, page.Done)
	if err != nil {
		s.fail(w, "saving the phone's habits and goals", err)
		return
	}
	writeJSON(w, habitsPage{Doc: doc})
}

// syncHabits sends what was done here and keeps the computer's habits and
// goals. changed: they are others than were here. A desktop too old to
// know them, or without Voxel Study, is no error: what was done stays here.
func (c *Client) syncHabits(ctx context.Context, hc *http.Client, base string) (changed bool, err error) {
	if ok, err := c.st.HasPhoneHabits(); err != nil || !ok {
		return false, err
	}
	self, err := c.st.Self()
	if err != nil {
		return false, err
	}
	done, err := c.st.PhoneHabits(self.ID)
	if err != nil {
		return false, err
	}
	was, err := c.st.HabitsDoc()
	if err != nil {
		return false, err
	}
	var page habitsPage
	if err := c.post(ctx, hc, base+"/v1/habits", habitsPage{Done: done}, &page); err != nil {
		if notFound(err) {
			return false, nil
		}
		return false, err
	}
	if page.Doc == "" || page.Doc == was {
		return false, nil
	}
	return true, c.st.KeepHabitsDoc(page.Doc)
}
