package api

import (
	"encoding/json"
	"strings"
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
	doc, err := migrateV2Doc(configdoc.Obj{"dashboards": list})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range doc["dashboards"].([]any) {
		d := x.(configdoc.Obj)
		if v, ok := gates[d["id"].(string)]; ok {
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
// page instead. On the tables, the upgrade of this data raises exactly one
// notice, the upgrade's report, and none of its lines is about status checks.
func TestNotices_NoStatusCheckNotice(t *testing.T) {
	router, _ := setupTestRouterSeeded(t, statusFixture(t))
	c := newClient(t, router)
	ns := noticesOf(t, getView(t, c))
	if len(ns) != 1 || ns[0]["kind"] != "upgrade-changes" || ns[0]["report"] != true {
		t.Fatalf("notices = %v, want exactly the upgrade's report", ns)
	}
	lines, ok := ns[0]["lines"].([]interface{})
	if !ok || len(lines) == 0 {
		t.Fatalf("the upgrade's report has no lines: %v", ns[0])
	}
	for _, l := range lines {
		text, _ := l.(map[string]interface{})["text"].(string)
		if text == "" || strings.Contains(strings.ToLower(text), "status check") {
			t.Errorf("report line %q: want words, and none about status checks", text)
		}
	}
}
