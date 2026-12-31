package main

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/restoreswap"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// Fix round 25 (owner, 2026-12-08: "failure technical details should go"): the start-up page and the notices show no
// Details fold, so what a start refused or undid keeps its technical side in HOPS's log, written once, when it happens.

func captureStartLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// Data a newer HOPS last used: the page says so in plain words; the log says what HOPS read.
func TestARefusalForNewerDataIsLogged(t *testing.T) {
	logs := captureStartLogs(t)
	if f := newerData("3.2.0", "3.3.0", "data_facts.last_run_version 3.3.0"); strings.Contains(f.Plain(), "data_facts") {
		t.Fatalf("%q", f.Plain())
	}
	if n := strings.Count(logs.String(), "data_facts.last_run_version 3.3.0"); n != 1 {
		t.Fatalf("logged %d times, want once: %s", n, logs.String())
	}
}

// A restore interrupted and undone at this start: the notice says it in plain words; what the undo found is logged.
func TestAnUndoneRestoreIsLoggedWithWhatTheUndoFound(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "hops.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Create(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	logs := captureStartLogs(t)
	const found = "The restore that was undone couldn't be put aside, so it was deleted"
	unsaved, _ := reportRestore(db, restoreAtStart{Applied: &store.RestoreApplied{RestoreResult: restoreswap.RestoreResult{
		Outcome: restoreswap.OutcomeUndone, Detail: found}}})
	if len(unsaved) != 0 {
		t.Fatalf("unsaved %+v", unsaved)
	}
	if n := strings.Count(logs.String(), found); n != 1 {
		t.Fatalf("what the undo found is logged %d times, want once: %s", n, logs.String())
	}
}
