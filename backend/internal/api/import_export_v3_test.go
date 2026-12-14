package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"gopkg.in/yaml.v3"
)

// legacyDetect is a deliberately frozen, verbatim copy of the v2.2.1
// converters.DetectFormat branches for YAML and JSON-object detection. It
// stands in for an older HOPS install receiving a v3 export.
func legacyDetect(data []byte) (string, error) {
	var yamlMap map[string]interface{}
	if err := yaml.Unmarshal(data, &yamlMap); err == nil {
		if _, hasServices := yamlMap["services"]; hasServices {
			return "homer", nil
		}
		if _, hasSections := yamlMap["sections"]; hasSections {
			return "dashy", nil
		}
	}
	var jsonMap map[string]interface{}
	if err := json.Unmarshal(data, &jsonMap); err == nil {
		if _, hasDashboards := jsonMap["dashboards"]; hasDashboards {
			return "hops", nil
		}
	}
	var jsonArray []map[string]interface{}
	if err := json.Unmarshal(data, &jsonArray); err == nil {
		if len(jsonArray) > 0 {
			first := jsonArray[0]
			if _, hasTitle := first["title"]; hasTitle {
				if _, hasURL := first["url"]; hasURL {
					return "heimdall", nil
				}
			}
		}
	}
	return "", fmt.Errorf("unknown dashboard format")
}

func TestExportEnvelope_RejectedByV2Detector(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	for _, q := range []string{"", "?dashboardId=d1"} {
		data := c.export(q)
		got, err := legacyDetect(data)
		if err == nil && got == "hops" {
			t.Errorf("export%s is accepted by the v2.2.1 detector as %q", q, got)
		}
	}
}

func TestExportImport_MigrationFailed503(t *testing.T) {
	router, db := setupTestRouterWithMigration(t, &configdoc.MigrationResult{Failed: true})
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

func TestImport_IconMatchingFailureIsSurfaced(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	if _, err := db.Exec("DROP TABLE icons"); err != nil {
		t.Skipf("cannot break icons table: %v", err)
	}
	homer := []byte("title: X\nservices:\n  - name: A\n    items:\n      - name: B\n        url: https://b.example\n")
	code, resp := c.importFileWith(homer, map[string]string{"autoMatchIcons": "true"})
	if code != 200 {
		t.Fatalf("got %d %v", code, resp)
	}
	// Review 3.6c list r5, R5-1: said once, plainly, under Check these (the page words the line from this flag); the
	// raw error is only in the log, never in the message or any field.
	if f, _ := resp["iconMatchFailed"].(bool); !f {
		t.Fatalf("iconMatchFailed missing: %v", resp)
	}
	all, _ := json.Marshal(resp)
	for _, raw := range []string{"no such table", "Icon auto-matching skipped", "iconMatchError", "sql:"} {
		if strings.Contains(string(all), raw) {
			t.Errorf("the answer holds %q: %s", raw, all)
		}
	}
}
