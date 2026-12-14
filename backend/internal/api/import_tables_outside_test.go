package api

import (
	"fmt"
	"strings"
	"testing"
	"time"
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

// F9 (a): a refused address (link-local, cloud metadata) in a file is never handed to the fetch: refused at once, and
// listed with its address and the old import's words (was TestOutsideFix_RefusedAddressNeverConnected's import part).
// The test router's fetch fails the test if the import asks for it at all; the preview says the same and counts it as
// nothing to copy.
func TestImportTablesRefusedAddressNeverConnected(t *testing.T) {
	for _, icon := range []string{"//169.254.169.254/x.png", "http://169.254.169.254/latest/x.png"} {
		t.Run(icon, func(t *testing.T) {
			_, h, _ := tablesInstall(t, "v2_basic.v31.json")
			c := newClient(t, h)
			d := v2Dash("a1", "Added one", "/added")
			d["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})["entries"].([]interface{})[0].(map[string]interface{})["iconUrl"] = icon
			code, prev := c.importFileWith(v2File(d), map[string]string{"preview": "true"})
			if code != 200 {
				t.Fatalf("preview: %d %v", code, prev)
			}
			row := prev["dashboards"].([]any)[0].(map[string]any)
			if row["copyIcons"] != float64(0) || !strings.Contains(fmt.Sprint(prev), refusedAddressWords) {
				t.Errorf("preview: %v icons to copy (want 0), and want %q said: %v", row["copyIcons"], refusedAddressWords, prev)
			}
			start := time.Now()
			code, resp := c.importFile(v2File(d))
			said := fmt.Sprint(resp["notCarried"], resp["changes"])
			if code != 200 || !strings.Contains(said, "169.254.169.254") || !strings.Contains(said, refusedAddressWords) {
				t.Errorf("import: %d %v %v", code, resp["notCarried"], resp["changes"])
			}
			if strings.Contains(said, "couldn't reach") {
				t.Errorf("a refused address is listed as unreachable: %s", said)
			}
			if took := time.Since(start); took > 4*time.Second {
				t.Errorf("import took %v", took)
			}
		})
	}
}

// refusedAddressWords: why an address HOPS never connects to was removed (the old import's words).
const refusedAddressWords = "HOPS does not connect to that kind of address"
