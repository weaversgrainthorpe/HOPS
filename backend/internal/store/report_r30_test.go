package store

import (
	"context"
	"os"
	"strings"
	"testing"
)

// Fix round 30 (review r28-29). Owner, 2026-12-08: "if information will be lost then state clearly what will be lost
// and where, if something is changed again state clearly what and where"; tenet 12 (one wording for places and
// steps); "One report, not many banners".

const sha5 = "5555555555555555555555555555555555555555555555555555555555555555"

// restoreReportLines is the restore's one report's lines, as the page shows them.
func restoreReportLines(t *testing.T, ns []ShownNotice) []string {
	t.Helper()
	r, n := reportOf(t, ns, RestoreReportKind)
	if n != 1 {
		t.Fatalf("%d restore reports, want 1", n)
	}
	var out []string
	for _, it := range r.Items {
		out = append(out, it.Words)
	}
	return out
}

// R29-1 and R29-2: a restore whose backup lacks pictures says each place now plain in the upgrade's own words (where
// first, then what, then the clicks), and says each icon and background it removed, used or not, as the upgrade does.
func TestARestoreSaysThePlacesMadePlainInTheUpgradesWords(t *testing.T) {
	f := newCarryFiles(t)
	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	mustExec(t, staged, `
INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES ('`+sha5+`', 'image/jpeg', 50, 1);
INSERT INTO background_categories (id, name, position) VALUES (1, 'Trips', 0);
INSERT INTO backgrounds (id, picture_sha256, name, category_id, added_by, added_at) VALUES
  (1, '`+sha5+`', 'Gone bg', 1, 'upload', 1), (2, '`+sha1+`', 'Kept bg', 1, 'upload', 1);
UPDATE tabs SET icon_choice = 'icon', icon_id = 2 WHERE id = 't1';
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('f1', 'folder', 't1', 1, 4, 0, 'Apps');
INSERT INTO folders (item_id, open, show_title) VALUES ('f1', 1, 1);
INSERT INTO items (id, kind, parent_folder_id, position, name, icon_choice, icon_id) VALUES
  ('l2', 'link', 'f1', 0, 'Jelly', 'icon', 2), ('l3', 'link', 'f1', 1, 'Sonarr', 'icon', 2);
INSERT INTO link_tiles (item_id, url) VALUES ('l2', 'https://jelly.example.com'), ('l3', 'https://sonarr.example.com');
INSERT INTO background_choices (id, dashboard_id, kind, picture_id) VALUES (1, 'd1', 'picture', 1);
INSERT INTO background_choices (id, folder_id, kind, slide_seconds) VALUES (2, 'f1', 'slideshow', 30);
INSERT INTO slideshow_pictures (choice_id, position, picture_id) VALUES (2, 0, 2), (2, 1, 1);`)
	closeDB(t, staged)
	mustCarry(t, f)
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	lines := restoreReportLines(t, ns)
	all := strings.Join(lines, "\n")
	const iconUsed = `used your icon "Gone icon", whose picture HOPS couldn't find among its files, so it was removed and HOPS now ` +
		`shows its plain icon. To choose another: open the dashboard, click the pencil in the top bar, then `
	for _, want := range []string{
		// R30-6: a place names which of your icons or backgrounds it used.
		`Dashboard "Home", tab "Home": the tile "Jelly" in the folder "Apps" ` + iconUsed + `the tile's pencil, and pick an icon`,
		`Dashboard "Home", tab "Home": the tile "Sonarr" in the folder "Apps" ` + iconUsed + `the tile's pencil, and pick an icon`,
		`Dashboard "Home", tab "Home": the tab ` + strings.Replace(iconUsed, "HOPS now shows its plain icon", "the tab now has no icon", 1) + `the pencil next to the tab's name, and pick an icon`,
		`Dashboard "Home": the dashboard's background was your background "Gone bg", whose picture HOPS couldn't find among its ` +
			`files, so it was removed and the dashboard now shows what's behind it. To choose another: open the dashboard, click ` +
			`the pencil in the top bar, then Dashboard in the bar at the bottom, and choose a background`,
		`Dashboard "Home", tab "Home": the slideshow of the folder "Apps" used your background "Gone bg", whose picture HOPS ` +
			`couldn't find among its files, so it was removed and the slideshow goes on without it. To choose another: open the ` +
			`dashboard, click the pencil in the top bar, then the folder's pencil, and choose a background`,
		// R29-2: what was removed from Settings, used or not, as the upgrade says it.
		`Icons: your icon "Gone icon" had lost its picture, so it was removed, and tiles that used it now show HOPS's plain icon and anything else that did has no icon. ` +
			`To add it again: Settings › Icons, click Upload icons`,
		`Backgrounds: your background "Gone bg" had lost its picture, so it was removed, and anything that used it now shows what's ` +
			`behind it. To add it again: Settings › Backgrounds, click Upload backgrounds`,
	} {
		found := 0
		for _, l := range lines {
			if l == want {
				found++
			}
		}
		if found != 1 {
			t.Errorf("the line is there %d times, want once:\n%s\nreport:\n%s", found, want, all)
		}
	}
	// No second wording: never "edit it", never the place last.
	for _, bad := range []string{"edit it", "now shows the plain icon:", "wasn't in the backup or in HOPS's data folder"} {
		if strings.Contains(all, bad) {
			t.Errorf("a line in a second wording (%q):\n%s", bad, all)
		}
	}
	// The categories the removed icon and background were in are the admin's own: they stay (nothing lost unsaid).
	wantRows(t, db, `SELECT name FROM icon_categories ORDER BY id`, "Mine")
	wantRows(t, db, `SELECT name FROM background_categories ORDER BY id`, "Trips")
	wantRows(t, db, `SELECT count(*) FROM slideshow_pictures WHERE choice_id = 2`, "1")
}

// R29-2: an icon nothing used, removed with its missing picture, is said as the upgrade says it.
func TestARestoreSaysAnUnusedIconItRemovedInTheUpgradesWords(t *testing.T) {
	f := newCarryFiles(t)
	mustCarry(t, f)
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	// R30-5: nothing used it, so it is said under Nothing to do.
	want := `Icons: your icon "Gone icon" had lost its picture, so it was removed. Nothing used it. Nothing to do`
	r, _ := reportOf(t, ns, RestoreReportKind)
	found := false
	for _, it := range r.Items {
		if it.Words == want {
			found = true
			if it.LookAt {
				t.Errorf("an icon nothing used is under You may want to look at")
			}
		}
	}
	if !found {
		t.Errorf("report %q, want the line %q", restoreReportLines(t, ns), want)
	}
}

// R29-6: a restore folds into its report only the notices it raised; a notice HOPS had today about something else
// (an import's pictures, an upgrade's record) stays a notice of its own.
func TestARestoreFoldsInOnlyWhatItRaised(t *testing.T) {
	f := newCarryFiles(t)
	live := openFile(t, f.live, "")
	mustExec(t, live, `INSERT INTO notices (kind, subject, raised_at, count) VALUES ('pictures-removed', 'import', 75, 1),
  ('upgrade-not-recorded', NULL, 76, 1)`)
	closeDB(t, live)
	mustCarry(t, f)
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"pictures-removed", "upgrade-not-recorded"} {
		if _, n := reportOf(t, ns, k); n != 1 {
			t.Errorf("%d %s notices of their own after the restore, want 1", n, k)
		}
	}
	all := strings.Join(restoreReportLines(t, ns), "\n")
	if strings.Contains(all, "when a file was imported") {
		t.Errorf("the restore's report holds the import's notice:\n%s", all)
	}
	// What the restore did raise is still folded in: the damage the database before had.
	if !strings.Contains(all, "The database HOPS had before the restore was damaged") {
		t.Errorf("the restore's own fact isn't in its report:\n%s", all)
	}
}

// R29-13 (controller, 2026-12-08): restoring a backup shows only that restore's report; an upgrade report held in the
// backup is dropped, with its list.
func TestARestoreDropsTheBackupsUpgradeReport(t *testing.T) {
	f := newCarryFiles(t)
	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	mustExec(t, staged, `INSERT INTO notices (id, kind, subject, raised_at, count) VALUES (40, '`+upgradeNoticeKind+`', '3.2.0', 9, 1);
INSERT INTO upgrade_changes (notice_id, seq, kind, count) VALUES (40, 0, '`+ChangeLeftovers+`', 3);`)
	closeDB(t, staged)
	mustCarry(t, f)
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	wantRows(t, db, `SELECT count(*) FROM notices WHERE kind = '`+upgradeNoticeKind+`'`, "0")
	wantRows(t, db, `SELECT count(*) FROM upgrade_changes WHERE notice_id = 40`, "0")
}

// R29-10: a picture HOPS couldn't look for says what to do.
func TestAPictureHOPSCouldntLookForSaysHowToCheck(t *testing.T) {
	for _, k := range []string{ItemIconUnchecked, ItemBackgroundUnchecked} {
		w := reportItemWords()[k](NoticeItem{Kind: k, Subject: "Router"})
		if !strings.HasSuffix(w, ". To check: Settings › Database, click Check database") {
			t.Errorf("%s: %q gives no step", k, w)
		}
	}
}

// R29-10: a converted older backup's report names each picture it couldn't keep in its own lines, so the folded
// "Some pictures couldn't be kept when a backup was restored" line, which only repeats them, isn't there; the
// Removed pictures list still has them.
func TestAConvertedRestoresReportDoesntRepeatItsRemovedPictures(t *testing.T) {
	f := stageOldBackup(t)
	applied, err := ApplyRestore(context.Background(), f.stopped(), "3.2.0", unreached)
	if err != nil || !applied.Applied() {
		t.Fatalf("ApplyRestore: %+v, %v", applied, err)
	}
	wantConverted(t, f.dir)
	db := openLiveDB(t, f.dir)
	ns, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Join(restoreReportLines(t, ns), "\n")
	if strings.Contains(all, "when a backup was restored") {
		t.Errorf("the report repeats its removed pictures:\n%s", all)
	}
	if !strings.Contains(all, "couldn't find among its files") {
		t.Fatalf("the report doesn't name the picture it couldn't keep (the check would pass on anything):\n%s", all)
	}
	if _, n := reportOf(t, ns, "pictures-removed"); n != 0 {
		t.Errorf("a pictures-removed notice of its own beside the report")
	}
	rs, err := ListRemovals(context.Background(), db)
	if err != nil || len(rs) == 0 {
		t.Errorf("the Removed pictures list lost the restore's: %v, %v", rs, err)
	}
}

// Fix round 30: every place a restore can make plain off a dashboard is said in the upgrade's words for it, with a
// step: a category, a detector, a result of the latest scan.
func TestARestoresPlacesOffADashboardSayWhereAndHow(t *testing.T) {
	for kind, want := range map[string]string{
		UseIconCategory: `Icons: your icon category "Mine" used a picture HOPS couldn't keep, so it now has no icon. To choose another: `,
		UseDetector:     `Discovery: your detector "Mine" had its own picture, but HOPS couldn't keep it, so the detector now shows the plain icon. To pick another: `,
		UseScanResult: `Discovery: the result "Mine" of your latest scan used a picture HOPS couldn't keep, so it now shows the plain icon. ` +
			`To pick another: Settings › Discovery, click Edit… on "Mine", choose an icon, and click Save`,
	} {
		c := madePlain(UsePlace{Kind: kind, Name: "Mine"}, false, nil)
		if w := c.Words(); !strings.HasPrefix(w, want) || !c.LookAt() {
			t.Errorf("%s: %q (look at: %v), want it to start %q", kind, w, c.LookAt(), want)
		}
	}
}

// Review r30, R30-1: the upgrade's line about a backup's missing picture says what a restore of it now does, in the
// words Add a backup from a file uses for the same fact (tenet 12); nothing is said to show "as missing" any more.
func TestABackupsMissingPictureSaysWhatARestoreDoes(t *testing.T) {
	several := alikeAsOne([]Change{{Kind: ChangeBackupPictureGone, Old: "a.db", New: "router", At: 5},
		{Kind: ChangeBackupPictureGone, Old: "b.db", New: "router", At: 5}})
	want := `Backups: 2 of your backups from ` + BackupMomentMark + ` use the picture "router", which HOPS couldn't find. ` +
		`If you restore one of them, what used that picture goes without it (a tile shows HOPS's plain icon, anything else has no icon, and a lost background shows what's behind it), and the restore's report ` +
		`says where. Nothing to do now`
	if len(several) != 1 || several[0].Words != want {
		t.Errorf("got  %+v\nwant %q", several, want)
	}
	b, err := os.ReadFile("counted_words.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "as missing") {
		t.Errorf("counted_words.go still says a restore shows a picture \"as missing\"")
	}
}

// Review batch 2026-12-09, B-5 (tenet 12, shared not copied): what a restore does with a picture HOPS no longer has is
// written once in the package, so Add a backup from a file's warning and the report's lines can't drift apart.
func TestWhatARestoreDoesWithAMissingPictureIsWrittenOnce(t *testing.T) {
	const words = "and the restore's report says where"
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var in []string
	for _, e := range entries {
		n := e.Name()
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		for range strings.Count(string(b), `"`+words) + strings.Count(string(b), " "+words+`"`) {
			in = append(in, n)
		}
	}
	if len(in) != 1 {
		t.Errorf("the words %q are written %d times (%v), want once", words, len(in), in)
	}
}

// Review r30, R30-2: a picture from a website HOPS couldn't copy says where its old address is kept, so the reader can
// find it again; a missing file's line doesn't (Removed pictures adds nothing for it).
func TestARemovedWebsitePictureSaysWhereItsOldAddressIs(t *testing.T) {
	const where = "Its old address is on Settings › Database › Removed pictures. "
	tile := Place{Kind: KindLink, Name: "Plex", Dashboard: "Home", Tab: "Main"}
	for _, c := range []Change{
		{Kind: ChangeOutsideRemoved, Place: tile, ID: "l1", Field: "iconUrl", Old: "https://x.example.com/p.png", Reason: "unreached", ShowsNow: reasonGenericIcon},
		{Kind: ChangeListOutsideRemoved, Field: "icons", Old: "Plex", New: "https://x.example.com/p.png", Reason: "unreached"},
		{Kind: ChangeListOutsideRemoved, Field: "backgrounds", Old: "Sea", New: "https://x.example.com/s.jpg", Reason: "unreached"},
	} {
		if w := c.Words(); !strings.Contains(w, where+"To ") {
			t.Errorf("%s: %q doesn't say where the old address is, before its step", c.Kind, w)
		}
	}
	slide := Change{Kind: ChangeOutsideRemoved, Place: Place{Kind: PlaceDashboard, Dashboard: "Home", Part: PartBackground}, ID: "d1",
		Field: "images", Old: "https://x.example.com/s.jpg", Reason: "unreached", ShowsNow: reasonSlideGone}
	if w := slide.Words(); !strings.Contains(w, where+"To ") {
		t.Errorf("a slideshow's: %q", w)
	}
	missing := Change{Kind: ChangePictureMissing, Place: tile, ID: "l1", Field: "iconUrl", Old: "/icons/p.png", ShowsNow: reasonGenericIcon}
	if w := missing.Words(); strings.Contains(w, "Removed pictures") {
		t.Errorf("a missing file's line points at Removed pictures: %q", w)
	}
}

// Review r30, R30-5 and R30-6, for the upgrade (one way with the restore): an icon of yours nothing used, removed with its
// lost picture, is said under Nothing to do; a place that used one of yours names it.
func TestAnUpgradeSaysAnUnusedIconAsNothingToDoAndNamesTheIconAPlaceUsed(t *testing.T) {
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v3_showcase_export.json",
		`INSERT INTO icons (id, name, icon, category_id, color, image_url, is_preset) VALUES
  ('upload-3', 'Lost', '', 'containers', '', '/icons/lost.png', 0), ('upload-4', 'Lost two', '', 'containers', '', '/icons/lost2.png', 0)`)
	mustExec(t, in.db, `UPDATE config SET data = json_set(data, '$.dashboards[0].tabs[0].root.children[0].iconUrl', '/icons/lost2.png')`)
	in.mustUpgrade()
	ns, err := ListNotices(context.Background(), in.db)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := reportOf(t, ns, upgradeNoticeKind)
	look := map[string]bool{}
	var all []string
	for _, it := range r.Items {
		look[it.Words] = it.LookAt
		all = append(all, it.Words)
	}
	for w, wantLook := range map[string]bool{
		`Icons: your icon "Lost" had lost its picture, so it was removed. Nothing used it. Nothing to do`: false,
		`Icons: your icon "Lost two" had lost its picture, so it was removed, and tiles that used it now show HOPS's plain icon and anything else that did has no icon. ` +
			`To add it again: Settings › Icons, click Upload icons`: true,
	} {
		got, ok := look[w]
		if !ok || got != wantLook {
			t.Errorf("the line %q (there: %v, look at: %v, want %v)\nall:\n%s", w, ok, got, wantLook, strings.Join(all, "\n"))
		}
	}
	if !strings.Contains(strings.Join(all, "\n"), `used your icon "Lost two", whose picture HOPS couldn't find among its files, so `+
		`it was removed and HOPS now shows its plain icon`) {
		t.Errorf("the place doesn't name the icon it used:\n%s", strings.Join(all, "\n"))
	}
}
