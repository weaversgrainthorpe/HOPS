package store

import (
	"strings"
	"testing"
)

// R3.7c c5 (wording round, owner rule 2026-12-11): a step that sends the admin to a list's Edit… says "on its row",
// HOPS's one pattern for a button on a list's row (old_files: "click the bin button (Delete) on its row again";
// detectors: "Click Edit… on its row"), never "beside it". Every line that said it, word for word.
func TestAListsEditIsOnItsRow(t *testing.T) {
	for _, f := range []struct {
		c    Change
		want string
	}{
		{Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonColourUnreadable},
			`Icons: your icon "router" had a colour HOPS couldn't read, so it now shows in its own colours. To colour it: ` +
				`Settings › Icons, click Edit… on its row.`},
		{Change{Kind: ChangeEntryFixed, Field: IconCategories, Old: "Media", Reason: reasonNameShortened},
			`Icons: the icon category "Media" had a name longer than HOPS takes, so it was shortened. To rename it: ` +
				`Settings › Icons, click Manage categories, then click Edit… on its row.`},
		{Change{Kind: ChangeEntryFixed, Field: IconCategories, Old: "Media", Reason: reasonIconUnknown},
			`Icons: your icon category "Media" had an icon HOPS 3.2 doesn't have, so it now shows none. To choose another: ` +
				`Settings › Icons, click Manage categories, then click Edit… on its row.`},
		{Change{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonCategoryToUploads},
			`Icons: your icon "router" was in a category that isn't there any more, so it is now in Uploads. To move it: ` +
				`Settings › Icons, click Edit… on its row.`},
		{Change{Kind: ChangeEntryFixed, Field: "backgrounds", Old: "beach", Reason: reasonCategoryToUploads},
			`Backgrounds: your background "beach" was in a category that isn't there any more, so it is now in Uploads. ` +
				`To move it: Settings › Backgrounds, click Edit… on its row.`},
		{Change{Kind: ChangePictureUseLost, Field: IconCategories, Old: "Media", Reason: reasonUnreadable},
			`Icons: your icon category "Media" used a picture HOPS couldn't keep, so it now shows the plain icon. To ` +
				`choose another: Settings › Icons, click Manage categories, then click Edit… on its row.`},
		{Change{Kind: ChangeBackgroundsListDamaged},
			`Backgrounds: your backgrounds list was damaged, so HOPS kept each picture in your backgrounds folder as ` +
				`"Uploaded Image 1", "Uploaded Image 2" and so on, in Uploads. Their own names, and the background ` +
				`categories you had made, were lost. To rename them: Settings › Backgrounds, click Edit… on each one's row.`},
	} {
		if got := shownLine(f.c); got != f.want {
			t.Errorf("got\n%s\nwant\n%s", got, f.want)
		}
	}
}

// The same step said of several named alike: "on each one's row" (never "on its row" after a count).
func TestAListsEditForSeveralIsOnEachOnesRow(t *testing.T) {
	for _, c := range []Change{
		{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonColourUnreadable, ID: "i1"},
		{Kind: ChangeEntryFixed, Field: "icons", Old: "router", Reason: reasonCategoryToUploads, ID: "i1"},
		{Kind: ChangePictureUseLost, Field: IconCategories, Old: "Media", Reason: reasonUnreadable, ID: "c1"},
	} {
		d := c
		d.ID = c.ID + "-2"
		items := alikeAsOne([]Change{c, d})
		if len(items) != 1 {
			t.Fatalf("%d lines for two alike: %+v", len(items), items)
		}
		w := items[0].Words
		if !strings.Contains(w, "click Edit… on each one's row") || strings.Contains(w, "on its row") || strings.Contains(w, "beside") {
			t.Errorf("%s: %q", c.Reason, w)
		}
	}
}
