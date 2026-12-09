package store

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/settings"
)

// Ruling R29 (owner, 2026-12-05): the upgrade's list is written from the reader's side. The owner read the list on
// a copy of his own data line by line and approved each line's words (design answers, "R3.6c upgrade-list review").
// One test per approved line: the sentence, as the page shows it, on made-up facts.

// shownLine is a line as the page shows it: a capital first and a full stop last (api's sentence).
func shownLine(c Change) string { return sentenceOf(c.Words()) }

func wantLine(t *testing.T, c Change, want string) {
	t.Helper()
	if got := shownLine(c); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// Line 1, backups: the one number is what the old settings actually kept ("what it actually had"), said first; the
// release named where the code works it out (owner "yes", 2026-12-09: "says it used to be 3, its now 10, then 10 is what
// it was before??").
func TestReaderLineBackups(t *testing.T) {
	const how = "Settings › Global settings › Backups › Number of backups kept, change it, and click Save."
	// As it kept before (3.1's defaults: the newest 10): the owner's approved words, word for word.
	wantLine(t, Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10", Release: "3.1"},
		"Backups: HOPS keeps your newest 10 backups, plus every one you pin, as before. HOPS 3.2 sets this with one "+
			"setting, where 3.1 had several. Nothing to do. To change it: "+how)
	// The release the old data came from, as the code works it out.
	wantLine(t, Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "25", New: "25", Release: "3.0"},
		"Backups: HOPS keeps your newest 25 backups, plus every one you pin, as before. HOPS 3.2 sets this with one "+
			"setting, where 3.0 had several. Nothing to do. To change it: "+how)
	// HOPS couldn't tell the release.
	wantLine(t, Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10"},
		"Backups: HOPS keeps your newest 10 backups, plus every one you pin, as before. HOPS 3.2 sets this with one "+
			"setting, where your older HOPS had several. Nothing to do. To change it: "+how)
	// Brought up to today's least, kept by age, capped, unreadable: TestReaderLineBackupsAtTheLeast,
	// TestReaderLineBackupsByAge, TestReaderLineBackupsAtTheMost, TestReaderLineBackupsUnreadable.
}

// The old "Always keep the newest" couldn't be read: the number first, then that it may not be what the admin had.
func TestReaderLineBackupsUnreadable(t *testing.T) {
	c := Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10", Reason: reasonUnreadable,
		Release: "3.1"}
	wantLine(t, c, "Backups: HOPS keeps your newest 10 backups, plus every one you pin. HOPS couldn't read how many 3.1 "+
		"kept, so check this is the number you want. HOPS 3.2 sets this with one setting, where 3.1 had several. To "+
		"change it: Settings › Global settings › Backups › Number of backups kept, change it, and click Save.")
	if !c.LookAt() {
		t.Fatal("it asks the admin to check")
	}
}

// More than the setting's most (never from released data: 3.0 and 3.1 kept at most 100 by number): the number first,
// that older ones go, and how to keep one; never "To keep more", which can't be done.
func TestReaderLineBackupsAtTheMost(t *testing.T) {
	wantLine(t, Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "5000", New: "1000", Release: "3.1"},
		"Backups: HOPS keeps your newest 1,000 backups, plus every one you pin. Before, it kept your newest 5,000, but "+
			"HOPS now keeps at most 1,000, so a day after the upgrade it starts deleting the older ones that aren't "+
			"pinned. HOPS 3.2 sets this with one setting, where 3.1 had several. To keep an older backup: Settings › "+
			"Backups, click its pin. To change it: Settings › Global settings › Backups › Number of backups kept, "+
			"change it, and click Save.")
}

// Line 2, settings: one line, information only (owner, 2026-12-09, "much better": the defaults and changed-by-you
// sentences go).
func TestReaderLineSettings(t *testing.T) {
	wantLine(t, Change{Kind: ChangeSettingsAtDefault, Count: 23, New: 2, Old: false}, "Settings: no changes. Nothing to do.")
}

// Line 3, a detector's own picture, kept; and the fallback when it can't be.
func TestReaderLineDetectorPicture(t *testing.T) {
	wantLine(t, Change{Kind: ChangeListPictureFromData, Field: "detectors", Old: "Door camera", New: "Door camera"},
		`Discovery: your detector "Door camera" had its own picture. It is now in your uploaded icons (Settings › Icons), `+
			`and the detector still uses it. Nothing to do.`)
	wantLine(t, Change{Kind: ChangePictureUseLost, Field: "detectors", Old: "Door camera", Reason: reasonUnreadable},
		`Discovery: your detector "Door camera" had its own picture, but HOPS couldn't keep it, so the detector now shows `+
			`the plain icon. To pick another: Settings › Discovery › Detectors, click Edit… on "Door camera", choose an `+
			`icon, and click Save.`)
}

// Line 4, scans cleared.
func TestReaderLineScans(t *testing.T) {
	wantLine(t, Change{Kind: ChangeScansCleared, Count: 4},
		"Discovery: the results of your 4 earlier scans were cleared, because HOPS 3.2 keeps scans differently. Your "+
			"detectors, and the tiles you added from scans, are unchanged. To see what's on your network again: Settings › "+
			"Discovery, click New scan.")
}

// Line 5, signed out once.
func TestReaderLineSignedOut(t *testing.T) {
	wantLine(t, Change{Kind: ChangeNotCarried, Field: "sessions", Count: 3},
		"Signing in: the upgrade signed everyone out once, which is why you had to sign in again. Your password is "+
			"unchanged. Any other browser or phone that was signed in to HOPS will ask you to sign in again too. Nothing "+
			"else to do.")
}

// Line 7, a folder made a little bigger, and what moved.
func TestReaderLineFolderGrown(t *testing.T) {
	p := Place{Kind: KindFolder, Name: "Media", Dashboard: "Home", Tab: "Apps"}
	wantLine(t, Change{Kind: ChangeFolderGrown, Place: p, Field: "placement", Old: "8×6", New: "8×8",
		Moved: []MovedItem{{Name: "Router", Kind: KindLink}, {Name: "Printers", Kind: KindFolder}}},
		`Dashboard "Home", tab "Apps": the folder "Media" was slightly too short for HOPS 3.2, so it is now a little `+
			`taller, and the tile "Router" and the folder "Printers" moved down to make room. Nothing was lost. Nothing to do, but you may `+
			`want to look at the tab and tidy it.`)
	wantLine(t, Change{Kind: ChangeFolderGrown, Place: p, Field: "placement", Old: "8×6", New: "8×8"},
		`Dashboard "Home", tab "Apps": the folder "Media" was slightly too short for HOPS 3.2, so it is now a little `+
			`taller. Nothing was lost. Nothing to do, but you may want to look at the tab and tidy it.`)
}

// Line 8, a folder's text colour 3.1 never showed, kept so 3.2 shows it (owner, 2026-12-09, "Folder text colour
// kept"): one line per folder, at its place.
func TestReaderLineTextColours(t *testing.T) {
	wantLine(t, Change{Kind: ChangeTextColourShown, Place: Place{Kind: KindFolder, Name: "Media", Dashboard: "Home", Tab: "Apps"},
		Field: "textColor", Old: "3.1"}, // the owner's data: 3.1 (review L14)
		`Dashboard "Home", tab "Apps": the folder "Media" had a text colour saved that HOPS 3.1 never showed. HOPS 3.2 `+
			`shows it, so its text may look different. To check or change it: open the dashboard, click the pencil in the `+
			`top bar, then the folder's pencil, and look at Text colour.`)
}

// Line 9, a tile's picture from its website, now HOPS's own copy.
func TestReaderLineOutsideCopied(t *testing.T) {
	wantLine(t, Change{Kind: ChangeOutsideCopied, Place: Place{Kind: KindLink, Name: "Router", Dashboard: "Home", Tab: "Apps"},
		Field: "iconUrl", Old: "https://router.example.com/favicon.png", New: "favicon"},
		`Dashboard "Home", tab "Apps": the tile "Router" used a picture from its website as its icon. HOPS now keeps its `+
			`own copy of that picture, so the tile looks the same and keeps its icon even when the website is down. `+
			`Nothing to do.`)
}

// Line 10, an icon from a set HOPS doesn't include. Task R3.6c-IC (owner, 2026-12-09): the line says the true reason,
// that the older HOPS fetched it from the internet (3.0 and 3.1 drew any Iconify set that way), which HOPS never
// does now; never "hasn't included since 3.0". The release is named when HOPS can tell it.
func TestReaderLineBuiltInMissing(t *testing.T) {
	folder := Place{Kind: KindFolder, Name: "Tools", Dashboard: "Home", Tab: "Apps"}
	const step = `To choose another: open the dashboard, click the pencil in the top bar, then the folder's pencil, and pick an icon.`
	wantLine(t, Change{Kind: ChangeBuiltInMissing, Place: folder, Field: "icon", Old: "logos:docker", New: "3.1",
		ShowsNow: reasonGenericIcon},
		`Dashboard "Home", tab "Apps": the folder "Tools" used an icon that HOPS 3.1 fetched from the internet, which `+
			`HOPS never does now, so it shows its plain icon. `+step)
	wantLine(t, Change{Kind: ChangeBuiltInMissing, Place: folder, Field: "icon", Old: "logos:docker", ShowsNow: reasonGenericIcon},
		`Dashboard "Home", tab "Apps": the folder "Tools" used an icon that your older HOPS fetched from the internet, `+
			`which HOPS never does now, so it shows its plain icon. `+step)
}

// Line 11, HOPS 2's leftovers.
func TestReaderLineLeftovers(t *testing.T) {
	wantLine(t, Change{Kind: ChangeLeftovers, Count: 12},
		"Tidy-up: 12 settings left over from HOPS 2, which HOPS 3 never used, were removed from your dashboards. "+
			"Nothing you see has changed. Nothing to do.")
}

// The notice's lead (round 29, the report's one line: the brief's "HOPS upgraded your data to 3.2.0 (7 Dec 2026,
// 17:53): 3 things to look at."), counts in the one number style.
func TestReaderLead(t *testing.T) {
	for _, tc := range []struct {
		lookAt int
		want   string
	}{
		{4, "HOPS upgraded your data to 3.2.0 ({when}): 4 things to look at"},
		{0, "HOPS upgraded your data to 3.2.0 ({when}): nothing for you to do"},
		{1234, "HOPS upgraded your data to 3.2.0 ({when}): 1,234 things to look at"},
	} {
		if got := ReportWords(upgradeNoticeKind, "3.2.0", MomentMark, tc.lookAt); got != tc.want {
			t.Errorf("got  %q\nwant %q", got, tc.want)
		}
	}
}

// The lines to look at come first, then the ones that need nothing; the lead counts them.
func TestReaderOrderLookAtFirst(t *testing.T) {
	ctx := context.Background()
	db := created(t)
	cs := []Change{
		{Kind: ChangeLeftovers, Count: 2},
		{Kind: ChangeScansCleared, Count: 1},
		{Kind: ChangeNotCarried, Field: "sessions", Count: 1},
		{Kind: ChangeFolderGrown, Place: Place{Kind: KindFolder, Name: "Media", Dashboard: "Home", Tab: "Apps"}, Old: "8×6", New: "8×8"},
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raiseListing(ctx, tx, upgradeNoticeKind, "3.2.0", 1700000000000, cs); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	ns, err := ListNotices(ctx, db)
	if err != nil || len(ns) != 1 {
		t.Fatalf("%v %d", err, len(ns))
	}
	n := ns[0]
	var first []string
	for _, it := range n.Items {
		first = append(first, strings.SplitN(it.Words, ":", 2)[0])
	}
	if got := strings.Join(first, " | "); got != `Discovery | Dashboard "Home", tab "Apps" | Tidy-up | Signing in` {
		t.Fatalf("order: %s", got)
	}
	// Round 29: the upgrade's one report says how many things are to look at.
	if want := "HOPS upgraded your data to 3.2.0 ({when}): 2 things to look at"; n.Words != want {
		t.Fatalf("lead %q", n.Words)
	}
}

// icoFixture is a made-up 2×2 picture as a Windows icon (32 bits a pixel, a bitmap inside, as the owner's
// detector had), the form a browser's page icon often has.
func icoFixture() []byte {
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	w(uint16(0))
	w(uint16(1))
	w(uint16(1))                 // one picture
	const dib = 40 + 2*2*4 + 2*4 // header, pixels, mask rows (4 bytes each)
	w([]uint8{2, 2, 0, 0})
	w(uint16(1))
	w(uint16(32))
	w(uint32(dib))
	w(uint32(6 + 16))
	w(uint32(40))
	w(int32(2))
	w(int32(4)) // twice the height: picture and mask
	w(uint16(1))
	w(uint16(32))
	w(uint32(0))
	w(uint32(0))
	w(int32(0))
	w(int32(0))
	w(uint32(0))
	w(uint32(0))
	for range 4 {
		w([]uint8{0x20, 0x40, 0xc0, 0xff}) // blue, green, red, alpha
	}
	w(make([]byte, 8))
	return b.Bytes()
}

// Item 5 (owner, 2026-12-05, line 3: "ok"): an old detector of yours whose icon is a picture kept inside the data
// (a data: address, here a Windows icon) keeps it: it is added to your uploaded icons and the detector points at
// it. One that can't be read shows the plain icon, with the approved fallback line.
func TestDetectorsOwnPictureIsKept(t *testing.T) {
	good := "data:image/x-icon;base64," + base64.StdEncoding.EncodeToString(icoFixture())
	db := oldDB(t, "v3.1.0", adminRow,
		`INSERT INTO user_detectors (id, name, icon, ports, paths, confidence) VALUES ('user/a', 'Door camera', '`+good+`', '[80]', '["/"]', 'low')`,
		`INSERT INTO user_detectors (id, name, icon, ports, paths, confidence) VALUES ('user/b', 'Garden lights', 'data:image/x-icon;base64,AAAA', '[81]', '["/"]', 'low')`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	for _, c := range out.Changes {
		if c.Kind == ChangeEntryFixed && c.Reason == reasonIconUnknown {
			t.Fatalf("the picture is handed on, never called an unknown icon: %s", c.Words())
		}
	}
	df := newOldFolder(t).read()
	run, err := convertFolderIn(t, db, df, out, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantRows(t, db, `SELECT d.name || ' ' || i.name || ' ' || coalesce(c.name, c.builtin_key) FROM detectors d
  JOIN icons i ON i.id = d.icon_id JOIN icon_categories c ON c.id = i.category_id`, "Door camera Door camera uploads")
	wantRows(t, db, `SELECT coalesce(icon_id, 0) FROM detectors WHERE name = 'Garden lights'`, "0")
	var sha string
	if err := db.QueryRow(`SELECT i.picture_sha256 FROM detectors d JOIN icons i ON i.id = d.icon_id`).Scan(&sha); err != nil {
		t.Fatal(err)
	}
	pic, err := os.ReadFile(filepath.Join(run.pics.Dir(), sha+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if img, err := png.Decode(bytes.NewReader(pic)); err != nil || img.Bounds().Dx() != 2 {
		t.Fatalf("the kept picture is a PNG of the icon: %v", err)
	}
	if w := run.words(ChangeListPictureFromData); w != `Discovery: your detector "Door camera" had its own picture. It is now in your uploaded icons (Settings › Icons), and the detector still uses it. Nothing to do` {
		t.Fatalf("%q", w)
	}
	if w := run.words(ChangePictureUseLost); !strings.HasPrefix(w, `Discovery: your detector "Garden lights" had its own picture, but HOPS couldn't keep it`) {
		t.Fatalf("%q", w)
	}
}
