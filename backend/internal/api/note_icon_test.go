package api

import (
	"net/http"
	"testing"
)

// Batch T part 3: a note tile may carry an icon (the tile's own icon fields).
// The save accepts it, and export/import keeps it. On the tables (phase 3.9 b12w): the export imported as Keep both.
func TestNoteTile_IconSavesAndRoundTrips(t *testing.T) {
	saved, imp := roundTripFirstTile(t, func(tile map[string]any) {
		delete(tile, "link")
		tile["kind"] = "note"
		tile["note"] = map[string]any{"noteDroop": false}
		tile["icon"] = "mdi:note-text"
		tile["iconBgColor"] = "#ffffff"
		tile["iconOpacity"] = 0.5
	})
	for what, n := range map[string]map[string]any{"stored": saved, "imported copy": imp} {
		if n["kind"] != "note" || n["icon"] != "mdi:note-text" || n["iconBgColor"] != "#ffffff" || n["iconOpacity"] != 0.5 {
			t.Errorf("%s note lost its icon fields: %v", what, n)
		}
	}
}

// A note's icon is checked like any tile's: one HOPS doesn't have is refused (on the tables, phase 3.9 b12w).
func TestNoteTile_BadIconRefused(t *testing.T) {
	_, router, _ := tablesInstall(t, "v2_basic.v31.json")
	session, csrf := loginTestUserWithCSRF(t, router)
	d := wireOf(t, router, session, "d1")
	f := d["tabs"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)
	tile := f["folder"].(map[string]any)["items"].([]any)[0].(map[string]any)
	delete(tile, "link")
	tile["kind"] = "note"
	tile["note"] = map[string]any{"noteDroop": false}
	tile["icon"] = "javascript:alert(1)"
	if code, resp := send(t, router, http.MethodPut, "/api/dashboards/d1", saveBody(d, d["revision"]), session, csrf); code != 400 {
		t.Errorf("a note's bad icon: %d %v, want 400", code, resp)
	}
}
