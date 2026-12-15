package api

import (
	"encoding/json"
	"testing"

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
	router, _ := setupOldHarnessForB5eSeeded(t, statusFixture(t))
	c := newClient(t, router)
	if ns := noticesOf(t, getView(t, c)); len(ns) != 0 {
		t.Errorf("notices = %v, want none", ns)
	}
}
