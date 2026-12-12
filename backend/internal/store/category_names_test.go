package store

import (
	"testing"
)

// R3.6c fix round 2 (review S10's gap): the converter never gives two categories one name. A category of yours whose
// name (ignoring case) is a built-in category's, or another of yours carried before it, is renamed "<name> <the
// release it came from>" (the next free number after that, as the Sample's "<name> 3.2"), and the upgrade's list
// says so, with where to rename it. Every list: icon categories and background categories here; Discovery's carry
// none of yours from an older release.
func TestNoTwoCategoriesShareANameAfterTheUpgrade(t *testing.T) {
	shortBudget(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json",
		// "Other apps" is a built-in icon category since 3.2; "Other apps 3.1" is already one of yours, so the clash
		// becomes "Other apps 3.1 (2)".
		`INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('mine-1', 'Other apps', '', 50, 0)`,
		`INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('mine-2', 'Other apps 3.1', '', 51, 0)`,
		`INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('mine-3', 'Home lab', '', 52, 0)`)
	in.putJSON("backgrounds.json", map[string]any{
		"categories": []any{
			map[string]any{"id": "mine-a", "name": "Uploads"}, // the built-in Uploads (3.1's "Uploaded")
			map[string]any{"id": "mine-b", "name": "Trips"},
			map[string]any{"id": "mine-c", "name": "trips"}, // a second of yours, ignoring case
		},
		"images": []any{map[string]any{"id": "b", "name": "Beach", "url": "/backgrounds/b.jpg", "category": "mine-a", "source": "uploaded"}},
	})
	in.mustUpgrade()

	wantRows(t, in.db, `SELECT name FROM icon_categories WHERE builtin_key IS NULL ORDER BY position`,
		"Other apps 3.1 (2)", "Other apps 3.1", "Home lab")
	wantRows(t, in.db, `SELECT name FROM background_categories WHERE builtin_key IS NULL ORDER BY position`,
		"Uploads 3.1", "Trips", "trips 3.1")
	// The background kept its category, under the new name.
	wantRows(t, in.db, `SELECT c.name FROM backgrounds b JOIN background_categories c ON c.id = b.category_id`, "Uploads 3.1")
	for _, line := range []string{
		// Review 3.6c list r2, N3: the line names the name it clashed with, never "that name" (which could be read as
		// the new one); a clash only in capitals says so, plainly (r3, P9).
		`Icons: your icon category "Other apps" is now called "Other apps 3.1 (2)", because HOPS has a built-in icon category ` +
			`named "Other apps". Everything in it stays in it. To rename it: Settings › Icons, click Manage categories, then click Edit… on its row`,
		`Backgrounds: your background category "Uploads" is now called "Uploads 3.1", because HOPS has a built-in background ` +
			`category named "Uploads". Everything in it stays in it. To rename it: Settings › Backgrounds, click Manage ` +
			`categories, then click Edit… on its row`,
		`Backgrounds: your background category "trips" is now called "trips 3.1", because another of your background ` +
			`categories has the same name written with other capitals (HOPS counts those as one name). Everything in it ` +
			`stays in it. To rename it: ` +
			`Settings › Backgrounds, click Manage categories, then click Edit… on its row`,
	} {
		if !listed(t, in.db, line) {
			t.Errorf("not listed: %q\nlisting: %q", line, listing(t, in.db))
		}
	}
	if listed(t, in.db, `"Home lab" is now`) || listed(t, in.db, `"Trips" is now`) {
		t.Errorf("a name that was free was changed: %q", listing(t, in.db))
	}
}

// The release a renamed category came from is the old data's. HOPS 2's releases can't be told apart from its data,
// but it is HOPS 2's, so a HOPS 2 category is "<name> (HOPS 2)", never a 2.x release it may not have been (review 3.6c
// list, L14; controller, 2026-12-06, Q2).
func TestACategoryFromHOPS2IsRenamedForItsRelease(t *testing.T) {
	shortBudget(t)
	in := oldInstall(t, "v2.2.1", "configdoc/testdata/v2_basic.json")
	in.putJSON("backgrounds.json", map[string]any{
		"categories": []any{map[string]any{"id": "mine", "name": "Network"}, map[string]any{"id": "trips-1", "name": "Trips"},
			map[string]any{"id": "trips-2", "name": "Trips"}}, "images": []any{}})
	in.mustUpgrade()
	wantRows(t, in.db, `SELECT name FROM background_categories WHERE builtin_key IS NULL ORDER BY position`,
		"Network (HOPS 2)", "Trips", "Trips (HOPS 2)")
	// Review 3.6c list r2, N3: the line names the name it clashed with.
	const line = `Backgrounds: your background category "Trips" is now called "Trips (HOPS 2)", because another of your ` +
		`background categories already has the name "Trips". Everything in it stays in it. To rename it: Settings › ` +
		`Backgrounds, click Manage categories, then click Edit… on its row`
	if !listed(t, in.db, line) {
		t.Errorf("not listed: %q\nlisting: %q", line, listing(t, in.db))
	}
}
