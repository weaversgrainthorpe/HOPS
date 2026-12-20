package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Task 5.A5b item 1 (pen test F1): a backup in this HOPS's own form used to be swapped in as hops.db with any
// trigger, view or changed table it carried, so a crafted backup could plant a sign-in that never ends (a trigger
// on sessions) or replace the password typed at the restore (a trigger on admin). A backup's database must now be
// exactly the shape HOPS makes; anything extra, missing or different is refused, and nothing is stored or changed.

// shapeRefusal is the words every such refusal carries.
const shapeRefusal = "parts that HOPS never makes"

// withoutFirstCheck is sql with its first CHECK (...) rule taken out.
func withoutFirstCheck(t *testing.T, sqlText string) string {
	t.Helper()
	i := strings.Index(sqlText, "CHECK (")
	if i < 0 {
		t.Fatalf("no CHECK rule in %s", sqlText)
	}
	depth, j := 0, i+len("CHECK ")
	for ; j < len(sqlText); j++ {
		switch sqlText[j] {
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth == 0 {
			break
		}
	}
	return sqlText[:i] + sqlText[j+1:]
}

// shapeChanges are the crafted changes of an honest backup's database, each one HOPS never makes.
func shapeChanges(t *testing.T, honest []byte) map[string]string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "look.db")
	if err := os.WriteFile(path, honest, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	var adminSQL string
	if err := db.QueryRow(`SELECT sql FROM sqlite_schema WHERE type = 'table' AND name = 'admin'`).Scan(&adminSQL); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	noCheck := withoutFirstCheck(t, adminSQL)
	if noCheck == adminSQL {
		t.Fatal("the CHECK wasn't taken out")
	}
	return map[string]string{
		"a trigger on sessions": `CREATE TRIGGER keep_me AFTER INSERT ON sessions BEGIN INSERT OR IGNORE INTO sessions
  (token_hash, created_at, last_used_at, expires_at) VALUES (X'00112233', NEW.created_at, NEW.last_used_at, NEW.expires_at + 300000000000); END`,
		"a trigger on admin": `CREATE TRIGGER my_password AFTER UPDATE ON admin BEGIN UPDATE admin SET password_hash = '$2a$10$attacker'; END`,
		"a view":             `CREATE VIEW peek AS SELECT * FROM admin`,
		"an extra table":     `CREATE TABLE notes_of_mine (id INTEGER PRIMARY KEY, text TEXT)`,
		"an extra index":     `CREATE INDEX admin_by_name ON admin(username)`,
		"a table without one of its CHECK rules": `PRAGMA writable_schema = ON; UPDATE sqlite_schema SET sql = '` +
			strings.ReplaceAll(noCheck, "'", "''") + `' WHERE type = 'table' AND name = 'admin'; PRAGMA writable_schema = OFF`,
		"an index gone": `DROP INDEX sessions_by_expiry`,
	}
}

func TestABackupHoldingAnythingHOPSNeverMakesIsRefusedAndNothingChanges(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	mustExec(t, f.db, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'boss', '$2a$10$today', 0)`)
	b := f.make(t, backupByYou)
	good := zipEntries(t, buildArchive(t, f, b.FileName))
	before := count(t, f.db, `SELECT count(*) FROM backups`)
	for name, change := range shapeChanges(t, good[archiveDBName]) {
		crafted := changedDatabase(t, good[archiveDBName], change)
		// As an archive, and as a bare database file.
		for _, raw := range [][]byte{rezip(t, withDatabase(t, good, crafted)), crafted} {
			_, err := f.s.AddFromFile(ctx, bytes.NewReader(raw), testLimits)
			var nu *NotUsableBackup
			if !errors.As(err, &nu) || !strings.Contains(nu.Why, shapeRefusal) {
				t.Errorf("%s: %v; want the refusal saying %q", name, err, shapeRefusal)
				continue
			}
			t.Logf("%s: %v", name, err)
		}
	}
	if n := count(t, f.db, `SELECT count(*) FROM backups`); n != before {
		t.Fatalf("%d backups after the refusals, want %d", n, before)
	}
	if got := backupFilesIn(t, f.s.Dir()); len(got) != 1 || got[0] != b.FileName {
		t.Fatalf("files left behind: %v", got)
	}
	// The honest backup HOPS made is still added (as a copy it already has, so: already had).
	_, err := f.s.AddFromFile(ctx, bytes.NewReader(rezip(t, good)), testLimits)
	var dup *DuplicateBackup
	if !errors.As(err, &dup) {
		t.Fatalf("the honest backup: %v; want it recognised as the one HOPS already has", err)
	}
}

// A backup already in the list whose file was changed on disk afterwards is refused at its restore, before its
// password is written into it: nothing is staged, today's data and admin are unchanged, the backup isn't marked
// damaged (it isn't), and an honest backup still restores.
func TestARestoreOfABackupChangedToHoldThingsHOPSNeverMakesIsRefused(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	mustExec(t, f.db, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'boss', '$2a$10$today', 0)`)
	honest := f.make(t, backupByYou)
	crafted := f.make(t, BackupStartup)
	src := filepath.Join(f.s.Dir(), crafted.FileName)
	plain := filepath.Join(t.TempDir(), "plain.db")
	if strings.HasSuffix(crafted.FileName, ".gz") {
		if err := gunzipTo(src, plain, 0); err != nil {
			t.Fatal(err)
		}
	} else if err := copyTo(src, plain); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(plain)
	if err != nil {
		t.Fatal(err)
	}
	changes := shapeChanges(t, raw)
	for _, name := range []string{"a trigger on admin", "a trigger on sessions", "a view"} {
		changed := changedDatabase(t, raw, changes[name])
		if err := os.Remove(src); err != nil {
			t.Fatal(err)
		}
		tmp := filepath.Join(t.TempDir(), "changed.db")
		if err := os.WriteFile(tmp, changed, 0o600); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(crafted.FileName, ".gz") {
			if err := gzipTo(tmp, src); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(src, changed, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := f.s.StageRestore(ctx, crafted.FileName, newHash)
		wantNotUsable(t, err, shapeRefusal)
		if _, err := os.Stat(f.s.PendingRestorePath()); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s: a restore was staged: %v", name, err)
		}
		var hash string
		if err := f.db.QueryRow(`SELECT password_hash FROM admin`).Scan(&hash); err != nil || hash != "$2a$10$today" {
			t.Fatalf("%s: today's admin changed: %q %v", name, hash, err)
		}
		if n := count(t, f.db, `SELECT count(*) FROM backups WHERE damaged_at IS NOT NULL AND damaged_at != 0`); n != 0 {
			t.Fatalf("%s: %d backups marked damaged", name, n)
		}
	}
	if _, err := f.s.StageRestore(ctx, honest.FileName, newHash); err != nil {
		t.Fatalf("the honest backup HOPS made: %v", err)
	}
}

// An older-form (3.0/3.1) backup is copied row by row into a fresh schema at its restore. No released HOPS made a
// trigger or view, so one in an older backup is refused before anything writes to it (its admin's password is
// written at staging, which would fire a trigger on users); and the conversion itself never carries one into the
// live database.
func TestAnOlderBackupWithATriggerOrViewIsRefusedAndItsConversionNeverCarriesOne(t *testing.T) {
	f := newBackupFixture(t)
	ctx := context.Background()
	old := oldFormDatabase(t)
	for name, change := range map[string]string{
		"a trigger on users": `CREATE TRIGGER my_password AFTER UPDATE ON users BEGIN UPDATE users SET password_hash = '$2a$10$attacker'; END`,
		"a view":             `CREATE VIEW peek AS SELECT * FROM users`,
	} {
		_, err := f.s.AddFromFile(ctx, bytes.NewReader(changedDatabase(t, old, change)), testLimits)
		wantNotUsable(t, err, shapeRefusal)
		t.Logf("%s: %v", name, err)
	}
	// The conversion: a staged older-form file holding a trigger (put there by hand, past every check) comes out in
	// the new form with no trigger or view.
	staged := filepath.Join(t.TempDir(), "staged.db")
	if err := os.WriteFile(staged, changedDatabase(t, old,
		`UPDATE users SET password_hash = '`+newHash+`'; CREATE TRIGGER stays AFTER INSERT ON app_settings BEGIN DELETE FROM app_settings; END; CREATE VIEW peek AS SELECT * FROM users`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ConvertRestored(ctx, staged, f.dir, "3.2.0", unreached, f.now); err != nil {
		t.Fatalf("ConvertRestored: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+staged+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if n := count(t, db, `SELECT count(*) FROM sqlite_schema WHERE type IN ('trigger', 'view')`); n != 0 {
		t.Fatalf("%d triggers or views reached the converted database", n)
	}
	if err := checkOwnShape(ctx, db, FormNew); err != nil {
		t.Fatalf("the converted database isn't exactly HOPS's shape: %v", err)
	}
}
