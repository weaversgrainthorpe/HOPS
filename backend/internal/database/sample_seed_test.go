package database

import (
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The old package's own fresh start seeds the Sample (sampleplace.SampleDoc) and never reseeds a stored document.
// These go with the package in 3.12 b6b; the store's fresh start has its own (store/fresh_install_test.go).

// A fresh, empty data dir is seeded with the native v3 Sample: the stored
// document is v3 at the current layout version, verifies, and start-up's
// migration has nothing to do (no conversion, no archived "original").
func TestFreshInstall_SeedsNativeV3Sample(t *testing.T) {
	db, err := Initialize(filepath.Join(t.TempDir(), "fresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatalf("seeded config is not v3: %v", err)
	}
	if err := configdoc.CheckLayoutVersion(doc); err != nil {
		t.Fatal(err)
	}
	if err := configdoc.VerifyIDs(doc); err != nil {
		t.Fatal(err)
	}
	ds := doc["dashboards"].([]any)
	if len(ds) != 2 {
		t.Fatalf("seeded %d dashboards, want 2 (Sample and Admin tools)", len(ds))
	}
	d := ds[0].(map[string]any)
	if d["path"] != "/sample-3-2" || d["name"] != "Sample 3.2" || d["adminOnly"] != nil {
		t.Fatalf("first seeded dashboard is %v %v (adminOnly %v), want Sample 3.2 at /sample-3-2 for everyone", d["name"], d["path"], d["adminOnly"])
	}
	a := ds[1].(map[string]any)
	if a["path"] != "/admin-tools-3-2" || a["name"] != "Admin tools 3.2" || a["adminOnly"] != true {
		t.Fatalf("second seeded dashboard is %v %v (adminOnly %v), want Admin tools 3.2 at /admin-tools-3-2, Admin only", a["name"], a["path"], a["adminOnly"])
	}
	for _, x := range ds {
		if err := configdoc.VerifyDashboard(x.(map[string]any)); err != nil {
			t.Fatal(err)
		}
	}
	// A fresh install records that the sample is there: the upgrade's one-time add never runs.
	var state string
	if err := db.QueryRow("SELECT state FROM once_markers WHERE name = ?", sampleAddedMarker).Scan(&state); err != nil || state != "done" {
		t.Fatalf("fresh install marker = %q, %v; want done", state, err)
	}
	if add, err := AddSampleOnce(db); err != nil || add.Added {
		t.Fatalf("AddSampleOnce on a fresh install = %+v, %v; want nothing added", add, err)
	}

	backedUp := false
	res, took, err := configdoc.MigrateWithBackup(db, func(string) error { backedUp = true; return nil })
	if err != nil || res.Failed || res.Migrated || took || backedUp {
		t.Fatalf("fresh install ran a migration: res=%+v backedUp=%v err=%v", res, took || backedUp, err)
	}
	var archived int
	if err := db.QueryRow("SELECT COUNT(*) FROM config_archive").Scan(&archived); err != nil {
		t.Fatal(err)
	}
	if archived != 0 {
		t.Fatalf("fresh install archived %d config rows, want 0", archived)
	}
}

// An existing config row is never reseeded.
func TestInitialize_NeverReseedsExistingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.db")
	db, err := Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	const mine = `{"schemaVersion":2,"dashboards":[]}`
	if _, err := db.Exec("UPDATE config SET data = ? WHERE id = 1", mine); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Initialize(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got string
	if err := db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != mine {
		t.Fatalf("existing config was rewritten: %s", got)
	}
}
