package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The carry step (design §4.5 step 2b; plan phase 1.6): at the start after a restore was staged, before the
// swap, working only on the staged file, reading the live one read-only. Owner (decision 10): carried — the
// backups list, pins, health, removed-pictures lists, install notices, the version check; rolled back with the
// data — everything else (paired helpers too); left out — the status results. Owner (Q2, 2026-11-28): "Restore
// anyway, say what was lost". Controller (review 1, ruling 2; review 2, R2-1): a restore clears db_health — the
// damage facts and the last full check were the replaced database's; the restored one is never fully checked.

const sha4 = "4444444444444444444444444444444444444444444444444444444444444444"

// carryFiles is a data folder with a live database, a staged one (a backup) and a pictures folder holding
// sha1's file only.
type carryFiles struct{ live, staged, pictures string }

func newCarryFiles(t *testing.T) carryFiles {
	t.Helper()
	return newCarryFilesIn(t, t.TempDir())
}

func newCarryFilesIn(t *testing.T, dir string) carryFiles {
	t.Helper()
	f := carryFiles{live: filepath.Join(dir, "hops.db"), staged: filepath.Join(dir, "hops.db.restore-pending"),
		pictures: filepath.Join(dir, "pictures")}
	if err := os.MkdirAll(f.pictures, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.pictures, sha1+".png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}

	live := openFile(t, f.live, "_pragma=foreign_keys(1)")
	if err := Create(context.Background(), live); err != nil {
		t.Fatal(err)
	}
	mustExec(t, live, `
INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES ('`+sha1+`', 'image/png', 3, 1), ('`+sha2+`', 'image/jpeg', 20, 1),
  ('`+sha4+`', 'image/png', 40, 1);
INSERT INTO icon_categories (id, name, position) VALUES (1, 'Mine', 0);
INSERT INTO icons (id, picture_sha256, name, category_id, added_by, added_at) VALUES (1, '`+sha1+`', 'Live icon', 1, 'upload', 1);
INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 10), ('d9', 'Live only', '/l', 1, 4);
INSERT INTO backup_picture_sets (id) VALUES (7), (8);
INSERT INTO backup_set_pictures (set_id, picture_sha256) VALUES (7, '`+sha2+`'), (8, '`+sha1+`');
INSERT INTO backups (id, file_name, made_at, reason, before_change, pinned, bytes, content_sha256, picture_set_id) VALUES
  (1, 'hops-backup-live-1.db.gz', 100, 'startup', NULL, 1, 5, '1111111111111111111111111111111111111111111111111111111111111111', 7), (2, 'hops-backup-live-2.db.gz', 200, 'before-save', 'saving "Home"', 0, 6, '2222222222222222222222222222222222222222222222222222222222222222', 8);
INSERT INTO backup_picture_names (backup_id, path, picture_sha256) VALUES (1, 'icons/router.png', '`+sha2+`');
INSERT INTO db_health (id, last_full_check_at, last_full_check, damaged_at, damaged_found_by, damage_detail)
  VALUES (1, 50, 'damaged', 55, 'full-check', 'page 7');
INSERT INTO picture_removals (id, happened_at, event, copied_icons, copied_backgrounds) VALUES (1, 60, 'upgrade', 1, 0);
INSERT INTO removed_pictures (removal_id, position, kind, address, reason) VALUES (1, 0, 'icon', 'https://example.com/x.png', 'unreached');
INSERT INTO removed_picture_uses (removal_id, position, use_no, dashboard, place, tab_id) VALUES (1, 0, 0, 'Home', 'tab "Home"', 'tab-1');
INSERT INTO notices (id, kind, subject, raised_at, count) VALUES
  (1, 'restore-failed', 'hops-backup-live-1.db.gz', 70, 1), (2, 'sample-added', 'Live dashboard', 71, 1),
  (3, 'from-the-future', 'x', 72, 1), (4, 'older-unknown', 'same', 73, 1), (5, 'pictures-missing', 'restore', 74, 1);
INSERT INTO notice_items (notice_id, position, subject, kind) VALUES (1, 0, 'live item', 'missing'), (3, 0, 'future item', 'from-the-future'), (5, 0, 'stale.png', 'missing');
INSERT INTO version_check (id, last_try_at, last_try, latest_version, latest_url, latest_known_at) VALUES
  (1, 80, 'ok', '3.3.0', 'https://example.com/r', 80);
INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'live-admin', 'live-hash', 0);
INSERT INTO sessions (token_hash, created_at, last_used_at, expires_at) VALUES (x'01', 1, 1, 9999999999999);
INSERT INTO helpers (id, name, secret_hash, added_at, paired_at, last_seen_at, uninstalled_at)
  VALUES ('hlive', 'Paired after the backup', x'01', 90, 90, 91, 92);`)

	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	if err := Create(context.Background(), staged); err != nil {
		t.Fatal(err)
	}
	// A backup as it might arrive from outside: not scrubbed (sign-ins, a secret, status results in it).
	mustExec(t, staged, `
INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES ('`+sha1+`', 'image/png', 3, 1), ('`+sha3+`', 'image/png', 30, 1);
INSERT INTO icon_categories (id, name, position) VALUES (1, 'Mine', 0);
INSERT INTO icons (id, picture_sha256, name, category_id, added_by, added_at) VALUES
  (1, '`+sha1+`', 'Old icon', 1, 'upload', 1), (2, '`+sha3+`', 'Gone icon', 1, 'upload', 1);
INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 3), ('d2', 'Old', '/old', 1, 1);
INSERT INTO tabs (id, dashboard_id, position, name) VALUES ('t1', 'd1', 0, 'Home');
INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES ('l1', 'link', 't1', 0, 0, 0, 'Plex');
INSERT INTO link_tiles (item_id, url) VALUES ('l1', 'https://plex.example.com');
INSERT INTO tile_status (item_id, checked_at, outcome) VALUES ('l1', 5, 'ok');
INSERT INTO notices (id, kind, subject, raised_at, count) VALUES
  (1, 'restore-failed', 'stale', 5, 1), (2, 'sample-added', 'Old dashboard', 6, 1), (3, 'older-unknown', 'same', 7, 1),
  (4, 'older-unknown', 'staged only', 8, 1);
INSERT INTO notice_items (notice_id, position, subject, kind) VALUES (3, 0, 'staged item', 'missing');
INSERT INTO data_facts (id, last_run_version, status_tracking_since_at) VALUES (1, '3.2.0', 2);
INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'admin', 'new-hash', 0);
INSERT INTO sessions (token_hash, created_at, last_used_at, expires_at) VALUES (x'02', 1, 1, 9999999999999);
INSERT INTO server_secrets (name, value, created_at) VALUES ('csrf', x'09', 1);
INSERT INTO helpers (id, name, secret_hash, added_at, paired_at, last_seen_at, uninstalled_at)
  VALUES ('hold', 'Paired before the backup', x'02', 2, 2, 3, 4);
INSERT INTO helper_move_keys (helper_id, public_key) VALUES ('hold', x'03');`)
	closeDB(t, live)
	closeDB(t, staged)
	return f
}

func closeDB(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func fileSum(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func rowsText(t *testing.T, db *sql.DB, q string) []string {
	t.Helper()
	rows, err := db.Query(q)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		var parts []string
		for _, v := range vals {
			parts = append(parts, v.String)
		}
		out = append(out, strings.Join(parts, "|"))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantRows(t *testing.T, db *sql.DB, q string, want ...string) {
	t.Helper()
	if got := rowsText(t, db, q); !slices.Equal(got, want) {
		t.Errorf("%s\n got  %q\n want %q", q, got, want)
	}
}

// detailOf is an error's technical detail, for a test's message.
func detailOf(err error) string {
	var f *Failure
	if errors.As(err, &f) {
		return f.Detail()
	}
	var r *Refused
	if errors.As(err, &r) {
		return r.Detail()
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

// reportLines and reportLinesCount read the restore's report's lines of one kind (round 29: what the carry raised as a
// notice of its own before is a line of that report).
const (
	reportLines = `SELECT i.subject FROM notice_items i JOIN notices n ON n.id = i.notice_id WHERE n.kind = 'restore-report'
AND i.kind = `
	reportLinesCount = `SELECT count(*) FROM notice_items i JOIN notices n ON n.id = i.notice_id WHERE n.kind = 'restore-report'
AND i.kind = `
)

func mustCarry(t *testing.T, f carryFiles) *CarryResult {
	t.Helper()
	res, err := Carry(context.Background(), f.staged, f.live, f.pictures)
	if err != nil {
		t.Fatalf("%v (%s)", err, detailOf(err))
	}
	return res
}

func TestTheCarryKeepsTodaysFactsAndRollsTheDataBack(t *testing.T) {
	f := newCarryFiles(t)
	before := fileSum(t, f.live)
	res := mustCarry(t, f)
	if after := fileSum(t, f.live); after != before {
		t.Fatal("the live file changed")
	}
	if len(res.Lost) != 0 || res.RevisionsGuessed {
		t.Fatalf("lost %+v, guessed %v", res.Lost, res.RevisionsGuessed)
	}
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")

	// Carried: the backups list, its pins, prints and pictures, and the change each came before (Task 5.A8b).
	wantRows(t, db, `SELECT id, coalesce(before_change, '-') FROM backups ORDER BY id`, `1|-`, `2|saving "Home"`)
	wantRows(t, db, `SELECT id, file_name, pinned, substr(content_sha256, 1, 4) FROM backups ORDER BY id`,
		"1|hops-backup-live-1.db.gz|1|1111", "2|hops-backup-live-2.db.gz|0|2222")
	wantRows(t, db, `SELECT b.id, b.picture_set_id, p.picture_sha256 FROM backups b JOIN backup_set_pictures p ON p.set_id = b.picture_set_id
  ORDER BY 1`, "1|7|"+sha2, "2|8|"+sha1)
	wantRows(t, db, `SELECT backup_id, path, picture_sha256 FROM backup_picture_names`, "1|icons/router.png|"+sha2)
	// Pictures: every live row (sha4: nothing needs it, the sweep decides that, not the carry). The restored icon
	// whose file is in neither the backup nor the data folder (sha3) is left out (round 29, owner "a"): nothing used
	// it, so its icon goes and its row with it.
	wantRows(t, db, `SELECT sha256 FROM picture_files ORDER BY 1`, sha1, sha2, sha4)
	// Health: the full check and the damage were the replaced database's, so both are cleared (rulings 2, R2-1)
	// and the damage kept as history: a line of the restore's one report (round 29), with its technical side.
	wantRows(t, db, `SELECT count(*) FROM db_health`, "0") // never fully checked, not known to be damaged
	wantRows(t, db, `SELECT count(*) FROM notices WHERE kind = 'damaged-before-restore'`, "0")
	wantRows(t, db, `SELECT i.subject, i.detail FROM notice_items i JOIN notices n ON n.id = i.notice_id
WHERE n.kind = 'restore-report' AND i.kind = 'damaged-before-restore'`, "full-check|page 7")
	// With the thing it was (owner, 2026-12-10: the list keeps Locate while the place is there).
	wantRows(t, db, `SELECT r.event, p.address, u.place, u.tab_id FROM picture_removals r JOIN removed_pictures p ON p.removal_id = r.id
JOIN removed_picture_uses u ON u.removal_id = r.id`, "upgrade|https://example.com/x.png|tab \"Home\"|tab-1")
	wantRows(t, db, `SELECT latest_version, latest_known_at FROM version_check`, "3.3.0|80")
	// Notices: live's install and unknown kinds (live wins on the same kind and subject); the backup's data
	// notices and unknown kinds stay; the backup's stale install notice and live's data notice don't; live's
	// pictures-missing goes: this restore's one report (round 29) says what it did: the damage the database before it
	// had, and (a line of its listing, in the upgrade's words: fix round 30) the icon it removed, which nothing used, and the computers it dropped and brought back (Task 9.64).
	wantRows(t, db, `SELECT n.kind, n.subject, coalesce(group_concat(i.subject), '') FROM notices n
LEFT JOIN notice_items i ON i.notice_id = n.id WHERE n.kind <> 'damaged-before-restore' GROUP BY n.id ORDER BY n.kind, n.subject`,
		"from-the-future|x|future item", "older-unknown|same|", "older-unknown|staged only|",
		"restore-failed|hops-backup-live-1.db.gz|live item", "restore-report||Paired after the backup,Paired before the backup,full-check",
		"sample-added|Old dashboard|")
	wantRows(t, db, `SELECT i.kind, i.subject FROM notice_items i JOIN notices n ON n.id = i.notice_id
WHERE n.kind = 'restore-report' ORDER BY i.position`, ItemComputerDropped+"|Paired after the backup", ItemComputerBack+"|Paired before the backup", "damaged-before-restore|full-check")
	wantRows(t, db, `SELECT c.kind, c.old_value FROM upgrade_changes c JOIN notices n ON n.id = c.notice_id
WHERE n.kind = 'restore-report' ORDER BY c.seq`, ChangeListPictureMissing+"|Gone icon")
	// Rolled back with the data: dashboards, icons, data facts, paired helpers (decision 10); the admin is the
	// one the restore wrote.
	wantRows(t, db, `SELECT id FROM dashboards ORDER BY id`, "d1", "d2")
	wantRows(t, db, `SELECT name FROM icons ORDER BY id`, "Old icon") // "Gone icon": its picture is gone, nothing used it
	wantRows(t, db, `SELECT last_run_version FROM data_facts`, "3.2.0")
	wantRows(t, db, `SELECT username, password_hash FROM admin`, "admin|new-hash")
	wantRows(t, db, `SELECT id FROM helpers`, "hold")
	wantRows(t, db, `SELECT uninstalled_at FROM helpers`, "4")
	wantRows(t, db, `SELECT helper_id FROM helper_move_keys`, "hold")
	// Never let through, even from a backup that wasn't scrubbed (R17, R3): sign-ins, secrets, status results.
	wantRows(t, db, `SELECT count(*) FROM sessions`, "0")
	wantRows(t, db, `SELECT count(*) FROM server_secrets`, "0")
	wantRows(t, db, `SELECT count(*) FROM tile_status`, "0")
	// Revisions past the live highest, so no save begun before the restore can land on restored data.
	wantRows(t, db, `SELECT id, revision > 10 FROM dashboards ORDER BY id`, "d1|1", "d2|1")
	wantRows(t, db, `SELECT count(*) FROM pragma_foreign_key_check`, "0")

	// The restored icon whose file is gone: counted as missing, not a failure.
	if !slices.Equal(res.MissingPictures, []string{sha3 + ".png"}) {
		t.Fatalf("missing %v", res.MissingPictures)
	}
}

func TestARestoredDashboardReadsNotCheckedYet(t *testing.T) {
	f := newCarryFiles(t)
	mustCarry(t, f)
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	tree, err := Assemble(context.Background(), db, "d1")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Dashboard.Tabs) != 1 || len(tree.Dashboard.Tabs[0].Items) != 1 {
		t.Fatalf("%+v", tree.Dashboard)
	}
	// "Not checked yet" is no status row for the tile: the backup's own was left out.
	wantRows(t, db, `SELECT count(*) FROM tile_status WHERE item_id = 'l1'`, "0")
}

// stepCopy copies the staged file and its rollback journal, as they stand, into dir: what a power cut leaves.
func stepCopy(t *testing.T, staged, dir string) string {
	t.Helper()
	to := filepath.Join(dir, "copy.db")
	for _, suf := range []string{"", "-journal"} {
		in, err := os.Open(staged + suf)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		out, err := os.Create(to + suf)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(out, in); err != nil {
			t.Fatal(err)
		}
		_ = in.Close()
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return to
}

func TestACrashAtEachStepLeavesTheLiveFileUntouched(t *testing.T) {
	for _, step := range CarrySteps {
		t.Run(step, func(t *testing.T) {
			f := newCarryFiles(t)
			before := fileSum(t, f.live)
			cut := t.TempDir()
			var copied string
			carryCrashAfter = func(s string) bool {
				if s == step {
					copied = stepCopy(t, f.staged, cut) // a power cut: the file and its journal as they stand
					return true
				}
				return false
			}
			t.Cleanup(func() { carryCrashAfter = nil })
			if _, err := Carry(context.Background(), f.staged, f.live, f.pictures); !errors.Is(err, errCarryCrash) {
				t.Fatalf("no crash: %v", err)
			}
			carryCrashAfter = nil
			if fileSum(t, f.live) != before {
				t.Fatal("the live file changed")
			}
			// Both the file the carry rolled back and the power cut's copy (opened as the next start would, its
			// hot journal rolled back by SQLite) hold none of the carry.
			for _, p := range []string{f.staged, copied} {
				db := openFile(t, p, "_pragma=foreign_keys(1)")
				wantRows(t, db, `PRAGMA quick_check`, "ok")
				wantRows(t, db, `SELECT count(*) FROM backups`, "0")
				wantRows(t, db, `SELECT revision FROM dashboards ORDER BY id`, "3", "1")
				wantRows(t, db, `SELECT subject FROM notices WHERE kind = 'restore-failed'`, "stale")
				wantRows(t, db, `SELECT count(*) FROM sessions`, "1")
				closeDB(t, db)
			}
			// And it carries in full when started again.
			mustCarry(t, f)
			if fileSum(t, f.live) != before {
				t.Fatal("the live file changed")
			}
		})
	}
}

func TestACarryCommittedButNotSwappedRunsAgain(t *testing.T) {
	// A crash after the commit and before the swap: the next start carries again into the carried file.
	f := newCarryFiles(t)
	before := fileSum(t, f.live)
	mustCarry(t, f)
	mustCarry(t, f)
	if fileSum(t, f.live) != before {
		t.Fatal("the live file changed")
	}
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	wantRows(t, db, `SELECT id FROM backups ORDER BY id`, "1", "2")
	wantRows(t, db, `SELECT subject FROM notices WHERE kind = 'restore-failed'`, "hops-backup-live-1.db.gz")
	wantRows(t, db, `SELECT id, revision > 10 FROM dashboards ORDER BY id`, "d1|1", "d2|1")
	wantRows(t, db, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
}

func TestADamagedStagedFileIsRefusedAndNothingChanges(t *testing.T) {
	for name, damage := range map[string]func(t *testing.T, f carryFiles){
		"not a database": func(t *testing.T, f carryFiles) {
			if err := os.WriteFile(f.staged, []byte(strings.Repeat("not a database ", 500)), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"a table missing": func(t *testing.T, f carryFiles) {
			db := openFile(t, f.staged, "")
			mustExec(t, db, `DROP TABLE version_check`)
			closeDB(t, db)
		},
		"no admin": func(t *testing.T, f carryFiles) {
			db := openFile(t, f.staged, "")
			mustExec(t, db, `DELETE FROM admin`)
			closeDB(t, db)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCarryFiles(t)
			damage(t, f)
			live, staged := fileSum(t, f.live), fileSum(t, f.staged)
			_, err := Carry(context.Background(), f.staged, f.live, f.pictures)
			var r *Refused
			if !errors.As(err, &r) || !strings.Contains(r.Plain(), "the backup's file") {
				t.Fatalf("want a plain refusal, got %v", err)
			}
			if fileSum(t, f.live) != live || fileSum(t, f.staged) != staged {
				t.Fatal("a file changed")
			}
		})
	}
}

func TestAStagedFileThatIsntThereIsRefusedNotMade(t *testing.T) {
	f := newCarryFiles(t)
	if err := os.Remove(f.staged); err != nil {
		t.Fatal(err)
	}
	_, err := Carry(context.Background(), f.staged, f.live, f.pictures)
	var r *Refused
	if !errors.As(err, &r) {
		t.Fatalf("want a refusal, got %v", err)
	}
	if _, err := os.Stat(f.staged); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the staged file was made: %v", err)
	}
}

func TestTheCarryWorksInAFolderWhoseNameLooksLikeAnAddress(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data?mode=memory#x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := newCarryFilesIn(t, dir)
	before := fileSum(t, f.live)
	mustCarry(t, f)
	if fileSum(t, f.live) != before {
		t.Fatal("the live file changed")
	}
	entries, err := os.ReadDir(filepath.Dir(dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("a file was made beside the data folder: %v", entries)
	}
	db := openFile(t, f.staged, "")
	wantRows(t, db, `SELECT count(*) FROM backups`, "2")
}

func TestAStagedFileThatCantTakeTheFactsIsRefusedNamingTheBackup(t *testing.T) {
	f := newCarryFiles(t)
	db := openFile(t, f.staged, "")
	// A backup whose version_check refuses every row (another release's rules, say).
	mustExec(t, db, `DROP TABLE version_check; CREATE TABLE version_check (id INTEGER PRIMARY KEY CHECK (id = 99),
  last_try_at INTEGER NOT NULL, last_try TEXT NOT NULL, failure_detail TEXT, latest_version TEXT, latest_url TEXT,
  latest_known_at INTEGER) STRICT`)
	closeDB(t, db)
	live, staged := fileSum(t, f.live), fileSum(t, f.staged)
	_, err := Carry(context.Background(), f.staged, f.live, f.pictures)
	var r *Refused
	if !errors.As(err, &r) || !strings.Contains(r.Plain(), "backup") || strings.Contains(r.Plain(), "damaged") {
		t.Fatalf("want a refusal that names the backup, got %v (%s)", err, detailOf(err))
	}
	if fileSum(t, f.live) != live || fileSum(t, f.staged) != staged {
		t.Fatal("a file changed")
	}
}

func lostNames(res *CarryResult) []string {
	var out []string
	for _, l := range res.Lost {
		out = append(out, l.What)
	}
	return out
}

func TestTodaysFactsThatCantBeReadAreSaidAndTheRestoreGoesAhead(t *testing.T) {
	f := newCarryFiles(t)
	live := openFile(t, f.live, "") // foreign keys off: a damaged file, as it might be
	mustExec(t, live, `DROP TABLE backup_set_pictures; DROP TABLE version_check`)
	closeDB(t, live)
	before := fileSum(t, f.live)
	res := mustCarry(t, f)
	if fileSum(t, f.live) != before {
		t.Fatal("the live file changed")
	}
	for _, l := range res.Lost {
		if l.Detail == "" {
			t.Errorf("%s: no detail", l.What)
		}
	}
	if got := lostNames(res); !slices.Equal(got, []string{"backups", "version-check"}) {
		t.Fatalf("lost %v", got)
	}
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	// As the restored backup had them (none), and said in the restore's report, one line per fact lost.
	wantRows(t, db, `SELECT count(*) FROM backups`, "0")
	wantRows(t, db, `SELECT count(*) FROM version_check`, "0")
	wantRows(t, db, reportLines+`'restore-facts-lost' ORDER BY i.subject`, "backups", "version-check")
	// The rest carried as usual.
	wantRows(t, db, reportLines+`'damaged-before-restore'`, "full-check")
	wantRows(t, db, `SELECT subject FROM notices WHERE kind = 'restore-failed'`, "hops-backup-live-1.db.gz")
	wantRows(t, db, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
	list, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	said := 0
	for _, n := range list {
		for _, it := range n.Items {
			if it.Kind == "restore-facts-lost" {
				said++
				if n.Kind != RestoreReportKind || !strings.Contains(it.Words, "couldn't be read") || !it.LookAt {
					t.Errorf("%s: words %q, look at %v", n.Kind, it.Words, it.LookAt)
				}
			}
		}
	}
	if said != 2 {
		t.Errorf("%d report lines say what couldn't be read, want 2", said)
	}
}

// corruptRoot overwrites the first page of table's rows in the database file at path: real damage, as a
// failing disk leaves it.
func corruptRoot(t *testing.T, path, table string) {
	t.Helper()
	db := openFile(t, path, "")
	var root, size int64
	if err := db.QueryRow(`SELECT rootpage FROM sqlite_schema WHERE name = ?`, table).Scan(&root); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`PRAGMA page_size`).Scan(&size); err != nil {
		t.Fatal(err)
	}
	closeDB(t, db)
	fh, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.WriteAt([]byte(strings.Repeat("\xff", int(size))), (root-1)*size); err != nil {
		t.Fatal(err)
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestADamagedPageInTodaysDatabaseLosesOnlyThatFact(t *testing.T) {
	for table, group := range map[string]string{"version_check": "version-check", "backups": "backups", "notices": "notices", "once_done": "sample-added"} {
		t.Run(table, func(t *testing.T) {
			f := newCarryFiles(t)
			live := openFile(t, f.live, "")
			mustExec(t, live, `INSERT INTO once_done (name, done_at) VALUES ('`+onceSampleAdded+`', 1)`) // a row to read
			closeDB(t, live)
			corruptRoot(t, f.live, table)
			before := fileSum(t, f.live)
			res := mustCarry(t, f)
			if fileSum(t, f.live) != before {
				t.Fatal("the live file changed")
			}
			if got := lostNames(res); !slices.Equal(got, []string{group}) {
				t.Fatalf("lost %v", got)
			}
			db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
			wantRows(t, db, reportLines+`'restore-facts-lost'`, group)
			wantRows(t, db, reportLines+`'damaged-before-restore'`, "full-check") // another group, carried
			wantRows(t, db, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
		})
	}
	t.Run("dashboards", func(t *testing.T) {
		f := newCarryFiles(t)
		corruptRoot(t, f.live, "dashboards")
		res := mustCarry(t, f)
		if !res.RevisionsGuessed || len(res.Lost) != 0 {
			t.Fatalf("guessed %v, lost %v", res.RevisionsGuessed, lostNames(res))
		}
		db := openFile(t, f.staged, "")
		wantRows(t, db, `SELECT id, revision > 1000000 FROM dashboards ORDER BY id`, "d1|1", "d2|1")
		wantRows(t, db, reportLines+`'restore-facts-lost'`, "save-counts")
	})
}

func TestALiveFileThatCantBeReadAtAllLosesEveryFactAndTheRestoreGoesAhead(t *testing.T) {
	f := newCarryFiles(t)
	if err := os.WriteFile(f.live, []byte(strings.Repeat("damaged ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	before := fileSum(t, f.live)
	res := mustCarry(t, f)
	if fileSum(t, f.live) != before {
		t.Fatal("the live file changed")
	}
	if len(res.Lost) != len(carryGroups)+1 || !res.RevisionsGuessed {
		t.Fatalf("lost %+v, guessed %v", res.Lost, res.RevisionsGuessed)
	}
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	// The live highest revision couldn't be read: the revisions are still raised past any it could have been.
	wantRows(t, db, `SELECT id, revision > 1000000 FROM dashboards ORDER BY id`, "d1|1", "d2|1")
	wantRows(t, db, reportLinesCount+`'restore-facts-lost'`, "9") // 7 groups, the paired computers and the save counts
}

func TestTheCarryReadsALiveFileLeftWithItsWriteAheadLog(t *testing.T) {
	f := newCarryFiles(t)
	// HOPS stopped without folding its log back in: the latest facts are only in hops.db-wal.
	live := openFile(t, f.live, "_pragma=journal_mode(WAL)&_pragma=wal_autocheckpoint(0)")
	mustExec(t, live, `UPDATE backups SET pinned = 0 WHERE id = 1`)
	before := fileSum(t, f.live)
	mustCarry(t, f)
	if fileSum(t, f.live) != before {
		t.Fatal("the live file changed")
	}
	db := openFile(t, f.staged, "")
	wantRows(t, db, `SELECT pinned FROM backups WHERE id = 1`, "0")
}

func TestTheCarryNeverWritesToTheLiveFile(t *testing.T) {
	f := newCarryFiles(t)
	tried := 0
	carryLiveOpened = func(ctx context.Context, live *sql.DB) {
		tried++
		if _, err := live.ExecContext(ctx, `DELETE FROM notices`); err == nil {
			t.Error("the live file was opened writable")
		}
	}
	t.Cleanup(func() { carryLiveOpened = nil })
	mustCarry(t, f)
	if tried == 0 {
		t.Fatal("the live file was never opened")
	}
}

// Task 9.07: a tab and a note whose icon has an icon background and icon opacity, and whose picture's file is missing:
// the restore goes ahead, with both left with no icon and no icon background or opacity, and each said.
func TestAMissingIconWithABackgroundNeverStopsARestore(t *testing.T) {
	f := newCarryFiles(t)
	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	mustExec(t, staged, `UPDATE tabs SET icon_choice = 'icon', icon_id = 2, icon_backing = '#112233', icon_opacity = 0.5 WHERE id = 't1'`)
	mustExec(t, staged, `INSERT INTO items (id, kind, tab_id, position, x, y, name, icon_choice, icon_id, icon_backing, icon_opacity)
  VALUES ('n1', 'note', 't1', 1, 4, 0, 'Remember', 'icon', 2, '#112233', 0.5)`)
	mustExec(t, staged, `INSERT INTO note_tiles (item_id, shape) VALUES ('n1', 'plain')`)
	closeDB(t, staged)
	res := mustCarry(t, f)
	if !slices.Equal(res.MissingPictures, []string{sha3 + ".png"}) {
		t.Fatalf("missing: %q", res.MissingPictures)
	}
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	const look = `coalesce(icon_choice, '-'), coalesce(icon_id, '-'), coalesce(icon_backing, '-'), coalesce(icon_opacity, '-')`
	wantRows(t, db, `SELECT `+look+` FROM tabs WHERE id = 't1'`, "-|-|-|-")
	wantRows(t, db, `SELECT `+look+` FROM items WHERE id = 'n1'`, "-|-|-|-")
	wantRows(t, db, `SELECT count(*) FROM upgrade_changes WHERE kind = '`+ChangePictureMissing+`'`, "2")
}

func TestAnEarlierMissingPicturesNoticeNeverSurvivesARestore(t *testing.T) {
	f := newCarryFiles(t)
	// The restored data has nothing missing now; today's database said pictures were missing (another subject).
	if err := os.WriteFile(filepath.Join(f.pictures, sha3+".png"), []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}
	live := openFile(t, f.live, "")
	mustExec(t, live, `UPDATE notices SET subject = 'import' WHERE kind = 'pictures-missing'`)
	closeDB(t, live)
	res := mustCarry(t, f)
	if len(res.MissingPictures) != 0 {
		t.Fatalf("missing %v", res.MissingPictures)
	}
	db := openFile(t, f.staged, "")
	wantRows(t, db, `SELECT count(*) FROM notices WHERE kind = 'pictures-missing'`, "0")
}

// Review R4 (round 3): the carry finds today's category in the backup ignoring case, as the converter and the
// Manage categories dialog compare names, so today's pictures join the backup's category of that name and no two
// categories are left whose names differ only by case. A backup's built-in category the admin gave today's name
// (ignoring case) is that category too.
func TestTheCarryMatchesACategoryIgnoringCase(t *testing.T) {
	f := newCarryFiles(t)
	live := openFile(t, f.live, "_pragma=foreign_keys(1)")
	mustExec(t, live, `
INSERT INTO icon_categories (id, name, position) VALUES (2, 'trips', 1);
INSERT INTO icons (id, picture_sha256, name, category_id, added_by, added_at) VALUES (2, '`+sha4+`', 'Tent', 2, 'upload', 1);
INSERT INTO background_categories (id, name, position) VALUES (5, 'holiday', 0);
INSERT INTO backgrounds (id, picture_sha256, name, category_id, added_by, added_at) VALUES (5, '`+sha2+`', 'Beach', 5, 'upload', 1);`)
	closeDB(t, live)
	// Their files are in the pictures folder (round 29: a picture in neither the backup nor the folder is made plain,
	// and its icon or background goes).
	for _, name := range []string{sha4 + ".png", sha2 + ".jpg"} {
		if err := os.WriteFile(filepath.Join(f.pictures, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	mustExec(t, staged, `
INSERT INTO icon_categories (id, name, position) VALUES (2, 'Trips', 1);
INSERT INTO background_categories (id, builtin_key, name) VALUES (9, 'homelab', 'Holiday');`)
	closeDB(t, staged)
	mustCarry(t, f)
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	wantRows(t, db, `SELECT coalesce(c.builtin_key, ''), c.name, i.name FROM icons i JOIN icon_categories c ON c.id = i.category_id
WHERE i.name = 'Tent'`, "|Trips|Tent")
	wantRows(t, db, `SELECT coalesce(c.builtin_key, ''), c.name, b.name FROM backgrounds b JOIN background_categories c ON c.id = b.category_id
WHERE b.name = 'Beach'`, "homelab|Holiday|Beach")
	for _, list := range []string{"icon_categories", "background_categories"} {
		wantRows(t, db, `SELECT count(*) FROM (SELECT lower(name) FROM `+list+` WHERE name IS NOT NULL GROUP BY lower(name) HAVING count(*) > 1)`, "0")
	}
}

// CarrySteps are the carry's steps, in order: a crash test stops after each.
var CarrySteps = []string{"checked", "read", "backups", "pictures", "notices", "health", "removed-pictures", "version-check", "sample-added",
	"cleared", "lost-said", "revisions", "missing-pictures", "report", "keys"}
