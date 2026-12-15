package api

import (
	"strings"
	"testing"
)

// While start-up's upgrade has failed, an export and an import are refused as every other request on the
// dashboards is (TestGetConfig_MigrationFailed503): the upgrade's own words, nothing changed, no backup.
func TestExportImport_MigrationFailed503(t *testing.T) {
	plain := "The upgrade stopped and changed nothing"
	router, db := setupTestRouterWithUpgrade(t, UpgradeOutcome{Failed: true, Plain: plain})
	c := newClient(t, router)
	before := tablesDump(t, db)

	code, body := c.raw("GET", "/api/config/export", nil, "")
	if code != 503 || strings.Contains(string(body), `"dashboards"`) {
		t.Errorf("export: %d %s", code, body)
	}
	code, resp := c.importFile([]byte(`{"dashboards":[]}`))
	if code != 503 || resp["error"] != "migration_failed" || resp["kind"] != UpgradeFailedKind || resp["backupHint"] != plain+"." {
		t.Errorf("import: %d %v", code, resp)
	}
	assertNothingChanged(t, db, before, "an export and an import while the upgrade has failed")
	if n := tableCount(t, db, `SELECT count(*) FROM backups WHERE reason <> 'before-upgrade'`); n != 0 {
		t.Fatalf("a refused import made %d backups", n)
	}
}
