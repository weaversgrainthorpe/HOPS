package store

import (
	"context"
	"testing"
	"time"
)

// Phase 3.10 b4 (R3: never claim history that was wiped): a restore and a factory reset empty every tile's status
// result, so "Failure history started on …" (Settings › Dashboards › Dead links) starts again at that moment, in the
// same transaction. Both fixtures start with a tracking start of 2 ms after 1970 and a kept result.

func trackingSince(t *testing.T, q querier) int64 {
	t.Helper()
	f, err := ReadDataFacts(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return f.StatusTrackingSinceAt
}

func TestARestoreStartsTheFailureHistoryAgain(t *testing.T) {
	f := newCarryFiles(t)
	before := time.Now().UnixMilli()
	mustCarry(t, f)
	after := time.Now().UnixMilli()
	db := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	wantRows(t, db, `SELECT count(*) FROM tile_status`, "0")
	if got := trackingSince(t, db); got < before || got > after {
		t.Fatalf("tracking since %d after the restore, want the restore's moment (%d..%d)", got, before, after)
	}
}

func TestAFactoryResetStartsTheFailureHistoryAgain(t *testing.T) {
	f := resetFixture(t)
	before := time.Now().UnixMilli()
	if _, err := f.s.FactoryReset(context.Background(), FactoryResetOptions{}); err != nil {
		t.Fatal(err)
	}
	after := time.Now().UnixMilli()
	if n := count(t, f.db, `SELECT count(*) FROM tile_status`); n != 0 {
		t.Fatalf("%d status results after the reset", n)
	}
	if got := trackingSince(t, f.db); got < before || got > after {
		t.Fatalf("tracking since %d after the reset, want the reset's moment (%d..%d)", got, before, after)
	}
}

// A restore whose data has no record of when tracking began is refused rather than leaving the date unknown.
func TestARestoreWithNoDataFactsIsNeverQuietlyUndated(t *testing.T) {
	f := newCarryFiles(t)
	staged := openFile(t, f.staged, "_pragma=foreign_keys(1)")
	mustExec(t, staged, `DELETE FROM data_facts`)
	closeDB(t, staged)
	if _, err := Carry(context.Background(), f.staged, f.live, f.pictures); err == nil {
		t.Fatal("a restore with no data_facts row went ahead")
	}
}
