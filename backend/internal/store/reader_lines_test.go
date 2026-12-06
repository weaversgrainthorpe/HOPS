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

// Line 1, backups: the one number is what the old settings actually kept ("what it actually had").
func TestReaderLineBackups(t *testing.T) {
	const how = "Settings › Global settings › Backups › Number of backups kept, change it, and click Save."
	// As it kept before (3.1's defaults: the newest 10).
	wantLine(t, Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10"},
		"Backups: HOPS 3.2 has one setting for how many backups it keeps, instead of three. Yours is now 10: HOPS keeps "+
			"your newest 10 backups, plus every one you pin. That is what it kept before. Nothing to do. To keep more or "+
			"fewer: "+how)
	// Brought up to today's least (3).
	wantLine(t, Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "1", New: "3"},
		"Backups: HOPS 3.2 has one setting for how many backups it keeps, instead of three. Yours is now 3: HOPS keeps "+
			"your newest 3 backups, plus every one you pin. Before, it kept your newest 1. To keep fewer: "+how)
	// Keeping by age has gone.
	wantLine(t, Change{Kind: ChangeBackupNumber, Field: settings.KeyBackupCount, Old: "10", New: "10", Count: 30},
		"Backups: HOPS 3.2 has one setting for how many backups it keeps, instead of three. Yours is now 10: HOPS keeps "+
			"your newest 10 backups, plus every one you pin. Before, it kept your newest 10 and also every backup newer "+
			"than 30 days; HOPS 3.2 doesn't keep backups by age, so older ones beyond your newest 10 will be deleted. To "+
			"keep a backup: Settings › Backups, click its pin. To keep more: "+how)
}

// Line 2, settings: one line, information only.
func TestReaderLineSettings(t *testing.T) {
	wantLine(t, Change{Kind: ChangeSettingsAtDefault, Count: 23, New: 2, Old: false},
		"Settings: nothing changed. The 23 settings you had never changed keep their values, and a later HOPS can now "+
			"improve them for you. The settings you had changed are kept as you set them. Nothing to do.")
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
		Moved: []MovedItem{{Name: "Router"}, {Name: "Printers"}}},
		`Dashboard "Home", tab "Apps": the folder "Media" was slightly too short for HOPS 3.2, so it is now a little `+
			`taller, and "Router" and "Printers" moved down to make room. Nothing was lost. Nothing to do, but you may `+
			`want to look at the tab and tidy it.`)
	wantLine(t, Change{Kind: ChangeFolderGrown, Place: p, Field: "placement", Old: "8×6", New: "8×8"},
		`Dashboard "Home", tab "Apps": the folder "Media" was slightly too short for HOPS 3.2, so it is now a little `+
			`taller. Nothing was lost. Nothing to do, but you may want to look at the tab and tidy it.`)
}

// Line 8, text colours that had no effect.
func TestReaderLineTextColours(t *testing.T) {
	wantLine(t, Change{Kind: ChangeTextColourCleared, Count: 5},
		"Folders: 5 of your folders had a text colour saved that HOPS 3.1 never used, because they have no colour of "+
			"their own. HOPS 3.2 would use it, so it was removed, and these folders look exactly as before. Nothing to do. "+
			"To give a folder's text a colour, open the folder's pencil and choose Text colour.")
}

// Line 9, a tile's picture from its website, now HOPS's own copy.
func TestReaderLineOutsideCopied(t *testing.T) {
	wantLine(t, Change{Kind: ChangeOutsideCopied, Place: Place{Kind: KindLink, Name: "Router", Dashboard: "Home", Tab: "Apps"},
		Field: "iconUrl", Old: "https://router.example.com/favicon.png", New: "favicon"},
		`Dashboard "Home", tab "Apps": the tile "Router" used a picture from its website as its icon. HOPS now keeps its `+
			`own copy of that picture, so the tile looks the same and keeps its icon even when the website is down. `+
			`Nothing to do.`)
}

// Line 10, a built-in icon from a collection HOPS no longer has.
func TestReaderLineBuiltInMissing(t *testing.T) {
	wantLine(t, Change{Kind: ChangeBuiltInMissing, Place: Place{Kind: KindFolder, Name: "Tools", Dashboard: "Home", Tab: "Apps"},
		Field: "icon", Old: "iconoir:tools", ShowsNow: reasonGenericIcon},
		`Dashboard "Home", tab "Apps": the folder "Tools" has an icon from a collection HOPS hasn't included since 3.0, `+
			`so it couldn't be shown and HOPS now shows its plain icon. To choose another: open the dashboard, click the `+
			`pencil in the top bar, then the folder's pencil, and pick an icon.`)
}

// Line 11, HOPS 2's leftovers.
func TestReaderLineLeftovers(t *testing.T) {
	wantLine(t, Change{Kind: ChangeLeftovers, Count: 12},
		"Tidy-up: 12 settings left over from HOPS 2, which HOPS 3 never used, were removed from your dashboards. "+
			"Nothing you see has changed. Nothing to do.")
}

// The notice's lead (owner, 2026-12-05, "Header + order": "yes, ok"), counts in the one number style.
func TestReaderLead(t *testing.T) {
	for _, tc := range []struct {
		lines, lookAt int
		want          string
	}{
		{11, 4, "HOPS 3.2.0 changed how it stores your data ({when}): 11 changes. 4 you may want to look at; the rest need nothing from you"},
		{6, 0, "HOPS 3.2.0 changed how it stores your data ({when}): 6 changes, none need anything from you"},
		{1234, 2, "HOPS 3.2.0 changed how it stores your data ({when}): 1,234 changes. 2 you may want to look at; the rest need nothing from you"},
	} {
		if got := UpgradeNoticeWords("3.2.0", MomentMark, tc.lines, tc.lookAt); got != tc.want {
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
	if want := "HOPS 3.2.0 changed how it stores your data ({when}): 4 changes. 2 you may want to look at; the rest need nothing from you"; n.Words != want {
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
