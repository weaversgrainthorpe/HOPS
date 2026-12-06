package store

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// W7 (owner, 2026-11-30): an unreadable old moment is the upgrade's time, in every place but one: a secret key's, a
// detector's and a one-time record's each become the upgrade's time, said, and never a file's date.
func TestUnreadableOldMomentIsTheUpgradesTime(t *testing.T) {
	db := oldDB(t, "v3.1.0", adminRow,
		`INSERT INTO server_secrets (name, value, created_at) VALUES ('other', x'03', 'not a date')`,
		`INSERT INTO user_detectors (id, name, ports, confidence, created_at, updated_at)
VALUES ('user/x', 'Mine', '[80]', 'low', 'not a date', 'nor this')`,
		`INSERT INTO settings_once (id, detail, applied_at) VALUES ('upload-defaults-v3', '[]', 'never')`)
	out := mustUpgradeOld(t, db, OldHOPS3)
	now := strconv.FormatInt(oldNow, 10)
	wantRows(t, db, `SELECT created_at FROM server_secrets WHERE name = 'other'`, now)
	wantRows(t, db, `SELECT created_at || ' ' || updated_at FROM detectors WHERE builtin_key IS NULL`, now+" "+now)
	wantRows(t, db, `SELECT done_at FROM once_done WHERE name = 'upload-defaults-v3'`, now)
	var got []string
	for _, c := range changesOf(out, ChangeEntryFixed) {
		if c.Reason == reasonDateUnreadable {
			got = append(got, c.Words())
		}
	}
	want := []string{
		`Signing in: the date of one of HOPS's own security keys couldn't be read, so it now shows the date of the upgrade. Nothing to do`,
		`Discovery: the date of the detector "Mine" couldn't be read, so it now shows the date of the upgrade. Nothing to do`,
		`Discovery: the date of the detector "Mine" couldn't be read, so it now shows the date of the upgrade. Nothing to do`,
		`Settings: the date of the record of HOPS's one-time change to the upload size limits couldn't be read, so it now shows the date of the upgrade. Nothing to do`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// W7, the named exception (owner, 2026-11-30: "File's saved date (Recommended)"): an old backup whose time can't
// be read from its name goes by its file's saved date, and the listing says so, in both cases: a name with no time
// HOPS can read, and a time in a zone HOPS doesn't know.
func TestOldBackupTimeIsTheFilesSavedDate(t *testing.T) {
	for _, tc := range []struct {
		name, zone, want string
	}{
		{"hops-backup-odd.db", "Europe/London",
			`Backups: HOPS couldn't read the time in the name of one of your backups, so Settings › ` +
				`Backups shows it at the time its file was last saved, {backup made}. Nothing to do`},
		{"hops-backup-2026-01-02_03-04-05_startup.db", "",
			`Backups: HOPS doesn't know which time zone this computer was in when the older HOPS named one of your ` +
				`backups, so Settings › Backups shows it at the time its file was last saved, {backup made}. Nothing to do`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			zoneForTest = func() string { return tc.zone }
			t.Cleanup(func() { zoneForTest = nil })
			o := newOldFolder(t)
			o.put("backups/"+tc.name, []byte("SQLite format 3\x00"))
			when := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
			if err := os.Chtimes(filepath.Join(o.dir, "backups", tc.name), when, when); err != nil {
				t.Fatal(err)
			}
			run := mustConvertFolder(t, o.read(), nil, nil, nil, nil)
			wantRows(t, run.db, `SELECT made_at FROM backups`, "1770091506000")
			if w := run.words(ChangeBackupTime); w != tc.want {
				t.Fatalf("got  %q\nwant %q", w, tc.want)
			}
		})
	}
}

// W7: the rule is written in one place. A file's saved date is read for a moment only in old_moments.go, and the
// upgrade's time for an unreadable moment is given only there.
func TestUnreadableMomentRuleInOnePlace(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("couldn't list the store's files: %v", err)
	}
	modTime := regexp.MustCompile(`\.ModTime\(\)`)
	var read int
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		read++
		if modTime.Match(b) && f != "old_moments.go" {
			t.Errorf("%s reads a file's saved date; only old_moments.go may (W7)", f)
		}
	}
	src, err := os.ReadFile("old_moments.go")
	if err != nil {
		t.Fatalf("old_moments.go: %v", err)
	}
	if !strings.Contains(string(src), "owner, 2026-11-30") {
		t.Error("old_moments.go doesn't cite the owner's ruling (2026-11-30)")
	}
	if read < 20 {
		t.Fatalf("read only %d files", read)
	}
}

// R29 (owner, 2026-12-05): the converter's picture lines never name a file, an address or a folder path; the line
// says what happened to the reader's tile, and the raw address is in Details only.
func TestConvertPictureLinesNameTheOldFile(t *testing.T) {
	items := link("c", "0", `"iconUrl": "/icons/gone.png"`) + ", " +
		link("e", "4", `"iconUrl": "/icons/notes.txt"`) + ", " +
		link("g", "8", `"iconUrl": "/icons/0000000000000001.svg?v=2"`)
	doc := doc3(t, items, `"background": {"type": "image", "value": "/backgrounds/gone.jpg"}`)
	got := mustConvert(t, doc, func(p *dirPictures) {
		p.put(t, "/icons/notes.txt", []byte("not a picture"))
		for _, gone := range []string{"/icons/gone.png", "/icons/0000000000000001.svg?v=2", "/backgrounds/gone.jpg"} {
			if err := os.Remove(p.file(gone)); err != nil {
				t.Fatal(err)
			}
		}
	})
	const plain = ", so it was removed and HOPS now shows its plain icon. To choose another: open the dashboard, click " +
		"the pencil in the top bar, then the tile's pencil, and pick an icon"
	for id, want := range map[string]string{
		"c": `the tile "C" used a picture as its icon that HOPS couldn't find among its files` + plain,
		"e": `the tile "E" used a picture as its icon that wasn't a picture HOPS can use` + plain,
		"g": `the tile "G" used a picture as its icon that HOPS couldn't find among its files` + plain,
	} {
		c := changeOf(t, got, id, "iconUrl")
		if w := c.Words(); !strings.HasSuffix(w, want) || strings.Contains(w, "/icons/") || strings.Contains(w, ".png") ||
			strings.Contains(w, ".txt") || strings.Contains(w, ".svg") {
			t.Errorf("%s: %q, want it to end %q", id, w, want)
		}
		if !strings.Contains(c.Detail(), "/icons/") {
			t.Errorf("%s: Details %q don't hold the address", id, c.Detail())
		}
	}
	var bg string
	for _, c := range got.conv.Changes {
		if c.Kind == ChangePictureMissing && strings.Contains(textOf(c.Old), "/backgrounds/") {
			bg = c.Words()
		}
	}
	// Review 3.6c list r5, R5-3: the dashboard's background picture, and the dashboard (never a second "it") shows what's behind.
	if bg != `Dashboard "Home": the dashboard's background picture was one HOPS couldn't find among its files, `+
		`so it was removed and the dashboard now shows what's behind it. To choose another: open the dashboard, click the pencil in `+
		`the top bar, then Dashboard in the bar at the bottom, and choose a background` {
		t.Errorf("background: %q", bg)
	}
}

// One wording for an old file, in the converter's lines and the upgrade's alike, never its name (R29: Details name it).
func TestOldFileWordsShared(t *testing.T) {
	for rel, want := range map[string]string{
		"icons/a.png":       `a file in HOPS's old icons folder`,
		"backgrounds/b.jpg": `a file in HOPS's old backgrounds folder`,
		"icons":             `HOPS's old icons folder`,
	} {
		if got := oldFileWords(rel); got != want {
			t.Errorf("oldFileWords(%q) = %q, want %q", rel, got, want)
		}
	}
}
