package api

import (
	"net/http"
	"testing"
)

// Phase 3.9 b12d: export, import and factory reset run only on the tables. A running HOPS always has them open
// (main.go); a router built without them (only a test builds one) answers each of the three with a plain 500 that
// says it is a fault in HOPS and where to report it, logs why, and changes nothing. It never panics, and never falls
// back to the old copy.
func TestImportExportResetWithoutTablesArePlain500(t *testing.T) {
	h, db := setupOldHarnessForB5e(t)
	seedOldForB5e(t, db)
	before := storedDocJSON(t, db)
	c := newClient(t, h)
	logs := logsTo(t)

	cases := []struct {
		what, lead, logged string
		call               func() (int, map[string]interface{})
	}{
		{"export one", "Couldn't export the dashboards", "export: asked of a router without its tables",
			func() (int, map[string]interface{}) { return c.do("GET", "/api/config/export?dashboardId=d1", nil) }},
		{"export all", "Couldn't export the dashboards", "export: asked of a router without its tables",
			func() (int, map[string]interface{}) { return c.do("GET", "/api/config/export?scope=dashboards", nil) }},
		{"import", "Couldn't import the file", "import: asked of a router without its tables",
			func() (int, map[string]interface{}) { return c.importFile([]byte(`{"dashboards": []}`)) }},
		{"import preview", "Couldn't import the file", "import: asked of a router without its tables",
			func() (int, map[string]interface{}) {
				return c.importFileWith([]byte(`{"dashboards": []}`), map[string]string{"preview": "true"})
			}},
		{"factory reset", "Couldn't do the factory reset", "factory reset: asked of a router without its tables",
			func() (int, map[string]interface{}) { return c.do("POST", "/api/config/reset", nil) }},
	}
	for _, tc := range cases {
		logs.Reset()
		code, resp := tc.call()
		msg, _ := resp["error"].(string)
		if code != http.StatusInternalServerError || msg != scanNoTablesWords(tc.lead) {
			t.Errorf("%s: got %d %q\nwant 500 %q", tc.what, code, msg, scanNoTablesWords(tc.lead))
		}
		loggedOnce(t, tc.what, logs, tc.logged)
	}
	if storedDocJSON(t, db) != before {
		t.Error("something was changed")
	}
}
