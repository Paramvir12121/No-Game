package store

import "time"

// PhoneAppCategory is a phone app's category (migration 0018): "productive",
// "distracting" or "neutral". At is when it was chosen (Unix ms; 0: the
// phone's guess).
type PhoneAppCategory struct {
	App      string `json:"app"`
	Category string `json:"category"`
	At       int64  `json:"at"`
}

// validPhoneCategory reports whether c is one of the three categories.
func validPhoneCategory(c string) bool {
	return c == "productive" || c == "distracting" || c == "neutral"
}

// PhoneAppCategories returns every phone app's category.
func (s *Store) PhoneAppCategories() ([]PhoneAppCategory, error) {
	rows, err := s.db.Query(`SELECT app, category, at FROM phone_app_categories ORDER BY app`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PhoneAppCategory{}
	for rows.Next() {
		var c PhoneAppCategory
		if err := rows.Scan(&c.App, &c.Category, &c.At); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ChoosePhoneAppCategory records the user's choice of an app's category,
// now.
func (s *Store) ChoosePhoneAppCategory(app, category string) error {
	return s.MergePhoneAppCategories([]PhoneAppCategory{{App: app, Category: category, At: time.Now().UnixMilli()}})
}

// GuessPhoneAppCategory records the phone's guess of an app's category, if
// it has none yet.
func (s *Store) GuessPhoneAppCategory(app, category string) error {
	if app == "" || !validPhoneCategory(category) {
		return nil
	}
	_, err := s.db.Exec(`INSERT INTO phone_app_categories (app, category, at) VALUES (?, ?, 0) ON CONFLICT (app) DO NOTHING`, app, category)
	return err
}

// MergePhoneAppCategories keeps each of cs that is later than what is here
// (a guess, at 0, replaces only another guess). Anything not a category is
// ignored.
func (s *Store) MergePhoneAppCategories(cs []PhoneAppCategory) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range cs {
		if c.App == "" || !validPhoneCategory(c.Category) {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO phone_app_categories (app, category, at) VALUES (?, ?, ?)
			ON CONFLICT (app) DO UPDATE SET category = excluded.category, at = excluded.at
			WHERE excluded.at > phone_app_categories.at OR (excluded.at = 0 AND phone_app_categories.at = 0)`,
			c.App, c.Category, c.At); err != nil {
			return err
		}
	}
	return tx.Commit()
}
