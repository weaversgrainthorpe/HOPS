package api

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Phase 3.12 b4a: the router's start runs none of the old code's own start-up passes, whichever database it was
// handed and whether or not the look-only preview is on (this harness is not the preview, as a release build after
// the switch is gone). Each has its own on the tables: the store's upgrade and start-up tidy (icons left over or
// without a library row, outside pictures copied in once, the 3.2 category rename, stored keys, tiles set to Medium,
// folders made bigger, HOPS 2's settings: lines of the upgrade's list), the store's notices, and the tables' check at
// start (SetUpgradeOutcome).
func TestNewRouterRunsNoOldStartPasses(t *testing.T) {
	dir := t.TempDir()
	icons := filepath.Join(dir, "icons")
	if err := os.MkdirAll(icons, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(icons, "feedface.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	migration := configdoc.MigrationResult{
		Migrated:    true,
		SizeChanges: []configdoc.SizeChange{{Path: "home", DashboardID: "home", TileID: "t1", TileName: "Router"}},
		V2Globals:   []configdoc.V2Global{{Setting: configdoc.V2CustomCSS, Value: "body{}"}},
	}
	r, _, _ := setupTestRouterStart(t, "", &migration, nil, dir, nil, nil, false)

	if rows := iconRowsByURL(t, r, "/icons/feedface.svg"); len(rows) != 0 {
		t.Errorf("the old code's adoption of icon files ran at start: %+v", rows)
	}
	if s := r.backupManager.CheckStatus(); s.Last != nil || s.Running {
		t.Errorf("the old code's database check ran at start: %+v", s)
	}
	if n, ok := r.sizeNotes.notice(); ok {
		t.Errorf("the old migration's tiles-set-to-Medium notice was raised: %+v", n)
	}
	if n, ok := r.v2Notes.notice(); ok {
		t.Errorf("the old migration's HOPS 2 settings notice was raised: %+v", n)
	}
	if n, ok := r.grownNotes.notice(); ok {
		t.Errorf("the old migration's folders-made-bigger notice was raised: %+v", n)
	}
}

// Phase 3.12 b4a: once the tables hold the backups (SetStore), the old manager's automatic clean-ups wait for good,
// whether or not the look-only preview is on: it knows no pin of the tables, and would delete files they still list.
func TestOldBackupCleanupsHeldOnceTheTablesHoldTheBackups(t *testing.T) {
	r, _, _ := setupTestRouterInDir(t, t.TempDir())
	if w := r.backupManager.CleanupWait(); !w.IsZero() {
		t.Fatalf("with no tables, the old manager's clean-ups are released: they wait until %v", w)
	}
	tr, _, _ := tablesInstall(t, "v2_basic.v31.json")
	if w := tr.backupManager.CleanupWait(); w.Before(time.Now().AddDate(50, 0, 0)) {
		t.Errorf("on the tables, the old manager's clean-ups must wait for good: they wait until %v", w)
	}
}
