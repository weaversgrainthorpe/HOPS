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
	for _, icon := range []string{"//169.254.169.254/x.png", "http://169.254.169.254/latest/x.png", `https:\\169.254.169.254\x.png`} {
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

// F9 (e): the preview counts every form of an outside picture, and leaves out a Dashboard Icon HOPS ships (a tile's
// icon here: a dashboard has no icon of its own; was TestOutsideFix_PreviewCounts, on the old copy's
// importOutsideCounts).
func TestImportTablesPreviewCountsEveryFormOfOutsidePicture(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	file := tablesV3FileOf(t, func(cfg map[string]interface{}, tile map[string]interface{}) {
		d := dashOf(cfg)
		d["background"] = map[string]interface{}{"type": "slideshow", "images": []interface{}{"//192.0.2.1/a.jpg", `https:\\192.0.2.1\b.jpg`}}
		tile["iconUrl"] = "https:192.0.2.1/i.png"
		d["tabs"].([]interface{})[0].(map[string]interface{})["iconUrl"] = jellyfinCDN
	})
	code, prev := c.importFileWith(file, map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	row := prev["dashboards"].([]any)[0].(map[string]any)
	if row["copyBackgrounds"] != float64(2) || row["copyIcons"] != float64(1) {
		t.Errorf("counts %v backgrounds, %v icons; want 2 and 1 (%v)", row["copyBackgrounds"], row["copyIcons"], prev)
	}
}

// The preview counts each icon once (Task 9.59, fault 9): copyIn's tileIcons is how many of counts' other icons are at
// web addresses on other sites, so the dialog leaves them out of "brought in as they are". 2 tiles that share a picture
// are 2 of the counts' icons and 1 picture to copy; an address HOPS refuses is neither.
func TestImportTablesPreviewCountsAnOutsideIconOnce(t *testing.T) {
	_, h, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, h)
	d := v2Dash("a1", "Added one", "/added")
	group := d["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})
	tile := func(id string, icon map[string]interface{}) map[string]interface{} {
		out := map[string]interface{}{"id": id, "name": id, "url": "http://192.168.1.5/" + id}
		for k, v := range icon {
			out[k] = v
		}
		return out
	}
	group["entries"] = []interface{}{
		tile("shared-1", map[string]interface{}{"iconUrl": "http://pictures.example.invalid/x.png"}),
		tile("shared-2", map[string]interface{}{"iconUrl": "http://pictures.example.invalid/x.png"}),
		tile("built-in", map[string]interface{}{"icon": "mdi:server"}),
		tile("refused", map[string]interface{}{"iconUrl": "http://169.254.169.254/x.png"}),
	}
	code, prev := c.importFileWith(v2File(d), map[string]string{"preview": "true"})
	if code != 200 {
		t.Fatalf("preview: %d %v", code, prev)
	}
	counts, copyIn := prev["counts"].(map[string]any), prev["copyIn"].(map[string]any)
	if counts["otherIcons"] != float64(4) || copyIn["icons"] != float64(1) || copyIn["tileIcons"] != float64(2) {
		t.Errorf("counts %v, copyIn %v; want 4 other icons (v2Dash has a tile more), 2 of them (1 picture) at other sites", counts, copyIn)
	}
}

// F9 (b): a host NAME whose address HOPS never connects to (link-local, cloud metadata) can't be known until the fetch
// looks it up; refused at the dial, it is still listed as refused, with the same words, never as "couldn't reach"
// (phase 3.9 b12u). The import's own fetch runs with a stub resolver: nothing is dialled.
func TestImportTablesRefusedHostNameListedAsRefused(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	r.importFetch = blockedNameFetch()
	c := newClient(t, h)
	d := v2Dash("a1", "Added one", "/added")
	d["tabs"].([]interface{})[0].(map[string]interface{})["groups"].([]interface{})[0].(map[string]interface{})["entries"].([]interface{})[0].(map[string]interface{})["iconUrl"] = "http://pictures.example.invalid/x.png"
	code, resp := c.importFile(v2File(d))
	said := fmt.Sprint(resp["notCarried"], resp["changes"])
	if code != 200 || !strings.Contains(said, "pictures.example.invalid") || !strings.Contains(said, refusedAddressWords) {
		t.Errorf("import: %d %v %v", code, resp["notCarried"], resp["changes"])
	}
	if strings.Contains(said, "couldn't reach") {
		t.Errorf("a refused host name is listed as unreachable: %s", said)
	}
}
