package main

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review S13 (b), S1: what a start couldn't record about its restore (the notices table refuses writes) is given
// back to be shown this run, each under its own kind and with its own words: a restore that failed, and damage the
// check at start found, never turned into "couldn't check".
func TestARestoreOutcomeThatCouldntBeRecordedIsShownUnderItsOwnKind(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Create(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER zz_refuse BEFORE INSERT ON notices BEGIN SELECT RAISE(ABORT, 'disk I/O error'); END`); err != nil {
		t.Fatal(err)
	}
	failed := &database.StagedNotUsable{Err: &store.RestoreStepFailed{Step: store.RestoreStepSwap, Err: errors.New("rename: permission denied")}}
	unsaved, _ := reportRestore(db, restoreAtStart{Err: failed,
		Notes: []store.NewNotice{{Kind: "restored-damaged", Detail: "NULL value in t.a; recording this notice: disk I/O error"}}})
	kinds := map[string]store.ShownNotice{}
	for _, n := range unsaved {
		kinds[n.Kind] = store.Shown(n)
	}
	if len(unsaved) != 2 {
		t.Fatalf("%+v", unsaved)
	}
	if f := kinds["restore-failed"]; f.When == "" ||
		!strings.HasPrefix(f.Words, "Couldn't restore a backup when HOPS restarted ("+f.When+"): HOPS couldn't put it in place") {
		w := f.Words
		t.Errorf("restore-failed: %q", w)
	}
	d := kinds["restored-damaged"]
	if !strings.HasPrefix(d.Words, "HOPS found damage in the restored database when it started") ||
		!strings.Contains(d.Detail, "NULL value in t.a") || !strings.Contains(d.Detail, "disk I/O error") || d.RaisedAt == 0 {
		t.Errorf("restored-damaged: %+v", d)
	}
}
