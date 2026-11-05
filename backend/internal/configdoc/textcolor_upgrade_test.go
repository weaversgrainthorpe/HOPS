package configdoc

import (
	"encoding/json"
	"strings"
	"testing"
)

// 3.1 ignored a folder's text colour when the folder had no colour of its own;
// 3.2 honours it. So that nothing already stored changes how it looks, the
// upgrade (2 → 3 layout, and the 2.x converter) drops textColor from every
// folder with no colour (missing or empty), at any depth, and keeps it on a
// coloured one. Tiles and tabs are untouched.

// textColorsOf maps each node id (and tab id) to its textColor, if any.
func textColorsOf(doc Obj) map[string]any {
	out := map[string]any{}
	Walk(doc, func(_, _ Obj, _ []Obj, n Obj) bool {
		if tc, has := n["textColor"]; has {
			out[n["id"].(string)] = tc
		}
		return true
	})
	for _, d := range doc["dashboards"].([]any) {
		for _, t := range d.(Obj)["tabs"].([]any) {
			if tc, has := t.(Obj)["textColor"]; has {
				out[t.(Obj)["id"].(string)] = tc
			}
		}
	}
	return out
}

func TestUpgradeLayout_DropsTextColorOnFoldersWithNoColour(t *testing.T) {
	doc := layout2Doc()
	tab := doc["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)
	tab["textColor"] = "light" // a tab: untouched
	kids := tab["root"].(Obj)["children"].([]any)
	kids[0].(Obj)["textColor"] = "dark" // a tile with no colour: untouched
	top := kids[4].(Obj)
	top["textColor"] = "light" // no colour: dropped
	inner := top["content"].(Obj)["children"].([]any)
	mid := inner[1].(Obj)
	mid["textColor"], mid["color"] = "dark", "#3b82f6" // coloured: kept
	deep := mid["content"].(Obj)["children"].([]any)[1].(Obj)
	deep["textColor"], deep["color"] = "light", "  " // empty colour: dropped
	closed := kids[5].(Obj)
	closed["textColor"] = "auto" // no colour: dropped too (Auto is the same as none)

	out, res, err := UpgradeLayout(doc)
	if err != nil {
		t.Fatal(err)
	}
	got := textColorsOf(out)
	want := map[string]any{"t": "light", "s": "dark", "mid": "dark"}
	if jsonOf(t, got) != jsonOf(t, want) {
		t.Errorf("textColors after upgrade = %v, want %v", got, want)
	}
	if res.TextColorsCleared != 3 {
		t.Errorf("TextColorsCleared = %d, want 3", res.TextColorsCleared)
	}
	if err := VerifyLayoutUpgrade(doc, out); err != nil {
		t.Errorf("the upgrade does not verify: %v", err)
	}
}

// The verifier names a no-colour folder's textColor the upgrade failed to drop,
// and a coloured folder's textColor it dropped wrongly.
func TestVerifyLayoutUpgrade_ChecksTextColorDrop(t *testing.T) {
	doc := layout2Doc()
	kids := doc["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)
	kids[4].(Obj)["textColor"] = "light"
	kids[5].(Obj)["textColor"], kids[5].(Obj)["color"] = "dark", "#000000"
	out, _, err := UpgradeLayout(doc)
	if err != nil {
		t.Fatal(err)
	}
	okids := out["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)
	okids[4].(Obj)["textColor"] = "light"
	delete(okids[5].(Obj), "textColor")
	err = VerifyLayoutUpgrade(doc, out)
	if err == nil {
		t.Fatal("want problems, got none")
	}
	ve := err.(*VerifyError)
	if len(ve.Problems) != 2 {
		t.Errorf("want 2 problems (kept on top, dropped on closed), got %v", ve.Problems)
	}
}

func TestConvertV2_DropsTextColorOnGroupsWithNoColour(t *testing.T) {
	var v2 Obj
	if err := json.Unmarshal([]byte(`{"dashboards": [{"id": "d1", "name": "Home", "path": "/home", "tabs": [
		{"id": "t1", "name": "Main", "textColor": "dark", "groups": [
			{"id": "plain", "name": "Plain", "textColor": "light", "entries": [
				{"id": "tile", "name": "Tile", "url": "http://a", "textColor": "dark"}]},
			{"id": "empty", "name": "Empty", "color": "", "textColor": "dark", "entries": []},
			{"id": "coloured", "name": "Coloured", "color": "#8b5cf6", "textColor": "light", "entries": []}
		]}]}]}`), &v2); err != nil {
		t.Fatal(err)
	}
	v3, renames, sizes, err := MigrateV2Full(v2)
	if err != nil {
		t.Fatal(err)
	}
	got := textColorsOf(v3)
	want := map[string]any{"t1": "dark", "tile": "dark", "coloured": "light"}
	if jsonOf(t, got) != jsonOf(t, want) {
		t.Errorf("textColors after conversion = %v, want %v", got, want)
	}
	if err := VerifyMigrationFull(v2, v3, renames, sizes); err != nil {
		t.Errorf("the conversion does not verify: %v", err)
	}
	// One dashboard (the v2 import path) does the same.
	one, err := ConvertDashboardV2(v2["dashboards"].([]any)[0].(Obj))
	if err != nil {
		t.Fatal(err)
	}
	got = textColorsOf(Obj{"dashboards": []any{one}})
	if jsonOf(t, got) != jsonOf(t, want) {
		t.Errorf("one dashboard: textColors = %v, want %v", got, want)
	}
}

// A textColor that is not auto / light / dark is never dropped: it is kept for
// verify to refuse, naming it (3.1 refused such a v2 import; nothing is swallowed).
func TestConvertV2_InvalidGroupTextColorIsRefusedNotDropped(t *testing.T) {
	var v2 Obj
	if err := json.Unmarshal([]byte(`{"dashboards": [{"id": "d1", "name": "Home", "path": "/home", "tabs": [
		{"id": "t1", "name": "Main", "groups": [{"id": "g", "name": "G", "textColor": "#fde68a", "entries": []}]}]}]}`), &v2); err != nil {
		t.Fatal(err)
	}
	if dropsTextColor(Obj{"kind": "folder", "textColor": "#fde68a"}) {
		t.Error("an invalid textColor must not be dropped")
	}
	v3, renames, sizes, err := MigrateV2Full(v2)
	if err == nil {
		err = VerifyMigrationFull(v2, v3, renames, sizes)
		if err == nil {
			err = VerifyWholeDocument(v3)
		}
	}
	if err == nil || !strings.Contains(err.Error(), "#fde68a") {
		t.Errorf("want a refusal naming #fde68a, got %v", err)
	}
}
