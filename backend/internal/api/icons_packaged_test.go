package api

import (
	"encoding/json"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// "Where used" for packaged icons (a Dashboard Icons image or an Iconify name).

type packagedUsageResp struct {
	Icons    map[string][]map[string]any `json:"icons"`
	Packaged *struct {
		Images map[string][]map[string]any `json:"images"`
		Names  map[string][]map[string]any `json:"names"`
	} `json:"packaged"`
}

func TestIconUsageCoversPackagedIcons(t *testing.T) {
	router, db := setupTestRouter(t)
	c := newClient(t, router)
	seedIconRows(t, db)
	node := func(id, name string, kv ...string) map[string]any {
		n := map[string]any{"id": id, "kind": "tile", "name": name, "url": "http://x", "size": "small",
			"placement": map[string]any{"x": 0.0, "y": 0.0, "w": 1.0, "h": 1.0}}
		for i := 0; i+1 < len(kv); i += 2 {
			n[kv[i]] = kv[i+1]
		}
		return n
	}
	doc := configdoc.Obj{
		"schemaVersion": 3.0,
		"layoutVersion": float64(configdoc.LayoutVersion),
		"dashboards": []any{
			map[string]any{"id": "d1", "name": "Home", "path": "/home", "revision": 1.0, "icon": "mdi:home", "tabs": []any{
				map[string]any{"id": "tab1", "name": "Main", "icon": "mdi:server", "root": map[string]any{"columns": 24.0,
					"children": []any{
						node("t1", "Plex", "iconUrl", "/api/icons/dashboard/plex.svg"),
						node("t2", "Plex 2", "iconUrl", "/api/icons/dashboard/plex.svg"),
						node("t3", "Server", "icon", "mdi:server"),
						// The image wins: its Iconify name is not shown, so not "used".
						node("t4", "Both", "icon", "mdi:shield", "iconUrl", "/icons/a.png"),
					}}},
			}},
		},
	}
	if err := configdoc.Save(db, doc); err != nil {
		t.Fatal(err)
	}
	w := c.rawReq("GET", "/api/icons/usage", nil, "")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	var u packagedUsageResp
	if err := json.Unmarshal(w.Body.Bytes(), &u); err != nil {
		t.Fatal(err)
	}
	if u.Packaged == nil || u.Packaged.Images == nil || u.Packaged.Names == nil {
		t.Fatalf("packaged usage missing: %s", w.Body.String())
	}
	if got := u.Packaged.Images["/api/icons/dashboard/plex.svg"]; len(got) != 2 || got[0]["dashboard"] != "Home" || got[0]["kind"] != "tile" {
		t.Errorf("plex usage: %v", got)
	}
	if _, ok := u.Packaged.Images["/icons/a.png"]; ok {
		t.Error("uploaded images are not packaged")
	}
	srv := u.Packaged.Names["mdi:server"]
	kinds := map[string]int{}
	for _, x := range srv {
		kinds[x["kind"].(string)]++
	}
	if kinds["tile"] != 1 || kinds["tab"] != 1 || len(srv) != 2 {
		t.Errorf("mdi:server usage: %v", srv)
	}
	if got := u.Packaged.Names["mdi:home"]; len(got) != 1 || got[0]["kind"] != "dashboard" {
		t.Errorf("mdi:home usage: %v", got)
	}
	if _, ok := u.Packaged.Names["mdi:shield"]; ok {
		t.Error("an Iconify name hidden by an image is not counted as used")
	}
	// The uploads map is unchanged.
	if got := u.Icons["ia"]; len(got) != 1 {
		t.Errorf("uploads usage of ia: %v", got)
	}
}
