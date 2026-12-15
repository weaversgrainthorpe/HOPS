package api

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Phase 3.12 b4a: the router's start runs none of the old code's own start-up passes, whichever database it was
// handed. Each has its own on the tables: the store's upgrade and start-up tidy (icons left over or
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
	r, _, _ := setupOldHarnessForB5eCfg(t, "", &migration, nil, dir, nil, nil)

	var adopted int
	if err := r.db.QueryRow(`SELECT count(*) FROM icons WHERE image_url = '/icons/feedface.svg'`).Scan(&adopted); err != nil || adopted != 0 {
		t.Errorf("the old code's adoption of icon files ran at start: %d (%v)", adopted, err)
	}
}
