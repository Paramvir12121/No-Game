package syncer

import (
	"slices"
	"testing"

	"nogame/internal/store"
)

// A phone app's category is the same on both devices: a guess goes over,
// a choice on either replaces it, and the later choice wins.
func TestPhoneAppCategoriesBothWays(t *testing.T) {
	r := paired(t)
	cat := func(st *store.Store, app string) string {
		t.Helper()
		cs, err := st.PhoneAppCategories()
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(cs, func(c store.PhoneAppCategory) bool { return c.App == app })
		if i < 0 {
			return ""
		}
		return cs[i].Category
	}
	r.phone.GuessPhoneAppCategory("com.video", "distracting")
	r.phone.GuessPhoneAppCategory("com.notes", "neutral")
	res := r.sync(t)
	if got := cat(r.desk, "com.video"); got != "distracting" {
		t.Fatalf("the desktop has the phone's guess as %q", got)
	}

	// Chosen on the desktop: the phone takes it, over its guess.
	if err := r.desk.ChoosePhoneAppCategory("com.notes", "productive"); err != nil {
		t.Fatal(err)
	}
	res = r.sync(t)
	if !slices.Contains(res.Tables, tableCategories) {
		t.Fatalf("a category from the desktop isn't reported: %+v", res.Tables)
	}
	if got := cat(r.phone, "com.notes"); got != "productive" {
		t.Fatalf("the phone has %q, want the desktop's choice", got)
	}
	// A guess never replaces a choice.
	r.phone.GuessPhoneAppCategory("com.notes", "neutral")
	r.phone.MergePhoneAppCategories([]store.PhoneAppCategory{{App: "com.notes", Category: "neutral", At: 0}})
	if got := cat(r.phone, "com.notes"); got != "productive" {
		t.Fatalf("a guess replaced the choice: %q", got)
	}

	// Chosen later on the phone: the desktop takes that.
	if err := r.phone.ChoosePhoneAppCategory("com.video", "neutral"); err != nil {
		t.Fatal(err)
	}
	r.sync(t)
	if got := cat(r.desk, "com.video"); got != "neutral" {
		t.Fatalf("the desktop has %q, want the phone's later choice", got)
	}
	// Nothing new: nothing reported.
	if res = r.sync(t); slices.Contains(res.Tables, tableCategories) {
		t.Fatalf("an unchanged set reported as changed")
	}
	// Not a category: ignored.
	r.phone.MergePhoneAppCategories([]store.PhoneAppCategory{{App: "com.x", Category: "evil", At: 5}})
	if got := cat(r.phone, "com.x"); got != "" {
		t.Fatalf("kept %q", got)
	}
}
