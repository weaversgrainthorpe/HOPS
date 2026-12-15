package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

func TestExportImport_MigrationFailed503(t *testing.T) {
	router, db := setupOldHarnessForB5eWithMigration(t, &configdoc.MigrationResult{Failed: true})
	c := newClient(t, router)
	var before string
	db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&before)

	code, _ := c.raw("GET", "/api/config/export", nil, "")
	if code != 503 {
		t.Errorf("export: %d", code)
	}
	code, resp := c.importFile([]byte(`{"dashboards":[]}`))
	if code != 503 || resp["error"] != "migration_failed" {
		t.Errorf("import: %d %v", code, resp)
	}
	var after string
	db.QueryRow("SELECT data FROM config WHERE id = 1").Scan(&after)
	if before != after {
		t.Error("config row changed")
	}
}
