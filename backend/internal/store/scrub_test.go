package store

import (
	"context"
	"path/filepath"
	"slices"
	"sort"
	"testing"
)

// The scrub's new list (design §4.5; R17; decision 10; plan phase 1.6): what a backup never holds.

func TestEveryTableHasItsScrubRule(t *testing.T) {
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tb := range tables {
		names = append(names, tb.Name)
		if _, ok := scrubRules[tb.Name]; !ok {
			t.Errorf("table %s has no scrub rule: say whether a backup keeps it, empties it or keeps part", tb.Name)
		}
	}
	for name := range scrubRules {
		if !slices.Contains(names, name) {
			t.Errorf("scrub rule for %s, which isn't a table", name)
		}
	}
	// The list the plan names, by hand: sign-ins, secrets, the admin row, status results, carried tables.
	var emptied []string
	for name, r := range scrubRules {
		if r == scrubEmpty {
			emptied = append(emptied, name)
		}
	}
	sort.Strings(emptied)
	want := []string{"admin", "backup_pictures", "backups", "db_health", "picture_removals", "removed_picture_uses",
		"removed_pictures", "server_secrets", "sessions", "tile_status", "version_check"}
	if !slices.Equal(emptied, want) {
		t.Errorf("emptied %v\nwant    %v", emptied, want)
	}
	if scrubRules["notices"] != scrubInstallNotices || scrubRules["picture_files"] != scrubUsedPictures {
		t.Errorf("notices %q, picture_files %q", scrubRules["notices"], scrubRules["picture_files"])
	}
}

func TestTheScrubLeavesOutWhatABackupNeverHolds(t *testing.T) {
	f := newCarryFiles(t)
	// The live file stands for the copy a backup is made from: it holds every kind of row.
	db := openFile(t, f.live, "_pragma=foreign_keys(1)")
	mustExec(t, db, `
INSERT INTO server_secrets (name, value, created_at) VALUES ('csrf', x'01', 1)`)
	closeDB(t, db)
	if err := Scrub(context.Background(), f.live); err != nil {
		t.Fatal(err)
	}
	db = openFile(t, f.live, "_pragma=foreign_keys(1)")
	for name, r := range scrubRules {
		if r == scrubEmpty {
			wantRows(t, db, `SELECT count(*) FROM `+name, "0")
		}
	}
	// Notices: the install kinds go; data notices and unknown kinds stay (never dropped).
	wantRows(t, db, `SELECT kind FROM notices ORDER BY kind`, "from-the-future", "older-unknown", "sample-added")
	// Pictures: only those the backup's own data uses (its icons need them).
	wantRows(t, db, `SELECT sha256 FROM picture_files`, sha1)
	wantRows(t, db, `SELECT name FROM icons`, "Live icon")
	wantRows(t, db, `SELECT id FROM dashboards ORDER BY id`, "d1", "d9")
	wantRows(t, db, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
}

func TestAScrubThatCantRunSaysSo(t *testing.T) {
	for _, p := range []string{filepath.Join(t.TempDir(), "no-such-folder", "copy.db"), filepath.Join(t.TempDir(), "copy.db")} {
		if err := Scrub(context.Background(), p); err == nil {
			t.Fatalf("%s: a copy that isn't there was scrubbed", p)
		}
	}
}
