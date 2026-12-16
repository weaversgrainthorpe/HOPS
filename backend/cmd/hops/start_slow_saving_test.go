package main

import (
	"database/sql"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/sqlitefile"
)

// 3.1 told the admin when SQLite wouldn't take its fast way of saving (WAL) for the data folder (a network share,
// say); the start says so again (b6a4), as a fact of this start: a later start that gets WAL says nothing.
func TestAStartWithoutFastSavingSaysSo(t *testing.T) {
	dir := t.TempDir()
	if st := runStart(t, dir, "3.2.0"); st.Outcome.SlowSavingFolder != "" {
		t.Fatalf("a start that got WAL: SlowSavingFolder = %q", st.Outcome.SlowSavingFolder)
	}
	prev := openLiveDB
	t.Cleanup(func() { openLiveDB = prev })
	openLiveDB = func(path string) (*sql.DB, bool, error) {
		db, _, err := sqlitefile.OpenNoting(path)
		return db, false, err // what SQLite answers on a share without shared memory: not WAL
	}
	st := runStart(t, dir, "3.2.0")
	if st.Outcome.SlowSavingFolder != dir {
		t.Fatalf("a start without WAL: SlowSavingFolder = %q, want the data folder %q", st.Outcome.SlowSavingFolder, dir)
	}
	openLiveDB = prev
	if st := runStart(t, dir, "3.2.0"); st.Outcome.SlowSavingFolder != "" {
		t.Fatalf("a later start that got WAL: SlowSavingFolder = %q", st.Outcome.SlowSavingFolder)
	}
}
