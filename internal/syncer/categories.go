package syncer

import (
	"context"
	"net/http"

	"nogame/internal/store"
)

// The phone apps' categories (phone_app_categories) are one small set,
// the same on both devices: either can choose one. Each sync the phone
// sends all of them; the desktop keeps those later than its own and
// replies with the whole set, which the phone keeps the same way.

type categoriesPage struct {
	Categories []store.PhoneAppCategory `json:"categories"`
}

// tableCategories is the name OnApplied and Result.Tables give a change
// to the phone apps' categories.
const tableCategories = "phone_app_categories"

func (s *Server) categoriesIn(w http.ResponseWriter, r *http.Request, _ store.Device) {
	var page categoriesPage
	if err := decode(w, r, &page); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	before, err := s.st.PhoneAppCategories()
	if err != nil {
		s.fail(w, "reading the phone apps' categories", err)
		return
	}
	if err := s.st.MergePhoneAppCategories(page.Categories); err != nil {
		s.fail(w, "saving the phone apps' categories", err)
		return
	}
	all, err := s.st.PhoneAppCategories()
	if err != nil {
		s.fail(w, "reading the phone apps' categories", err)
		return
	}
	if s.OnApplied != nil && !sameCategories(before, all) {
		s.OnApplied([]string{tableCategories})
	}
	writeJSON(w, categoriesPage{Categories: all})
}

// syncCategories sends the phone apps' categories and keeps the
// desktop's. changed: the reply changed some here. A desktop too old to
// know them is no error.
func (c *Client) syncCategories(ctx context.Context, hc *http.Client, base string) (changed bool, err error) {
	mine, err := c.st.PhoneAppCategories()
	if err != nil {
		return false, err
	}
	var page categoriesPage
	if err := c.post(ctx, hc, base+"/v1/categories", categoriesPage{Categories: mine}, &page); err != nil {
		if notFound(err) {
			return false, nil
		}
		return false, err
	}
	if err := c.st.MergePhoneAppCategories(page.Categories); err != nil {
		return false, err
	}
	now, err := c.st.PhoneAppCategories()
	if err != nil {
		return false, err
	}
	return !sameCategories(mine, now), nil
}

func sameCategories(a, b []store.PhoneAppCategory) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
