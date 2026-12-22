package store

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task 5.B1b, W1: the report's "N settings left over from HOPS 2, which HOPS 3 never used" counts only keys HOPS 2
// wrote that no HOPS 3 release wrote itself, and only what HOPS 3 never used. A setup 3.1 made itself (its Sample, its
// editor's order, a status check's type and interval, a place's z) has none; 3.0 data an early 3.0 build carried over
// from HOPS 2 has HOPS 2's own group keys and dashboard colour; HOPS 2 data has those, and HOPS 2's interval and
// showStatus (3.0 and 3.1 wrote those too, so only HOPS 2's count).
func leftoversOf(t *testing.T, doc configdoc.Obj) int {
	t.Helper()
	got, err := convertInto(t, created(t), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range got.conv.Changes {
		if c.Kind == ChangeLeftovers {
			n += c.Count
		}
	}
	return n
}

func TestLeftoversCountOnlyHOPS2sOwn(t *testing.T) {
	t.Run("data 3.0 and 3.1 made: none", func(t *testing.T) {
		// A 3.x export (order on every item and tab, a status check's type and interval) and HOPS 2 data as 3.1
		// brought it in (its form, its own keys).
		for _, f := range []string{"v3_showcase_export", "v2_messy.v31", "v2_basic.v31"} {
			if n := leftoversOf(t, rawFixture(t, "configdoc/testdata/"+f+".json")); n != 0 {
				t.Errorf("%s: %d leftovers counted, want none", f, n)
			}
		}
		// Every key 3.1's editor wrote on a tile, a note and a tab: none is HOPS 2's.
		doc := rawFixture(t, "configdoc/testdata/v2_basic.v31.json")
		tab := doc["dashboards"].([]any)[0].(map[string]any)["tabs"].([]any)[0].(map[string]any)
		tab["order"] = 0
		kids := tab["root"].(map[string]any)
		kids["children"] = append(kids["children"].([]any),
			map[string]any{"kind": "tile", "id": "w1-tile", "type": "link", "name": "NAS", "url": "https://nas.example.lan/",
				"size": "medium", "order": 0, "placement": map[string]any{"x": 0, "y": 8, "w": 2, "h": 2, "z": 1},
				"statusCheck": map[string]any{"type": "http", "enabled": true, "interval": 60}},
			map[string]any{"kind": "tile", "id": "w1-note", "type": "note", "name": "Read me", "size": "medium", "order": 1,
				"showStatus": false, "placement": map[string]any{"x": 2, "y": 8, "w": 2, "h": 2}})
		if n := leftoversOf(t, doc); n != 0 {
			t.Errorf("3.1's own keys: %d leftovers counted, want none", n)
		}
	})
	t.Run("3.0 data carrying HOPS 2's own keys: counted", func(t *testing.T) {
		// What an early 3.0 build carried over from HOPS 2 unconverted (configdoc legacyKeys) and HOPS 2's dashboard
		// colour (3.1's known fields: "v2 dashboard colour; carried, unused").
		doc := rawFixture(t, "configdoc/testdata/v2_basic.v31.json")
		d := doc["dashboards"].([]any)[0].(map[string]any)
		d["theme"] = map[string]any{"color": "#223344", "opacity": 0.8}
		g := d["tabs"].([]any)[0].(map[string]any)["root"].(map[string]any)["children"].([]any)[0].(map[string]any)
		g["collapsed"], g["displayStyle"], g["width"], g["_sourceGroupId"] = true, "folder", "third", "g9"
		if n := leftoversOf(t, doc); n != 5 {
			t.Errorf("%d leftovers counted, want 5 (4 group keys and the dashboard colour)", n)
		}
	})
	t.Run("HOPS 2 data: HOPS 2's interval, showStatus and dashboard colour", func(t *testing.T) {
		// v2_basic: one status check's interval (30). real_weavers: one (60).
		for f, want := range map[string]int{"v2_basic": 1, "real_weavers": 1, "real_sample": 0} {
			if n := leftoversOf(t, rawFixture(t, "configdoc/testdata/"+f+".json")); n != want {
				t.Errorf("%s: %d leftovers counted, want %d", f, n, want)
			}
		}
		doc := rawFixture(t, "configdoc/testdata/v2_basic.json")
		d := doc["dashboards"].([]any)[0].(map[string]any)
		d["theme"] = map[string]any{"color": "#223344", "opacity": 0.8}
		e := d["tabs"].([]any)[0].(map[string]any)["groups"].([]any)[0].(map[string]any)["entries"].([]any)[1].(map[string]any)
		e["showStatus"] = true
		if n := leftoversOf(t, doc); n != 3 {
			t.Errorf("%d leftovers counted, want 3 (an interval, a showStatus, the dashboard colour)", n)
		}
	})
}
