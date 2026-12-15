package api

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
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
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	addD2OldForB5e(t, db)
	stale := v3BodyOldForB5e(t, c, "d2") // browser A: holds d2 at revision 1

	// Browser B deletes d2.
	if code, r := c.do("DELETE", "/api/dashboards/d2?revision=1", nil); code != 200 {
		t.Fatalf("B delete: %d %v", code, r)
	}
	before := storedRawOldForB5e(db)

	// A saves its stale copy of d2: refused, never brought back.
	stale["name"] = "Renamed by A"
	code, resp := v3PutOldForB5e(c, "d2", stale, 1)
	if code != 404 {
		t.Fatalf("stale resurrect: %d %v", code, resp)
	}
	if storedRawOldForB5e(db) != before {
		t.Fatal("rejected save changed the stored doc")
	}
	for _, d := range dashList(storedDocOldForB5e(t, db)) {
		if d["id"] == "d2" {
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

// --- I5: every stored-doc writer refuses a document with bad ids ------------

func TestWriters_RefuseDuplicateOrMissingIDs(t *testing.T) {
	router, db := setupOldHarnessForB5e(t)
	c := newClient(t, router)
	seedOldForB5e(t, db)
	addD2OldForB5e(t, db)
	before := storedRawOldForB5e(db)
	logs := logsTo(t)

	// PUT /api/dashboards/d2: d2's tab reuses d1's tab id.
	d2 := v3BodyOldForB5e(t, c, "d2")
	d2["tabs"].([]interface{})[0].(map[string]interface{})["id"] = "t1"
	code, resp := v3PutOldForB5e(c, "d2", d2, 1)
	faultLogged(t, "tab dup", code, resp, computeDocFaultText, logs, `duplicate id \"t1\"`)
	// PUT /api/dashboards/d1: an id-less tile.
	d := v3BodyOldForB5e(t, c, "d1")
	rootOf(d)["children"] = append(rootOf(d)["children"].([]interface{}), map[string]interface{}{
		"kind": "tile", "name": "NoID", "url": "http://x", "placement": map[string]interface{}{"x": 0, "y": 9, "w": 1, "h": 1}})
	if code, resp = v3PutOldForB5e(c, "d1", d, 1); code != 400 {
		t.Fatalf("id-less tile: %d %v", code, resp)
	}
	// PUT /api/dashboards/d1: a folder reuses d2's folder id.
	d = v3BodyOldForB5e(t, c, "d1")
	rootOf(d)["children"].([]interface{})[0].(map[string]interface{})["id"] = "d2-g1"
	code, resp = v3PutOldForB5e(c, "d1", d, 1)
	faultLogged(t, "dashboard dup", code, resp, computeDocFaultText, logs, `duplicate id \"d2-g1\"`)
	if storedRawOldForB5e(db) != before {
		t.Fatal("a rejected write changed the stored doc")
	}

	// A stored doc that already holds a duplicate: a settings save refuses to write it back.
	doc, err := configdoc.Load(db)
	if err != nil {
		t.Fatal(err)
	}
	sd2 := storedDashboards(doc)["d2"]
	sd2["tabs"].([]interface{})[0].(configdoc.Obj)["id"] = "t1"
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	before = storedRawOldForB5e(db)
	logs.Reset()
	code, resp = putSettingsOldForB5e(t, c, "d1", map[string]interface{}{"statusCheckIntervalMinutes": 9}, 1)
	faultLogged(t, "settings over dup doc", code, resp, computeDocFaultText, logs, `duplicate id \"t1\"`)
	if storedRawOldForB5e(db) != before {
		t.Fatal("a rejected write changed the stored doc")
	}
}
