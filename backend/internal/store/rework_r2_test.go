package store

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

// Batch-2 review r2, N1 and N2: pictures/ is a name HOPS writes, so it isn't listed as unknown; an earlier try's
// copy whose bytes don't match its name is written again by the door and never listed as "left". Task 9.07: a file named
// as HOPS names its pictures that nothing uses is never removed by the upgrade: a backup HOPS doesn't list may need it
// (TestAnUpgradeKeepsThePicturesOnlyAnEarlierRunsBackupUses). The admin's own file stays, listed.
func TestUpgradePicturesFolderEarlierCopies(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	unused := pngBytes("a picture nothing uses now")
	in.put("pictures/holiday.jpg", jpegBytes("the admin's own holiday"))
	in.put("pictures/"+fingerprint(unused)+".png", unused)
	in.put("pictures/"+fingerprint(mineIcon)+".png", pngBytes("not mine")) // damaged, still needed
	in.mustUpgrade()
	if listed(t, in.db, `The file "pictures"`) {
		t.Fatalf("the pictures folder listed as unknown: %q", listing(t, in.db))
	}
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, fingerprint(mineIcon)) || strings.Contains(l, fingerprint(unused)) {
			t.Errorf("one of HOPS's own picture files listed: %q", l)
		}
	}
	if got := mustRead(t, in.dir, "pictures/"+fingerprint(mineIcon)+".png"); string(got) != string(mineIcon) {
		t.Fatal("the damaged copy wasn't written again")
	}
	if err := os.Remove(in.path("pictures/" + fingerprint(unused) + ".png")); err != nil { // the one file with no row (checkUpgraded)
		t.Errorf("the upgrade removed a picture file nothing uses, which may be a backup's: %v", err)
	}
	if !in.exists("pictures/holiday.jpg") ||
		!listedWith(t, in.db, `HOPS's data folder: a file in the pictures folder isn't one HOPS knows, so HOPS doesn't use it; HOPS left it where it is`, "holiday.jpg") {
		t.Fatalf("the admin's file: %q", listing(t, in.db))
	}
	checkUpgraded(t, in)
}

// Task 9.07: 3.2 ran on this folder, HOPS went back to 3.1.0 (the guide's steps move only hops.db), and is upgraded again.
// The first run's backups aren't in the list, and a picture only they use stays: the backup added again has its picture.
func TestAnUpgradeKeepsThePicturesOnlyAnEarlierRunsBackupUses(t *testing.T) {
	testClock(t)
	first := newBackupFixture(t) // the first run of 3.2
	made := first.make(t, BackupByYou)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.put("backups/"+made.FileName, mustRead(t, first.dir, "backups/"+made.FileName))
	in.put("pictures/"+first.sha+".png", mustRead(t, first.dir, "pictures/"+first.sha+".png"))
	in.mustUpgrade()
	if !in.exists("pictures/" + first.sha + ".png") {
		t.Error("the upgrade deleted the picture only the first run's backup uses")
	}
	pics := NewPictures(in.path("pictures"))
	f := &backupFixture{db: in.db, dir: in.dir, p: pics, s: NewBackupService(in.db, in.dir, pics, func() BackupKeep { return BackupKeep{Count: 100} })}
	if added := addStray(t, f, made.FileName); added.PicturesLeftOut != 0 {
		t.Errorf("the first run's backup came back without %d of its pictures", added.PicturesLeftOut)
	}
}

// N3: a missing built-in is named in words, never by its key (R4); the key is in Details.
func TestBuiltInMissingNamedBySet(t *testing.T) {
	items := link("s", "0", `"icon": "mdi:nosuchicon-zz"`) + ", " + link("r", "4", `"iconUrl": "/api/icons/dashboard/nosuchapp-zz.svg"`)
	got := mustConvert(t, doc3(t, items, `"background": {"type": "image", "value": "/presets/nosuch-zz.jpg"}`), nil)
	for _, tc := range []struct{ id, field, want, key string }{
		{"s", "icon", `Dashboard "Home", tab "Main": the tile "S" has an icon HOPS 3.2.0 doesn't have, so it couldn't be shown and HOPS now shows its plain icon. To choose another: open the dashboard, click the pencil in the top bar, then the tile's pencil, and pick an icon`, "mdi:nosuchicon-zz"},
		{"r", "iconUrl", `Dashboard "Home", tab "Main": the tile "R" has an icon HOPS 3.2.0 doesn't have, so it couldn't be shown and HOPS now shows its plain icon. To choose another: open the dashboard, click the pencil in the top bar, then the tile's pencil, and pick an icon`, "app:nosuchapp-zz"},
		{"d", "value", `Dashboard "Home": the dashboard had a built-in background that HOPS 3.2.0 doesn't have, so it was removed and the dashboard now shows what's behind it. To choose another: open the dashboard, click the pencil in the top bar, then Dashboard in the bar at the bottom, and choose a background`, "/presets/nosuch-zz.jpg"},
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
	testClock(t)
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
	testClock(t)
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

// N2 on the resume path: a start stopped after the commit; the next start (the new form, the tidy not yet recorded)
// finishes the tidy, and removes no file of the pictures folder (Task 9.07: one nothing uses may be a backup's that HOPS
// doesn't list).
func TestResumedTidyKeepsEveryPictureFile(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	unused := pngBytes("a picture nothing uses now")
	in.put("pictures/"+fingerprint(unused)+".png", unused)
	upgradeStepForTest = func(s string, _ querier) error {
		if s == stepCommit {
			return errors.New("stopped")
		}
		return nil
	}
	t.Cleanup(func() { upgradeStepForTest = nil })
	in.mustUpgrade()
	upgradeStepForTest = nil
	if !oldFilesThere(in.dir) {
		t.Fatal("tidied before the stop: the test proves nothing")
	}
	if res := in.mustUpgrade(); res.Form != FormNew || oldFilesThere(in.dir) {
		t.Fatalf("not tidied: %+v", res)
	}
	for _, kept := range [][]byte{unused, mineIcon} {
		if !in.exists("pictures/" + fingerprint(kept) + ".png") {
			t.Errorf("the resumed tidy removed %s", fingerprint(kept))
		}
	}
}
