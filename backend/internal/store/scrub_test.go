package store

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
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
	// Both directions: every table the rules empty is emptied, and only those.
	for name, r := range scrubRules {
		if (r == scrubEmpty) != slices.Contains(scrubEmptyOrder, name) {
			t.Errorf("%s: rule %q, in the emptying order %v", name, r, slices.Contains(scrubEmptyOrder, name))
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
	// helper_codes: backups hold no pairing codes (R17; controller, 2026-11-28).
	want := []string{"admin", "backup_picture_names", "backup_pictures", "backups", "db_health", "helper_codes", "picture_removals",
		"removed_picture_uses", "removed_pictures", "server_secrets", "sessions", "tile_status", "version_check"}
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
	// A row in every table the scrub empties, so a table left out of the emptying can't pass.
	mustExec(t, db, `
INSERT INTO server_secrets (name, value, created_at) VALUES ('csrf', x'01', 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Home');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('l1', 'link', 't1', 0, 0, 0, 'Plex');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'https://plex.example.com');
INSERT INTO tile_status (item_id, checked_at, outcome) VALUES ('l1', 5, 'ok');
INSERT INTO helper_codes (hash, expires_at) VALUES (x'aa', 9999999999999);`)
	for name, r := range scrubRules {
		if r == scrubEmpty && count(t, db, `SELECT count(*) FROM `+name) == 0 {
			t.Fatalf("the test has no row in %s", name)
		}
	}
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
	wantRows(t, db, `SELECT id FROM helpers`, "hlive") // paired helpers are data: kept, and rolled back by a restore
	wantRows(t, db, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
}

func TestAScrubThatCantRunSaysSo(t *testing.T) {
	for _, p := range []string{filepath.Join(t.TempDir(), "no-such-folder", "copy.db"), filepath.Join(t.TempDir(), "copy.db")} {
		if err := Scrub(context.Background(), p); err == nil {
			t.Fatalf("%s: a copy that isn't there was scrubbed", p)
		}
	}
}

func TestTheScrubWorksInAFolderWhoseNameLooksLikeAnAddress(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data?mode=memory#x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := newCarryFilesIn(t, dir)
	if err := Scrub(context.Background(), f.live); err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	entries, err := os.ReadDir(filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("a file was made beside the data folder: %v", entries)
	}
	db := openFile(t, f.live, "")
	wantRows(t, db, `SELECT count(*) FROM sessions`, "0")
}

// Task 142, kept as today (review 1, ruling 2): a file check's entries in the groups that may name a public
// site are deleted from every backup, and none of what they held is left in the file's bytes. The check is
// marked, so its page says those groups' addresses and counts aren't in it.
func TestTheScrubRemovesAddressesThatMayBePublicSites(t *testing.T) {
	f := newCarryFiles(t)
	db := openFile(t, f.live, "_pragma=foreign_keys(1)")
	mustExec(t, db, `
INSERT INTO scan (id, source, state, started_at, finished_at, run_token, file_found, file_not_read, file_nmap_other,
  file_nmap_skipped, file_nmap_unreadable, file_caddy_unreadable, file_json_unreadable, file_npm_unreadable, file_caddy_no_sites,
  file_proxy_local, file_proxy_not_paired, file_proxy_no_address, file_proxy_too_deep, file_proxy_sites, file_proxy_patterns)
  VALUES (1, 'file', 'complete', 1, 2, 9, 6, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0);
INSERT INTO scan_file_entries (position, file_group, address, reason, name, no_site_name, link, target, no_answer) VALUES
  (0, 'lookup', 'http://bank-of-someone.example.com/', 'name-blocked', NULL, NULL, NULL, NULL, NULL),
  (1, 'behind', '192.168.1.10:80', NULL, 'secretbookmark.example.org', 'nosite-private.example.org', NULL, NULL, NULL),
  (2, 'lookup', 'nowhere-site.example.net', 'lookup-failed', NULL, NULL, NULL, NULL, NULL),
  (3, 'not-read', 'too-many.example.info', 'too-many', NULL, NULL, NULL, NULL, NULL),
  (4, 'not-checked', 'http://192.168.1.20/', 'not-checked', NULL, NULL, NULL, NULL, NULL),
  (5, 'other-path', 'http://192.168.1.21/b', 'other-path', NULL, NULL, 'http://192.168.1.21/a', NULL, NULL);`)
	closeDB(t, db)
	if err := Scrub(context.Background(), f.live); err != nil {
		t.Fatal(err)
	}
	db = openFile(t, f.live, "")
	wantRows(t, db, `SELECT position || ' ' || file_group FROM scan_file_entries ORDER BY position`, "4 not-checked", "5 other-path")
	wantRows(t, db, `SELECT private_entries_left_out FROM scan`, "1")
	got, err := ReadScan(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if !got.PrivateEntriesLeftOut || got.PrivateEntriesWords == "" {
		t.Errorf("the restored check doesn't say its private groups are left out: %+v", got)
	}
	plainWords(t, got.PrivateEntriesWords)
	for _, g := range PrivateFileGroups {
		if _, known := got.FileGroupCounts[g]; known {
			t.Errorf("group %s has a count (%d) in a backup that doesn't keep it", g, got.FileGroupCounts[g])
		}
	}
	if got.FileGroupCounts["not-checked"] != 1 {
		t.Errorf("counts %v", got.FileGroupCounts)
	}
	closeDB(t, db)
	b, err := os.ReadFile(f.live)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"bank-of-someone", "secretbookmark", "nosite-private", "nowhere-site", "too-many.example"} {
		if strings.Contains(string(b), s) {
			t.Errorf("%q is still in the scrubbed file's bytes", s)
		}
	}
}

// Direction item 5b ("every table that grows has a stated rule for what is kept"): every table has its keep
// rule in a sentence, beside its scrub rule, so a table added later can't grow unseen (branch review B3).
func TestEveryTableHasItsKeepRule(t *testing.T) {
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tb := range tables {
		names[tb.Name] = true
		r, ok := keepRules[tb.Name]
		if !ok {
			t.Errorf("table %s has no keep rule: say what bounds it (one row, one per something, until deleted, a cap…)", tb.Name)
			continue
		}
		if len(strings.Fields(r)) < 3 {
			t.Errorf("table %s: keep rule %q isn't a sentence", tb.Name, r)
		}
	}
	for name := range keepRules {
		if !names[name] {
			t.Errorf("keep rule for %s, which isn't a table", name)
		}
	}
}

// An old-form copy (the old storage's scan_file_entries, whose group column is grp) loses exactly the file-check
// entries a backup never holds: the groups that may name a public site (R17; review N3 of the schema batch).
func TestOldFormScrubLeavesOutThePrivateFileEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db := openFile(t, path, "mode=rwc")
	mustExec(t, db, `CREATE TABLE scan_file_entries (scan_id TEXT NOT NULL, grp TEXT NOT NULL, seq INTEGER NOT NULL,
  address TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', PRIMARY KEY (scan_id, seq))`)
	mustExec(t, db, `INSERT INTO scan_file_entries (scan_id, grp, seq, address, reason) VALUES
  ('fc', 'public', 0, 'bank-of-someone.example.com', ''),
  ('fc', 'behind', 1, '192.168.1.10:80', ''),
  ('fc', 'lookup', 2, 'nowhere-site.example.net', 'lookup-failed'),
  ('fc', 'not-read', 3, 'too-many.example.info', 'too-many'),
  ('fc', 'not-checked', 4, 'http://192.168.1.20/', 'not-checked'),
  ('fc', 'other-path', 5, 'http://192.168.1.21/b', 'other-path')`)
	closeDB(t, db)
	if err := scrubOldForm(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	db = openFile(t, path, "")
	wantRows(t, db, `SELECT seq || ' ' || grp FROM scan_file_entries ORDER BY seq`, "4 not-checked", "5 other-path")
}
