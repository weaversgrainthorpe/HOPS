package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The carry step (design §4.5 step 2b; plan phase 1.6): at the start after a restore was staged, before the
// swap, working only on the staged file with the live one attached read-only. Owner (decision 10): carried —
// the backups list, pins, health, removed-pictures lists, install notices, the version check; rolled back with
// the data — everything else. Owner (Q2, 2026-11-28): "Restore anyway, say what was lost".

const sha4 = "4444444444444444444444444444444444444444444444444444444444444444"

// carryFiles is a data folder with a live database, a staged one (a backup, as the scrub left it) and a
// pictures folder holding sha1's file only.
type carryFiles struct{ live, staged, pictures string }

func newCarryFiles(t *testing.T) carryFiles {
	t.Helper()
	dir := t.TempDir()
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
INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES ('`+sha1+`', 'image/png', 3, 1), ('`+sha2+`', 'image/jpeg', 20, 1);
INSERT INTO icon_categories (id, name, position) VALUES (1, 'Mine', 0);
INSERT INTO icons (id, picture_sha256, name, category_id, added_at) VALUES (1, '`+sha1+`', 'Live icon', 1, 1);
INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 10), ('d9', 'Live only', '/l', 1, 4);
INSERT INTO backups (id, file_name, made_at, reason, pinned, bytes) VALUES
  (1, 'hops-backup-live-1.db.gz', 100, 'startup', 1, 5), (2, 'hops-backup-live-2.db.gz', 200, 'by-you', 0, 6);
INSERT INTO backup_pictures (backup_id, picture_sha256) VALUES (1, '`+sha2+`'), (2, '`+sha1+`');
INSERT INTO db_health (id, last_full_check_at, last_full_check) VALUES (1, 50, 'sound');
INSERT INTO picture_removals (id, happened_at, event, copied_icons, copied_backgrounds) VALUES (1, 60, 'upgrade', 1, 0);
INSERT INTO removed_pictures (removal_id, position, kind, address, reason) VALUES (1, 0, 'icon', 'https://example.com/x.png', 'unreached');
INSERT INTO removed_picture_uses (removal_id, position, use_no, dashboard, place) VALUES (1, 0, 0, 'Home', 'tab "Home"');
INSERT INTO notices (id, kind, subject, raised_at, count) VALUES
  (1, 'restore-failed', 'hops-backup-live-1.db.gz', 70, 1), (2, 'sample-added', 'Live dashboard', 71, 1),
  (3, 'from-the-future', 'x', 72, 1), (4, 'older-unknown', 'same', 73, 1);
INSERT INTO notice_items (notice_id, position, subject) VALUES (1, 0, 'live item'), (3, 0, 'future item');
INSERT INTO version_check (id, last_try_at, last_try, latest_version, latest_url, latest_known_at) VALUES
  (1, 80, 'ok', '3.3.0', 'https://example.com/r', 80);
INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'live-admin', 'live-hash', 0);
INSERT INTO sessions (token_hash, created_at, last_used_at, expires_at) VALUES (x'01', 1, 1, 9999999999999);`)

	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	if err := Create(context.Background(), staged); err != nil {
		t.Fatal(err)
	}
	mustExec(t, staged, `
INSERT INTO picture_files (sha256, media_type, bytes, added_at) VALUES ('`+sha1+`', 'image/png', 3, 1), ('`+sha3+`', 'image/png', 30, 1);
INSERT INTO icon_categories (id, name, position) VALUES (1, 'Mine', 0);
INSERT INTO icons (id, picture_sha256, name, category_id, added_at) VALUES
  (1, '`+sha1+`', 'Old icon', 1, 1), (2, '`+sha3+`', 'Gone icon', 1, 1);
INSERT INTO dashboards (id, name, path, position, revision) VALUES ('d1', 'Home', '/home', 0, 3), ('d2', 'Old', '/old', 1, 1);
INSERT INTO notices (id, kind, subject, raised_at, count) VALUES
  (1, 'restore-failed', 'stale', 5, 1), (2, 'sample-added', 'Old dashboard', 6, 1), (3, 'older-unknown', 'same', 7, 1),
  (4, 'older-unknown', 'staged only', 8, 1);
INSERT INTO notice_items (notice_id, position, subject) VALUES (3, 0, 'staged item');
INSERT INTO data_facts (id, last_run_version, status_tracking_since_at) VALUES (1, '3.2.0', 2);
INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'admin', 'new-hash', 0);`)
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

func TestTheCarryKeepsTodaysFactsAndRollsTheDataBack(t *testing.T) {
	f := newCarryFiles(t)
	before := fileSum(t, f.live)
	res, err := Carry(context.Background(), f.staged, f.live, f.pictures)
	if err != nil {
		t.Fatal(err)
	}
	if after := fileSum(t, f.live); after != before {
		t.Fatal("the live file changed")
	}
	if len(res.Lost) != 0 {
		t.Fatalf("lost %+v", res.Lost)
	}
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")

	// Carried: the backups list, its pins and pictures.
	wantRows(t, db, `SELECT id, file_name, pinned FROM backups ORDER BY id`,
		"1|hops-backup-live-1.db.gz|1", "2|hops-backup-live-2.db.gz|0")
	wantRows(t, db, `SELECT backup_id, picture_sha256 FROM backup_pictures ORDER BY 1`, "1|"+sha2, "2|"+sha1)
	// Pictures: the live rows, plus the one the restored data needs that live doesn't have.
	wantRows(t, db, `SELECT sha256 FROM picture_files ORDER BY 1`, sha1, sha2, sha3)
	wantRows(t, db, `SELECT last_full_check_at, last_full_check FROM db_health`, "50|sound")
	wantRows(t, db, `SELECT r.event, p.address, u.place FROM picture_removals r JOIN removed_pictures p ON p.removal_id = r.id
JOIN removed_picture_uses u ON u.removal_id = r.id`, "upgrade|https://example.com/x.png|tab \"Home\"")
	wantRows(t, db, `SELECT latest_version, latest_known_at FROM version_check`, "3.3.0|80")
	// Notices: live's install and unknown kinds (live wins on the same kind and subject); the backup's data
	// notices and unknown kinds stay; the backup's stale install notice and live's data notice don't.
	wantRows(t, db, `SELECT n.kind, n.subject, coalesce(group_concat(i.subject), '') FROM notices n
LEFT JOIN notice_items i ON i.notice_id = n.id WHERE n.kind <> 'pictures-missing' GROUP BY n.id ORDER BY n.kind, n.subject`,
		"from-the-future|x|future item", "older-unknown|same|", "older-unknown|staged only|",
		"restore-failed|hops-backup-live-1.db.gz|live item", "sample-added|Old dashboard|")
	// Rolled back with the data: dashboards, icons, data facts; the admin is the one the restore wrote.
	wantRows(t, db, `SELECT id FROM dashboards ORDER BY id`, "d1", "d2")
	wantRows(t, db, `SELECT name FROM icons ORDER BY id`, "Old icon", "Gone icon")
	wantRows(t, db, `SELECT last_run_version FROM data_facts`, "3.2.0")
	wantRows(t, db, `SELECT username, password_hash FROM admin`, "admin|new-hash")
	wantRows(t, db, `SELECT count(*) FROM sessions`, "0")
	// Revisions past the live highest, so no save begun before the restore can land on restored data.
	wantRows(t, db, `SELECT id, revision > 10 FROM dashboards ORDER BY id`, "d1|1", "d2|1")
	wantRows(t, db, `SELECT count(*) FROM pragma_foreign_key_check`, "0")

	// The restored icon whose file is gone: listed as missing, not a failure, never cleared.
	if !slices.Equal(res.MissingPictures, []string{sha3 + ".png"}) {
		t.Fatalf("missing %v", res.MissingPictures)
	}
	wantRows(t, db, `SELECT n.subject, i.subject FROM notices n JOIN notice_items i ON i.notice_id = n.id
WHERE n.kind = 'pictures-missing'`, "restore|"+sha3+".png")
}

func TestACrashAtEachStepLeavesTheLiveFileUntouched(t *testing.T) {
	for _, step := range CarrySteps {
		t.Run(step, func(t *testing.T) {
			f := newCarryFiles(t)
			before := fileSum(t, f.live)
			carryCrashAfter = func(s string) bool { return s == step }
			t.Cleanup(func() { carryCrashAfter = nil })
			if _, err := Carry(context.Background(), f.staged, f.live, f.pictures); !errors.Is(err, errCarryCrash) {
				t.Fatalf("no crash: %v", err)
			}
			carryCrashAfter = nil
			if fileSum(t, f.live) != before {
				t.Fatal("the live file changed")
			}
			// The staged file holds none of the carry: the next start begins it again from the start.
			db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
			wantRows(t, db, `SELECT count(*) FROM backups`, "0")
			wantRows(t, db, `SELECT revision FROM dashboards ORDER BY id`, "3", "1")
			wantRows(t, db, `SELECT subject FROM notices WHERE kind = 'restore-failed'`, "stale")
			closeDB(t, db)
			// And it carries in full when started again.
			if _, err := Carry(context.Background(), f.staged, f.live, f.pictures); err != nil {
				t.Fatalf("again after the crash: %v", err)
			}
			if fileSum(t, f.live) != before {
				t.Fatal("the live file changed")
			}
		})
	}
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
			if !errors.As(err, &r) || !strings.Contains(r.Plain(), "restore didn't happen") {
				t.Fatalf("want a plain refusal, got %v", err)
			}
			if fileSum(t, f.live) != live || fileSum(t, f.staged) != staged {
				t.Fatal("a file changed")
			}
		})
	}
}

func TestTodaysFactsThatCantBeReadAreSaidAndTheRestoreGoesAhead(t *testing.T) {
	f := newCarryFiles(t)
	live := openFile(t, f.live, "") // foreign keys off: a damaged file, as it might be
	mustExec(t, live, `DROP TABLE backup_pictures; DROP TABLE version_check`)
	closeDB(t, live)
	before := fileSum(t, f.live)
	res, err := Carry(context.Background(), f.staged, f.live, f.pictures)
	if err != nil {
		t.Fatal(err)
	}
	if fileSum(t, f.live) != before {
		t.Fatal("the live file changed")
	}
	var lost []string
	for _, l := range res.Lost {
		lost = append(lost, l.What)
		if l.Detail == "" {
			t.Errorf("%s: no detail", l.What)
		}
	}
	if !slices.Equal(lost, []string{"backups", "version-check"}) {
		t.Fatalf("lost %v", lost)
	}
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	// As the restored backup had them (none), and said in a notice, one per fact lost.
	wantRows(t, db, `SELECT count(*) FROM backups`, "0")
	wantRows(t, db, `SELECT count(*) FROM version_check`, "0")
	wantRows(t, db, `SELECT subject FROM notices WHERE kind = 'restore-facts-lost' ORDER BY subject`, "backups", "version-check")
	// The rest carried as usual.
	wantRows(t, db, `SELECT last_full_check FROM db_health`, "sound")
	wantRows(t, db, `SELECT subject FROM notices WHERE kind = 'restore-failed'`, "hops-backup-live-1.db.gz")
	wantRows(t, db, `SELECT count(*) FROM pragma_foreign_key_check`, "0")
	list, err := ListNotices(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range list {
		if n.Kind == "restore-facts-lost" && (!n.Known || !strings.Contains(n.Words, "couldn't be read")) {
			t.Errorf("words %q", n.Words)
		}
	}
}

func TestALiveFileThatCantBeReadAtAllLosesEveryFactAndTheRestoreGoesAhead(t *testing.T) {
	f := newCarryFiles(t)
	if err := os.WriteFile(f.live, []byte(strings.Repeat("damaged ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	before := fileSum(t, f.live)
	res, err := Carry(context.Background(), f.staged, f.live, f.pictures)
	if err != nil {
		t.Fatal(err)
	}
	if fileSum(t, f.live) != before {
		t.Fatal("the live file changed")
	}
	if len(res.Lost) != len(carryGroups) {
		t.Fatalf("lost %+v", res.Lost)
	}
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	// The live highest revision couldn't be read: the revisions are still raised past any it could have been.
	wantRows(t, db, `SELECT id, revision > 1000000 FROM dashboards ORDER BY id`, "d1|1", "d2|1")
	wantRows(t, db, `SELECT count(*) FROM notices WHERE kind = 'restore-facts-lost'`, "5")
}

func TestTheCarryReadsALiveFileLeftWithItsWriteAheadLog(t *testing.T) {
	f := newCarryFiles(t)
	// HOPS stopped without folding its log back in: the latest facts are only in hops.db-wal.
	live := openFile(t, f.live, "_pragma=journal_mode(WAL)&_pragma=wal_autocheckpoint(0)")
	mustExec(t, live, `UPDATE backups SET pinned = 0 WHERE id = 1`)
	before := fileSum(t, f.live)
	if _, err := Carry(context.Background(), f.staged, f.live, f.pictures); err != nil {
		t.Fatal(err)
	}
	if fileSum(t, f.live) != before {
		t.Fatal("the live file changed")
	}
	db := openFile(t, f.staged, "")
	wantRows(t, db, `SELECT pinned FROM backups WHERE id = 1`, "0")
}

func TestTheCarryNeverWritesToTheLiveFile(t *testing.T) {
	f := newCarryFiles(t)
	carryAfterAttach = func(ctx context.Context, q querier) {
		if _, err := q.ExecContext(ctx, `DELETE FROM live.notices`); err == nil {
			t.Error("the live file was attached writable")
		}
	}
	t.Cleanup(func() { carryAfterAttach = nil })
	if _, err := Carry(context.Background(), f.staged, f.live, f.pictures); err != nil {
		t.Fatal(err)
	}
}
