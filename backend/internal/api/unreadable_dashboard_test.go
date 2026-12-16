package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// unplacedDash is a current-form dashboard (as31 makes it 3.1's) whose tab-level tile has no placement: the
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
	// As 3.0 and 3.1 wrote it (as31; Task 3.12 b9c: no release wrote an older-form file in this HOPS's layout).
	file := v3ExportOf(t, as31(t, map[string]interface{}{"layoutVersion": configdoc.LayoutVersion, "dashboards": []interface{}{d}}))
	code, resp := c.importFile(file)
	if code != 400 {
		t.Fatalf("got %d %v, want 400", code, resp)
	}
	t.Logf("REFUSAL %v", resp["error"])
	// Named in the log (HOPS's own check's problem: review 3.6c list r17, R17-2), the refusal in plain words.
	// A 3.1 file's tabs are brought up to date first (configdoc.UpgradeLayout), whose check names the node by its place
	// on the tab, the second child of the first tab (pz-a), and the message names its dashboard and tab.
	refusedByTheCheck(t, "import", fmt.Sprint(resp["error"]), logs, "tabs[0].children[1]: placement is null")
	if msg := fmt.Sprint(resp["error"]); !strings.Contains(msg, `the dashboard "Probe"`) || !strings.Contains(msg, `its "T" tab`) {
		t.Errorf("the refusal doesn't name the dashboard and its tab: %q", msg)
	}
	if tablesDump(t, db) != before || backupsMade(t, r) != backups {
		t.Error("a refused import changed the stored dashboards or kept a backup")
	}
	if code, v := c.do("GET", "/api/config", nil); code != 200 {
		t.Fatalf("GET /api/config after refused import: %d %v", code, v)
	}
}
