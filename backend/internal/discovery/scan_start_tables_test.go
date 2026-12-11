package discovery_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/database"
	"github.com/weaversgrainthorpe/HOPS/internal/discovery"
	"github.com/weaversgrainthorpe/HOPS/internal/settings/settingstest"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	_ "modernc.org/sqlite"
)

// openFile is a new database in a file of the test's own, one connection as HOPS keeps it.
func openFile(t *testing.T, name string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), name)+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// tablesOrchestrator is an orchestrator writing into the real latest-scan tables (store.ScanSink), holding a
// finished scan with one result as the latest.
func tablesOrchestrator(t *testing.T) (*discovery.Orchestrator, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	db := openFile(t, "tables.db")
	if err := store.Create(ctx, db); err != nil {
		t.Fatal(err)
	}
	old := openFile(t, "old.db") // the old store, which a scan started by its run never touches
	if err := database.RunMigrations(old); err != nil {
		t.Fatal(err)
	}
	o := discovery.NewOrchestrator(discovery.NewStore(old), store.ScanSink{DB: db}, settingstest.New())
	t.Cleanup(o.Stop)
	run, err := store.StartScan(ctx, db, store.NewScan{Source: "network", Ranges: "192.0.2.0/24", Intensity: "light", At: 100})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddResult(ctx, db, run, store.NewResult{Host: "192.0.2.9", Port: 80, URL: "http://192.0.2.9/",
		Detector: "core/plex", Confidence: "high", Name: "Plex"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.FinishScan(ctx, db, run, store.ScanEnd{State: "complete", At: 200}); err != nil {
		t.Fatal(err)
	}
	return o, db
}

// M1, in the tables: a start that fails after the clear leaves the new scan there as "not-started", with no
// results (the previous scan's are gone), and the slot free; one whose clear fails leaves the previous scan as it
// was. Either way the refusal says which (StartError).
func TestAStartThatFailsLeavesTheTablesSayingSo(t *testing.T) {
	ctx := context.Background()
	o, db := tablesOrchestrator(t)
	if _, err := db.Exec(`CREATE TRIGGER no_run BEFORE UPDATE OF state ON scan WHEN NEW.state = 'running'
		BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := o.StartScan(discovery.ScanParams{Ranges: "192.0.2.0/30", Intensity: discovery.IntensityLight})
	var se *discovery.StartError
	if !errors.As(err, &se) || se.NothingChanged || se.Words() != discovery.StartFailedText {
		t.Fatalf("a start that failed after the clear: %v, want refused, not started", err)
	}
	got, err := store.ReadScan(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.State != "failed" || got.Failure != "not-started" || got.Ranges != "192.0.2.0/30" ||
		got.FailureWords != discovery.StartFailedText || len(got.Results) != 0 {
		t.Fatalf("the latest scan = %+v, want this one, failed to start, with no results", got)
	}
	if _, err := db.Exec(`DROP TRIGGER no_run`); err != nil {
		t.Fatal(err)
	}

	// The clear itself fails: nothing changed.
	o, db = tablesOrchestrator(t)
	if _, err := db.Exec(`CREATE TRIGGER no_clear BEFORE DELETE ON scan_results BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatal(err)
	}
	_, err = o.StartScan(discovery.ScanParams{Ranges: "192.0.2.0/30", Intensity: discovery.IntensityLight})
	if !errors.As(err, &se) || !se.NothingChanged || se.Words() != discovery.StartNothingChangedText {
		t.Fatalf("a start whose clear failed: %v, want refused, nothing changed", err)
	}
	got, err = store.ReadScan(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.State != "complete" || got.Ranges != "192.0.2.0/24" || len(got.Results) != 1 {
		t.Fatalf("the latest scan = %+v, want the previous one as it was", got)
	}
	if !o.Reserve() {
		t.Fatal("the slot wasn't freed after a refused start")
	}
	o.Release()
}
