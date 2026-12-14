package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Phase 3.9 b12j: on the tables, Auto-match icons runs inside the import's one transaction, so HOPS's own icons that
// can't be read fail the whole import: nothing changes, and the answer says so in the import's own words, as every
// other save does when HOPS's own database fails it, never a raw error (was TestImport_IconMatchingFailureIsSurfaced,
// on the old copy, where matching was a step after the save and could fail alone).
func TestImportTablesBrokenIconsChangeNothing(t *testing.T) {
	_, h, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	before := tablesDump(t, db)
	if _, err := db.Exec("ALTER TABLE icons RENAME TO icons_broken"); err != nil {
		t.Fatalf("couldn't break the icons table: %v", err)
	}
	homer := []byte("title: X\nservices:\n  - name: A\n    items:\n      - name: B\n        url: https://b.example\n")
	code, resp := c.importFileWith(homer, map[string]string{"autoMatchIcons": "true"})
	all, _ := json.Marshal(resp)
	if code != http.StatusInternalServerError || !strings.Contains(string(all), "Couldn't import the file, nothing was changed. Try again; if it keeps happening, restart HOPS from Settings › Global settings") {
		t.Errorf("got %d %s", code, all)
	}
	for _, raw := range []string{"no such table", "sql:", "icons_broken", "please report"} {
		if strings.Contains(string(all), raw) {
			t.Errorf("the answer holds %q: %s", raw, all)
		}
	}
	if _, err := db.Exec("ALTER TABLE icons_broken RENAME TO icons"); err != nil {
		t.Fatal(err)
	}
	if after := tablesDump(t, db); after != before {
		t.Error("the failed import changed the dashboards")
	}
}
