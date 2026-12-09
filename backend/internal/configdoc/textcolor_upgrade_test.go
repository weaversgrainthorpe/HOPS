package configdoc

import (
	"encoding/json"
	"strings"
	"testing"
)

// 3.1 (and HOPS 2) ignored a folder's text colour when the folder had no
// colour of its own; 3.2 shows it. The owner (2026-12-09, "Folder text colour
// kept"): "no - it keeps it so the colour is shown - yes there should be a
// note to check". So the upgrade (2 → 3 layout, and the 2.x converter) keeps
// every textColor, and names each folder with no colour whose Light or Dark
// text colour 3.2 now shows, for the report's line about it.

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

func TestUpgradeLayout_KeepsTextColorOnFoldersWithNoColour(t *testing.T) {
	doc := layout2Doc()
	tab := doc["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)
	tab["textColor"] = "light" // a tab: untouched
	kids := tab["root"].(Obj)["children"].([]any)
	kids[0].(Obj)["textColor"] = "dark" // a tile with no colour: untouched
	top := kids[4].(Obj)
	top["textColor"] = "light" // no colour: kept, and named
	inner := top["content"].(Obj)["children"].([]any)
	mid := inner[1].(Obj)
	mid["textColor"], mid["color"] = "dark", "#3b82f6" // coloured: kept (3.1 showed it)
	deep := mid["content"].(Obj)["children"].([]any)[1].(Obj)
	deep["textColor"], deep["color"] = "light", "  " // empty colour: kept, and named
	closed := kids[5].(Obj)
	closed["textColor"] = "auto" // no colour, Auto: kept, looks the same, not named

	out, res, err := UpgradeLayout(doc)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.TextColorsShown, ",") != "top,deep" {
		t.Errorf("TextColorsShown = %v, want [top deep]", res.TextColorsShown)
	}
	got := textColorsOf(out)
	want := map[string]any{"t": "light", "s": "dark", "top": "light", "mid": "dark", "deep": "light", "closed": "auto"}
	if jsonOf(t, got) != jsonOf(t, want) {
		t.Errorf("textColors after upgrade = %v, want %v", got, want)
	}
	if err := VerifyLayoutUpgrade(doc, out); err != nil {
		t.Errorf("the upgrade does not verify: %v", err)
	}
}

// The verifier names a textColor the upgrade dropped, from a folder with no
// colour and from a coloured one alike.
func TestVerifyLayoutUpgrade_ChecksTextColorKept(t *testing.T) {
	doc := layout2Doc()
	kids := doc["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)
	kids[4].(Obj)["textColor"] = "light"
	kids[5].(Obj)["textColor"], kids[5].(Obj)["color"] = "dark", "#000000"
	out, _, err := UpgradeLayout(doc)
	if err != nil {
		t.Fatal(err)
	}
	okids := out["dashboards"].([]any)[0].(Obj)["tabs"].([]any)[0].(Obj)["root"].(Obj)["children"].([]any)
	delete(okids[4].(Obj), "textColor")
	delete(okids[5].(Obj), "textColor")
	err = VerifyLayoutUpgrade(doc, out)
	if err == nil {
		t.Fatal("want problems, got none")
	}
	ve := err.(*VerifyError)
	if len(ve.Problems) != 2 {
		t.Errorf("want 2 problems (dropped on top and on closed), got %v", ve.Problems)
	}
}

func TestConvertV2_KeepsTextColorOnGroupsWithNoColour(t *testing.T) {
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
	want := map[string]any{"t1": "dark", "tile": "dark", "plain": "light", "empty": "dark", "coloured": "light"}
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

// A textColor that is not auto / light / dark is kept for verify to refuse,
// naming it (3.1 refused such a v2 import; nothing is swallowed), and never
// named as a text colour 3.2 now shows.
func TestConvertV2_InvalidGroupTextColorIsRefusedNotDropped(t *testing.T) {
	var v2 Obj
	if err := json.Unmarshal([]byte(`{"dashboards": [{"id": "d1", "name": "Home", "path": "/home", "tabs": [
		{"id": "t1", "name": "Main", "groups": [{"id": "g", "name": "G", "textColor": "#fde68a", "entries": []}]}]}]}`), &v2); err != nil {
		t.Fatal(err)
	}
	if textColorNowShown(Obj{"kind": "folder", "textColor": "#fde68a"}) {
		t.Error("an invalid textColor must not be named as shown")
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

// Review L3: an outline folder's Light or Dark text depends on the release.
// 3.1 drew it as chosen, with a colour or without; 3.0 drew no outline's text
// colour at all, so 3.2 shows one 3.0 never did. The layout upgrade can't tell
// 3.0 from 3.1, so it names outline folders apart (TextColorsShownOutline),
// for the store to keep for 3.0 only; never with the others.
func TestUpgradeLayout_NamesOutlineFolderTextColorsApart(t *testing.T) {
	doc := layout2Doc()
	byID := map[string]Obj{}
	Walk(doc, func(_, _ Obj, _ []Obj, n Obj) bool {
		if id, ok := n["id"].(string); ok {
			byID[id] = n
		}
		return true
	})
	byID["shape-folder-outline"]["textColor"] = "light"                                            // no colour: apart
	byID["in-folder-outline"]["textColor"], byID["in-folder-outline"]["color"] = "dark", "#3b82f6" // coloured: apart
	byID["shape-folder-flat"]["textColor"] = "light"                                               // not an outline: with the others
	byID["in-folder-flat"]["textColor"], byID["in-folder-flat"]["color"] = "dark", "#3b82f6"       // coloured, not an outline: none
	byID["shape-rounded"]["textColor"] = "auto"                                                    // Auto: none
	byID["in-rounded"]["textColor"] = "auto"
	out, res, err := UpgradeLayout(doc)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(res.TextColorsShown, ","); got != "shape-folder-flat" {
		t.Errorf("TextColorsShown = %v, want [shape-folder-flat]", res.TextColorsShown)
	}
	if got := strings.Join(res.TextColorsShownOutline, ","); got != "shape-folder-outline,in-folder-outline" {
		t.Errorf("TextColorsShownOutline = %v, want [shape-folder-outline in-folder-outline]", res.TextColorsShownOutline)
	}
	if err := VerifyLayoutUpgrade(doc, out); err != nil {
		t.Errorf("the upgrade does not verify: %v", err)
	}
}
