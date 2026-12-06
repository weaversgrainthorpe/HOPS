package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// Task R3.6b (the upgrade proof's "it has no place on its tab"): a 3.0/3.1 tab-level folder below the 3.2
// minimum is grown by the layout step, which pushes what it now covers down. The converter must read the
// grown folder and the pushed items like any stored numbers, and the folder's line must name what moved.

// docB3 is a 3.1-form document (layoutVersion 2, 24 columns) holding the upgrade proof's tab_b3: the
// 3×4 folder "Tight" holding a tile and a closed folder (3.1.0 accepts it), a tile "Beside" right of it
// and a tile "Below" under it.
func docB3(t *testing.T) configdoc.Obj {
	t.Helper()
	src := `{"schemaVersion": 3, "layoutVersion": 2, "dashboards": [{"id": "d", "name": "Upgrade grid", "path": "/upgrade-grid",
	"tabs": [{"id": "t", "name": "Nested minimum", "root": {"columns": 24, "children": [
	{"id": "f", "kind": "folder", "name": "Tight", "display": "expanded", "shape": "rounded", "showTitle": true,
	 "size": "medium", "contentSize": "medium", "placement": {"x": 0, "y": 0, "w": 3, "h": 4}, "content": {"children": [
		{"id": "k1", "kind": "tile", "type": "link", "name": "Inside", "size": "medium", "url": "https://svc-91.example.com/", "icon": "mdi:lan", "openMode": "newtab"},
		{"id": "sub", "kind": "folder", "name": "Sub", "display": "collapsed", "shape": "folder-flat", "showTitle": true,
		 "size": "medium", "contentSize": "medium", "content": {"children": [
			{"id": "k2", "kind": "tile", "type": "link", "name": "Deep", "size": "medium", "url": "https://svc-92.example.com/", "icon": "mdi:lan", "openMode": "newtab"}]}}]}},
	{"id": "beside", "kind": "tile", "type": "link", "name": "Beside", "size": "medium", "url": "https://svc-93.example.com/", "icon": "mdi:lan", "openMode": "newtab",
	 "placement": {"x": 3, "y": 0, "w": 2, "h": 2}},
	{"id": "below", "kind": "tile", "type": "link", "name": "Below", "size": "medium", "url": "https://svc-94.example.com/", "icon": "mdi:lan", "openMode": "newtab",
	 "placement": {"x": 0, "y": 4, "w": 2, "h": 2}}]}}]}]}`
	var doc configdoc.Obj
	if err := json.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// The 3.1 data converts: the folder is grown and listed, what it pushed down sits below it and is named on
// the folder's line, and nothing is listed as a setting HOPS doesn't know.
func TestUpgradeGrowsAFolderAndListsWhatMoved(t *testing.T) {
	got := mustConvert(t, docB3(t), nil)
	ch := changeOf(t, got, "f", "placement")
	if ch.Kind != ChangeFolderGrown || textOf(ch.Old) != "6×8" || textOf(ch.New) != "13×9" {
		t.Fatalf("folder line %+v, want folder-grown 6×8 → 13×9", ch)
	}
	if p := itemOf(t, got, "f").Placement; p == nil || *p != (Placement{X: 0, Y: 0, W: 13, H: 9}) {
		t.Fatalf("folder placement %+v, want 0,0 13×9", p)
	}
	for _, id := range []string{"beside", "below"} {
		want := map[string]int{"beside": 6, "below": 0}[id]
		if p := itemOf(t, got, id).Placement; p == nil || p.X != want || p.Y != 9 {
			t.Fatalf("%s placement %+v, want x %d, y 9 (pushed below the grown folder)", id, p, want)
		}
	}
	// The owner's approved line 7 (2026-12-05), no grid units; what moved is named by its kind (review 3.6c list, L9).
	want := `Dashboard "Upgrade grid", tab "Nested minimum": the folder "Tight" was slightly too small for HOPS 3.2, so it ` +
		`is now a little bigger, and the tiles "Beside" and "Below" moved down to make room. Nothing was lost. Nothing to do, but ` +
		`you may want to look at the tab and tidy it`
	if w := ch.Words(); w != want {
		t.Fatalf("words\n  %q\nwant\n  %q", w, want)
	}
	if d := ch.Detail(); !strings.Contains(d, "moved beside to x 6, y 9") || !strings.Contains(d, "moved below to x 0, y 9") {
		t.Fatalf("Details %q, want each moved item's id and new place", d)
	}
	for _, c := range got.conv.Changes {
		if c.Kind == ChangeUnknownValue || c.Kind == ChangeUnknownField {
			t.Fatalf("listed %+v (%s), want nothing unknown", c, c.Words())
		}
	}
	// The line reads back the same from the stored listing.
	sameLines(t, created(t), []Change{ch})
}

// The middle step hands the converter the form stored data has: every number in its output is what JSON
// gives (a float64), whatever an in-memory step (growing a folder, pushing aside, setting the columns and
// the layout version) wrote. Both the 3.0/3.1 path and the HOPS 2 path.
func TestCurrentFormHoldsOnlyJSONNumbers(t *testing.T) {
	for name, doc := range map[string]configdoc.Obj{
		"3.1 with a folder grown": docB3(t),
		"HOPS 2":                  rawFixture(t, "configdoc/testdata/v2_basic.json"),
	} {
		t.Run(name, func(t *testing.T) {
			out, _, err := CurrentForm(doc)
			if err != nil {
				t.Fatal(err)
			}
			if bad := notJSONNumbers(out, "doc"); len(bad) > 0 {
				t.Fatalf("numbers JSON wouldn't give: %s", strings.Join(bad, "; "))
			}
		})
	}
}

func notJSONNumbers(v any, at string) []string {
	var out []string
	switch t := v.(type) {
	case configdoc.Obj:
		for k, e := range t {
			out = append(out, notJSONNumbers(e, at+"."+k)...)
		}
	case []any:
		for i, e := range t {
			out = append(out, notJSONNumbers(e, fmt.Sprintf("%s[%d]", at, i))...)
		}
	case nil, string, bool, float64:
	default:
		out = append(out, fmt.Sprintf("%s is %T", at, v))
	}
	return out
}

// One reader rule: the converter reads a Go whole number as the number it is, wherever it reads one (a
// placement, a revision, an order, a dashboard's own setting, a tile's check), never as "not a number".
func TestConverterReadsGoWholeNumbers(t *testing.T) {
	doc := doc3(t, link("a", "0", `"statusCheck": {"enabled": true, "timeoutSeconds": 7}`),
		`"revision": 4, "order": 2, "settings": {"statusCheckIntervalMinutes": 5}`)
	d := doc["dashboards"].([]any)[0].(configdoc.Obj)
	d["revision"], d["order"] = 4, int64(2)
	d["settings"].(configdoc.Obj)["statusCheckIntervalMinutes"] = 5
	a := d["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any)[0].(configdoc.Obj)
	a["placement"] = configdoc.Obj{"x": 8, "y": int64(4), "w": 4, "h": 4}
	a["statusCheck"].(configdoc.Obj)["timeoutSeconds"] = 7
	got := mustConvert(t, doc, nil)
	if p := itemOf(t, got, "a").Placement; p == nil || p.X != 8 || p.Y != 4 {
		t.Fatalf("placement %+v, want x 8, y 4", p)
	}
	ds := dash(t, got)
	if ds.Revision != 5 {
		t.Fatalf("revision %d, want 5 (one past 4)", ds.Revision)
	}
	if ds.Settings.StatusCheckIntervalMinutes == nil || *ds.Settings.StatusCheckIntervalMinutes != 5 {
		t.Fatalf("interval %v, want 5", ds.Settings.StatusCheckIntervalMinutes)
	}
	if l := itemOf(t, got, "a").Link; l == nil || l.TimeoutSeconds == nil || *l.TimeoutSeconds != 7 {
		t.Fatalf("link %+v, want its 7-second check kept", l)
	}
	for _, c := range got.conv.Changes {
		if c.Kind == ChangeUnknownValue || c.Kind == ChangeUnknownField {
			t.Fatalf("listed %+v (%s), want nothing unknown", c, c.Words())
		}
	}
}

// A place on a tab that is there but isn't a number HOPS can use is refused saying so, with the value in
// Details; "has no place on its tab" stays for a place that is missing. (The 3.2 form's check, VerifyIDs,
// refuses these first; the converter's own refusal must still say the true reason.)
func TestUnusablePlaceIsRefusedSayingSo(t *testing.T) {
	for _, tc := range []struct{ name, placement, rule, detail string }{
		{"x is text", `{"x": "left", "y": 0, "w": 4, "h": 4}`, "its place on its tab isn't a whole number HOPS can use", `placement x "left"`},
		{"y is yes/no", `{"x": 0, "y": true, "w": 4, "h": 4}`, "its place on its tab isn't a whole number HOPS can use", `placement y true`},
		{"x is missing", `{"y": 0, "w": 4, "h": 4}`, "it has no place on its tab", "placement x/y"},
		{"y is null", `{"x": 0, "y": null, "w": 4, "h": 4}`, "it has no place on its tab", "placement x/y"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var raw configdoc.Obj
			src := `{"id": "a", "kind": "tile", "type": "link", "name": "A", "url": "https://a.example.com", "placement": ` + tc.placement + `}`
			if err := json.Unmarshal([]byte(src), &raw); err != nil {
				t.Fatal(err)
			}
			c := &converter{done: map[string]resolved{}, placeOf: map[string]Place{}, pathWhy: map[string]string{}, dash: "Home"}
			_, err := c.item(raw, &Tab{ID: "t", Name: "Main"}, nil)
			var r *ConvertRefusal
			if !errors.As(err, &r) || len(r.Problems) != 1 {
				t.Fatalf("got %v, want one refusal", err)
			}
			want := Problem{Where: `the tile "A" on the "Main" tab of the dashboard "Home"`, Rule: tc.rule, Detail: tc.detail}
			if p := r.Problems[0]; p != want {
				t.Fatalf("refused %+v, want %+v", p, want)
			}
		})
	}
}

// Review 3.6c list fixes, M3: through the real producer (the layout step growing a folder, then the converter), a
// moved note is "the note", not "the tile", and its kind is stored as a note.
func TestAMovedNoteIsCalledANote(t *testing.T) {
	doc := docB3(t)
	kids := doc["dashboards"].([]any)[0].(configdoc.Obj)["tabs"].([]any)[0].(configdoc.Obj)["root"].(configdoc.Obj)["children"].([]any)
	beside := kids[1].(configdoc.Obj)
	beside["type"] = "note"
	delete(beside, "url")
	delete(beside, "openMode")
	got := mustConvert(t, doc, nil)
	ch := changeOf(t, got, "f", "placement")
	if w := ch.Words(); !strings.Contains(w, `and the note "Beside" and the tile "Below" moved down to make room`) {
		t.Fatalf("words %q", w)
	}
	sameLines(t, created(t), []Change{ch})
}

// M3: a moved item of a kind HOPS doesn't know is refused when the list is stored, never stored as a tile.
func TestAMovedItemOfAnUnknownKindIsRefused(t *testing.T) {
	ctx := t.Context()
	db := created(t)
	c := Change{Kind: ChangeFolderGrown, Place: folderPlace, Field: "placement", Old: "8×6", New: "8×8",
		Moved: []MovedItem{{ID: "x", Name: "Thing", Kind: "tile", X: 1, Y: 9}}}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := raiseListing(ctx, tx, upgradeNoticeKind, "3.2.0", 1700000000000, []Change{c}); err == nil {
		t.Fatal("a moved item of kind \"tile\" was stored")
	}
}
