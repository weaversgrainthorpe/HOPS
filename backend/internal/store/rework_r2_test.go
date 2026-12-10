package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Batch-2 review r2, N1 and N2: pictures/ is a name HOPS writes, so it isn't listed as unknown; an earlier try's
// copy whose bytes don't match its name is written again by the door and never listed as "left"; and after the
// commit an earlier try's copy that nothing uses (no row) is removed, never left for Check database to find. The
// admin's own file stays, listed.
func TestUpgradePicturesFolderEarlierCopies(t *testing.T) {
	shortBudget(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	unused := pngBytes("an earlier try's copy nothing uses now")
	damagedUnused := fingerprint(pngBytes("never used")) + ".png"
	in.put("pictures/holiday.jpg", jpegBytes("the admin's own holiday"))
	in.put("pictures/"+fingerprint(unused)+".png", unused)                 // an earlier try's copy, no longer needed
	in.put("pictures/"+fingerprint(mineIcon)+".png", pngBytes("not mine")) // damaged, still needed
	in.put("pictures/"+damagedUnused, pngBytes("not that one"))            // damaged, and nothing uses it
	in.mustUpgrade()
	if listed(t, in.db, `The file "pictures"`) {
		t.Fatalf("the pictures folder listed as unknown: %q", listing(t, in.db))
	}
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, fingerprint(mineIcon)) || strings.Contains(l, damagedUnused) || strings.Contains(l, fingerprint(unused)) {
			t.Errorf("an earlier try's copy listed: %q", l)
		}
	}
	if got := mustRead(t, in.dir, "pictures/"+fingerprint(mineIcon)+".png"); string(got) != string(mineIcon) {
		t.Fatal("the damaged copy wasn't written again")
	}
	for _, gone := range []string{fingerprint(unused) + ".png", damagedUnused} {
		if in.exists("pictures/" + gone) {
			t.Errorf("an earlier try's unused copy %s left with no row", gone)
		}
	}
	if !in.exists("pictures/holiday.jpg") ||
		!listedWith(t, in.db, `HOPS's data folder: a file in the pictures folder isn't one HOPS knows, so HOPS doesn't use it; HOPS left it where it is`, "holiday.jpg") {
		t.Fatalf("the admin's file: %q", listing(t, in.db))
	}
	checkUpgraded(t, in)
}

// N2: an earlier try's copy that can't be removed is listed, never left quietly.
func TestUpgradeEarlierCopyNotRemovedIsListed(t *testing.T) {
	shortBudget(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	unused := pngBytes("an earlier try's copy nothing uses now")
	name := fingerprint(unused) + ".png"
	in.put("pictures/"+name, unused)
	removeForTest = func(p string) error {
		if filepath.Base(p) == name {
			return errors.New("permission denied")
		}
		return os.Remove(p)
	}
	t.Cleanup(func() { removeForTest = nil })
	in.mustUpgrade()
	if !in.exists("pictures/" + name) {
		t.Fatal("removed anyway")
	}
	want := "HOPS's data folder: HOPS couldn't delete an unused earlier copy of a picture in HOPS's pictures folder after " +
		"the upgrade. HOPS never uses it again. To delete it: on Settings › Backups, click Delete leftover pictures" // phase 3.6e: the place that lists it
	if !listedWith(t, in.db, want, name) {
		t.Fatalf("not listed: %q", listing(t, in.db))
	}
}

// N3: a missing built-in is named by its set's words, never its key (R4); the key is in Details.
func TestBuiltInMissingNamedBySet(t *testing.T) {
	for key, want := range map[string]string{
		"mdi:nosuchicon-zz":   `Material Design icon "nosuchicon-zz"`,
		"simple-icons:nosuch": `Simple Icons icon "nosuch"`,
		"fa6-solid:nosuch":    `Font Awesome icon "nosuch"`,
		"app:plex":            `app icon "plex"`,
		"/presets/nosuch.jpg": `built-in background "nosuch"`,
		"preset:nosuch.jpg":   `built-in background "nosuch"`,
		"zz:what":             `built-in icon "what"`,
	} {
		if got := builtInWords(key); got != want {
			t.Errorf("builtInWords(%q) = %q, want %q", key, got, want)
		}
	}
	items := link("s", "0", `"icon": "mdi:nosuchicon-zz"`) + ", " + link("r", "4", `"iconUrl": "/api/icons/dashboard/nosuchapp-zz.svg"`)
	got := mustConvert(t, doc3(t, items, `"background": {"type": "image", "value": "/presets/nosuch-zz.jpg"}`), nil)
	for _, tc := range []struct{ id, field, want, key string }{
		{"s", "icon", `Dashboard "Home", tab "Main": the tile "S" has an icon HOPS 3.2 doesn't have, so it couldn't be shown and HOPS now shows its plain icon. To choose another: open the dashboard, click the pencil in the top bar, then the tile's pencil, and pick an icon`, "mdi:nosuchicon-zz"},
		{"r", "iconUrl", `Dashboard "Home", tab "Main": the tile "R" has an icon HOPS 3.2 doesn't have, so it couldn't be shown and HOPS now shows its plain icon. To choose another: open the dashboard, click the pencil in the top bar, then the tile's pencil, and pick an icon`, "app:nosuchapp-zz"},
		{"d", "value", `Dashboard "Home": the dashboard had a built-in background that HOPS 3.2 doesn't have, so it was removed and the dashboard now shows what's behind it. To choose another: open the dashboard, click the pencil in the top bar, then Dashboard in the bar at the bottom, and choose a background`, "/presets/nosuch-zz.jpg"},
	} {
		var c Change
		for _, ch := range got.conv.Changes {
			if ch.ID == tc.id && ch.Field == tc.field && ch.Kind == ChangeBuiltInMissing {
				c = ch
			}
		}
		if c.Words() != tc.want {
			t.Errorf("%s: %q\nwant %q", tc.id, c.Words(), tc.want)
		}
		if !strings.Contains(c.Detail(), tc.key) {
			t.Errorf("%s: Details %q don't hold the key", tc.id, c.Detail())
		}
	}
}

// N4: a resumed tidy (a start stopped after the commit) never removes a non-picture file it can't be sure of
// unsaid: one added by hand in the old icons folder is left where it is and listed.
func TestResumedTidyListsNonPictureFiles(t *testing.T) {
	shortBudget(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stepCommit {
			return errors.New("stopped")
		}
		return nil
	}
	t.Cleanup(func() { upgradeStepForTest = nil })
	in.mustUpgrade()
	upgradeStepForTest = nil
	in.put("icons/notes.txt", []byte("the admin's notes, added by hand"))
	in.mustUpgrade()
	if !in.exists("icons/notes.txt") {
		t.Fatal("a file HOPS couldn't be sure of was removed")
	}
	ns, err := ListNotices(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	want := `HOPS's data folder: a file in HOPS's old icons folder was still there after an upgrade that stopped partway, ` +
		`and HOPS can't tell whether it chose not to keep it, so it left it where it was; HOPS doesn't use it. If you ` +
		`don't need it, to delete it: Settings › Backups lists it under "Old files HOPS no longer uses", with the bin button (Delete)`
	var found bool
	for _, n := range ns {
		for _, it := range n.Items {
			found = found || (n.Kind == filesNotRemovedKind && it.Words == want)
		}
	}
	if !found {
		t.Fatalf("not listed: %+v", ns)
	}
	if in.exists("attic/" + oldAtticIndex) {
		t.Fatal("HOPS's own list of deleted pictures wasn't removed")
	}
}

// N5: a file that appeared after HOPS read the folder is said as appearing, not as changing.
func TestUpgradeFileAppearedSinceReading(t *testing.T) {
	shortBudget(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stepCommit {
			in.put("icons/new.png", pngBytes("added after reading"))
		}
		return nil
	}
	t.Cleanup(func() { upgradeStepForTest = nil })
	in.mustUpgrade()
	want := `HOPS's data folder: a file in HOPS's old icons folder appeared after HOPS read the folder for the upgrade, so ` +
		`HOPS left it where it was and doesn't use it. To use it, if it is a picture: on Settings › Backups, under "Old ` +
		`files HOPS no longer uses", first download it (the down-arrow button (Download) on its row), then on Settings › ` +
		`Icons click Upload icons and choose the downloaded file. HOPS doesn't know its name, so Upload icons names it after ` +
		`the file: rename it with its Edit… on Settings › Icons. If you don't want it back, to delete it: Settings › Backups lists it under "Old files HOPS no longer uses", with the bin button (Delete)`
	if !listedWith(t, in.db, want, "new.png") {
		t.Fatalf("%q", listing(t, in.db))
	}
	if listed(t, in.db, `in HOPS's old icons folder changed after`) {
		t.Fatal("said as changed")
	}
	if _, err := os.Stat(in.path("icons/new.png")); err != nil {
		t.Fatal(err)
	}
}

// N2 on the resume path: a start stopped after the commit; the next start (the new form, the tidy not yet
// recorded) removes the earlier try's copy nothing uses, as the first start would have, before giving the space
// back; a copy HOPS keeps stays.
func TestResumedTidyRemovesUnusedEarlierCopies(t *testing.T) {
	shortBudget(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	unused := pngBytes("an earlier try's copy nothing uses now")
	name := fingerprint(unused) + ".png"
	in.put("pictures/"+name, unused)
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stepCommit {
			return errors.New("stopped")
		}
		return nil
	}
	t.Cleanup(func() { upgradeStepForTest = nil })
	in.mustUpgrade()
	if !in.exists("pictures/" + name) {
		t.Fatal("removed before the stop: the test proves nothing")
	}
	upgradeStepForTest = nil
	var order []string
	vacuumForTest = func() error {
		if in.exists("pictures/" + name) {
			order = append(order, "vacuum before the copy was removed")
		}
		return nil
	}
	t.Cleanup(func() { vacuumForTest = nil })
	res := in.mustUpgrade()
	if res.Form != FormNew {
		t.Fatalf("%+v", res)
	}
	if in.exists("pictures/" + name) {
		t.Fatal("the resumed tidy left the unused earlier copy")
	}
	if len(order) != 0 {
		t.Fatal(order)
	}
	if !in.exists("pictures/" + fingerprint(mineIcon) + ".png") {
		t.Fatal("a copy HOPS keeps was removed")
	}
}
