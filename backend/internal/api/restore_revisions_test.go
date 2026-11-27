package api

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/database"
)

// The "restore ABA" case: an editor opened d1 at revision 1, others saved it
// to 3, then a backup from revision 1 was restored. Without the floor, the
// restored d1 is at revision 1 again and the stale editor's save (base 1) is
// accepted over the restore. With it, the restored revisions are raised past
// the highest one before the restore, so that save is refused.
func TestRestore_StaleRevisionRefusedAfterRestore(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db) // d1 at revision 1
	c := newClient(t, router)
	dir, _, name := backupsOf(t, c) // the backup holds d1 at revision 1
	dbPath := filepath.Join(filepath.Dir(dir), "hops.db")

	for rev := 1; rev <= 2; rev++ { // saved elsewhere: d1 goes to 3
		d := v3Body(t, c, "d1")
		d["name"] = "Saved elsewhere"
		if code, resp := v3Put(c, "d1", d, rev); code != 200 {
			t.Fatalf("save %d: %d %v", rev, code, resp)
		}
	}
	if code, resp := c.do("POST", "/api/backups/"+name, restoreBody); code != 200 {
		t.Fatalf("restore: %d %v", code, resp)
	}

	// The next start: the staged file is the database; the floor is applied.
	restored, err := sql.Open("sqlite", database.PendingRestorePath(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	before := storedDashboards(mustLoad(t, restored))["d1"]
	if ce := checkRevision("d1", before, float64(1)); ce != nil {
		t.Fatalf("setup: the restored d1 should be at revision 1 before the floor, got %v", before["revision"])
	}
	n, err := database.ApplyRevisionFloor(restored, dbPath)
	if err != nil || n != 1 {
		t.Fatalf("ApplyRevisionFloor: %d %v", n, err)
	}
	after := storedDashboards(mustLoad(t, restored))["d1"]
	if after["revision"] != float64(4) {
		t.Fatalf("restored d1 revision = %v, want 4 (past the 3 before the restore)", after["revision"])
	}
	// The stale editor's save (base 1), and any base before the restore, is refused.
	for _, base := range []float64{1, 2, 3} {
		if ce := checkRevision("d1", after, base); ce == nil || ce.status != 409 {
			t.Fatalf("a stale base %v was accepted after the restore", base)
		}
	}
	// The floor is used once.
	if _, err := os.Stat(dbPath + database.RevisionFloorSuffix); !os.IsNotExist(err) {
		t.Fatalf("floor left behind: %v", err)
	}
	if n, err := database.ApplyRevisionFloor(restored, dbPath); n != 0 || err != nil {
		t.Fatalf("second apply: %d %v", n, err)
	}
}

// A discarded restore leaves no floor behind.
func TestRestore_DiscardRemovesTheFloor(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
	c := newClient(t, router)
	dir, _, name := backupsOf(t, c)
	floor := filepath.Join(filepath.Dir(dir), "hops.db") + database.RevisionFloorSuffix
	if code, resp := c.do("POST", "/api/backups/"+name, restoreBody); code != 200 {
		t.Fatalf("restore: %d %v", code, resp)
	}
	if raw, err := os.ReadFile(floor); err != nil || string(raw) != "1" {
		t.Fatalf("floor: %q %v", raw, err)
	}
	if code, resp := c.do("DELETE", "/api/backups/pending-restore", nil); code != 200 {
		t.Fatalf("discard: %d %v", code, resp)
	}
	if _, err := os.Stat(floor); !os.IsNotExist(err) {
		t.Fatalf("floor kept after discard: %v", err)
	}
}

// A factory reset raises the Sample's revisions past the ones before it.
func TestReset_RevisionsRaisedPastTheOldOnes(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
	c := newClient(t, router)
	for rev := 1; rev <= 4; rev++ {
		d := v3Body(t, c, "d1")
		d["name"] = "Busy"
		if code, resp := v3Put(c, "d1", d, rev); code != 200 {
			t.Fatalf("save: %d %v", code, resp)
		}
	}
	if code, resp := c.do("POST", "/api/config/reset", nil); code != 200 {
		t.Fatalf("reset: %d %v", code, resp)
	}
	for _, d := range dashList(storedDoc(t, db)) {
		if n, _ := intRevision(d["revision"]); n <= 5 {
			t.Fatalf("Sample dashboard %v kept revision %v (an editor could hold it)", d["id"], d["revision"])
		}
	}
}

func mustLoad(t *testing.T, db *sql.DB) configdoc.Obj {
	t.Helper()
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// Review M-3: a write made after the restore was staged is covered too: at start, the floor is
// raised to the outgoing database's highest revision before the restore replaces it.
func TestRestore_FloorCoversWritesAfterStaging(t *testing.T) {
	router, db := setupTestRouter(t)
	seed(t, db)
	c := newClient(t, router)
	dir, _, name := backupsOf(t, c)
	dbPath := filepath.Join(filepath.Dir(dir), "hops.db")
	if code, resp := c.do("POST", "/api/backups/"+name, restoreBody); code != 200 {
		t.Fatalf("restore: %d %v", code, resp)
	}
	// The outgoing database, with d1 saved to revision 9 after staging.
	raw, err := os.ReadFile(database.PendingRestorePath(dbPath))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	doc := mustLoad(t, out)
	storedDashboards(doc)["d1"]["revision"] = 9
	if err := configdoc.Save(out, doc); err != nil {
		t.Fatal(err)
	}
	out.Close()

	database.RaiseFloorFromOutgoing(dbPath)
	if got, _ := os.ReadFile(dbPath + database.RevisionFloorSuffix); string(got) != "9" {
		t.Fatalf("floor = %q, want 9", got)
	}
}

// Review M-4: when no revisions from before the restore can be read, the restore says so (the
// notice), once, rather than only in a log line.
func TestRestore_UnknownFloorIsSaid(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hops.db")
	if err := os.WriteFile(dbPath+database.RevisionFloorSuffix, []byte("unknown"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, db := setupTestRouter(t)
	seed(t, db)
	if _, err := database.ApplyRevisionFloor(db, dbPath); !errors.Is(err, database.ErrFloorUnknown) {
		t.Fatalf("want ErrFloorUnknown, got %v", err)
	}
	if _, err := os.Stat(dbPath + database.RevisionFloorSuffix); !os.IsNotExist(err) {
		t.Fatal("an unknown floor is said once, then removed")
	}
}
