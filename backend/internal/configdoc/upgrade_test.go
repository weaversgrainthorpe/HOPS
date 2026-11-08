package configdoc

import (
	"encoding/json"
	"strings"
	"testing"
)

// layout2Doc is a layoutVersion 2 document (24 columns, sizes 1/2/4) covering
// tiles of every size, open and closed tab boxes, z, nested folders three deep
// and every folder shape.
func layout2Doc() Obj {
	pl := func(x, y, w, h int) Obj { return Obj{"x": x, "y": y, "w": w, "h": h} }
	tile := func(id, size string, p Obj) Obj {
		n := Obj{"id": id, "kind": "tile", "name": id, "type": "link", "url": "https://" + id + ".example.lan/"}
		if size != "" {
			n["size"] = size
		}
		if p != nil {
			n["placement"] = p
		}
		return n
	}
	folder := func(id, display, shape string, p Obj, kids ...any) Obj {
		n := Obj{"id": id, "kind": "folder", "name": id, "display": display, "size": "medium", "contentSize": "medium",
			"shape": shape, "content": Obj{"children": kids}}
		if p != nil {
			n["placement"] = p
		}
		return n
	}
	deep := folder("deep", "expanded", "folder-paper", nil, tile("t-deep", "large", nil))
	mid := folder("mid", "expanded", "simple-tab", nil, tile("t-mid", "small", nil), deep)
	top := folder("top", "expanded", "rounded", Obj{"x": 8, "y": 0, "w": 10, "h": 12, "z": 3}, tile("t-top", "medium", nil), mid)
	kids := []any{
		tile("s", "small", pl(0, 0, 1, 1)),
		tile("m", "medium", pl(1, 0, 2, 2)),
		tile("dflt", "", pl(3, 0, 2, 2)),
		tile("l", "large", Obj{"x": 0, "y": 2, "w": 4, "h": 4, "z": 2}),
		top,
		folder("closed", "collapsed", "folder-flat", pl(18, 0, 4, 6), tile("c1", "medium", nil)),
	}
	for i, sh := range FolderShapes {
		kids = append(kids, folder("shape-"+sh, "expanded", sh, pl(i*3, 14, 3, 5), tile("st"+sh, "small", nil),
			folder("in-"+sh, "expanded", sh, nil, tile("it"+sh, "small", nil))))
	}
	return Obj{"schemaVersion": 3, LayoutVersionKey: 2, "dashboards": []any{
		Obj{"id": "d", "name": "D", "path": "/d", "revision": 1, "settings": nullSettings(),
			"tabs": []any{Obj{"id": "t", "name": "T", "root": Obj{"columns": 24, "children": kids}}}},
		Obj{"id": "d2", "name": "D2", "path": "/d2", "revision": 1, "settings": nullSettings(),
			"tabs": []any{Obj{"id": "t2", "name": "T2", "root": Obj{"columns": 24, "children": []any{}}}}},
	}}
}

func jsonOf(t *testing.T, o any) string {
	t.Helper()
	b, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUpgradeLayout_DoublesEveryPlacement(t *testing.T) {
	in := layout2Doc()
	out, res, err := UpgradeLayout(in)
	if err != nil {
		t.Fatal(err)
	}
	if out[LayoutVersionKey] != 3 {
		t.Errorf("layoutVersion = %v", out[LayoutVersionKey])
	}
	if res.Dashboards != 2 {
		t.Errorf("Dashboards = %d, want 2", res.Dashboards)
	}
	// Build the expected document by doubling every tab-level placement by hand
	// and closing every inner folder, then compare the whole thing.
	want := jsonOf(t, in)
	var w Obj
	_ = json.Unmarshal([]byte(want), &w)
	w[LayoutVersionKey] = 3
	for _, d := range w["dashboards"].([]any) {
		for _, tb := range d.(Obj)["tabs"].([]any) {
			root := tb.(Obj)["root"].(Obj)
			root["columns"] = 48.0
			for _, k := range root["children"].([]any) {
				p := k.(Obj)["placement"].(Obj)
				for _, key := range []string{"x", "y", "w", "h"} {
					p[key] = p[key].(float64) * 2
				}
				if k.(Obj)["kind"] == "folder" {
					closeInner(k.(Obj))
				}
			}
		}
	}
	// Ruling E (B3): each shape-* folder holds a folder, so its doubled 6 × 10 box is below the 3.2
	// minimum (13 × 9: room for that folder open with a row of its tiles and its title bar, batch D2); it
	// is made 13 wide once, its neighbours pushed aside by the editor's rule, and each is reported.
	for _, d := range w["dashboards"].([]any) {
		GrowFolderMinimums(d.(Obj))
	}
	if got := jsonOf(t, out); got != jsonOf(t, w) {
		t.Errorf("upgraded document differs:\n got %s\nwant %s", got, jsonOf(t, w))
	}
	if len(res.FoldersGrown) != 7 {
		t.Fatalf("FoldersGrown = %d, want the 7 shape folders: %v", len(res.FoldersGrown), res.FoldersGrown)
	}
	for _, g := range res.FoldersGrown {
		if !strings.HasPrefix(g.FolderID, "shape-") || g.OldW != 6 || g.OldH != 10 || g.NewW != 13 || g.NewH != 10 {
			t.Errorf("grown %+v, want a shape folder 6×10 → 13×10", g)
		}
	}
	if err := VerifyLayoutUpgrade(in, out); err != nil {
		t.Errorf("the grown upgrade does not verify: %v", err)
	}
	// Spot checks: z kept, tab folders keep their display, sizes unchanged.
	_, _, _, top := findNode(out, "top")
	if jsonOf(t, top["placement"]) != `{"h":24,"w":20,"x":16,"y":0,"z":3}` {
		t.Errorf("top placement = %v", top["placement"])
	}
	if top["display"] != "expanded" {
		t.Errorf("tab folder display = %v, want expanded", top["display"])
	}
	_, _, _, mid := findNode(out, "mid")
	if mid["display"] != "collapsed" {
		t.Errorf("inner folder display = %v, want collapsed", mid["display"])
	}
	_, _, _, l := findNode(out, "l")
	if l["size"] != "large" || jsonOf(t, l["placement"]) != `{"h":8,"w":8,"x":0,"y":4,"z":2}` {
		t.Errorf("large tile = %v", l)
	}
}

func closeInner(f Obj) {
	for _, c := range f["content"].(Obj)["children"].([]any) {
		if c.(Obj)["kind"] == "folder" {
			c.(Obj)["display"] = "collapsed"
			closeInner(c.(Obj))
		}
	}
}

func TestUpgradeLayout_InnerFoldersClosed(t *testing.T) {
	_, res, err := UpgradeLayout(layout2Doc())
	if err != nil {
		t.Fatal(err)
	}
	// mid, deep and one inner folder per shape; none was already collapsed.
	if want := 2 + len(FolderShapes); res.InnerFoldersClosed != want {
		t.Errorf("InnerFoldersClosed = %d, want %d", res.InnerFoldersClosed, want)
	}
	// An already-collapsed inner folder is not counted, and openSize is dropped.
	d := layout2Doc()
	_, _, _, mid := findNode(d, "mid")
	mid["display"] = "collapsed"
	mid["openSize"] = Obj{"rows": 2, "cols": 2}
	out, res, err := UpgradeLayout(d)
	if err != nil {
		t.Fatal(err)
	}
	if want := 1 + len(FolderShapes); res.InnerFoldersClosed != want {
		t.Errorf("with one collapsed: %d, want %d", res.InnerFoldersClosed, want)
	}
	if _, _, _, m := findNode(out, "mid"); m["openSize"] != nil {
		t.Error("openSize survived the upgrade")
	}
}

func TestUpgradeLayout_OnlyFromVersion2(t *testing.T) {
	for name, v := range map[string]any{"1": 1, "3": 3, "missing": nil, "string": "2"} {
		d := layout2Doc()
		if v == nil {
			delete(d, LayoutVersionKey)
		} else {
			d[LayoutVersionKey] = v
		}
		_, _, err := UpgradeLayout(d)
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		if name == "1" || name == "3" {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("%s: error %q does not name the version", name, err)
			}
		}
	}
}

func TestUpgradeLayout_DoesNotMutateInput(t *testing.T) {
	in := layout2Doc()
	before := jsonOf(t, in)
	out, _, err := UpgradeLayout(in)
	if err != nil {
		t.Fatal(err)
	}
	if jsonOf(t, in) != before {
		t.Fatal("input changed")
	}
	// The output shares nothing with the input.
	out["dashboards"].([]any)[0].(Obj)["name"] = "changed"
	if jsonOf(t, in) != before {
		t.Fatal("output aliases input")
	}
	// An error leaves it alone too.
	bad := layout2Doc()
	bad["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)[0].(Obj)["placement"] = Obj{"x": "a"}
	b4 := jsonOf(t, bad)
	if _, _, err := UpgradeLayout(bad); err == nil {
		t.Error("bad placement accepted")
	}
	if jsonOf(t, bad) != b4 {
		t.Error("failed upgrade changed input")
	}
}

func TestUpgradeLayout_ResultVerifies(t *testing.T) {
	out, _, err := UpgradeLayout(layout2Doc())
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyWholeDocument(out); err != nil {
		t.Fatal(err)
	}
	if err := CheckLayoutVersion(out); err != nil {
		t.Fatal(err)
	}
	if err := VerifyIDs(out); err != nil {
		t.Fatal(err)
	}
	for _, d := range out["dashboards"].([]any) {
		if err := VerifyDashboard(d.(Obj)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestVerifyLayoutUpgrade_CatchesTamper(t *testing.T) {
	before := layout2Doc()
	good, _, err := UpgradeLayout(before)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyLayoutUpgrade(before, good); err != nil {
		t.Fatalf("good upgrade refused: %v", err)
	}
	tamper := map[string]func(o Obj){
		"placement off by one": func(o Obj) { _, _, _, n := findNode(o, "m"); n["placement"].(Obj)["x"] = 3 },
		"extra key":            func(o Obj) { _, _, _, n := findNode(o, "m"); n["extra"] = true },
		"changed name":         func(o Obj) { _, _, _, n := findNode(o, "m"); n["name"] = "other" },
		"dropped tile": func(o Obj) {
			_, _, _, f := findNode(o, "top")
			c := f["content"].(Obj)
			c["children"] = c["children"].([]any)[1:]
		},
		"inner folder left open": func(o Obj) { _, _, _, n := findNode(o, "mid"); n["display"] = "expanded" },
		"columns":                func(o Obj) { o["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)["root"].(Obj)["columns"] = 24 },
		"layoutVersion":          func(o Obj) { o[LayoutVersionKey] = 2 },
		"inner tile key changed": func(o Obj) { _, _, _, n := findNode(o, "t-mid"); n["name"] = "other" },
		"placement added in folder": func(o Obj) {
			_, _, _, n := findNode(o, "t-mid")
			n["placement"] = Obj{"x": 0, "y": 0, "w": 2, "h": 2}
		},
		"openSize left on inner": func(o Obj) {
			_, _, _, n := findNode(o, "mid")
			n["openSize"] = Obj{"rows": 2, "cols": 2}
		},
		"z dropped": func(o Obj) { _, _, _, n := findNode(o, "top"); delete(n["placement"].(Obj), "z") },
	}
	for name, fn := range tamper {
		t.Run(name, func(t *testing.T) {
			cp, _ := deepCopy(good)
			fn(cp)
			if err := VerifyLayoutUpgrade(before, cp); err == nil {
				t.Error("tamper not caught")
			}
		})
	}
}

// The frozen 3.1.0 conversion of a v2 export, upgraded, is exactly what the
// converter writes now.
func TestMigrateV2_EqualsV31ThenUpgrade(t *testing.T) {
	for _, name := range []string{"v2_basic", "v2_messy"} {
		t.Run(name, func(t *testing.T) {
			frozen := loadJSON(t, "testdata/"+name+".v31.json")
			if frozen[LayoutVersionKey] != 2.0 {
				t.Fatalf("frozen file is layout %v, want 2", frozen[LayoutVersionKey])
			}
			want, _, err := UpgradeLayout(frozen)
			if err != nil {
				t.Fatal(err)
			}
			got, _, sizes, err := MigrateV2Full(loadJSON(t, "testdata/"+name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			if jsonOf(t, got) != jsonOf(t, want) {
				t.Errorf("MigrateV2Full differs from 3.1 + upgrade:\n got %s\nwant %s", jsonOf(t, got), jsonOf(t, want))
			}
			v2 := loadJSON(t, "testdata/"+name+".json")
			_, renames, _, _ := MigrateV2Full(v2)
			if err := VerifyMigrationFull(v2, got, renames, sizes); err != nil {
				t.Error(err)
			}
		})
	}
}

// 2.x leftovers (a folder's collapsed, displayStyle and width, and the drag tag
// _sourceGroupId on any item) that early 3.0 builds kept are cleared by the
// upgrade, at every depth, and counted; nothing else changes.
func TestUpgradeLayout_ClearsV2Leftovers(t *testing.T) {
	doc := layout2Doc()
	kids := doc["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)
	top := kids[4].(Obj)
	top["collapsed"], top["displayStyle"], top["width"] = false, "folder", 4
	inner := top["content"].(Obj)["children"].([]any)
	inner[0].(Obj)["_sourceGroupId"] = "services"
	mid := inner[1].(Obj)
	mid["collapsed"] = true
	mid["content"].(Obj)["children"].([]any)[0].(Obj)["_sourceGroupId"] = "g"
	kids[0].(Obj)["_sourceGroupId"] = "x"

	out, res, err := UpgradeLayout(doc)
	if err != nil {
		t.Fatal(err)
	}
	if res.LegacyKeysCleared != 7 {
		t.Errorf("LegacyKeysCleared = %d, want 7", res.LegacyKeysCleared)
	}
	for _, k := range []string{"collapsed", "displayStyle", "width", "_sourceGroupId"} {
		if strings.Contains(jsonOf(t, out), `"`+k+`":`) {
			t.Errorf("upgraded document still has %q", k)
		}
	}
	if err := VerifyLayoutUpgrade(doc, out); err != nil {
		t.Errorf("upgrade with leftovers does not verify: %v", err)
	}
}

// The verifier still names a leftover the upgrade failed to clear.
func TestVerifyLayoutUpgrade_NamesKeptLeftover(t *testing.T) {
	doc := layout2Doc()
	kids := doc["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)
	kids[0].(Obj)["_sourceGroupId"] = "x"
	out, _, err := UpgradeLayout(doc)
	if err != nil {
		t.Fatal(err)
	}
	okids := out["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)
	okids[0].(Obj)["_sourceGroupId"] = "x"
	err = VerifyLayoutUpgrade(doc, out)
	if err == nil || !strings.Contains(err.Error(), "_sourceGroupId") {
		t.Errorf("want a problem naming _sourceGroupId, got %v", err)
	}
}

// A grown folder's placement must be the whole grown rectangle (or the whole doubled one), never a mix.
func TestVerifyLayoutUpgrade_GrownRectIsWhole(t *testing.T) {
	in := layout2Doc()
	out, res, err := UpgradeLayout(in)
	if err != nil || len(res.FoldersGrown) == 0 {
		t.Fatalf("upgrade: %v, grown %d", err, len(res.FoldersGrown))
	}
	if err := VerifyLayoutUpgrade(in, out); err != nil {
		t.Fatalf("the grown upgrade does not verify: %v", err)
	}
	_, _, _, f := findNode(out, res.FoldersGrown[0].FolderID)
	p := f["placement"].(Obj)
	// Width from the grown rect, height from neither: not the whole doubled nor the whole grown rect.
	p["w"] = float64(res.FoldersGrown[0].NewW)
	p["h"] = float64(res.FoldersGrown[0].NewH + 2)
	if err := VerifyLayoutUpgrade(in, out); err == nil || !strings.Contains(err.Error(), res.FoldersGrown[0].FolderID) {
		t.Fatalf("a mixed placement verified: %v", err)
	}
}
