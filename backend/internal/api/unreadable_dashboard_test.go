package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// unplacedDash is a current-form dashboard whose tab-level tile has no placement: the
// reviewer's I3 probe (folder contents are unplaced by design; a tab-level
// node never is).
const unplacedDash = `{"id": "pz", "name": "Probe", "path": "/pz", "revision": 1,
	"settings": {"statusChecksEnabled": null, "statusCheckIntervalMinutes": null, "statusCheckTimeoutSeconds": null,
	             "editIdleTimeoutMinutes": null, "animatedFolderBackgrounds": null},
	"tabs": [{"id": "pz-t", "name": "T", "root": {"columns": 48, "children": [
		{"id": "pz-f", "kind": "folder", "name": "F", "size": "medium", "contentSize": "medium",
		 "placement": {"x": 0, "y": 0, "w": 10, "h": 8}, "content": {"children": []}},
		{"id": "pz-a", "kind": "tile", "name": "A", "url": "http://a"}]}}]}`

// Importing it is a 400 naming the node, and nothing is written. On the tables (phase 3.9 b12w): an older HOPS 3 export.
func TestImport_V3NodeWithoutPlacementIs400(t *testing.T) {
	r, router, db := tablesInstall(t, "v2_basic.v31.json")
	c := newClient(t, router)
	var d map[string]interface{}
	if err := json.Unmarshal([]byte(unplacedDash), &d); err != nil {
		t.Fatal(err)
	}
	before, backups := tablesDump(t, db), backupsMade(t, r)
	logs := problemLog(t)
	code, resp := c.importFile(v3ExportOf(t, map[string]interface{}{"layoutVersion": configdoc.LayoutVersion, "dashboards": []interface{}{d}}))
	if code != 400 {
		t.Fatalf("got %d %v, want 400", code, resp)
	}
	t.Logf("REFUSAL %v", resp["error"])
	// Named in the log (HOPS's own check's problem: review 3.6c list r17, R17-2), the refusal in plain words.
	refusedByTheCheck(t, "import", fmt.Sprint(resp["error"]), logs, "pz-a")
	refusedByTheCheck(t, "import", fmt.Sprint(resp["error"]), logs, "placement")
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Error("a refused import changed the stored dashboards or kept a backup")
	}
	if code, v := c.do("GET", "/api/config", nil); code != 200 {
		t.Fatalf("GET /api/config after refused import: %d %v", code, v)
	}
}

// A stored document already holding such a dashboard (written
// before the check existed) still serves GET /api/config: every dashboard is
// served as stored, the unplaced tile included (the renderer shows it as a
// visible placeholder, never silently drops it).
func TestGetConfig_UnplacedNodeIsServedNot500(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	doc := storedDocOldForB5e(t, db)
	var d configdoc.Obj
	if err := json.Unmarshal([]byte(unplacedDash), &d); err != nil {
		t.Fatal(err)
	}
	doc["dashboards"] = append(doc["dashboards"].([]any), d)
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}

	code, v := c.do("GET", "/api/config", nil)
	if code != 200 {
		t.Fatalf("GET /api/config = %d %v, want 200", code, v)
	}
	dashes, _ := v["dashboards"].([]interface{})
	if len(dashes) != 2 || dashes[0].(map[string]interface{})["id"] != "d1" || dashes[1].(map[string]interface{})["id"] != "pz" {
		t.Fatalf("dashboards = %v, want d1 and pz", dashes)
	}
	b, _ := json.Marshal(dashes[1])
	if !strings.Contains(string(b), `"pz-a"`) {
		t.Fatalf("pz served without its unplaced tile: %s", b)
	}
	// Saving it as-is is refused visibly, the node named in the log (review 3.6c list r17, R17-2).
	logs := problemLog(t)
	code, resp := c.do("PUT", "/api/dashboards/pz", map[string]interface{}{"schema": 3, "dashboard": dashes[1], "revision": 1, "layoutVersion": configdoc.LayoutVersion})
	if code != 400 {
		t.Fatalf("save of unplaced tile: %d %v", code, resp)
	}
	refusedByTheCheck(t, "save", fmt.Sprint(resp["error"]), logs, "pz-a")
	refusedByTheCheck(t, "save", fmt.Sprint(resp["error"]), logs, "placement")
}
