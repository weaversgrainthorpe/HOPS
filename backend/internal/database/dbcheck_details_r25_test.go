package database

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/dbcheck"
)

// Fix round 25 (owner, 2026-12-08: "failure technical details should go"): Settings › Database shows each finding in
// plain words with no Details fold, so the technical side of a finding (SQLite's own report of damage, HOPS's own
// names of two linked lists) is written to HOPS's log once, when the check finds it.

func TestCheck_TheDamageReportIsLoggedOnce(t *testing.T) {
	dir := t.TempDir()
	path := damagedCopy(t, dir)
	db := openPlain(t, path)
	bm := NewBackupManager(path)
	logs := captureLogs(t)
	res := bm.CheckDatabase(context.Background(), db, true, dbcheck.CheckByButton)
	if res.Outcome != dbcheck.CheckDamaged {
		t.Fatalf("outcome %q, want damaged", res.Outcome)
	}
	const msg = `msg="database check: what SQLite reports about the damage"`
	if n := strings.Count(logs.String(), msg); n != 1 {
		t.Fatalf("SQLite's report is logged %d times, want once: %s", n, logs.String())
	}
	for _, l := range strings.Split(logs.String(), "\n") {
		if strings.Contains(l, msg) && !strings.Contains(l, "detail=") {
			t.Errorf("logged without the report: %s", l)
		}
	}
}

func TestCheck_ListsWithNoWordsAreNamedInTheLog(t *testing.T) {
	db := openPlain(t, filepath.Join(t.TempDir(), "x.db"))
	for _, q := range []string{`PRAGMA foreign_keys=OFF`, `CREATE TABLE zz_parent (id INTEGER PRIMARY KEY)`,
		`CREATE TABLE zz_child (id INTEGER PRIMARY KEY, p INTEGER REFERENCES zz_parent(id))`, `INSERT INTO zz_child (p) VALUES (7)`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	logs := captureLogs(t)
	var found []dbcheck.CheckFinding
	if err := foreignKeyCheck(context.Background(), db, func(f dbcheck.CheckFinding) { found = append(found, f) }); err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || strings.Contains(found[0].Text, "zz_") {
		t.Fatalf("findings %+v", found)
	}
	if n := strings.Count(logs.String(), `zz_child`); n != 1 || !strings.Contains(logs.String(), `zz_parent`) {
		t.Fatalf("the two lists are logged %d times, want once: %s", n, logs.String())
	}
}
