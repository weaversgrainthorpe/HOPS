package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task R3.6c, folder text colour kept (owner, 2026-12-09): "So a colour was specified, but not used, so the upgrade
// removes the colour?? no - it keeps it so the colour is shown - yes there should be a note to check". A folder with
// no colour of its own whose saved text colour (Light or Dark) the older HOPS never showed keeps it, so 3.2 shows it;
// the report has one line per folder, at its place, under "You may want to look at", in the report's one order.

// textColourDoc is 3.1 data (layoutVersion 2): dashboard "Home", tab "Apps", holding the folder "Media" (no colour,
// Light text), the folder "Tools" (coloured, Dark text: 3.1 showed it), the folder "Plain" (no colour, Auto: looks the
// same) and the folder "Outer" holding the folder "Inner" (no colour, Dark text).
func textColourDoc(t *testing.T) configdoc.Obj {
	t.Helper()
	folder := func(id, name, fields, x, children string) string {
		if fields != "" {
			fields = ", " + fields
		}
		pl := ""
		if x != "" {
			pl = `, "placement": {"x": ` + x + `, "y": 0, "w": 6, "h": 6}`
		}
		return `{"id": "` + id + `", "kind": "folder", "name": "` + name + `", "display": "expanded", "shape": "rounded", ` +
			`"showTitle": true, "size": "medium", "contentSize": "medium"` + pl + `, "content": {"children": [` + children + `]}` +
			fields + `}`
	}
	tile := func(id string) string {
		return `{"id": "` + id + `", "kind": "tile", "type": "link", "name": "` + id + `", "size": "medium", ` +
			`"url": "https://` + id + `.example.com/", "icon": "mdi:lan", "openMode": "newtab"}`
	}
	src := `{"schemaVersion": 3, "layoutVersion": 2, "dashboards": [{"id": "d", "name": "Home", "path": "/home",
	"tabs": [{"id": "t", "name": "Apps", "root": {"columns": 24, "children": [` +
		folder("media", "Media", `"textColor": "light"`, "0", tile("k1")) + `, ` +
		folder("tools", "Tools", `"textColor": "dark", "color": "#3b82f6"`, "6", tile("k2")) + `, ` +
		folder("plain", "Plain", `"textColor": "auto"`, "12", tile("k3")) + `, ` +
		folder("outer", "Outer", "", "18", tile("k4")+`, `+folder("inner", "Inner", `"textColor": "dark"`, "", tile("k5"))) +
		`]}}]}]}`
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

const textColourSteps = " had a text colour saved that HOPS 3.1.0 never showed. HOPS 3.2.0 shows it, so its text may look " +
	"different. To check or change it: open the dashboard, click the pencil in the top bar, then the folder's pencil, " +
	"and look at Text colour"

func TestUpgradeKeepsAFolderTextColourAndListsEachFolder(t *testing.T) {
	got := mustConvert(t, textColourDoc(t), nil)
	// Kept, so 3.2 shows it.
	for id, want := range map[string]string{"media": "light", "tools": "dark", "inner": "dark"} {
		if c := itemOf(t, got, id).TextColor; c != want {
			t.Errorf("folder %s text colour %q, want %q (kept)", id, c, want)
		}
	}
	changes := fromRelease(got.conv.Changes, "3.1")
	where, err := readPlaceOrder(context.Background(), got.db)
	if err != nil {
		t.Fatal(err)
	}
	ordered, lookAt := orderLines(changes, where)
	var lines []string
	for i, c := range ordered {
		w := c.Words()
		if strings.Contains(w, "text colour") || strings.Contains(w, "Text colour") {
			if strings.Contains(w, "removed") || strings.Contains(w, "never used") {
				t.Errorf("a removed-colour line: %q", w)
			}
			if i >= lookAt {
				t.Errorf("line %q is under Nothing to do, want You may want to look at", w)
			}
			lines = append(lines, w)
		}
	}
	want := []string{
		`Dashboard "Home", tab "Apps": the folder "Media"` + textColourSteps,
		`Dashboard "Home", tab "Apps": the folder "Inner" in the folder "Outer"` + textColourSteps,
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("text colour lines\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	// They read back the same from the stored listing.
	var mine []Change
	for _, c := range changes {
		if strings.Contains(c.Words(), "Text colour") {
			mine = append(mine, c)
		}
	}
	sameLines(t, got.db, mine)
}

// HOPS 2 also ignored a group's text colour when it had no colour (its Group.svelte coloured the header text only
// with a colour): the HOPS 2 path keeps it and lists the folder the same way.
func TestUpgradeFromHOPS2KeepsAGroupTextColour(t *testing.T) {
	var v2 configdoc.Obj
	if err := json.Unmarshal([]byte(`{"dashboards": [{"id": "d1", "name": "Home", "path": "/home", "tabs": [
		{"id": "t1", "name": "Main", "groups": [
			{"id": "plain", "name": "Plain", "textColor": "light", "entries": [
				{"id": "tile", "name": "Tile", "url": "http://a.example.com"}]}]}]}]}`), &v2); err != nil {
		t.Fatal(err)
	}
	got := mustConvert(t, v2, nil)
	if c := itemOf(t, got, "plain").TextColor; c != "light" {
		t.Errorf("folder text colour %q, want light (kept)", c)
	}
	changes := fromRelease(got.conv.Changes, releaseHOPS2)
	var lines []string
	for _, c := range changes {
		if w := c.Words(); strings.Contains(w, "Text colour") {
			lines = append(lines, w)
		}
	}
	want := `Dashboard "Home", tab "Main": the folder "Plain" had a text colour saved that your HOPS 2 never showed. ` +
		`HOPS 3.2.0 shows it, so its text may look different. To check or change it: open the dashboard, click the pencil ` +
		`in the top bar, then the folder's pencil, and look at Text colour`
	if len(lines) != 1 || lines[0] != want {
		t.Fatalf("lines %q, want [%q]", lines, want)
	}
}

// End to end, through the start-up upgrade (Upgrade) of a 3.1.0 install (controller, 2026-12-09: the preview's
// report had no text colour line): the report has one line per folder whose text colour 3.1 never showed, and none
// for a coloured folder (3.1 showed its text colour) or one set to Auto (it looks the same). A picture copied from a
// website keeps its file name (owner, 2026-12-09: "if that was the name then that is the name we use").
func TestUpgradeFrom31ListsEachFolderTextColour(t *testing.T) {
	doc := textColourDoc(t)
	media := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	tile := media["content"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	tile["name"], tile["iconUrl"] = "Club", "https://club.example.com/img/icon_auto.png"
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	in := oldInstall(t, "v3.1.0", "", `INSERT INTO config (id, data) VALUES (1, '`+strings.ReplaceAll(string(raw), "'", "''")+`')`)
	in.mustUpgrade()
	var lines []string
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, "text colour") {
			lines = append(lines, l)
		}
	}
	want := []string{
		`Dashboard "Home", tab "Apps": the folder "Media"` + textColourSteps,
		`Dashboard "Home", tab "Apps": the folder "Inner" in the folder "Outer"` + textColourSteps,
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("text colour lines\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	wantRows(t, in.db, `SELECT name || ' ' || coalesce(text_colour, '') FROM items WHERE kind = 'folder' ORDER BY name`,
		"Inner dark", "Media light", "Outer ", "Plain ", "Tools dark")
	wantRows(t, in.db, `SELECT name FROM icons WHERE added_by = 'address' ORDER BY name`, "Outside", "icon_auto")
}

// Review L3: an outline folder's Light or Dark text depends on the release. 3.1 drew it as chosen (see-through: no
// colour to contrast with), with a colour of its own or not, so 3.2 looks the same and there is no line; 3.0 drew no
// outline's text colour, so a 3.0 outline folder with Light or Dark gets the line, coloured or not.

// outlineDoc is textColourDoc with 2 outline folders on the tab below the others: "Glass" (no colour, Light text) and
// "Frame" (coloured, Dark text).
func outlineDoc(t *testing.T) configdoc.Obj {
	t.Helper()
	doc := textColourDoc(t)
	root := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)
	add := func(id, name, colour, text string, x int) {
		f := configdoc.Obj{"id": id, "kind": "folder", "name": name, "display": "expanded", "shape": configdoc.ShapeOutline,
			"showTitle": true, "size": "medium", "contentSize": "medium", "textColor": text,
			"placement": configdoc.Obj{"x": float64(x), "y": float64(6), "w": float64(6), "h": float64(6)},
			"content": configdoc.Obj{"children": []any{configdoc.Obj{"id": id + "-tile", "kind": "tile", "type": "link",
				"name": id + "-tile", "size": "medium", "url": "https://" + id + ".example.com/", "icon": "mdi:lan",
				"openMode": "newtab"}}}}
		if colour != "" {
			f["color"] = colour
		}
		root["children"] = append(root["children"].([]any), f)
	}
	add("glass", "Glass", "", "light", 0)
	add("frame", "Frame", "#3b82f6", "dark", 6)
	return doc
}

// upgradedOutlines upgrades outlineDoc in an install of release, at a start, and answers its text colour lines.
func upgradedOutlines(t *testing.T, release string) (*oldInst, []string) {
	t.Helper()
	raw, err := json.Marshal(outlineDoc(t))
	if err != nil {
		t.Fatal(err)
	}
	in := oldInstall(t, release, "", `INSERT INTO config (id, data) VALUES (1, '`+strings.ReplaceAll(string(raw), "'", "''")+`')`)
	in.mustUpgrade()
	var lines []string
	for _, l := range listing(t, in.db) {
		if strings.Contains(l, "text colour") {
			lines = append(lines, l)
		}
	}
	// Kept either way, so 3.2 shows it.
	wantRows(t, in.db, `SELECT name || ' ' || coalesce(text_colour, '') FROM items WHERE kind = 'folder' ORDER BY name`,
		"Frame dark", "Glass light", "Inner dark", "Media light", "Outer ", "Plain ", "Tools dark")
	return in, lines
}

func TestUpgradeFrom31ListsNoOutlineFolderTextColour(t *testing.T) {
	_, lines := upgradedOutlines(t, "v3.1.0")
	want := []string{
		`Dashboard "Home", tab "Apps": the folder "Media"` + textColourSteps,
		`Dashboard "Home", tab "Apps": the folder "Inner" in the folder "Outer"` + textColourSteps,
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("text colour lines\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestUpgradeFrom30ListsEachOutlineFolderTextColour(t *testing.T) {
	_, lines := upgradedOutlines(t, "v3.0.1")
	steps30 := strings.Replace(textColourSteps, "HOPS 3.1.0", "HOPS 3.0.0 or 3.0.1", 1)
	want := []string{
		`Dashboard "Home", tab "Apps": the folder "Media"` + steps30,
		`Dashboard "Home", tab "Apps": the folder "Inner" in the folder "Outer"` + steps30,
		`Dashboard "Home", tab "Apps": the folder "Glass"` + steps30,
		`Dashboard "Home", tab "Apps": the folder "Frame"` + steps30,
	}
	slices.Sort(lines)
	slices.Sort(want)
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("text colour lines\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}
