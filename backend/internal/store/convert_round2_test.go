package store

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

// Review 2 of phase 2.1 (2026-11-29), each finding as a test, run against 4f74a714 first (where each
// failed).

// R2-1: a picture kept inside the data on a dashboard's or tab's background is named after that
// dashboard or tab.
func TestRound2DataPictureNamedAfterItsPlace(t *testing.T) {
	png := func(s string) string {
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes(s))
	}
	doc := doc3(t, "", `"background": {"type": "image", "value": "`+png("dash")+`"}`)
	tab := doc["dashboards"].([]any)[0].(map[string]any)["tabs"].([]any)[0].(map[string]any)
	tab["background"] = map[string]any{"type": "image", "value": png("tab")}
	got := mustConvert(t, doc, nil)
	rows, err := got.db.Query(`SELECT name FROM backgrounds WHERE picture_sha256 IS NOT NULL ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		_ = rows.Scan(&n)
		names = append(names, n)
	}
	if strings.Join(names, ", ") != "Picture from Home, Picture from Main" {
		t.Fatalf("named %v", names)
	}
}

// R2-2 (rewritten for how a change is now stored, batch-2 review W2): a stored listing line never holds a
// picture's data, only its size; and no value is stored as words.
func TestRound2NoPictureDataInAChange(t *testing.T) {
	big := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes(strings.Repeat("x", 4000)))
	got := mustConvert(t, doc3(t, link("a", "0", `"iconUrl": "`+big+`"`)+", "+
		link("b", "4", `"noIcon": true, "iconUrl": "`+big+`"`)+", "+link("c", "8", `"iconUrl": "data:image/png;base64,@@bad@@"`), ""), nil)
	if len(got.conv.Changes) < 3 {
		t.Fatalf("%d changes, want the three pictures listed: %+v", len(got.conv.Changes), got.conv.Changes)
	}
	db := created(t)
	roundTrip(t, db, got.conv.Changes)
	if n := count(t, db, `SELECT count(*) FROM upgrade_changes WHERE old_value LIKE '%base64%' OR new_value LIKE '%base64%'
  OR length(old_value) > 200`); n != 0 {
		t.Fatalf("%d lines hold a picture's data", n)
	}
	if n := count(t, db, `SELECT count(*) FROM upgrade_changes WHERE old_kind = 'picture-data' AND old_value GLOB '[0-9]*'`); n == 0 {
		t.Fatal("no picture kept inside the data stored by its size")
	}
	if n := count(t, db, `SELECT count(*) FROM upgrade_changes WHERE old_value LIKE '%kept inside%'`); n != 0 {
		t.Fatal("a picture's mark stored as words")
	}
}

// R2-3 (rewritten, W2): columns and rows are stored as numbers, never as words like "2 across, 3 down", and
// worded only when shown.
func TestRound2SizesAsData(t *testing.T) {
	got := mustConvert(t, doc3(t, folder3("f", "0", `"maxTiles": {"cols": 2, "rows": 3}`, ""), ""), nil)
	c := changeOf(t, got, "f", "maxTiles")
	db := created(t)
	lines := roundTrip(t, db, []Change{c})
	wantRows(t, db, `SELECT old_kind || ' ' || old_value FROM upgrade_changes`, "per-page 2,3")
	if stored := storedChanges(t, db); len(lines) != 1 || lines[0].Words != c.Words() || len(stored) != 1 ||
		!strings.Contains(stored[0].Detail(), "(cols 2, rows 3)") {
		t.Fatalf("%+v", lines)
	}
}

// R2-5: a hidden note value says what the note is; a colour background's colour is "its colour".
func TestRound2NoteShapeAndColourWords(t *testing.T) {
	got := mustConvert(t, doc3(t, `{"id": "n", "kind": "tile", "type": "note", "name": "N", "shape": "sticky", "pin": "round",
		"placement": {"x": 0, "y": 0, "w": 4, "h": 4}}`, `"background": {"type": "color", "value": "#ABC"}`), nil)
	if w := wordsFor(t, got, "n", "pin"); !strings.Contains(w, "only a pinned note has a pin, and this note is a sticky note") {
		t.Errorf("%q", w)
	}
	if w := wordsFor(t, got, "d", "value"); !strings.Contains(w, "the dashboard's background had its colour written in a way HOPS now tidies") {
		t.Errorf("%q", w)
	}
}

// R2-6: a refusal about the whole data doesn't name "the data" as a place inside a sentence about it.
func TestRound2RefusalWithoutPlaceForTheData(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal([]byte(`{"schemaVersion": 3, "layoutVersion": 3, "dashboards": [{"id": "d", "name": "D", "path": "/d",
		"tabs": [{"id": "t", "name": "T", "root": {"columns": 24, "children": []}}]}]}`), &doc); err != nil {
		t.Fatal(err)
	}
	_, err := convertInto(t, created(t), doc, nil)
	if err == nil {
		t.Fatal("converted")
	}
	if msg := err.Error(); strings.Contains(msg, "the data:") || !strings.Contains(msg, "keeps your data as it was: it isn't laid out") {
		t.Fatalf("%q", msg)
	}
}
