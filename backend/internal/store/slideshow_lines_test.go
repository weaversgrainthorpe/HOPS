package store

import (
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Review review-3.6c-list-r2.md N2 (brief, list fix round 3): a slideshow's pictures that the same thing happened to are
// one line about the slideshow, with how many in the line itself, from the real converter's facts; never the singular
// sentence with "This happened N times" tacked on.

// slideshowTab upgrades the basic 3.1 fixture with its first tab's background a slideshow of images.
func slideshowTab(t *testing.T, images ...any) *oldInst {
	t.Helper()
	return upgradeWithDoc(t, func(doc configdoc.Obj) {
		tab := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)
		tab["background"] = configdoc.Obj{"type": "slideshow", "images": images}
	})
}

const slideshowWhere = `Dashboard "Home", tab "Main": the tab's slideshow `
const chooseOthers = `To choose others: open the dashboard, click the pencil in the top bar, then the pencil next to the tab's ` +
	`name, and choose a background`

func TestASlideshowsRepeatedPicturesAreOneLineSayingHowMany(t *testing.T) {
	in := slideshowTab(t,
		"/backgrounds/gone-a.jpg", "/backgrounds/gone-b.jpg",
		"https://pics.example.com/fail-a.png", "https://pics.example.com/fail-b.png",
		"https://pics.example.com/ok-a.png", "https://pics.example.com/ok-b.png",
		"/presets/old-a.jpg", "/presets/old-b.jpg",
		"", "  ")
	for _, want := range []string{
		slideshowWhere + `used 2 backgrounds that HOPS couldn't find among its files, so they were removed and the slideshow ` +
			`goes on without them. ` + chooseOthers,
		slideshowWhere + `used 2 pictures from websites, and HOPS couldn't copy them (the websites answered with errors ` +
			`instead of the pictures), so they were removed and the slideshow goes on without them. Their old addresses are on Settings › ` +
			`Database › Removed pictures. ` + chooseOthers, // review r30, R30-2
		slideshowWhere + `used 2 pictures from websites. HOPS now keeps its own copies of those pictures, so the ` +
			`slideshow looks the same and keeps them even when the websites are down. Nothing to do`,
		slideshowWhere + `had 2 built-in backgrounds that HOPS 3.2.0 doesn't have, so they were removed and the slideshow ` +
			`goes on without them. ` + chooseOthers,
		// Review 3.6c list r3, P3: what the admin sees (the old slideshow skipped a blank picture); r4, R4-10: one "it"
		// for one thing.
		slideshowWhere + `had 2 backgrounds left blank, which the slideshow already skipped, so they were removed; the ` +
			`slideshow looks as before. Nothing to do`,
	} {
		if !listed(t, in.db, want) {
			t.Errorf("not listed:\n%s\nlisting: %q", want, listing(t, in.db))
		}
	}
	for _, w := range listing(t, in.db) {
		if strings.Contains(w, "This happened") {
			t.Errorf("the last resort: %q", w)
		}
	}
}

// With none of its pictures left, the line says what the tab shows now; one picture is said as one.
func TestASlideshowWithNonePicturesLeftSaysWhatShows(t *testing.T) {
	in := slideshowTab(t, "/backgrounds/gone-a.jpg", "/backgrounds/gone-b.jpg")
	want := slideshowWhere + `used 2 backgrounds that HOPS couldn't find among its files, so they were removed; with no ` +
		`backgrounds left in it, the tab now shows what's behind it. ` + chooseOthers
	if !listed(t, in.db, want) {
		t.Errorf("not listed:\n%s\nlisting: %q", want, listing(t, in.db))
	}
	in = slideshowTab(t, "/backgrounds/gone-a.jpg", "https://pics.example.com/ok-a.png")
	want = slideshowWhere + `used a background that HOPS couldn't find among its files, so it was removed and the slideshow ` +
		`goes on without it. To choose another: open the dashboard, click the pencil in the top bar, then the pencil next ` +
		`to the tab's name, and choose a background`
	if !listed(t, in.db, want) {
		t.Errorf("not listed:\n%s\nlisting: %q", want, listing(t, in.db))
	}
}

// Backups with no time that the same thing happened to are one line, "2 of your backups", from the line's facts
// (a backup's time is its own fact, so only backups with none read alike).
func TestBackupsWithNoTimeAreCountedInOneLine(t *testing.T) {
	for _, c := range []struct {
		kind, reason, want string
	}{
		{ChangeBackupUnchecked, "", `Backups: HOPS couldn't check 2 of your backups during the upgrade, so they ` +
			`are listed as usual, not marked damaged; HOPS checks each again if you restore it. Nothing to do`},
		{ChangeBackupUnreadable, "", `Backups: 2 of your backups couldn't be read, so they are ` +
			`marked damaged and can't be restored. To delete them: on Settings › Backups, click the bin button (Delete) on each one's row`},
		{ChangeBackupTime, reasonZoneUnknown, `Backups: HOPS doesn't know which time zone this computer was in when the ` +
			`older HOPS named 2 of your backups, so Settings › Backups shows each at the time its file ` +
			`was last saved. Nothing to do`},
		{ChangeBackupPicturesUnknown, reasonNoRecord, `Backups: HOPS has no record of which pictures 2 of your backups use, ` +
			`so HOPS keeps every picture they might need while those backups are kept; this only ` +
			`takes some disk space. Nothing to do`},
	} {
		items := alikeAsOne([]Change{{Kind: c.kind, Reason: c.reason, Old: "a.db"}, {Kind: c.kind, Reason: c.reason, Old: "b.db"}})
		if len(items) != 1 || items[0].Words != c.want {
			t.Errorf("%s:\ngot  %+v\nwant %s", c.kind, items, c.want)
		}
	}
}

// Review 3.6c list r3, P3: a slideshow picture left blank says what the admin sees. The old slideshow skipped it, so
// with other pictures left the slideshow looks as before (nothing to do, not a line to look at); with none left, what's
// behind shows now (the old page showed a plain colour then), so it asks for others, as every slideshow line with none
// left does.
func TestASlideshowPictureLeftBlankSaysWhatShows(t *testing.T) {
	in := slideshowTab(t, "", "https://pics.example.com/ok-a.png")
	want := slideshowWhere + `had a background left blank, which the slideshow already skipped, so it was removed; the slideshow ` +
		`looks as before. Nothing to do`
	var found *NoticeItem
	for _, l := range listingLines(t, in.db) {
		if l.Words == want {
			found = &l
		}
	}
	if found == nil {
		t.Fatalf("not listed:\n%s\nlisting: %q", want, listing(t, in.db))
	}
	if found.LookAt {
		t.Error("a blank picture the slideshow skipped asks nothing, but is a line to look at")
	}
	in = slideshowTab(t, "", " ")
	want = slideshowWhere + `had 2 backgrounds left blank, so they were left out; with no backgrounds left in it, the tab now ` +
		`shows what's behind it. ` + chooseOthers
	if !listed(t, in.db, want) {
		t.Errorf("not listed:\n%s\nlisting: %q", want, listing(t, in.db))
	}
}

// Review 3.6c list r3, P3: single lines N5's words functions make, read from the admin's chair: a slideshow file that
// isn't a picture is "a file", never "a picture that wasn't a picture"; a folder inside HOPS's old icons folder is "a
// folder or link", never "a file that isn't a picture".
func TestSingleLinesSayWhatTheThingIs(t *testing.T) {
	for _, f := range []struct {
		c    Change
		want string
	}{
		{Change{Kind: ChangePictureUnusable, Place: tabBackground, ID: "t1", Field: "images", Reason: reasonNotAPicture, ShowsNow: reasonSlideGone},
			`Dashboard "Home", tab "Apps": the tab's slideshow used a file that wasn't a picture HOPS can use, so it was ` +
				`removed and the slideshow goes on without it.`},
		{Change{Kind: ChangeFileNotKept, Field: oldIconsDir, Old: "notes", Reason: reasonNotAFile},
			`HOPS's data folder: a folder or link in HOPS's old icons folder wasn't kept.`},
	} {
		if w := WordsFor(f.c); !strings.HasPrefix(w, f.want) {
			t.Errorf("got  %q\nwant %q…", w, f.want)
		}
	}
}
