package configdoc

import (
	"strings"
	"testing"
)

// saveDash is a dashboard with a tab, a tile and a folder holding a tile.
func saveDash() Obj {
	return Obj{"id": "d", "name": "D", "tabs": []any{Obj{"id": "t1", "name": "Home", "root": Obj{
		"children": []any{
			Obj{"id": "a", "kind": "tile", "name": "Plex", "url": "http://x", "statusCheck": Obj{"enabled": true}},
			Obj{"id": "f", "kind": "folder", "name": "Media", "content": Obj{"children": []any{
				Obj{"id": "b", "kind": "tile", "name": "Sonarr", "url": "http://y"},
			}}},
		}}}}}
}

func tabKids(d Obj) []any {
	return d["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)
}

func whereList(fs []UnknownField) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Where)
	}
	return out
}

func TestUnknownFieldsOnSave_NewFieldRefused(t *testing.T) {
	in := saveDash()
	tabKids(in)[0].(Obj)["foo"] = 1
	fs := UnknownFieldsOnSave(in, saveDash())
	if len(fs) != 1 || fs[0].Where != `"foo" (tab "Home", tile "Plex")` {
		t.Errorf("got %v", whereList(fs))
	}
}

func TestUnknownFieldsOnSave_StoredFieldExempt(t *testing.T) {
	stored := saveDash()
	tabKids(stored)[0].(Obj)["foo"] = 1
	stored["bar"] = 2
	in := saveDash()
	tabKids(in)[0].(Obj)["foo"] = 1
	in["bar"] = 2
	if fs := UnknownFieldsOnSave(in, stored); len(fs) != 0 {
		t.Errorf("stored fields blocked: %v", whereList(fs))
	}
	if got := strings.Join(UnknownFieldKeys(stored), ","); got != "dashboard.bar,tile:a.foo" {
		t.Errorf("keys = %s", got)
	}
}

func TestUnknownFieldsOnSave_ExemptSurvivesReorder(t *testing.T) {
	stored := saveDash()
	kids := tabKids(stored)
	kids[0].(Obj)["foo"] = 1
	kids[1].(Obj)["content"].(Obj)["children"].([]any)[0].(Obj)["baz"] = 1
	in := saveDash()
	ik := tabKids(in)
	ik[0].(Obj)["foo"] = 1
	ik[1].(Obj)["content"].(Obj)["children"].([]any)[0].(Obj)["baz"] = 1
	ik[0], ik[1] = ik[1], ik[0] // reordered: indices change
	if fs := UnknownFieldsOnSave(in, stored); len(fs) != 0 {
		t.Errorf("reorder blocked: %v", whereList(fs))
	}
	// A newly typed field on the same tile is still refused.
	ik[1].(Obj)["fresh"] = 1
	if fs := UnknownFieldsOnSave(in, stored); len(fs) != 1 || !strings.HasPrefix(fs[0].Where, `"fresh" (`) {
		t.Errorf("got %v", whereList(fs))
	}
	// A stored field that moved to a different tile id is refused.
	in2 := saveDash()
	tabKids(in2)[1].(Obj)["foo"] = 1 // folder f, not tile a
	if fs := UnknownFieldsOnSave(in2, stored); len(fs) != 1 {
		t.Errorf("moved field: %v", whereList(fs))
	}
}

func TestUnknownFieldsOnSave_SameKeyDifferentTileRefused(t *testing.T) {
	stored := saveDash()
	tabKids(stored)[0].(Obj)["foo"] = 1
	in := saveDash()
	in["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)[1].(Obj)["content"].(Obj)["children"].([]any)[0].(Obj)["foo"] = 1
	fs := UnknownFieldsOnSave(in, stored)
	if len(fs) != 1 || fs[0].Where != `"foo" (tab "Home", folder "Media", tile "Sonarr")` {
		t.Errorf("got %v", whereList(fs))
	}
}

func TestUnknownFieldsOnSave_StatusCheckNestedKey(t *testing.T) {
	in := saveDash()
	tabKids(in)[0].(Obj)["statusCheck"].(Obj)["mustContian"] = "ok"
	fs := UnknownFieldsOnSave(in, saveDash())
	if len(fs) != 1 || fs[0].Where != `"mustContian" (tab "Home", tile "Plex", its status check)` {
		t.Errorf("typo: %v", whereList(fs))
	}
	in2 := saveDash()
	tabKids(in2)[0].(Obj)["statusCheck"].(Obj)["mustContain"] = "ok"
	if fs := UnknownFieldsOnSave(in2, saveDash()); len(fs) != 0 {
		t.Errorf("mustContain refused: %v", whereList(fs))
	}
}

func TestUnknownFieldsOnSave_SettingsKeyAndNoIDFallback(t *testing.T) {
	in := saveDash()
	in["settings"] = Obj{"nope": 1}
	if fs := UnknownFieldsOnSave(in, saveDash()); len(fs) != 1 || fs[0].Where != `"nope" (the dashboard, its settings)` {
		t.Errorf("settings: %v", whereList(fs))
	}
	d := Obj{"tabs": []any{Obj{"root": Obj{"children": []any{Obj{"kind": "tile", "x1": 1}}}}}}
	if got := strings.Join(UnknownFieldKeys(d), ","); got != "tab[0]/root/tile[0].x1" {
		t.Errorf("fallback key = %s", got)
	}
}

func TestUnknownFieldsOnSave_FullFieldsFixtureClean(t *testing.T) {
	doc := loadJSON(t, "testdata/v3_full_fields.json")
	d := list(t, doc, "dashboards")[0]
	if fs := UnknownFieldsOnSave(d, d); len(fs) != 0 {
		t.Errorf("full fixture: %v", whereList(fs))
	}
	if fs := UnknownFieldsOnSave(d, Obj{}); len(fs) != 0 {
		t.Errorf("full fixture vs empty: %v", whereList(fs))
	}
}

func TestUnknownFieldsOnSave_MovedNodesStayExempt(t *testing.T) {
	stored := saveDash()
	tabKids(stored)[0].(Obj)["foo"] = 1 // tile a
	folder := tabKids(stored)[1].(Obj)
	folder["fold"] = 1
	folder["content"].(Obj)["children"].([]any)[0].(Obj)["baz"] = 1 // tile b

	// Tile a moves into the folder.
	in := saveDash()
	ik := tabKids(in)
	a := ik[0].(Obj)
	a["foo"] = 1
	f := ik[1].(Obj)
	f["fold"] = 1
	fc := f["content"].(Obj)
	fc["children"].([]any)[0].(Obj)["baz"] = 1
	fc["children"] = append(fc["children"].([]any), a)
	f["content"] = fc
	in["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"] = []any{f}
	if fs := UnknownFieldsOnSave(in, stored); len(fs) != 0 {
		t.Errorf("tile into folder blocked: %v", whereList(fs))
	}
	// A new key on the moved tile is still refused.
	a["fresh"] = 1
	if fs := UnknownFieldsOnSave(in, stored); len(fs) != 1 || !strings.HasPrefix(fs[0].Where, `"fresh" (`) {
		t.Errorf("new key on moved tile: %v", whereList(fs))
	}
	delete(a, "fresh")

	// The folder moves into another folder.
	outer := Obj{"id": "o", "kind": "folder", "name": "Outer", "content": Obj{"children": []any{f}}}
	in["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"] = []any{outer}
	if fs := UnknownFieldsOnSave(in, stored); len(fs) != 0 {
		t.Errorf("folder into folder blocked: %v", whereList(fs))
	}

	// A tile moves to another tab.
	in2 := saveDash()
	a2 := tabKids(in2)[0].(Obj)
	a2["foo"] = 1
	tabKids(in2)[1].(Obj)["fold"] = 1
	tabKids(in2)[1].(Obj)["content"].(Obj)["children"].([]any)[0].(Obj)["baz"] = 1
	in2["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"] = tabKids(in2)[1:]
	in2["tabs"] = append(in2["tabs"].([]any), Obj{"id": "t2", "name": "Other", "root": Obj{"children": []any{a2}}})
	if fs := UnknownFieldsOnSave(in2, stored); len(fs) != 0 {
		t.Errorf("tile to other tab blocked: %v", whereList(fs))
	}
	a2["fresh"] = 1
	if fs := UnknownFieldsOnSave(in2, stored); len(fs) != 1 {
		t.Errorf("new key on tile in other tab: %v", whereList(fs))
	}
}

// sentinelAll puts an unknown key in every object of v.
func sentinelAll(v any) {
	switch x := v.(type) {
	case Obj:
		x["zzSentinel"] = true
		for _, c := range x {
			sentinelAll(c)
		}
	case []any:
		for _, c := range x {
			sentinelAll(c)
		}
	}
}

// The three hand-written walkers (UnknownFields, the save keys, RemoveUnknownFields)
// must visit the same objects.
func TestUnknownWalkersAgree(t *testing.T) {
	doc := loadJSON(t, "testdata/v3_full_fields.json")
	d := list(t, doc, "dashboards")[0]
	sentinelAll(d)
	fs := UnknownFields(d)
	if len(fs) == 0 {
		t.Fatal("no unknown fields found")
	}
	keys := unknownFieldKeysByPath(d)
	for _, f := range fs {
		if keys[f.Path] == "" {
			t.Errorf("save walker has no key for %s", f.Path)
		}
	}
	if len(keys) != len(fs) {
		t.Errorf("save walker has %d keys, UnknownFields %d", len(keys), len(fs))
	}
	if n := RemoveUnknownFields(d); n != len(fs) {
		t.Errorf("RemoveUnknownFields removed %d, UnknownFields listed %d", n, len(fs))
	}
	if left := UnknownFields(d); len(left) != 0 {
		t.Errorf("left after removal: %v", whereList(left))
	}
}
