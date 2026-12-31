package store

import (
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
)

// The converter reads what released HOPS wrote (and the built-in Sample), nothing else (Task 9.02, A02-8): a setting
// only a 3.2 development build ever had is, in a file edited by hand, a setting HOPS doesn't know: listed as one,
// never read, and never dropped without a word.

func wantUnknown(t *testing.T, doc configdoc.Obj, id string, fields ...string) *converted {
	t.Helper()
	got := mustConvert(t, doc, nil)
	for _, field := range fields {
		if c := changeOf(t, got, id, field); c.Kind != ChangeUnknownField {
			t.Errorf("%s: %+v, want it listed as a setting HOPS doesn't know", field, c)
		}
	}
	return got
}

func TestConvertKnowsNoRemoteScriptTile(t *testing.T) {
	got := wantUnknown(t, doc3(t, `{"id": "s", "kind": "tile", "type": "sshScript", "name": "Back up", "url": "https://nas.example.com",
		"computer": "h1", "action": "backup", "showOutput": false, "whenClicked": "confirm", "stopAfterMinutes": 5, "signedInOnly": false,
		"placement": {"x": 0, "y": 0, "w": 4, "h": 4}}`, ""),
		"s", "computer", "action", "showOutput", "whenClicked", "stopAfterMinutes", "signedInOnly")
	if it := itemOf(t, got, "s"); it.Kind != KindLink || it.Link == nil || it.Link.URL != "https://nas.example.com" {
		t.Errorf("%+v, want a link tile, as every released HOPS drew it", it)
	}
	if c := changeOf(t, got, "s", "type"); c.Kind != ChangeUnknownValue || c.Reason != reasonReadLink {
		t.Errorf("its kind: %+v", c)
	}
}

func TestConvertKnowsNoCheckRulesOfATilesOwn(t *testing.T) {
	got := wantUnknown(t, doc3(t, link("a", "0", `"statusCheck": {"enabled": true, "timeoutSeconds": 5, "mustContain": "ok", "upCodes": "200"}`), ""),
		"a", "timeoutSeconds", "mustContain", "upCodes")
	if l := itemOf(t, got, "a").Link; !l.StatusCheck || l.TimeoutSeconds != nil || l.MustContain != "" || l.UpCodes != nil {
		t.Errorf("%+v, want its check on, by the dashboard's rules", l)
	}
}

func TestConvertKnowsNoSizingOfAFoldersTiles(t *testing.T) {
	doc := doc3(t, folder3("f", "0", `"itemSizing": "own", "contentSize": "large"`, `{"id": "a", "kind": "tile", "type": "link", "name": "A", "url": "http://192.168.1.2/"}`), `"newItemSize": "large"`)
	got := wantUnknown(t, doc, "f", "itemSizing")
	if f := itemOf(t, got, "f").Folder; f.ItemSizing != "" || f.ContentSize != "large" {
		t.Errorf("sizing %q, contents size %q, want none and its contents size kept, as every released HOPS drew it", f.ItemSizing, f.ContentSize)
	}
	wantUnknown(t, doc, "d", "newItemSize")
	if d := dash(t, got); d.NewItemSize != "" {
		t.Errorf("size for new tiles %q", d.NewItemSize)
	}
}

// A note's looks: the built-in Sample has a pinned note (its pin's colour and place, its droop) and a taped one, so
// those are read for the shape that shows them; no file HOPS made holds anything else of them.
func TestConvertKnowsOnlyTheSamplesNoteLooks(t *testing.T) {
	note := func(id, x, extra string) string {
		return `{"id": "` + id + `", "kind": "tile", "type": "note", "name": "` + id + `", ` + extra + `, "placement": {"x": ` + x + `, "y": 0, "w": 4, "h": 4}}`
	}
	doc := doc3(t, note("p", "0", `"shape": "pinned", "pin": "round", "pinColor": "#112233", "notePinAt": "left", "noteDroop": true, "pinMetal": "brass", "tape": "corners"`)+", "+
		note("s", "8", `"shape": "speech", "noteTail": "left", "pin": "round", "pinColor": "#112233", "notePinAt": "left", "noteDroop": true`)+", "+
		note("k", "16", `"shape": "sticky", "noteFold": "left"`)+", "+
		note("m", "24", `"shape": "pinned", "noteDroop": true`), "")
	got := wantUnknown(t, doc, "p", "pinMetal", "tape")
	wantUnknown(t, doc, "s", "noteTail", "pin", "pinColor", "notePinAt", "noteDroop")
	wantUnknown(t, doc, "k", "noteFold")
	wantUnknown(t, doc, "m", "noteDroop")
	if n := itemOf(t, got, "p").Note; n.Pin != "round" || n.PinColor != "#112233" || n.PinAt != "left" || !n.Droop || n.PinMetal != "" || n.Tape != "" {
		t.Errorf("the pinned note: %+v", n)
	}
	for _, id := range []string{"s", "k", "m"} {
		if n := itemOf(t, got, id).Note; n.Pin != "" || n.PinColor != "" || n.PinAt != "" || n.Droop || n.Tail != "" || n.Fold != "" {
			t.Errorf("%s: %+v", id, n)
		}
	}
}

// No icon on a tile and a closed folder's most tiles per page are in the built-in Sample, so they are read there; the
// Sample never holds an icon beside No icon, No icon on a note, or a most per page on a folder of the tab itself.
func TestConvertKnowsOnlyTheSamplesNoIconAndMostPerPage(t *testing.T) {
	doc := doc3(t, link("a", "0", `"noIcon": true, "icon": "mdi:home", "iconUrl": "/icons/one.png"`)+", "+
		`{"id": "n", "kind": "tile", "type": "note", "name": "N", "icon": "mdi:home", "noIcon": true, "placement": {"x": 8, "y": 0, "w": 4, "h": 4}}, `+
		folder3("f", "16", `"maxTiles": {"cols": 2, "rows": 2}`, ""), "")
	got := wantUnknown(t, doc, "a", "icon", "iconUrl")
	wantUnknown(t, doc, "n", "noIcon")
	wantUnknown(t, doc, "f", "maxTiles")
	if a := itemOf(t, got, "a"); a.Icon != "none" {
		t.Errorf("the tile's icon %q, want No icon", a.Icon)
	}
	if n := itemOf(t, got, "n"); n.Icon != "mdi:home" {
		t.Errorf("the note's icon %q", n.Icon)
	}
}
