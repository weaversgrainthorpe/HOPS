package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// R3.6c list fix round 1 (review-3.6c-list L2–L20): each line from the reader's chair (Ruling R29), on made-up facts.
// Each test was written before its words changed and failed on fbaf2bf9.

const editTile = "open the dashboard, click the pencil in the top bar, then the tile's pencil"

// L2 (controller, 2026-12-06): a line about an old file HOPS couldn't remove names the exact place Settings › Backups
// lists it (built by 3.6e, which must use this heading: OldFilesHeading).
func TestReaderLineOldFilesNameTheirPlace(t *testing.T) {
	place := `Settings › Backups lists it under "` + OldFilesHeading + `", with the bin button (Delete)`
	wantLine(t, Change{Kind: ChangeOldFileNotRemoved, Old: "icons/router.png"},
		"HOPS's data folder: HOPS couldn't delete a file in HOPS's old icons folder after the upgrade. "+
			"HOPS never uses it again. To delete it: "+place+".")
	wantLine(t, Change{Kind: ChangeCopyUnchecked, Old: "icons/router.png", Reason: reasonChangedSince},
		"HOPS's data folder: a file in HOPS's old icons folder changed after HOPS read it for the upgrade, so HOPS left it "+
			"where it was and doesn't use it. To use it: Settings › Icons, click Upload icons, and "+
			"choose it; otherwise, to delete it: "+place+".")
	wantLine(t, Change{Kind: ChangeCopyNotRemoved, Old: "pictures/.tmp-1", Reason: reasonThisStart},
		"HOPS's data folder: HOPS couldn't remove a temporary copy of a picture it made at this start, while copying in "+
			"the pictures your old data had from websites. HOPS doesn't use it and tries again each time "+
			`it starts. Nothing to do; if Settings › Backups still lists it under "`+OldFilesHeading+`" after the next `+
			"start, click the bin button (Delete) on its row there.")
	for _, c := range []Change{
		{Kind: ChangeCopyUnchecked, Old: "icons/a.png", Reason: reasonOldUnreadable},
		{Kind: ChangeCopyUnchecked, Old: "icons/a.png", Reason: reasonUnsure},
		{Kind: ChangeCopyUnchecked, Old: "attic/a.png", Reason: reasonCopyMissing},
	} {
		if w := shownLine(c); !strings.Contains(w, place) && !strings.Contains(w, `under "`+OldFilesHeading+`"`) {
			t.Errorf("%s/%s doesn't name the place: %q", c.Kind, c.Reason, w)
		}
	}
	// A backup file that isn't a backup is listed today, below the backups, as a file that isn't in the list.
	wantLine(t, Change{Kind: ChangeBackupNotRecorded, Old: "hops-backup-x.db", Reason: reasonEmptyFile},
		"Backups: a file in the backups folder is empty, so it isn't a backup. To delete it: "+
			"Settings › Backups lists it below your backups, as a file that isn't in the list, with the bin button (Delete).")
}

// L3: a built-in background in the old backgrounds list that HOPS 3.2 no longer has.
func TestReaderLineBuiltInBackgroundGone(t *testing.T) {
	c := Change{Kind: ChangeEntryDropped, Field: "backgrounds", Old: "Sunset", Reason: reasonBuiltInGone}
	wantLine(t, c, `Backgrounds: the built-in background "Sunset" is one HOPS 3.2 no longer has, so it was removed from `+
		`your backgrounds. Anything that used it has its own line in this list. Nothing to do.`)
	if c.LookAt() {
		t.Fatal("it asks nothing: its users have their own lines")
	}
}

// L5, M4: HOPS 2's settings with no HOPS 3 equivalent say the effect and HOPS 3's way: the top bar's icon-only
// Theme settings button as HOPS describes it, that the choice is this browser's, and where the style sheet still is.
func TestReaderLineV2Settings(t *testing.T) {
	const theme = "click Theme settings (the sun, moon or half-and-half button in the top bar)"
	const own = ", and click Save; each browser keeps its own choice."
	for _, tc := range []struct {
		c      Change
		want   string
		lookAt bool
	}{
		{Change{Kind: ChangeV2Setting, Field: configdoc.V2ThemeMode, Old: "light"},
			`Settings: HOPS 2's "Theme" was "light". HOPS 3 keeps the brightness in each browser instead, starting at ` +
				`Dark, so HOPS now shows dark. To go back to light in this browser: ` + theme + `, choose Light under ` +
				`Brightness mode` + own, true},
		{Change{Kind: ChangeV2Setting, Field: configdoc.V2ThemeMode, Old: "sepia"},
			`Settings: HOPS 2's "Theme" was "sepia". HOPS 3 keeps the brightness in each browser instead, starting at ` +
				`Dark, so HOPS now shows dark. To choose another in this browser: ` + theme + `, choose a Brightness mode` + own, true},
		{Change{Kind: ChangeV2Setting, Field: configdoc.V2CustomCSS, Old: "body{}", New: "3.2.0"},
			`Settings: HOPS 2's "Custom CSS" (your own style sheet) can't be used by HOPS 3, so your dashboards no longer ` +
				`use it and may look different. Your style sheet is still in the backup HOPS made before the upgrade, ` +
				`"Before the upgrade to 3.2.0" on Settings › Backups. To change the colours in this browser: ` + theme +
				`, choose a Theme preset` + own, true},
		{Change{Kind: ChangeV2Setting, Field: configdoc.V2CustomCSS, Old: "body{}"},
			`Settings: HOPS 2's "Custom CSS" (your own style sheet) can't be used by HOPS 3, so your dashboards no longer ` +
				`use it and may look different. Your style sheet is still in the backup you restored, on Settings › ` +
				`Backups. To change the colours in this browser: ` + theme + `, choose a Theme preset` + own, true},
		{Change{Kind: ChangeV2Setting, Field: configdoc.V2SearchHotkey, Old: "k"},
			`Settings: HOPS 2's "Search hotkey" was "k". HOPS 3 always opens Search with the / key, so "k" no longer ` +
				`does. Nothing to do.`, false},
		{Change{Kind: ChangeV2Setting, Field: configdoc.V2DefaultView, Old: "/media", New: "Media"},
			`Settings: HOPS 2's "Default view" made HOPS's address open the dashboard "Media". HOPS 3 opens the top ` +
				`dashboard on Settings › Dashboards instead. To change which: on Settings › Dashboards, click To the top on ` +
				`the row of "Media", then click Save.`, true},
		{Change{Kind: ChangeV2Setting, Field: configdoc.V2DefaultView, Old: "/media"},
			`Settings: HOPS 2's "Default view" made HOPS's address open "/media". HOPS 3 opens the top dashboard on ` +
				`Settings › Dashboards instead. To choose which: on Settings › Dashboards, click To the top on that ` +
				`dashboard's row, then click Save.`, true},
	} {
		wantLine(t, tc.c, tc.want)
		if tc.c.LookAt() != tc.lookAt {
			t.Errorf("%s: look at %v, want %v", tc.c.Field, tc.c.LookAt(), tc.lookAt)
		}
	}
}

// L7: never "HOPS's data folder" for a picture the reader can't look for there.
func TestReaderLineMissingPictures(t *testing.T) {
	wantLine(t, Change{Kind: ChangePictureMissing, Place: tilePlace, Field: "icon", ShowsNow: reasonGenericIcon},
		`Dashboard "Home", tab "Apps": the tile "Media server" used a picture as its icon that HOPS couldn't find among `+
			`its files, so it was removed and HOPS now shows its plain icon. To choose another: `+editTile+`, and pick an icon.`)
	wantLine(t, Change{Kind: ChangeListPictureMissing, Field: "icons", Old: "router"},
		`Icons: your icon "router" had lost its picture, so it was removed, and anything that used it now shows its plain `+
			`icon. To add it again: Settings › Icons, click Upload icons.`)
}

// L8: the reader reads the list signed in, so the sign-in lines say what HOPS did and how to sign in from now on.
func TestReaderLineSigningIn(t *testing.T) {
	const made = "so HOPS made a new one, named admin, and asked you to choose its password when you first signed in. " +
		"To sign in from now on: use the user name admin, with the password you chose."
	wantLine(t, Change{Kind: ChangeNoAdmin}, "Signing in: your old data had no admin account HOPS could keep, "+made)
	wantLine(t, Change{Kind: ChangeOldTableMissing, Field: "users"}, "Signing in: your old data had no admin account, "+made)
	wantLine(t, Change{Kind: ChangeEntryDropped, Field: "users", Old: "helper", New: "jon", Reason: reasonSecondAdmin},
		`Signing in: your old data had a second user name, "helper", but HOPS has one admin, "jon", so "helper" wasn't `+
			`kept. To sign in: use the user name "jon", with its password.`)
}

// L8: the second user's line names the admin that was kept (the first user, or the admin HOPS made).
func TestTheSecondAdminLineNamesTheAdmin(t *testing.T) {
	db := oldDB(t, "v3.1.0", `INSERT INTO users (id, username, password_hash) VALUES (1, 'jon', 'h1'), (2, 'helper', 'h2')`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	for _, c := range out.Changes {
		if c.Kind == ChangeEntryDropped && c.Reason == reasonSecondAdmin {
			if textOf(c.New) != "jon" {
				t.Fatalf("names %q", textOf(c.New))
			}
			return
		}
	}
	t.Fatal("no second-admin line")
}

// L9: what a folder made bigger pushed down is named with its kind (the approved "the folders/tiles "<a>" and "<b>"").
func TestReaderLineFolderGrownNamesWhatMoved(t *testing.T) {
	grown := func(moved ...MovedItem) Change {
		return Change{Kind: ChangeFolderGrown, Place: folderPlace, Field: "placement", Old: "8×6", New: "8×8", Moved: moved}
	}
	const lead = `Dashboard "Home", tab "Apps": the folder "Tools" was slightly too short for HOPS 3.2, so it is now a little taller, and `
	const tail = ` moved down to make room. Nothing was lost. Nothing to do, but you may want to look at the tab and tidy it.`
	wantLine(t, grown(MovedItem{Name: "Router", Kind: KindLink}, MovedItem{Name: "Printers", Kind: KindFolder}),
		lead+`the tile "Router" and the folder "Printers"`+tail)
	wantLine(t, grown(MovedItem{Name: "Router", Kind: KindLink}, MovedItem{Name: "Printer", Kind: KindLink}),
		lead+`the tiles "Router" and "Printer"`+tail)
	wantLine(t, grown(MovedItem{Name: "Shopping", Kind: KindNote}), lead+`the note "Shopping"`+tail)
}

// L9: the kind of each moved thing is kept with the list, and read back.
func TestTheMovedKindIsStored(t *testing.T) {
	ctx := t.Context()
	db := created(t)
	c := Change{Kind: ChangeFolderGrown, Place: folderPlace, Field: "placement", Old: "8×6", New: "8×8",
		Moved: []MovedItem{{ID: "l1", Name: "Router", Kind: KindLink, X: 1, Y: 9}, {ID: "g2", Name: "Printers", Kind: KindFolder, X: 4, Y: 9}}}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raiseListing(ctx, tx, upgradeNoticeKind, "3.2.0", 1700000000000, []Change{c}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	ns, err := ListNotices(ctx, db)
	if err != nil || len(ns) != 1 || len(ns[0].Items) != 1 {
		t.Fatalf("%v %+v", err, ns)
	}
	if w := ns[0].Items[0].Words; !strings.Contains(w, `the tile "Router" and the folder "Printers" moved down`) {
		t.Fatalf("%q", w)
	}
}

// The settings line (owner, 2026-12-09, "much better", replacing L10's "apart from" form): "Settings: no other
// changes. Nothing to do." when another line of the same report says a setting changed (the backups line is one: it
// says what became of Number of backups kept), otherwise "Settings: no changes. Nothing to do."
func TestReaderLineSettingsBothForms(t *testing.T) {
	wantLine(t, Change{Kind: ChangeSettingsAtDefault, Count: 23, New: 2, Old: false}, "Settings: no changes. Nothing to do.")
	wantLine(t, Change{Kind: ChangeSettingsAtDefault, Count: 23, New: 2, Old: true}, "Settings: no other changes. Nothing to do.")
	line := Change{Kind: ChangeSettingsAtDefault, Count: 23, New: 2, Old: false}
	for _, tc := range []struct {
		other Change
		want  bool
	}{
		{Change{Kind: ChangeLeftovers, Count: 2}, false},
		{Change{Kind: ChangeBackupNumber, Old: "10", New: "10"}, true},
		{Change{Kind: ChangeV2Setting, Field: configdoc.V2SearchHotkey, Old: "k"}, true},
		{Change{Kind: ChangeSettingDefault, Field: "upload.max_bytes_icon"}, true},
	} {
		got := markOtherSettingLines([]Change{line, tc.other})
		if b, _ := got[0].Old.(bool); b != tc.want {
			t.Errorf("beside %s: apart-from %v, want %v", tc.other.Kind, b, tc.want)
		}
	}
}

// L11: a number brought up to the setting's least says so, and asks nothing ("To keep fewer" can't be done).
func TestReaderLineBackupsAtTheLeast(t *testing.T) {
	const how = "Settings › Global settings › Backups › Number of backups kept, change it, and click Save."
	c := Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "1", New: "3", Release: "3.1"}
	wantLine(t, c, "Backups: HOPS keeps your newest 3 backups, plus every one you pin. Before, it kept your newest 1, "+
		"but HOPS now keeps at least 3. HOPS 3.2 sets this with one setting, where 3.1 had several. Nothing to do. To "+
		"change it: "+how)
	if c.LookAt() {
		t.Fatal("it asks nothing")
	}
	wantLine(t, Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "0", New: "3", Release: "3.1"},
		"Backups: HOPS keeps your newest 3 backups, plus every one you pin. Before, it didn't keep a set number, but "+
			"HOPS now keeps at least 3. HOPS 3.2 sets this with one setting, where 3.1 had several. Nothing to do. To "+
			"change it: "+how)
}

// L12: keeping by age has gone: when the deleting starts, and that pinned ones are kept.
func TestReaderLineBackupsByAge(t *testing.T) {
	const how = "Settings › Global settings › Backups › Number of backups kept, change it, and click Save."
	wantLine(t, Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10", Count: 30,
		Release: "3.1"},
		"Backups: HOPS keeps your newest 10 backups, plus every one you pin. Before, it also kept every backup newer "+
			"than 30 days; HOPS 3.2 doesn't keep backups by age, so a day after the upgrade it starts deleting the "+
			"older ones that aren't pinned. HOPS 3.2 sets this with one setting, where 3.1 had several. To keep a "+
			"backup: Settings › Backups, click its pin. To change it: "+how)
	// The number changed as well (brought up to the least): both said.
	wantLine(t, Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "1", New: "3", Count: 30,
		Release: "3.0"},
		"Backups: HOPS keeps your newest 3 backups, plus every one you pin. Before, it kept your newest 1 and every "+
			"backup newer than 30 days; HOPS 3.2 doesn't keep backups by age, so a day after the upgrade it starts "+
			"deleting the older ones that aren't pinned. HOPS 3.2 sets this with one setting, where 3.0 had several. To "+
			"keep a backup: Settings › Backups, click its pin. To change it: "+how)
}

// L13: "may look a little different" only for what shows; a length of time says no more than its new value.
func TestReaderLineClampedSaysLookOnlyForLooks(t *testing.T) {
	wantLine(t, Change{Kind: ChangeClamped, Place: tilePlace, Field: "timeoutSeconds", Old: 900.0, New: 300.0},
		`Dashboard "Home", tab "Apps": the tile "Media server" had its check's wait set to 15 minutes, outside what HOPS `+
			`allows, so it is now 5 minutes. To change it: `+editTile+`.`)
	wantLine(t, Change{Kind: ChangeClamped, Place: tilePlace, Field: "opacity", Old: 1.5, New: 1.0},
		`Dashboard "Home", tab "Apps": the tile "Media server" had its opacity set to 150%, outside what HOPS allows, so `+
			`it is now 100%, and may look a little different. To change it: `+editTile+`.`)
}

// L14 (controller, 2026-12-06): a line names the release the data came from; when HOPS can't tell, "your older HOPS".
func TestReaderLineNamesTheOldRelease(t *testing.T) {
	const closed = "Your dashboards: 2 folders inside other folders were closed, because HOPS 3.2 opens a folder inside a " +
		"folder in place when you click it ("
	wantLine(t, Change{Kind: ChangeInnerClosed, Count: 2, Old: "3.0"}, closed+"HOPS 3.0 showed it as its folder tile anyway). Nothing to do.")
	wantLine(t, Change{Kind: ChangeInnerClosed, Count: 2}, closed+"your older HOPS showed it as its folder tile anyway). Nothing to do.")
	shown := func(old any) Change {
		return Change{Kind: ChangeTextColourShown, Place: Place{Kind: KindFolder, Name: "Media", Dashboard: "Home", Tab: "Apps"},
			Field: "textColor", Old: old}
	}
	const folderHad = `Dashboard "Home", tab "Apps": the folder "Media" had a text colour saved that `
	const nowShown = " never showed. HOPS 3.2 shows it, so its text may look different. To check or change it: open the " +
		"dashboard, click the pencil in the top bar, then the folder's pencil, and look at Text colour."
	wantLine(t, shown("3.1"), folderHad+"HOPS 3.1"+nowShown)
	wantLine(t, shown("3.0"), folderHad+"HOPS 3.0"+nowShown)
	wantLine(t, shown(nil), folderHad+"your older HOPS"+nowShown)
	// Q2: HOPS 2's data is "your HOPS 2"; M6: a 3.2 development build's is "an earlier build of HOPS 3.2", never "HOPS 3.2
	// never used … HOPS 3.2 would use it".
	wantLine(t, Change{Kind: ChangeInnerClosed, Count: 2, Old: "2"}, closed+"your HOPS 2 showed it as its folder tile anyway). Nothing to do.")
	wantLine(t, Change{Kind: ChangeInnerClosed, Count: 2, Old: "3.2"}, closed+"an earlier build of HOPS 3.2 showed it as its folder tile anyway). Nothing to do.")
	wantLine(t, shown("3.2"), folderHad+"an earlier build of HOPS 3.2"+nowShown)
	wantLine(t, shown("2"), folderHad+"your HOPS 2"+nowShown)
}

// L14: which release old data came from: 3.1 seeds "display.signed_out_buttons" at every start, 3.0 doesn't have it;
// HOPS 2's releases can't be told apart, but its data is HOPS 2's (Q2); a 3.2 build's data is 3.2.
func TestTheOldReleaseIsToldApart(t *testing.T) {
	for _, tc := range []struct {
		release string
		form    OldForm
		want    string
	}{{"v2.2.1", OldHOPS2, "2"}, {"v3.0.1", OldHOPS3, "3.0"}, {"v3.1.0", OldHOPS3, "3.1"}, {"3.2-dev", OldHOPS32Dev, "3.2"}} {
		out := mustUpgradeOld(t, oldDB(t, tc.release, adminRow), tc.form)
		if out.Release != tc.want {
			t.Errorf("%s: release %q, want %q", tc.release, out.Release, tc.want)
		}
	}
	// No settings at all: can't tell.
	db := oldDB(t, "v3.1.0", adminRow, `DELETE FROM app_settings`)
	if out := mustUpgradeOld(t, db, OldHOPS3); out.Release != "" {
		t.Errorf("no settings: release %q", out.Release)
	}
}

// L14: a category of yours renamed for a clash carries the true release, or "(older HOPS)" when it isn't known.
func TestACategoryRenamedWhenTheReleaseIsUnknown(t *testing.T) {
	if got := releaseSuffix(""); got != " (older HOPS)" {
		t.Fatalf("%q", got)
	}
	// Q2 (controller, 2026-12-06): HOPS 2's data is HOPS 2's, though its 2.x release can't be told.
	if got := releaseSuffix("2"); got != " (HOPS 2)" {
		t.Fatalf("%q", got)
	}
	if got := releaseSuffix("3.0"); got != " 3.0" {
		t.Fatalf("%q", got)
	}
}

// L16: a line about one backup names it as Settings › Backups shows it: its time (the page puts it at the mark, with
// its seconds); the file's name stays in Details.
func TestReaderLinesNameTheBackupByItsTime(t *testing.T) {
	const at = int64(1764482400000)
	for _, tc := range []struct {
		c    Change
		want string
	}{
		{Change{Kind: ChangeBackupPictureGone, Old: "hops-backup-x.db", New: "router", At: at},
			`Backups: your backup from {backup made} uses the picture "router", which HOPS couldn't find. If you restore it, ` +
				`what used that picture shows the plain icon or background, and the restore's report says where. Nothing to do now.`},
		{Change{Kind: ChangeBackupPicturesUnknown, Old: "hops-backup-x.db", Reason: reasonNoRecord, At: at},
			`Backups: HOPS has no record of which pictures your backup from {backup made} uses, so HOPS keeps every ` +
				`picture it might need while that backup is kept; this only takes some disk space. Nothing to do.`},
		{Change{Kind: ChangeBackupUnreadable, Old: "hops-backup-x.db", At: at},
			`Backups: your backup from {backup made} couldn't be read, so it is marked damaged and ` +
				`can't be restored. To delete it: on Settings › Backups, click the bin button (Delete) on its row.`},
		{Change{Kind: ChangeBackupUnchecked, Old: "hops-backup-x.db", At: at},
			`Backups: HOPS couldn't check your backup from {backup made} during the upgrade, so it is ` +
				`listed as usual, not marked damaged; HOPS checks it again if you restore it. Nothing to do.`},
		{Change{Kind: ChangeBackupPictureUnsure, Old: "hops-backup-x.db", New: "router", Count: 2, At: at},
			`Backups: your backup from {backup made} uses the picture "router", whose version HOPS couldn't tell when it ` +
				`made the backup, so HOPS keeps both versions it has of it; this only takes some disk space. Nothing to do.`},
		{Change{Kind: ChangeBackupTime, Old: "hops-backup-x.db", Reason: reasonZoneUnknown, At: at},
			`Backups: HOPS doesn't know which time zone this computer was in when the older HOPS named one of your ` +
				`backups, so Settings › Backups shows it at the time its file was last saved, {backup made}. Nothing to do.`},
	} {
		if got := sentenceOf(tc.c.Words()); got != tc.want {
			t.Errorf("%s:\ngot  %s\nwant %s", tc.c.Kind, got, tc.want)
		}
	}
}

// L16: the backup's time is kept with the list and handed to the page with its mark.
func TestTheBackupsTimeIsStoredWithItsLine(t *testing.T) {
	ctx := t.Context()
	db := created(t)
	const at = int64(1764482400000)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raiseListing(ctx, tx, upgradeNoticeKind, "3.2.0", 1700000000000,
		[]Change{{Kind: ChangeBackupUnreadable, Old: "hops-backup-x.db", At: at, Cause: "bad"}}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	ns, err := ListNotices(ctx, db)
	if err != nil || len(ns) != 1 || len(ns[0].Items) != 1 {
		t.Fatalf("%v %+v", err, ns)
	}
	it := ns[0].Items[0]
	if it.BackupAt != at || !strings.Contains(it.Words, BackupMomentMark) || it.Detail != "" {
		t.Fatalf("%+v", it)
	}
	// The backup's file is in the line's technical side (HOPS's log), never on screen (fix round 22).
	if cs := storedChanges(t, db); len(cs) != 1 || !strings.Contains(cs[0].Detail(), "hops-backup-x.db") {
		t.Fatalf("%+v", cs)
	}
}

// L17: an icon of yours that couldn't be kept points at the lines that say where it was used.
func TestReaderLineIconNotKeptPointsAtItsUses(t *testing.T) {
	const uses = " Anything that used it now shows its plain icon, and has its own line in this list saying where it is. " +
		"Nothing to do here."
	for _, tc := range []struct {
		c    Change
		want string
	}{
		{Change{Kind: ChangeEntryDropped, Field: "icons", Old: "server", Reason: reasonBuiltInGone},
			`Icons: your changed copy of the built-in icon "server" is of one HOPS 3.2 no longer has, so it wasn't kept.` + uses},
		{Change{Kind: ChangeEntryDropped, Field: "icons", Old: "router", Reason: reasonIconUnknown},
			`Icons: your icon "router" was a copy of an icon HOPS 3.2 doesn't have, so it wasn't kept.` + uses},
	} {
		wantLine(t, tc.c, tc.want)
		if tc.c.LookAt() {
			t.Errorf("%s: asks nothing here", tc.c.Reason)
		}
	}
}

// L18: an upgrade with nothing to look at still says how much it matters (round 29: its report's lead).
func TestReaderLeadWithNoLines(t *testing.T) {
	if got := ReportWords(upgradeNoticeKind, "3.2.0", MomentMark, 0); got != "HOPS upgraded your data to 3.2.0 ({when}): nothing for you to do" {
		t.Fatalf("%q", got)
	}
}

// L20: the restore step names which backup.
func TestReaderLineNoDashboards(t *testing.T) {
	wantLine(t, Change{Kind: ChangeNoDashboards}, "Your dashboards: there were no dashboards in your old data, so HOPS "+
		"starts with none of yours. If you expected some, to restore an earlier backup: on Settings › Backups, click the "+
		"circular-arrow button (Restore) on the row of the backup you want.")
}

// Review 3.6c list r3, P8: the old backgrounds list holding one built-in HOPS 3.2 doesn't have twice (3.1's list could:
// its catalogue listed some files under several entries, and its gallery showed each address once) is one fact, so
// one line: the built-in was removed from your backgrounds, never "This happened 2 times" (the last resort).
func TestTheSameBuiltInBackgroundGoneTwiceIsOneLine(t *testing.T) {
	shortBudget(t)
	in := oldInstall(t, "v3.1.0", "configdoc/testdata/v2_basic.v31.json")
	in.putJSON("backgrounds.json", map[string]any{
		"categories": []any{},
		"images": []any{
			map[string]any{"id": "p1", "name": "Sunset", "url": "/presets/old-sunset.jpg", "source": "preset"},
			map[string]any{"id": "p2", "name": "Sunset", "url": "/presets/old-sunset.jpg", "source": "preset"},
		},
	})
	in.mustUpgrade()
	const want = `Backgrounds: the built-in background "Sunset" is one HOPS 3.2 no longer has, so it was removed from ` +
		`your backgrounds. Anything that used it has its own line in this list. Nothing to do`
	n := 0
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, `the built-in background "Sunset"`) {
			n++
			if l != want {
				t.Errorf("got  %q\nwant %q", l, want)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d lines for the one built-in: %q", n, listing(t, in.db))
	}
}
