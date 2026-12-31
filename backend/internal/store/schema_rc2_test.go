package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The database's tables are fixed since 3.2.0-rc2 (review of Task 9.02, R02-1; owner, 2026-12-30): a computer that ran
// rc2 or a later test copy keeps the tables it made then, and Restore compares each table's text with what HOPS makes and
// refuses any difference, so one changed list of allowed values would make none of its backups usable.

// rc2Tables is the text of every table and index as rc2 makes them (testdata, never rewritten), in its order.
func rc2Tables(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "schema_3.2.0-rc2.sql"))
	if err != nil {
		t.Fatal(err)
	}
	_, ddl, ok := strings.Cut(string(b), "\n\n") // after the file's own note
	if !ok || strings.Count(ddl, "CREATE TABLE ") < 40 {
		t.Fatalf("rc2's tables aren't in the file: %d of them", strings.Count(ddl, "CREATE TABLE "))
	}
	return ddl
}

func TestTheTablesAreThoseOfRC2(t *testing.T) {
	tables, err := Schema()
	if err != nil {
		t.Fatal(err)
	}
	var now strings.Builder
	for _, tb := range tables {
		now.WriteString(strings.Join(tb.DDL(), ";\n") + ";\n\n")
	}
	want, got := strings.Split(rc2Tables(t), "\n"), strings.Split(now.String(), "\n")
	for i := range max(len(want), len(got)) {
		if i >= len(want) || i >= len(got) || want[i] != got[i] {
			t.Fatalf("line %d of the tables' text isn't rc2's:\n got %.300q\nwant %.300q", i+1, lineOf(got, i), lineOf(want, i))
		}
	}
}

func lineOf(lines []string, i int) string {
	if i < len(lines) {
		return lines[i]
	}
	return ""
}

// asRC2MadeIt is the database raw with every table's text as rc2 makes it.
func asRC2MadeIt(t *testing.T, raw []byte) []byte {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "rc2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	mustExec(t, db, rc2Tables(t))
	rows, err := db.Query(`SELECT name, sql FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	change := "PRAGMA writable_schema = ON;"
	for rows.Next() {
		var name, text string
		if err := rows.Scan(&name, &text); err != nil {
			t.Fatal(err)
		}
		change += "UPDATE sqlite_schema SET sql = '" + strings.ReplaceAll(text, "'", "''") + "' WHERE type = 'table' AND name = '" + name + "';"
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return changedDatabase(t, raw, change+"PRAGMA writable_schema = OFF")
}

// A backup of a database rc2 made can be added from its file and restored.
func TestABackupRC2MadeRestores(t *testing.T) {
	ctx := context.Background()
	old := newBackupFixture(t)
	mustExec(t, old.db, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'boss', '$2a$10$today', 0)`)
	entries := zipEntries(t, buildArchive(t, old, old.make(t, backupByYou).FileName))
	file := rezip(t, withDatabase(t, entries, asRC2MadeIt(t, entries[archiveDBName])))

	f := newBackupFixture(t)
	mustExec(t, f.db, `INSERT INTO admin (id, username, password_hash, must_change_password) VALUES (1, 'boss', '$2a$10$today', 0)`)
	added, err := f.s.AddFromFile(ctx, bytes.NewReader(file), testLimits)
	if err != nil {
		var d interface{ Detail() string }
		errors.As(err, &d)
		t.Fatalf("adding it: %v (%v)", err, d)
	}
	if _, err := f.s.StageRestore(ctx, added.Backup.FileName, newHash); err != nil {
		t.Fatalf("restoring it: %v", err)
	}
}
