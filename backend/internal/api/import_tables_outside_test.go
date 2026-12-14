package api

import (
	"testing"
)

// Outside pictures at an import, on the tables (phase 3.9 b12r; were the import parts of outside_pictures_fix1_test.go's
// tests on the old copy).

// F9 (b): a skipped dashboard's pictures are never fetched (was TestOutsideFix_SkippedDashboardNeverFetched).
func TestImportTablesSkippedDashboardNeverFetched(t *testing.T) {
	site := newPicSite(t)
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	var asked []string
	r.importFetch = localSiteFetch(t, site.srv, &asked)
	c := newClient(t, h)
	d := v2Dash("a1", "Added one", "/added")
	d["iconUrl"] = site.url("/sky.png")
	code, resp := c.importFileWith(v2File(d), map[string]string{"choices": `["skip"]`, "targets": `[""]`})
	if code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	if len(asked) != 0 || site.hits.Load() != 0 {
		t.Errorf("a skipped dashboard's picture was fetched: %v (%d hits)", asked, site.hits.Load())
	}
}
