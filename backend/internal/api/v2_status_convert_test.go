package api

import (
	"encoding/json"
	"fmt"
	"testing"
)

// A v2 import converts the same way and raises no notice.
func TestV2Import_TickedTilesOnOthersOff(t *testing.T) {
	// On the tables (phase 3.9 b12w): each imported dashboard's one tile read from an export, by the dashboard's name.
	r, router, _ := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	on := map[string]interface{}{"type": "http", "enabled": true}
	b, _ := json.Marshal(map[string]interface{}{"dashboards": []interface{}{
		statusDash("dx", "Imported", nil, ""), statusDash("dy", "Ticked", on, ""),
	}})
	// The install's own upgrade notice is there before; the import adds none.
	before := fmt.Sprint(noticesOf(t, getView(t, c)))
	if code, resp := c.importFile(b); code != 200 {
		t.Fatalf("import: %d %v", code, resp)
	}
	got := map[string]any{}
	for _, x := range fileDashboards(exportAllOf(t, r)) {
		d := x.(map[string]any)
		f := d["tabs"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)
		tile := f["folder"].(map[string]any)["items"].([]any)[0].(map[string]any)
		got[fmt.Sprint(d["name"])] = tile["link"].(map[string]any)["statusCheck"]
	}
	for name, wantOn := range map[string]bool{"Imported": false, "Ticked": true} {
		if got[name] != wantOn {
			t.Errorf("the tile of %q: status check %v, want %v", name, got[name], wantOn)
		}
	}
	if ns := fmt.Sprint(noticesOf(t, getView(t, c))); ns != before {
		t.Errorf("notices after a v2 import: %v, want none added to %v", ns, before)
	}
}
