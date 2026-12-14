package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/store"
)

// A file whose tab-level folder is below its minimum (hand-made, or stored before the minimum) is made bigger as it
// comes in, what it then overlaps pushed down, and the result lists it: never refused, never imported squashed, never
// silent (was TestImport_V3UndersizedFolderEnlargedAndListed, on the old copy; phase 3.9 b12q). Here a 3.x export.
func TestImportTablesV3UndersizedFolderEnlargedAndListed(t *testing.T) {
	file := tablesV3FileOf(t, func(cfg, _ map[string]interface{}) {
		undersize(t, rootOf(dashOf(cfg)))
	})
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	checkEnlarged(t, r, h, file, "First")
}

// The same for an export of this HOPS (the current form): its folder below its minimum is made bigger and listed.
func TestImportTablesCurrentFileUndersizedFolderEnlargedAndListed(t *testing.T) {
	r, h, _ := tablesInstall(t, "v2_basic.v31.json")
	if code, res := newClient(t, h).importFile(tablesV3FileOf(t, func(_, _ map[string]interface{}) {})); code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	var file map[string]interface{}
	if err := json.Unmarshal(exportOf(t, r, idOf(t, r, "First")), &file); err != nil {
		t.Fatal(err)
	}
	d := file["content"].(map[string]interface{})["dashboards"].([]interface{})[0].(map[string]interface{})
	d["name"], d["path"] = "Second", "/second"
	tab := d["tabs"].([]interface{})[0].(map[string]interface{})
	var kids []interface{}
	for _, k := range tab["items"].([]interface{}) {
		if m := k.(map[string]interface{}); m["kind"] == "folder" {
			m["name"] = "Media"
			m["folder"].(map[string]interface{})["contentSize"] = "medium"
			m["placement"] = map[string]interface{}{"x": 0, "y": 0, "w": 4, "h": 8}
			kids = append(kids, m)
		}
	}
	if len(kids) != 1 {
		t.Fatalf("the export has %d tab-level folders, want 1", len(kids))
	}
	kids = append(kids, map[string]interface{}{"id": "router", "kind": "link", "name": "Router", "size": "small",
		"placement": map[string]interface{}{"x": 4, "y": 0}, "link": map[string]interface{}{"url": "http://router.example.lan"}})
	tab["items"] = kids
	b, _ := json.Marshal(file)
	checkEnlarged(t, r, h, b, "Second")
}

// undersize makes the first tab-level folder of root "Media", of medium contents, 4 wide and 8 high (below the 6×8
// least for Medium), and puts the tile "Router" beside it, where it grows.
func undersize(t *testing.T, root map[string]interface{}) {
	t.Helper()
	var kids []interface{}
	for _, k := range root["children"].([]interface{}) {
		if g := k.(map[string]interface{}); g["kind"] == "folder" {
			g["name"], g["contentSize"] = "Media", "medium"
			g["placement"] = map[string]interface{}{"x": 0, "y": 0, "w": 4, "h": 8}
			kids = append(kids, g)
			break
		}
	}
	if len(kids) == 0 {
		t.Fatal("the file has no tab-level folder")
	}
	root["children"] = append(kids, tileJSON("Router", 2, 0))
}

// checkEnlarged imports file and checks the folder "Media" of the dashboard name came in 6×8, the tile "Router" no
// longer under it, and its line said once, in the upgrade list's words (store WordsFor: "the tab", where the old
// copy said "its tab"), with no grid numbers.
func checkEnlarged(t *testing.T, r *Router, h http.Handler, file []byte, name string) {
	t.Helper()
	code, res := newClient(t, h).importFile(file)
	if code != 200 {
		t.Fatalf("import: %d %v", code, res)
	}
	t.Logf("IMPORT result (a folder below its minimum): %s", res["message"])
	want := `Dashboard "` + name + `", tab "Tab": the folder "Media" was slightly too narrow for HOPS 3.2, so it is now a ` +
		`little wider, and the tile "Router" moved down to make room. Nothing was lost. Nothing to do, but you may want to ` +
		`look at the tab and tidy it.`
	found := 0
	for _, l := range stringsOf(res["changes"]) {
		t.Logf("IMPORT line (You may want to look at): %s", l)
		if l == want {
			found++
		}
	}
	if found != 1 {
		t.Errorf("the folder's line, said %d times, want once:\n%s", found, want)
	}
	if all, _ := json.Marshal(res); strings.Contains(string(all), "×") {
		t.Errorf("grid numbers in the answer: %s", all)
	}
	var out map[string]interface{}
	if err := json.Unmarshal(exportOf(t, r, idOf(t, r, name)), &out); err != nil {
		t.Fatal(err)
	}
	d := out["content"].(map[string]interface{})["dashboards"].([]interface{})[0].(map[string]interface{})
	var g, n [4]float64
	for _, k := range d["tabs"].([]interface{})[0].(map[string]interface{})["items"].([]interface{}) {
		m := k.(map[string]interface{})
		p := m["placement"].(map[string]interface{})
		box := [4]float64{num(p["x"]), num(p["y"]), num(p["w"]), num(p["h"])}
		if m["kind"] == "folder" {
			g = box
		} else if m["name"] == "Router" {
			n = box
			n[2], n[3] = 2, 2 // a small tile's square
		}
	}
	if g[2] != 6 || g[3] != 8 {
		t.Errorf("folder box %v×%v, want 6×8", g[2], g[3])
	}
	if n[0] < g[0]+g[2] && g[0] < n[0]+n[2] && n[1] < g[1]+g[3] && g[1] < n[1]+n[3] {
		t.Errorf("the tile (%v) still overlaps the enlarged folder (%v)", n, g)
	}
}

// idOf is the id of the dashboard here named name.
func idOf(t *testing.T, r *Router, name string) string {
	t.Helper()
	index, err := store.Index(t.Context(), r.storeDB)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range index {
		if e.Name == name {
			return e.ID
		}
	}
	t.Fatalf("no dashboard %q here: %v", name, indexNames(t, r))
	return ""
}

func num(v interface{}) float64 { f, _ := v.(float64); return f }
