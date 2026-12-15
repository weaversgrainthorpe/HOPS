package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/config"
	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// statusDash is a v2 dashboard (ids prefixed by p) with one tile whose
// statusCheck is sc (nil = absent) and whose type is typ ("" = link).
func statusDash(p, name string, sc map[string]interface{}, typ string) map[string]interface{} {
	tile := map[string]interface{}{"id": p + "-e", "name": "Tile", "url": "https://example.com/" + p, "order": 0}
	if sc != nil {
		tile["statusCheck"] = sc
	}
	if typ != "" {
		tile["type"] = typ
	}
	return map[string]interface{}{
		"id": p, "name": name, "path": "/" + p, "order": 0,
		"tabs": []interface{}{map[string]interface{}{
			"id": p + "-t", "name": "Tab", "order": 0,
			"groups": []interface{}{map[string]interface{}{
				"id": p + "-g", "name": "Group", "order": 0,
				"entries": []interface{}{tile},
			}},
		}},
	}
}

// statusDoc migrates the v2 dashboards and applies each dashboard's
// statusChecksEnabled gate (nil = Enabled), returning the stored JSON. As in
// the conversion, a ticked tile is On and every other tile Off.
func statusDoc(t *testing.T, dashes []map[string]interface{}, gates map[string]interface{}) string {
	t.Helper()
	list := make([]any, len(dashes))
	for i, d := range dashes {
		list[i] = d
	}
	doc, err := configdoc.MigrateV2(configdoc.Obj{"dashboards": list})
	if err != nil {
		t.Fatal(err)
	}
	for id, d := range storedDashboards(doc) {
		if v, ok := gates[id]; ok {
			d["settings"].(configdoc.Obj)["statusChecksEnabled"] = v
		}
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// restartRouter builds a fresh Router over the same database, as a process
// restart would (the startup migration is a no-op on a v3 document).
func restartRouter(t *testing.T, db *sql.DB) http.Handler {
	t.Helper()
	migration, err := configdoc.MigrateOnStartup(db)
	if err != nil {
		t.Fatal(err)
	}
	svc := testLiveSettings(t, nil, nil)
	cfg := &config.Config{DataDir: t.TempDir()}
	r, h := NewRouter(db, restartSignIns(t, svc), cfg, svc, time.Now(), testOrchestrator(t, svc), migration)
	runOldStartPasses(r, migration)   // the tests of the old code's own areas (old_start_passes_test.go)
	r.importFetch = noOutsideFetch(t) // no test contacts anything outside this computer (import_fetch_guard_test.go)
	return h
}

func noticesOf(t *testing.T, v map[string]interface{}) []map[string]interface{} {
	t.Helper()
	if _, has := v["notices"]; !has {
		return nil // absent when there are none
	}
	raw, ok := v["notices"].([]interface{})
	if !ok || len(raw) == 0 {
		t.Fatalf("GET /api/config notices is %#v, want a non-empty list or absent", v["notices"])
	}
	out := make([]map[string]interface{}, len(raw))
	for i, n := range raw {
		out[i] = n.(map[string]interface{})
	}
	return out
}

// statusFixture: Alpha is Disabled with its tile On; Beta is Enabled with its
// tile Off; Gamma is Enabled with its tile On; Zeta is Enabled and its tile has
// no setting (Off).
func statusFixture(t *testing.T) string {
	on := map[string]interface{}{"type": "http", "enabled": true}
	off := map[string]interface{}{"type": "http", "enabled": false}
	return statusDoc(t, []map[string]interface{}{
		statusDash("da", "Alpha", on, ""),
		statusDash("db", "Beta", off, ""),
		statusDash("dc", "Gamma", on, ""),
		statusDash("df", "Zeta", nil, ""),
	}, map[string]interface{}{"da": false})
}

// Status checks raise no notice, whatever the gates and tiles say: the
// model needs no announcement and a blocked tile is reported on the settings
// page instead.
func TestNotices_NoStatusCheckNotice(t *testing.T) {
	router, _ := setupTestRouterSeeded(t, statusFixture(t))
	c := newClient(t, router)
	if ns := noticesOf(t, getView(t, c)); len(ns) != 0 {
		t.Errorf("notices = %v, want none", ns)
	}
}
