package api

import (
	"fmt"
	"testing"
)

// legacyDashWithID is legacyDash for dashboard id, with child ids derived from
// it so several dashboards never share a tab/group/entry id.
func legacyDashWithID(id, name string) map[string]interface{} {
	return map[string]interface{}{
		"id": id, "name": name, "path": "/" + id, "order": 0,
		"tabs": []interface{}{map[string]interface{}{
			"id": id + "-t1", "name": "Tab", "order": 0,
			"groups": []interface{}{map[string]interface{}{
				"id": id + "-g1", "name": "Group", "order": 0,
				"entries": []interface{}{map[string]interface{}{
					"id": id + "-e1", "name": "Example", "url": "https://example.com", "order": 0,
				}},
			}},
		}},
	}
}

func backupCount(t *testing.T, c *apiClient) int {
	t.Helper()
	code, resp := c.do("GET", "/api/backups", nil)
	if code != 200 {
		t.Fatalf("list backups: %d %v", code, resp)
	}
	l, _ := resp["backups"].([]interface{})
	return len(l)
}

// --- I1: a dashboard deleted elsewhere must not silently come back ---------

func TestDashboardDeletedElsewhereIsNotResurrected(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	stale := v3Body(t, c, "d2") // browser A: holds d2 at its stored revision
	rev := stale["revision"]

	// Browser B deletes d2.
	if code, r := c.do("DELETE", fmt.Sprintf("/api/dashboards/d2?revision=%v", rev), nil); code != 200 {
		t.Fatalf("B delete: %d %v", code, r)
	}
	before := tablesDump(t, db)

	// A saves its stale copy of d2: refused, never brought back.
	stale["name"] = "Renamed by A"
	code, resp := v3Put(c, "d2", stale, rev)
	if code != 404 {
		t.Fatalf("stale resurrect: %d %v", code, resp)
	}
	assertNothingChanged(t, db, before, "a stale save of a deleted dashboard")
	for _, tr := range tablesTrees(t, db) {
		if tr.Dashboard.ID == "d2" {
			t.Fatal("d2 resurrected")
		}
	}

	// A genuinely new dashboard is still created.
	code, resp = c.do("POST", "/api/dashboards", map[string]interface{}{"name": "Third", "path": "/d3"})
	if code != 200 || resp["revision"] != float64(1) {
		t.Fatalf("new dashboard: %d %v", code, resp)
	}
}

// (I2, a rejected change takes no backup: TestBackupsTablesRefusedChangeTakesNoBackup.)

// --- I5: every dashboard save refuses ids used twice or left out ------------
// On the tables. The old document's last case (a stored document already holding an id twice, written back by a
// settings save) is gone: the tables can't hold an id twice (each tab's and item's id is its table's primary key).

func TestWriters_RefuseDuplicateOrMissingIDs(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seed(t, db)
	addD2(t, db)
	before := tablesDump(t, db)
	const same = `it is the same as a tab, tile or folder on another dashboard; reload the page and make the change again.`

	// PUT /api/dashboards/d2: d2's tab reuses d1's tab id.
	d2 := v3Body(t, c, "d2")
	firstTab(d2)["id"] = "t1"
	logs := problemLog(t)
	code, resp := v3Put(c, "d2", d2, d2["revision"])
	refusedOnTables(t, "tab dup", code, resp, logs, "d2", `Couldn't save the dashboard, nothing was changed: the "Tab" tab: `+same,
		"a dashboard change was refused", `id "t1" is already used`)
	// PUT /api/dashboards/d1: an id-less tile.
	d := v3Body(t, c, "d1")
	n := tablesTile("x", 0, 18)
	delete(n, "id")
	addToFirstTab(d, n)
	logs = problemLog(t)
	code, resp = v3Put(c, "d1", d, d["revision"])
	const left = `Not saved: this page left out a setting HOPS needs ("id") on the tile "x" on the "Tab" tab; reload the page, then make your change again.`
	if code != 400 || resp["error"] != left {
		t.Fatalf("id-less tile: %d %v, want 400 %q", code, resp, left)
	}
	loggedLine(t, "id-less tile", logs, "dashboard save: a required setting left out", "dashboard=d1", "field=id")
	// PUT /api/dashboards/d1: a folder reuses d2's folder id.
	d = v3Body(t, c, "d1")
	wireItemOfKind(d, "folder")["id"] = "d2-g1"
	logs = problemLog(t)
	code, resp = v3Put(c, "d1", d, d["revision"])
	refusedOnTables(t, "folder dup", code, resp, logs, "d1", `Couldn't save the dashboard, nothing was changed: the folder "Group" on the "Tab" tab: `+same,
		"a dashboard change was refused", `id "d2-g1" is already used`)
	assertNothingChanged(t, db, before, "a refused save")
}
