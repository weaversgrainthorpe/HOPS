package main

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Review S13 (b), S1: what a start couldn't record about its restore (the notices table refuses writes) is given
// back to be shown this run, each under its own kind and with its own words: a restore that failed, and a note about
// it (here, a restore HOPS finished).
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
	failed := &restoreswap.StagedNotUsable{Err: &store.RestoreStepFailed{Step: store.RestoreStepSwap, Err: errors.New("rename: permission denied")}}
	unsaved, journalLeft := reportRestore(db, restoreAtStart{Err: failed,
		Applied: &store.RestoreApplied{RestoreResult: restoreswap.RestoreResult{Outcome: restoreswap.OutcomeRecoveredApplied, JournalLeft: "held open"}}})
	if journalLeft != "held open" { // a restore that failed says it too (A20-2)
		t.Errorf("why the restore couldn't be tidied up after: %q", journalLeft)
	}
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
	d := kinds["restore-recovered"]
	if !strings.HasPrefix(d.Words, "A restore was interrupted, and HOPS finished it") || d.RaisedAt == 0 {
		t.Errorf("restore-recovered: %+v", d)
	}
}
