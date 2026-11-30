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
		`HOPS's secret key "other": its date couldn't be read, so it is the date of the upgrade`,
		`The detector "Mine": its date couldn't be read, so it is the date of the upgrade`,
		`The detector "Mine": its date couldn't be read, so it is the date of the upgrade`,
		`The record of HOPS's one-time change to the upload size limits: its date couldn't be read, so it is the date of the upgrade`,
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
			`HOPS couldn't read a time in the name of the backup "hops-backup-odd.db", so it goes by the file's saved date`},
		{"hops-backup-2026-01-02_03-04-05_startup.db", "",
			`HOPS doesn't know which time zone this computer was in when the older HOPS named the backup ` +
				`"hops-backup-2026-01-02_03-04-05_startup.db", so it goes by the file's saved date`},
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

// The converter's picture lines name a file of the old data folder as the admin knows it, with the one wording the
// upgrade's file lines use (oldFileWords, tenet 12); the raw address is in Details only.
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
	for id, want := range map[string]string{
		"c": `its icon (the file "gone.png" in HOPS's old icons folder) wasn't there, so it was removed; it now shows HOPS's generic icon`,
		"e": `its icon (the file "notes.txt" in HOPS's old icons folder) isn't a picture HOPS can use, so it was removed; it now shows HOPS's generic icon`,
		"g": `its icon (the file "0000000000000001.svg" in HOPS's old icons folder) wasn't there, so it was removed; it now shows HOPS's generic icon`,
	} {
		c := changeOf(t, got, id, "iconUrl")
		if w := c.Words(); !strings.HasSuffix(w, want) || strings.Contains(w, "/icons/") {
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
	if bg != `The background of the dashboard "Home": its background picture (the file "gone.jpg" in HOPS's old backgrounds folder) wasn't there, so it was removed; it now shows what's behind it` {
		t.Errorf("background: %q", bg)
	}
}

// One wording for an old file, in the converter's lines and the upgrade's alike.
func TestOldFileWordsShared(t *testing.T) {
	for rel, want := range map[string]string{
		"icons/a.png":       `the file "a.png" in HOPS's old icons folder`,
		"backgrounds/b.jpg": `the file "b.jpg" in HOPS's old backgrounds folder`,
	} {
		if got := oldFileWords(rel); got != want {
			t.Errorf("oldFileWords(%q) = %q, want %q", rel, got, want)
		}
	}
	for addr, want := range map[string]string{
		"/icons/a.png":           ` (the file "a.png" in HOPS's old icons folder)`,
		"/backgrounds/b.jpg?x=1": ` (the file "b.jpg" in HOPS's old backgrounds folder)`,
		"https://example.com/c":  ` (https://example.com/c)`,
		"/icons/sub/d.png":       ` (/icons/sub/d.png)`,
		"data:image/png;base64,": ``,
	} {
		if got := refInBrackets(addr); got != want {
			t.Errorf("refInBrackets(%q) = %q, want %q", addr, got, want)
		}
	}
}
