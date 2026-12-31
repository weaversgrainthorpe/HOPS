package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/backupname"
)

// Phase 2.4, controller's ruling NC1: each listing line is a typed fact row, worded when shown. Every line a
// conversion makes reads back to the same words (and Details), whatever its values' types.

// roundTrip stores changes as one notice's listing and reads them back as shown.
func roundTrip(t *testing.T, db *sql.DB, changes []Change) []NoticeItem {
	t.Helper()
	ctx := context.Background()
	mustExec(t, db, `DELETE FROM notices`)
	err := inTxAs(ctx, db, noticeFailed, func(q querier) error {
		id, err := raiseListing(ctx, q, upgradeNoticeKind, "3.2.0", oldNow, changes)
		if err != nil {
			return err
		}
		// The release the lines name is the report's one fact, as the upgrade keeps it (review L1).
		from := ""
		for _, c := range changes {
			if c.Release != "" && from != "" && c.Release != from {
				t.Fatalf("lines from 2 releases, %q and %q, in one report", from, c.Release)
			}
			if c.Release != "" {
				from = c.Release
			}
		}
		if from == "" {
			return nil
		}
		return setReportFact(ctx, q, id, ItemUpgradedFrom, from)
	})
	if err != nil {
		t.Fatalf("storing %d lines: %v", len(changes), err)
	}
	return listingLines(t, db)
}

func sameLines(t *testing.T, db *sql.DB, changes []Change) {
	t.Helper()
	orig := append([]Change(nil), changes...)
	got := roundTrip(t, db, changes)
	// R3.6c (owner, 2026-12-05, "Header + order"): the lines to look at are shown first, each group in the order
	// the upgrade found them; lines that read the same are one (controller, 2026-12-06).
	where, err := readPlaceOrder(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	changes, _ = orderLines(changes, where)
	for i := range changes {
		for _, v := range []any{changes[i].Old, changes[i].New} {
			if s, ok := v.(string); ok && len([]rune(s)) > maxValueRunes {
				changes[i].Shortened = true // a cut value: its line says so
			}
		}
	}
	want := groupedLines(changes)
	if len(got) != len(want) {
		t.Fatalf("%d lines read back for %d", len(got), len(want))
	}
	for i, w := range want {
		if got[i].Words != w.Words {
			t.Errorf("line %d reads back as\n  %q\nwas\n  %q", i, got[i].Words, w.Words)
		}
		if got[i].Detail != "" {
			t.Errorf("line %d carries Details (fix round 22): %q", i, got[i].Detail)
		}
	}
	// The technical side (HOPS's log's, logListed) reads back the same from each stored fact.
	stored := storedChanges(t, db)
	if len(stored) != len(orig) {
		t.Fatalf("%d facts read back for %d", len(stored), len(orig))
	}
	for i, c := range orig {
		if stored[i].Detail() != c.Detail() {
			t.Errorf("fact %d's technical side reads back as %q, was %q", i, stored[i].Detail(), c.Detail())
		}
	}
}

// Every value type a line can hold reads back to the same words: text, whole and fractional numbers, yes/no, a
// most-per-page pair, a group, a picture kept inside the data, a long address.
func TestListingLinesReadBackTheSame(t *testing.T) {
	db := created(t)
	place := Place{Kind: KindLink, Name: "Plex", Dashboard: "Home", Tab: "Main", Folder: "Apps"}
	sameLines(t, db, []Change{
		{Kind: ChangeClamped, Place: place, ID: "l1", Field: "opacity", Old: 1.5, New: 1.0},
		{Kind: ChangeClamped, Place: place, Field: "interval", Old: 5, New: 30},
		{Kind: ChangeHidden, Place: Place{Kind: KindFolder, Name: "Apps", Dashboard: "Home", Tab: "Main"}, Field: "maxTiles",
			Reason: reasonShapeNoTab, Old: map[string]any{"cols": 2, "rows": nil}},
		{Kind: ChangeUnknownValue, Place: place, Field: "maxTiles", Old: map[string]any{"cols": 3, "rows": 4}},
		{Kind: ChangeUnknownField, Place: Place{Kind: PlaceDashboard, Dashboard: "Home"}, ID: "d1", Field: "futureKey",
			Old: map[string]any{"a": []any{1.0, 2.0}}},
		{Kind: ChangeUnknownValue, Place: place, Field: "noIcon", Old: true},
		{Kind: ChangePictureFromData, Place: place, Field: "iconUrl", Old: "data:image/png;base64,AAAA", New: "Plex"},
		{Kind: ChangeOutsideRemoved, Place: Place{Kind: PlaceTab, Dashboard: "Home", Tab: "Main", Part: PartBackground},
			Field: "value", Old: "https://pics.example.com/" + strings.Repeat("a", 2000) + ".jpg", Reason: reasonBehind},
		{Kind: ChangeLeftovers, Count: 12},
		{Kind: ChangeSettingDefault, Field: "upload.max_bytes_icon", Old: "8388608", New: "2097152"},
		{Kind: ChangeListOutsideRemoved, Field: "icons", Old: "Outside", New: "https://fail.example.com/o.png", Reason: "site-error"},
		{Kind: ChangeOldFileNotRemoved, Old: "attic/icons/x", Field: "permission denied"},
		{Kind: ChangeSpaceNotGivenBack, Reason: reasonDiskFull, Field: "database or disk is full"},
	})
	// Nothing stored is a sentence or JSON.
	if n := count(t, db, `SELECT count(*) FROM upgrade_changes WHERE old_value LIKE '{%' OR new_value LIKE '{%'
  OR old_value LIKE '[%' OR old_value LIKE 'data:%'`); n != 0 {
		t.Fatalf("%d values stored as JSON or picture data", n)
	}
	if n := count(t, db, `SELECT count(*) FROM notice_items`); n != 0 {
		t.Fatalf("%d sentences stored", n)
	}
	if n := count(t, db, `SELECT max(length(old_value)) FROM upgrade_changes`); n > maxValueRunes {
		t.Fatalf("a value of %d characters stored", n)
	}
	// The cut value is marked as cut, and its line says it was shortened.
	if n := count(t, db, `SELECT count(*) FROM upgrade_changes WHERE shortened = 1 AND old_value LIKE '%…'`); n != 1 {
		t.Fatalf("%d cut values marked", n)
	}
	// Values are kept in one canonical, language-free form: a pair as its numbers, never English words.
	wantRows(t, db, `SELECT old_kind || ' ' || old_value FROM upgrade_changes WHERE kind IN ('hidden-value', 'unknown-value')
  AND field = 'maxTiles' ORDER BY seq`, "per-page 2,-", "per-page 3,4")
	if n := count(t, db, `SELECT count(*) FROM upgrade_changes WHERE old_value LIKE '%across%' OR old_value LIKE '% on' OR
  old_value LIKE '%none%'`); n != 0 {
		t.Fatalf("%d values stored as English words", n)
	}
}

// Every line a real conversion makes (each fixture document, each released schema's old tables) reads back to
// the same words.
func TestListingLinesOfEveryConversionReadBack(t *testing.T) {
	db := created(t)
	for _, name := range convertFixtures {
		got, err := convertInto(t, created(t), rawFixture(t, name), nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Run(filepath.Base(name), func(t *testing.T) { sameLines(t, db, got.conv.Changes) })
	}
	for _, r := range releases {
		t.Run(r.file, func(t *testing.T) {
			out := mustUpgradeOld(t, oldDB(t, r.file, adminRow, `DELETE FROM users`), r.form)
			sameLines(t, db, out.Changes)
		})
	}
}

// Every reason a listing line can carry is in the one list its CHECK is made from: a reason constant missing
// from it would be refused when the upgrade writes its listing.
func TestEveryReasonIsListed(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	reasons := ChangeReasons()
	found := 0
	for _, p := range pkgs {
		for _, f := range p.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				vs, ok := n.(*ast.ValueSpec)
				if !ok {
					return true
				}
				for i, id := range vs.Names {
					if !strings.HasPrefix(id.Name, "reason") || len(id.Name) < 7 || id.Name[6] < 'A' || id.Name[6] > 'Z' || i >= len(vs.Values) {
						continue
					}
					lit, ok := vs.Values[i].(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING {
						continue
					}
					v, _ := strconv.Unquote(lit.Value)
					found++
					if !slices.Contains(reasons, v) {
						t.Errorf("%s (%q) isn't in ChangeReasons", id.Name, v)
					}
				}
				return true
			})
		}
	}
	if found < len(changeReasonKeys) {
		t.Fatalf("GUARD COULDN'T CHECK: found only %d reason constants for the %d listed", found, len(changeReasonKeys))
	}
}

// Controller, 2026-12-08 (review r28-29, R29-13; "One report, not many banners"): restoring a backup shows only that
// restore's report. The upgrade's report a backup holds (it was the admin's at that upgrade) is dropped with its list,
// and today's isn't carried either: it is about the data the restore replaced.
func TestARestoreDropsAnyUpgradeReport(t *testing.T) {
	dir := t.TempDir()
	f := newCarryFilesIn(t, dir)
	live := openFile(t, f.live, "_pragma=foreign_keys(1)")
	if err := inTxAs(context.Background(), live, noticeFailed, func(q querier) error {
		_, err := raiseListing(context.Background(), q, upgradeNoticeKind, "3.2.0", oldNow, []Change{{Kind: ChangeScansCleared}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	closeDB(t, live)
	lines := []Change{{Kind: ChangeLeftovers, Count: 3}, {Kind: ChangeSettingDefault, Field: "upload.max_bytes_icon",
		Old: "8388608", New: "2097152"}}
	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	if err := inTxAs(context.Background(), staged, noticeFailed, func(q querier) error {
		_, err := raiseListing(context.Background(), q, upgradeNoticeKind, "3.2.0", oldNow, lines)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	closeDB(t, staged)
	mustCarry(t, f)
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	if n := count(t, db, `SELECT count(*) FROM notices WHERE kind = ?`, upgradeNoticeKind); n != 0 {
		t.Fatalf("%d upgrade reports after the restore, want none", n)
	}
	// The restore's own listing only (the icon it removed, whose picture was missing).
	if n := count(t, db, `SELECT count(*) FROM upgrade_changes c JOIN notices n ON n.id = c.notice_id WHERE n.kind <> ?`,
		RestoreReportKind); n != 0 {
		t.Fatalf("%d lines of another listing came across", n)
	}
	// A backup keeps its data's notices (the scrub leaves out only notices about the install).
	if !slices.Contains(installKinds(), filesNotRemovedKind) || slices.Contains(installKinds(), upgradeNoticeKind) {
		t.Fatalf("install kinds %v", installKinds())
	}
}

// Batch-2 review W3, W4: an outside picture that couldn't be copied says why in one wording, in the lists and on
// the dashboards alike; one spelling per reason; what shows now in its own column, never in reason or new_value.
func TestOneWordingAndOneReasonList(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "")
	const lost = "https://fail.example.com/lost.png"
	execScript(t, in.db, `UPDATE icons SET image_url = '`+lost+`' WHERE id = 'upload-2'`)
	raw, err := json.Marshal(docJSON(t, `{"schemaVersion": 3, "layoutVersion": 2, "dashboards": [{"id": "d", "name": "Home",
		"path": "/home", "tabs": [{"id": "t", "name": "Main", "root": {"columns": 24, "children": [{"id": "a", "kind": "tile",
		"type": "link", "name": "Router", "url": "https://router.example.lan/", "iconUrl": "`+lost+`", "order": 0,
		"placement": {"x": 0, "y": 0, "w": 2, "h": 2}}]}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, in.db, `INSERT INTO config (id, data) VALUES (1, ?)`, string(raw))
	in.mustUpgrade()
	why := "HOPS couldn't copy it (the website answered with an error instead of the picture), so it was removed"
	if !listed(t, in.db, `Icons: your icon "Outside" was a picture from a website, and `+why+`, and tiles that used it now show HOPS's plain icon and anything else that did has no icon`) ||
		!listed(t, in.db, `used a picture from a website as its icon, and `+why+` and HOPS now shows its plain icon`) {
		t.Fatalf("%q", listing(t, in.db))
	}
	wantRows(t, in.db, `SELECT reason || ' ' || shows_now FROM upgrade_changes WHERE kind = 'outside-removed'`, "site-error generic-icon")
	reasons := ChangeReasons()
	if slices.Contains(reasons, "not-a-picture") || !slices.Contains(reasons, "not-picture") {
		t.Fatalf("two spellings of one reason: %v", reasons)
	}
	for _, r := range ShowsNowChoices {
		if n := count(t, in.db, `SELECT count(*) FROM upgrade_changes WHERE reason = ? OR new_value = ?`, r, r); n != 0 {
			t.Fatalf("what shows now (%s) stored outside its column", r)
		}
	}
}

// Batch-2 review W15: a detector with no name is listed without its old id (which only Details show), as a
// category with no name is.
func TestANamelessDetectorIsListedWithoutItsID(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow, `INSERT INTO user_detectors (id, name, icon, ports, paths, confidence) VALUES ('17', '', '', '[80]', '["/"]', 'low')`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	c := changesOf(out, ChangeEntryDropped)
	if len(c) != 1 || strings.Contains(c[0].Words(), "17") || !strings.Contains(c[0].Detail(), "17") {
		t.Fatalf("%+v: %q / %q", c, c[0].Words(), c[0].Detail())
	}
}

// Batch-2 review W6: a dashboard's own setting is named by the setting's one label (settingLabels), never a copy.
func TestDashboardOverridesUseTheSettingsLabels(t *testing.T) {
	for field, key := range dashboardOverrideKeys {
		label := settingLabels[key]
		if label == "" || whatField(field) != `its "`+label+`" setting` {
			t.Errorf("%s: %q, label %q", field, whatField(field), label)
		}
	}
	if len(dashboardOverrideKeys) != 4 {
		t.Fatalf("%d", len(dashboardOverrideKeys))
	}
}

// Batch-2 review W5: an icon category and a background category are converted by the one rule, so the same old
// icon gives the same line in both (here an address in HOPS's icons folder that isn't a picture HOPS served).
func TestOneCategoryConversion(t *testing.T) {
	testClock(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json",
		`INSERT INTO icon_categories (id, name, icon, order_num, is_preset) VALUES ('mine', 'Mine', '/icons/sub/x.png', 30, 0)`)
	in.putJSON("backgrounds.json", map[string]any{"categories": []any{map[string]any{"id": "trips", "name": "Trips",
		"icon": "/icons/sub/x.png"}}, "images": []any{}})
	in.mustUpgrade()
	var lines []string
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, `"Mine"`) || strings.Contains(l, `"Trips"`) {
			lines = append(lines, l)
		}
	}
	same := func(l, area, one, name string) string { // the list's own area, category and page aside, one line
		return strings.NewReplacer(area+": your "+one+" category "+name, "X", "Settings › "+area, "Y").Replace(l)
	}
	if len(lines) != 2 || same(lines[0], "Icons", "icon", `"Mine"`) != same(lines[1], "Backgrounds", "background", `"Trips"`) {
		t.Fatalf("one fact, two wordings: %q", lines)
	}
}

// Batch-2 review W14: the reasons the conversion names are the lists' own (RemovalReasons, BackupReasons).
func TestNamedReasonsAreTheListsOwn(t *testing.T) {
	for _, r := range []string{removalMissing, removalNotPicture, removalTooBig, removalOther, removalSiteError,
		removalUnreached, removalTimeout, removalSave} {
		if !slices.Contains(RemovalReasons, r) {
			t.Errorf("%q isn't a removed-pictures reason", r)
		}
	}
	for _, r := range []string{backupStartup, backupBeforeSave, backupByYou, backupAdded, backupBeforeRestore,
		backupBeforeReset, backupBeforeUpgrade} {
		if !slices.Contains(BackupReasons, r) {
			t.Errorf("%q isn't a backup reason", r)
		}
	}
	if !upgradeBackupName.MatchString(backupname.Prefix + "2026-11-29_00-00-00Z_" + backupname.UpgradeReason("3.2.0") + ".db.gz") {
		t.Fatal("the safety backup's own name isn't read")
	}
	if pathOf(" /icons/a.png?v=2#x ") != "/icons/a.png" || pathOf("/b.jpg#top?no") != "/b.jpg" || !isDataAddress(" DATA:image/png,x") {
		t.Fatal("the address helpers")
	}
}

// Review M1 (owner, 2026-11-21, Task 112): on the upgrade list a slideshow's pictures are "backgrounds", as the
// background screens and the save say them.
func TestUpgradeLinesSayBackgroundForASlideshow(t *testing.T) {
	place := Place{Kind: PlaceTab, Dashboard: "Home", Tab: "Main", Part: PartBackground}
	for field, want := range map[string]string{"images": "its slideshow backgrounds", "interval": "its time per background"} {
		if got := whatField(field); got != want {
			t.Errorf("%s: %q, want %q", field, got, want)
		}
		w := Change{Kind: ChangeHidden, Place: place, Field: field, Old: 1}.Words()
		if !strings.Contains(w, want) || strings.Contains(w, "picture") {
			t.Errorf("%s: %q", field, w)
		}
	}
}

// Review M1: a slideshow left empty by the upgrade says "backgrounds", in the line and in its reason's words.
func TestUpgradeLineSaysBackgroundsForAnEmptiedSlideshow(t *testing.T) {
	const want = "with none of its slideshow's backgrounds left, it now shows what's behind it"
	if got := changeReasonWords[reasonSlideshowEmpty]; got != want {
		t.Errorf("reason words: %q, want %q", got, want)
	}
	tab := Place{Kind: PlaceTab, Dashboard: "Home", Tab: "Main", Part: PartBackground}
	c := Change{Kind: ChangePictureMissing, Place: tab, ID: "t1", Field: "images", ShowsNow: reasonSlideshowEmpty, Old: "/backgrounds/a.jpg"}
	if got := showsNow(c); got != "with none of its slideshow's backgrounds left, the tab now shows what's behind it" {
		t.Errorf("shows now: %q", got)
	}
	if w := pageLine(c); !strings.Contains(w, "; with no backgrounds left in it, the tab now shows what's behind it.") {
		t.Errorf("line: %q", w)
	}
}

// Review M1 (owner, 2026-11-21, Task 112): every upgrade line about a background says "background", never "picture"
// for it; a picture file stays a picture ("a picture from a website", "wasn't a picture HOPS can use").
func TestUpgradeLinesSayBackgroundForABackground(t *testing.T) {
	for reason, want := range map[string]string{
		reasonColourNoPictures: "a colour background shows only its colour",
		reasonPictureOne:       "an image background shows just one",
		reasonSlideshowOwn:     "a slideshow shows its own backgrounds",
		reasonNotSlideshow:     "only a slideshow moves from background to background",
		reasonNoPictureChosen:  "it had no background chosen",
	} {
		if got := changeReasonWords[reason]; got != want {
			t.Errorf("%s: %q, want %q", reason, got, want)
		}
	}
	folder := Place{Kind: KindFolder, Name: "F", Dashboard: "Home", Tab: "Main"}
	for _, l := range []struct {
		c    Change
		want string
	}{
		{Change{Kind: ChangePictureMissing, Place: folder, ID: "f1", Field: "value", ShowsNow: reasonBehind},
			`the folder "F" used a background that HOPS couldn't find among its files, so it was removed and`},
		{Change{Kind: ChangePictureMissing, Place: folder, ID: "f1", Field: "images", ShowsNow: reasonSlideGone},
			`the slideshow of the folder "F" used a background that HOPS couldn't find among its files, so it was removed and`},
		{Change{Kind: ChangePictureUnusable, Place: folder, ID: "f1", Field: "value", Reason: reasonUnreadable, ShowsNow: reasonBehind},
			`the folder "F" used a background that couldn't be read, so it was removed and`},
		{Change{Kind: ChangeOutsideCopied, Place: folder, ID: "f1", Field: "value"},
			`the folder "F" used a picture from a website as its background. HOPS now keeps its own copy of that picture, ` +
				`so the folder looks the same and keeps its background even when the website is down.`},
	} {
		if w := WordsFor(l.c); !strings.Contains(w, l.want) {
			t.Errorf("%s %s: %q\nwant it to say %q", l.c.Kind, l.c.Field, w, l.want)
		}
	}
}

// Review R1: the server names the Image kind by its screen name, "an image background" (the kind button says Image).
func TestTheImageKindIsNamedAsOnScreen(t *testing.T) {
	if got := backgroundWords[BackgroundPicture]; got != "an image background" {
		t.Errorf("kind words: %q", got)
	}
	if got := ruleWords["picture_id set exactly for a picture background"]; got != "an image background needs a background chosen, and only it has one" {
		t.Errorf("rule words: %q", got)
	}
	if got := whatField("value"); got != "its image or colour" {
		t.Errorf("value words: %q", got)
	}
	tab := Place{Kind: PlaceTab, Dashboard: "Home", Tab: "Main", Part: PartBackground}
	w := Change{Kind: ChangeHidden, Place: tab, Field: "images", Reason: reasonPictureOne, Old: 1}.Words()
	if !strings.Contains(w, "(an image background shows just one)") {
		t.Errorf("line: %q", w)
	}
}
