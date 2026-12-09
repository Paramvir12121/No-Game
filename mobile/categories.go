package mobile

import (
	"encoding/json"

	"nogame/internal/store"
)

// The phone apps' categories (productive, distracting or neutral), kept in
// the core so the desktop shows them and can change them: sync keeps the
// later choice. Kotlin guesses an app's category from what Android says it
// is, the first time it's needed; any choice replaces the guess.

// AppCategoriesJSON is every phone app's category: {"package": "productive", ...}.
func (c *Core) AppCategoriesJSON() (string, error) {
	cs, err := c.st.PhoneAppCategories()
	if err != nil {
		return "", err
	}
	m := make(map[string]string, len(cs))
	for _, x := range cs {
		m[x.App] = x.Category
	}
	b, err := json.Marshal(m)
	return string(b), err
}

// ChooseAppCategory records the user's choice of an app's category, sent
// to the desktop with the next sync.
func (c *Core) ChooseAppCategory(pkg, category string) error {
	err := c.st.ChoosePhoneAppCategory(pkg, category)
	if err == nil {
		c.syncSoon(afterChange)
	}
	return err
}

// GuessAppCategory records the phone's guess of an app's category, if it
// has none.
func (c *Core) GuessAppCategory(pkg, category string) error {
	return c.st.GuessPhoneAppCategory(pkg, category)
}

// KeepOldAppCategory brings in a choice made before the categories were
// kept here (in the app's preferences): older than any made since, on
// either device.
func (c *Core) KeepOldAppCategory(pkg, category string) error {
	return c.st.MergePhoneAppCategories([]store.PhoneAppCategory{{App: pkg, Category: category, At: 1}})
}
